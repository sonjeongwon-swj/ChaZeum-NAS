package main

import (
	"context"
	"crypto/sha256"
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"golang.zx2c4.com/wireguard/tun"
	"golang.zx2c4.com/wireguard/windows/tunnel/winipcfg"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

func svcName() string { return "ChaZeumNAS6" + role }
func ifName() string {
	if server() {
		return "CZNAS6Server"
	}
	return "CZNAS6Client"
}
func ensureService(root string) error {
	m, e := mgr.Connect()
	if e != nil {
		return e
	}
	defer m.Disconnect()
	s, e := m.OpenService(svcName())
	if errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		s, e = m.CreateService(svcName(), filepath.Join(root, "ChaZeumVPN.exe"), mgr.Config{StartType: mgr.StartAutomatic, DisplayName: "차즘 NAS 6.4 " + role + " 서비스", Description: "차즘 NAS 서비스와 등록한 기기 연결"}, "service")
	}
	if e != nil {
		return e
	}
	defer s.Close()
	cfg, e := s.Config()
	if e != nil {
		return e
	}
	if !strings.EqualFold(cfg.BinaryPathName, windows.ComposeCommandLine([]string{filepath.Join(root, "ChaZeumVPN.exe"), "service"})) && !strings.EqualFold(cfg.BinaryPathName, `"`+filepath.Join(root, "ChaZeumVPN.exe")+`" service`) {
		return errors.New("기존 서비스의 실행 경로가 차즘 NAS와 다릅니다.")
	}
	if cfg.DisplayName == "차즘 NAS 6.3 "+role+" 서비스" || cfg.DisplayName == "차즘 NAS 6.1 "+role+" 서비스" || cfg.DisplayName == "차즘 NAS 6.2 "+role+" 서비스" {
		cfg.DisplayName = "차즘 NAS 6.4 " + role + " 서비스"
		if e = s.UpdateConfig(cfg); e != nil {
			return e
		}
	}
	e = s.Start()
	if errors.Is(e, windows.ERROR_SERVICE_ALREADY_RUNNING) {
		return nil
	}
	return e
}

type handler struct{ root string }

func (h handler) Execute(_ []string, control <-chan svc.ChangeRequest, status chan<- svc.Status) (bool, uint32) {
	status <- svc.Status{State: svc.StartPending}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		var workers sync.WaitGroup
		if server() {
			workers.Add(1)
			go func() { defer workers.Done(); watchJobs(ctx, h.root) }()
		}
		h.watch(ctx)
		workers.Wait()
	}()
	running := svc.Status{State: svc.Running, Accepts: svc.AcceptStop | svc.AcceptShutdown}
	status <- running
	for req := range control {
		switch req.Cmd {
		case svc.Interrogate:
			status <- running
		case svc.Stop, svc.Shutdown:
			status <- svc.Status{State: svc.StopPending}
			cancel()
			<-done
			_ = regSet("Ready", "")
			return false, 0
		}
	}
	cancel()
	<-done
	return false, 0
}
func pause(ctx context.Context, d time.Duration) bool {
	select {
	case <-ctx.Done():
		return false
	case <-time.After(d):
		return true
	}
}
func (h handler) watch(ctx context.Context) {
	path := filepath.Join(h.root, "vault", "config.dpapi")
	for ctx.Err() == nil {
		_ = regSet("Ready", "")
		raw, e := os.ReadFile(path)
		if e != nil {
			pause(ctx, time.Second)
			continue
		}
		sum := sha256.Sum256(raw)
		c, e := loadConfig(h.root)
		if e != nil || !server() && c.Registration == nil || server() && (len(c.Peers) == 0 || !vpnAllowed(h.root)) {
			pause(ctx, time.Second)
			continue
		}
		active, cancel := context.WithCancel(ctx)
		done := make(chan error, 1)
		go func() { done <- transport(active, c) }()
		ticker := time.NewTicker(time.Second)
		watching := true
		for watching {
			select {
			case <-ctx.Done():
				cancel()
				<-done
				watching = false
			case e := <-done:
				if e != nil {
					_ = regSet("Detail", e.Error())
				}
				watching = false
			case <-ticker.C:
				b, e := os.ReadFile(path)
				if e != nil || sha256.Sum256(b) != sum || server() && !vpnAllowed(h.root) {
					cancel()
					<-done
					watching = false
				}
			}
		}
		ticker.Stop()
		cancel()
		_ = regSet("Ready", "")
		pause(ctx, 500*time.Millisecond)
	}
}
func powershellPath() (string, error) {
	s, e := windows.GetSystemDirectory()
	return filepath.Join(s, `WindowsPowerShell\v1.0\powershell.exe`), e
}
func routeOnAdapter(ip netip.Addr, name string) bool {
	if !ip.Is4() {
		return false
	}
	dev, e := net.InterfaceByName(name)
	if e != nil {
		return false
	}
	var idx uint32
	e = windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: ip.As4()}, &idx)
	return e == nil && int(idx) == dev.Index
}
func serviceRunning() bool {
	m, e := windows.OpenSCManager(nil, nil, windows.SC_MANAGER_CONNECT)
	if e != nil {
		return false
	}
	defer windows.CloseServiceHandle(m)
	s, e := windows.OpenService(m, wide(svcName()), windows.SERVICE_QUERY_STATUS)
	if e != nil {
		return false
	}
	defer windows.CloseServiceHandle(s)
	var st windows.SERVICE_STATUS
	return windows.QueryServiceStatus(s, &st) == nil && st.CurrentState == windows.SERVICE_RUNNING
}
func registeredInterface(ip netip.Addr, expected string) bool {
	var idx uint32
	if e := windows.GetBestInterfaceEx(&windows.SockaddrInet4{Addr: ip.As4()}, &idx); e != nil {
		return false
	}
	luid, e := winipcfg.LUIDFromIndex(idx)
	return e == nil && strconv.FormatUint(uint64(luid), 10) == expected && routeOnAdapter(ip, ifName())
}
func loopInterface() (winipcfg.LUID, error) {
	interfaces, e := net.Interfaces()
	if e != nil {
		return 0, e
	}
	for _, it := range interfaces {
		if it.Flags&net.FlagLoopback != 0 {
			return winipcfg.LUIDFromIndex(uint32(it.Index))
		}
	}
	return 0, errors.New("로컬 차단 경로를 만들 수 없습니다.")
}

