package main

import (
	"bytes"
	"crypto/sha256"
	_ "embed"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"net/netip"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

//go:embed payload/wintun.dll
var driver []byte

//go:embed payload/notices.txt
var notices []byte

//go:embed payload/desktop.exe
var desktop []byte

//go:embed settings.ps1
var settings string

//go:embed "사용 안내.txt"
var userGuide []byte

//go:embed mac-backup.sh
var macHelper []byte

const driverHash = "e5da8447dc2c320edc0fc52fa01885c103de8c118481f683643cacc3220dafce"

func desktopName() string {
	if server() {
		return "Chazeum-NAS_SERVER.exe"
	}
	return "Chazeum-NAS_USER.exe"
}
func pop(msg string) {
	_, _ = windows.MessageBox(0, wide(msg), wide("차즘 NAS 6.1"), 0x40)
}

type shellInfo struct {
	Size, Mask            uint32
	Window                uintptr
	Verb, File, Args, Dir *uint16
	Show                  int32
	Instance              uintptr
	ID                    uintptr
	Class                 *uint16
	ClassKey              uintptr
	Hot                   uint32
	Icon                  uintptr
	Process               windows.Handle
}

func elevate(path, args string) error {
	si := shellInfo{Mask: 0x40 | 0x100, Verb: wide("runas"), File: wide(path), Args: wide(args), Show: 1}
	si.Size = uint32(unsafe.Sizeof(si))
	f := windows.NewLazySystemDLL("shell32.dll").NewProc("ShellExecuteExW")
	ret, _, e := f.Call(uintptr(unsafe.Pointer(&si)))
	if ret == 0 {
		return e
	}
	if si.Process == 0 {
		return errors.New("설치 프로세스를 확인하지 못했습니다.")
	}
	defer windows.CloseHandle(si.Process)
	windows.WaitForSingleObject(si.Process, windows.INFINITE)
	var code uint32
	if e = windows.GetExitCodeProcess(si.Process, &code); e != nil {
		return e
	}
	if code != 0 {
		return fmt.Errorf("관리자 작업을 완료하지 못했습니다 (%d).", code)
	}
	return nil
}
func install(root, self string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("최초 설치에는 Windows 관리자 승인이 필요합니다.")
	}
	if fmt.Sprintf("%x", sha256.Sum256(driver)) != driverHash {
		return errors.New("VPN 드라이버 무결성 검사 실패")
	}
	if e := os.MkdirAll(root, 0755); e != nil {
		return e
	}
	for _, p := range []string{filepath.Dir(root), root} {
		a, e := windows.GetFileAttributes(wide(p))
		if e != nil {
			return e
		}
		if a&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("설치 폴더의 실제 위치를 확인하세요.")
		}
	}
	me, e := os.ReadFile(self)
	if e != nil {
		return e
	}
	parts := []installedPart{{"ChaZeumVPN.exe", me}, {"wintun.dll", driver}, {desktopName(), desktop}, {"NOTICE.txt", notices}, {"사용 안내.txt", append([]byte{0xef, 0xbb, 0xbf}, userGuide...)}}
	return applyVersion(root, parts, func() error { return finishInstall(root) })
}
func finishInstall(root string) error {
	var e error
	if e = withConfig(root, nil); e != nil {
		return e
	}
	if server() {
		st, err := settingsStore(root)
		if err != nil {
			return err
		}
		old, err := loadConfig(root)
		if err != nil {
			return err
		}
		if err = st.MarkPreviousVPN(len(old.Peers) > 0); err != nil {
			return err
		}
		cfg, err := st.Load()
		if err != nil {
			return err
		}
		for _, kind := range []string{"files", "photos", "backup", "sync"} {
			f := cfg.Features[kind]
			if f.Enabled {
				if err = applyShares(kind, f, f); err != nil {
					return err
				}
			}
		}
	}
	if e = ensureService(root); e != nil {
		return e
	}
	// Common Start Menu shortcut opens the correct role with the user's own token.
	ps, e := powershellPath()
	if e != nil {
		return e
	}
	name := "차즘 NAS 사용자용"
	if server() {
		name = "차즘 NAS 서버용"
	}
	script := `$ErrorActionPreference='Stop';$s=(New-Object -ComObject WScript.Shell).CreateShortcut((Join-Path ([Environment]::GetFolderPath('CommonPrograms')) ($env:CZ_LINK+'.lnk')));$s.TargetPath=$env:CZ_TARGET;$s.IconLocation=$env:CZ_ICON+',0';$s.Save()`
	cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command", script)
	cmd.Env = append(os.Environ(), "CZ_LINK="+name, "CZ_TARGET="+filepath.Join(root, "ChaZeumVPN.exe"), "CZ_ICON="+filepath.Join(root, desktopName()))
	if e = cmd.Run(); e != nil {
		return e
	}
	return uninstallEntry(root)
}
func check(key, ip string) int {
	if !validKey(key) || overlay(key, 1).String() != ip {
		return 1
	}
	dst := netip.MustParseAddr(ip)
	deadline := time.Now().Add(26 * time.Second)
	for time.Now().Before(deadline) {
		ready, _ := regRead("Ready")
		p := strings.Split(ready, "|")
		if len(p) == 4 && p[0] == key && (p[1] == "LAN" || p[1] == "WAN") {
			t, e := strconv.ParseInt(p[2], 10, 64)
			age := time.Since(time.Unix(t, 0))
			if e == nil && age >= 0 && age < 6*time.Second && registeredInterface(dst, p[3]) && serviceRunning() {
				// An authenticated check written by SYSTEM plus the current OS route is
				// sufficient here; opening the service with full access would reject standard users.
				if p[1] == "LAN" {
					return 0
				}
				return 10
			}
		}
		time.Sleep(170 * time.Millisecond)
	}
	return 1
}
func launchSettings(root, self string) error {
	if !windows.GetCurrentProcessToken().IsElevated() {
		return elevate(self, "settings")
	}
	ps, e := powershellPath()
	if e != nil {
		return e
	}
	cmd := exec.Command(ps, "-NoLogo", "-NoProfile", "-STA", "-Command", settings)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	cmd.Env = append(os.Environ(), "CZ_HOST="+filepath.Join(root, "ChaZeumVPN.exe"), "CZ_ROLE="+role)
	return cmd.Run()
}
func run() error {
	root, e := rootDir()
	if e != nil {
		return e
	}
	self, e := os.Executable()
	if e != nil {
		return e
	}
	args := os.Args[1:]
	if len(args) == 0 {
		target := filepath.Join(root, "ChaZeumVPN.exe")
		same := strings.EqualFold(filepath.Clean(self), target)
		if !same {
			me, e := os.ReadFile(self)
			if e != nil {
				return e
			}
			installed, _ := os.ReadFile(target)
			d, _ := os.ReadFile(filepath.Join(root, desktopName()))
			w, _ := os.ReadFile(filepath.Join(root, "wintun.dll"))
			_, registered := regRead("Request")
			if !bytes.Equal(me, installed) || !bytes.Equal(d, desktop) || !bytes.Equal(w, driver) || registered != nil {
				if windows.GetCurrentProcessToken().IsElevated() {
					e = install(root, self)
				} else {
					e = elevate(self, "install")
				}
				if e != nil {
					return e
				}
			}
		}
		return openRole(root, "dashboard")
	}
	switch args[0] {
	case "dashboard":
		return dashboard(root)
	case "client-watch":
		return clientWatch(root)
	case "library":
		return libraryCLI(root, args[1:])
	case "service":
		return svc.Run(svcName(), handler{root})
	case "install":
		return install(root, self)
	case "uninstall":
		return uninstall(root, self)
	case "settings":
		return launchSettings(root, self)
	case "check":
		if len(args) != 3 || server() {
			return errNoRoute
		}
		os.Exit(check(args[1], args[2]))
	case "info":
		c, e := loadConfig(root)
		if e != nil {
			return e
		}
		fmt.Println("CZ6R." + pub(c.Secret))
		fmt.Println(c.WAN)
		fmt.Println(c.Port)
		for _, p := range c.Peers {
			fmt.Println(p.Key)
		}
		return nil
	case "approve":
		if !server() || len(args) != 4 {
			return errors.New("승인 정보를 확인하세요.")
		}
		port, e := strconv.Atoi(args[3])
		if e != nil {
			return e
		}
		lan, _ := lanCandidates()
		var grant Grant
		wan := args[2]
		if wan == "-" {
			wan = ""
		}
		e = withConfig(root, func(c *Config) error { var e error; grant, e = approve(c, args[1], lan, wan, port); return e })
		if e == nil {
			fmt.Println(grantCode(grant))
		}
		return e
	case "revoke":
		if !server() || len(args) != 2 || !validKey(args[1]) {
			return errors.New("선택한 기기를 확인하세요.")
		}
		return withConfig(root, func(c *Config) error {
			t := slices.DeleteFunc(c.Peers, func(p Peer) bool { return p.Key == args[1] })
			if len(t) == len(c.Peers) {
				return errors.New("등록된 기기를 찾지 못했습니다.")
			}
			c.Peers = t
			return nil
		})
	case "register":
		if server() || len(args) != 2 {
			return errors.New("승인 코드를 확인하세요.")
		}
		return withConfig(root, func(c *Config) error {
			g, e := parseGrant(args[1], pub(c.Secret))
			if e != nil {
				return e
			}
			if c.Registration != nil && c.Registration.Server != g.Server {
				return errors.New("이미 다른 서버를 등록했습니다. 현재 연결 설정을 먼저 정리하세요.")
			}
			c.Registration = &g
			return nil
		})
	}
	return errors.New("지원하지 않는 작업입니다.")
}
func main() {
	if e := run(); e != nil {
		if len(os.Args) < 2 || os.Args[1] == "install" || os.Args[1] == "dashboard" || os.Args[1] == "settings" || os.Args[1] == "uninstall" {
			pop(e.Error())
		} else {
			fmt.Fprintln(os.Stderr, e)
		}
		os.Exit(1)
	}
}
