package main

import (
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
	"net/netip"
	"os"
	"os/exec"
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
	title := "차즘 NAS 6.0 비공개 시험판 · 사용자용"
	if server() {
		title = "차즘 NAS 6.0 비공개 시험판 · 서버용"
	}
	for n, v := range map[string]string{"DisplayName": title, "DisplayVersion": "6.0.0.1", "Publisher": "ChaZeum NAS", "DisplayIcon": filepath.Join(root, desktopName()), "UninstallString": windows.ComposeCommandLine([]string{filepath.Join(root, "ChaZeumVPN.exe"), "uninstall"})} {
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
	yes, _ := windows.MessageBox(0, wide("이 역할의 6.0 시험판·VPN 서비스·기기 등록 키를 제거할까요? 열려 있는 NAS 파일을 먼저 저장하세요."), wide("차즘 NAS 시험판 제거"), 0x124)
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
		ps, e := powershellPath()
		if e != nil {
			return e
		}
		script := `$ErrorActionPreference='Stop'; foreach($n in 'UDP','SMB','Echo') {Get-NetFirewallRule -Name ('ChaZeumNAS6-'+$n) -ErrorAction SilentlyContinue | Where-Object {$_.Group -eq 'ChaZeum NAS 6 Review'} | Remove-NetFirewallRule}`
		if e = exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script).Run(); e != nil {
			return e
		}
	}
	programs, e := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if e != nil {
		return e
	}
	shortcut := "차즘 NAS 6.0 사용자용.lnk"
	if server() {
		shortcut = "차즘 NAS 6.0 서버용.lnk"
	}
	paths := []string{filepath.Join(programs, shortcut), filepath.Join(root, "vault", "config.dpapi"), filepath.Join(root, "vault", "edit.lock"), filepath.Join(root, "vault"), filepath.Join(root, desktopName()), filepath.Join(root, "wintun.dll"), filepath.Join(root, "NOTICE.txt"), self, root}
	for _, p := range paths {
		if e = removeInstalled(p); e != nil {
			return e
		}
	}
	if e = registry.DeleteKey(registry.LOCAL_MACHINE, regKey()); e != nil && !errors.Is(e, windows.ERROR_FILE_NOT_FOUND) {
		return e
	}
	return registry.DeleteKey(registry.LOCAL_MACHINE, uninstallKey())
}
