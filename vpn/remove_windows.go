package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"time"
)

func uninstallKey() string {
	return `SOFTWARE\Microsoft\Windows\CurrentVersion\Uninstall\ChaZeumNAS6Preview` + role
}
func uninstallEntry(root string) error {
	k, _, e := registry.CreateKey(registry.LOCAL_MACHINE, uninstallKey(), registry.SET_VALUE|registry.WOW64_64KEY)
	if e != nil {
		return e
	}
	defer k.Close()
	title := "차즘 NAS 6.2 · 사용자용"
	if server() {
		title = "차즘 NAS 6.2 · 서버용"
	}
	for n, v := range map[string]string{"DisplayName": title, "DisplayVersion": "6.2.0.0", "Publisher": "ChaZeum NAS", "DisplayIcon": filepath.Join(root, desktopName()), "UninstallString": windows.ComposeCommandLine([]string{filepath.Join(root, "ChaZeumVPN.exe"), "uninstall"})} {
		if e = k.SetStringValue(n, v); e != nil {
			return e
		}
	}
	return nil
}
func removeInstalled(p string) error {
	e := os.Remove(p)
	if e == nil || os.IsNotExist(e) {
		return nil
	}
	return windows.MoveFileEx(wide(p), nil, windows.MOVEFILE_DELAY_UNTIL_REBOOT)
}
func uninstall(root, self string) error {
	if !strings.EqualFold(filepath.Clean(self), filepath.Join(root, "ChaZeumVPN.exe")) {
		return errors.New("설치된 앱에서 제거를 실행하세요.")
	}
	if !windows.GetCurrentProcessToken().IsElevated() {
		return elevate(self, "uninstall")
	}
	yes, _ := windows.MessageBox(0, wide("이 역할의 프로그램과 서비스를 제거할까요? 데이터와 설정을 보존합니다. 열려 있는 NAS 파일을 먼저 저장하세요."), wide("차즘 NAS 제거"), 0x124)
	if yes != 6 {
		return nil
	}
	c, _ := loadConfig(root)
	m, e := mgr.Connect()
	if e != nil {
		return e
	}
	defer m.Disconnect()
	s, e := m.OpenService(svcName())
	if e == nil {
		defer s.Close()
		cfg, e := s.Config()
		if e != nil {
			return e
		}
		if !strings.EqualFold(cfg.BinaryPathName, windows.ComposeCommandLine([]string{self, "service"})) {
			return errors.New("서비스 경로가 다릅니다.")
		}
		status, e := s.Query()
		if e != nil {
			return e
		}
		if status.State != svc.Stopped {
			_, e = s.Control(svc.Stop)
			if e != nil && !errors.Is(e, windows.ERROR_SERVICE_NOT_ACTIVE) {
				return e
			}
			end := time.Now().Add(35 * time.Second)
			for time.Now().Before(end) {
				status, e = s.Query()
				if e != nil {
					return e
				}
				if status.State == svc.Stopped {
					break
				}
				time.Sleep(150 * time.Millisecond)
			}
			if status.State != svc.Stopped {
				return errors.New("VPN 서비스가 아직 종료 중입니다.")
			}
		}
		if e = s.Delete(); e != nil {
			return e
		}
	} else if !errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return e
	}
	if !server() && c.Registration != nil {
		if lo, e := loopInterface(); e == nil {
			p := netip.PrefixFrom(overlay(c.Registration.Server, 1), 32)
			z := netip.IPv4Unspecified()
			if row, e := lo.Route(p, z); e == nil && row.Metric == guardMetric {
				if e = lo.DeleteRoute(p, z); e != nil {
					return e
				}
			}
		}
	}
	if server() {
		st, err := settingsStore(root)
		if err != nil {
			return err
		}
		cfg, err := st.Load()
		if err != nil {
			return err
		}
		for _, kind := range []string{"files", "photos", "backup", "sync"} {
			f := cfg.Features[kind]
			for _, sh := range shareList(kind, f) {
				if err = removeShare(sh); err != nil {
					return err
				}
			}
		}
	} else if e = userStartup(root, false); e != nil {
		return e
	}
	programs, e := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if e != nil {
		return e
	}
	shortcut := "차즘 NAS 사용자용.lnk"
	if server() {
		shortcut = "차즘 NAS 서버용.lnk"
	}
	paths := []string{filepath.Join(programs, shortcut), filepath.Join(root, desktopName()), filepath.Join(root, "wintun.dll"), filepath.Join(root, "NOTICE.txt"), filepath.Join(root, "사용 안내.txt"), self}
	for _, p := range paths {
		if e = removeInstalled(p); e != nil {
			return e
		}
	}
	_ = regSet("Ready", "")
	return registry.DeleteKey(registry.LOCAL_MACHINE, uninstallKey())
}