const guardMetric = 40000

func guardRoute(dst netip.Addr) error {
	lo, e := loopInterface()
	if e != nil {
		return e
	}
	p := netip.PrefixFrom(dst, 32)
	zero := netip.IPv4Unspecified()
	if row, e := lo.Route(p, zero); e == nil {
		if row.Metric != guardMetric {
			return errors.New("같은 NAS 주소에 기존 루프백 경로가 있습니다.")
		}
		return nil
	}
	return lo.AddRoute(p, zero, guardMetric)
}
func transport(ctx context.Context, c Config) error {
	ownKey := pub(c.Secret)
	key := ownKey
	id := byte(1)
	port := c.Port
	if !server() {
		g := c.Registration
		if g == nil {
			return errNoRoute
		}
		if e := g.validate(ownKey); e != nil {
			return e
		}
		key = g.Server
		id = g.ID
		port = 0
	}
	ip := overlay(key, id)
	dst := overlay(key, 1)
	t, e := tun.CreateTUN(ifName(), 1380)
	if e != nil {
		return e
	}
	native, ok := t.(*tun.NativeTun)
	if !ok {
		t.Close()
		return errors.New("VPN 어댑터를 확인하지 못했습니다.")
	}
	luid := winipcfg.LUID(native.LUID())
	d, e := engine(t, c.Secret, port)
	if e != nil {
		return e
	}
	defer d.Close()
	iface, e := luid.IPInterface(windows.AF_INET)
	if e != nil {
		return e
	}
	iface.SitePrefixLength = 0
	iface.ForwardingEnabled = false
	if e = iface.Set(); e != nil {
		return e
	}
	// The client only installs a /32 route to this NAS. No default route or DNS change.
	if e = luid.AddIPAddress(netip.PrefixFrom(ip, 32)); e != nil && !errors.Is(e, windows.ERROR_OBJECT_ALREADY_EXISTS) {
		return e
	}
	addRoute := func(a netip.Addr) error {
		e := luid.AddRoute(netip.PrefixFrom(a, 32), netip.IPv4Unspecified(), 0)
		if errors.Is(e, windows.ERROR_OBJECT_ALREADY_EXISTS) {
			return nil
		}
		return e
	}
	if server() {
		for _, p := range c.Peers {
			a := overlay(key, p.ID)
			if e = addRoute(a); e != nil {
				return e
			}
			if e = d.IpcSet(peerEntry(p.Key, a.String(), "", false)); e != nil {
				return e
			}
		}
		listener, e := echoListener(net.IP(ip.AsSlice()))
		if e != nil {
			return e
		}
		defer listener.Close()
		go echoLoop(listener)
		_ = regSet("Detail", "기기 승인 목록을 적용했습니다.")
		<-ctx.Done()
		return nil
	}
	if e = guardRoute(dst); e != nil {
		return e
	}
	if e = addRoute(dst); e != nil {
		return e
	}
	g := *c.Registration
retry:
	for ctx.Err() == nil {
		_, nets := lanCandidates()
		choices := connectionChoices(ctx, g, nets, net.DefaultResolver.LookupNetIP)
		for _, p := range choices {
			if ctx.Err() != nil {
				break
			}
			res, cancel := context.WithTimeout(ctx, 2*time.Second)
			name, portStr, _ := net.SplitHostPort(p.Address)
			ips, e := net.DefaultResolver.LookupNetIP(res, "ip4", name)
			cancel()
			if e != nil {
				continue
			}
			for _, resolved := range ips {
				address := resolved.Unmap()
				if !address.Is4() || !address.IsGlobalUnicast() || address == dst || routeOnAdapter(address, ifName()) {
					continue
				}
				endpoint := net.JoinHostPort(address.String(), portStr)
				if e = d.IpcSet(peerEntry(key, dst.String(), endpoint, true)); e != nil {
					continue
				}
				mode := "WAN"
				if p.Local {
					mode = "LAN"
				}
				timeout := time.Duration(2800) * time.Millisecond
				if !p.Local {
					timeout = 7500 * time.Millisecond
				}
				for ctx.Err() == nil && routeOnAdapter(dst, ifName()) && probe(net.IP(ip.AsSlice()), net.IP(dst.AsSlice()), timeout) && boundPeer(d, key, endpoint) {
					_ = regSet("Ready", strings.Join([]string{key, mode, strconv.FormatInt(time.Now().Unix(), 10), strconv.FormatUint(uint64(luid), 10)}, "|"))
					_ = regSet("Detail", mode)
					if !pause(ctx, 2*time.Second) {
						break
					}
					// Re-evaluate on movement, including returning from WAN to the registered LAN.
					_, now := lanCandidates()
					if !slices.Equal(now, nets) {
						_ = regSet("Ready", "")
						continue retry
					}
				}
				_ = regSet("Ready", "")
			}
		}
		if ctx.Err() == nil {
			_ = regSet("Detail", "등록된 NAS에 연결할 수 없습니다. 공유기를 바꿨다면 서버 주소와 VPN 포트 전달을 확인하세요.")
			pause(ctx, 3*time.Second)
		}
	}
	return nil
}
