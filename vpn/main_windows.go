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
	_, _ = windows.MessageBox(0, wide(msg), wide("차즘 NAS 6.4"), 0x40)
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
		for _, kind := range managedShareKinds {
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
	if e = createShortcut(root); e != nil {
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
	if len(os.Args) == 3 && os.Args[1] == "document-text" {
		return documentWorker(os.Args[2])
	}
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
	case "recovery":
		return recoveryCLI(root)
	case "drive-panel", "drive-raid-panel", "raid-panel", "snapshots-panel":
		selected := ""
		if args[0] == "drive-panel" && len(args) == 2 {
			selected = args[1]
		}
		_, err := recoveryPanel(root, args[0], selected, false)
		return err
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
	case "supporter":
		return supporterCommand(self, args[1:])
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
		if !server() && c.Registration != nil {
			g := c.Registration
			host := g.WAN
			if host == "" && len(g.LAN) != 0 {
				host = g.LAN[0]
			}
			fmt.Println(host)
			fmt.Println(g.Port)
			fmt.Println("registered")
			return nil
		}
		fmt.Println(c.WAN)
		fmt.Println(c.Port)
		for _, p := range c.Peers {
			fmt.Println(p.Key)
		}
		return nil
	case "update-endpoint":
		if server() || len(args) != 3 {
			return errors.New("사용자용에서 NAS 주소와 UDP 포트를 입력하세요.")
		}
		port, err := strconv.Atoi(args[2])
		if err != nil {
			return errors.New("서버 UDP 포트는 1~65535 사이의 숫자입니다.")
		}
		return withConfig(root, func(c *Config) error { return updateEndpoint(c, args[1], port) })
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
		if len(os.Args) < 2 || os.Args[1] == "install" || os.Args[1] == "dashboard" || os.Args[1] == "settings" || os.Args[1] == "uninstall" || os.Args[1] == "drive-raid-panel" || os.Args[1] == "drive-panel" || os.Args[1] == "raid-panel" || os.Args[1] == "snapshots-panel" {
			pop(e.Error())
		} else {
			fmt.Fprintln(os.Stderr, e)
		}
		os.Exit(1)
	}
}
