package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

type managedShare struct {
	Name, Path, Mark, Principal string
	Write                       bool
}
type shareInfo502 struct {
	Name                              *uint16
	Type                              uint32
	Remark                            *uint16
	Permissions, MaxUses, CurrentUses uint32
	Path, Password                    *uint16
	Reserved                          uint32
	Security                          *windows.SECURITY_DESCRIPTOR
}

var netAPI = windows.NewLazySystemDLL("netapi32.dll")
var shareAdd = netAPI.NewProc("NetShareAdd")
var shareRead = netAPI.NewProc("NetShareGetInfo")
var shareDrop = netAPI.NewProc("NetShareDel")
var netFree = netAPI.NewProc("NetApiBufferFree")
var managedShareKinds = []string{"files", "photos", "backup", "sync", "search"}

func shareList(kind string, f library.Feature) []managedShare {
	if !f.Enabled {
		return nil
	}
	share := func(name, folder string, write bool) managedShare {
		return managedShare{name, folder, "ChaZeum NAS 6.1/" + kind, f.Account, write}
	}
	switch kind {
	case "files":
		folder := f.Folder
		if f.BoundVolume != "" && f.BoundShare != "" {
			folder = f.BoundShare
		}
		return []managedShare{share("CZ-Files", folder, true)}
	case "search":
		return []managedShare{share("CZ-Search", f.Folder, false)}
	case "photos":
		return []managedShare{share("CZ-Photo-In", filepath.Join(f.Folder, "Incoming"), true), share("CZ-Photo-Albums", filepath.Join(f.Folder, "Albums"), false)}
	case "backup":
		return []managedShare{share("CZ-Backup-In", f.Peer, true)}
	case "sync":
		return []managedShare{share("CZ-Sync", f.Folder, true)}
	}
	return nil
}
func accountSID(account string) (*windows.SID, error) {
	account = strings.TrimSpace(account)
	if account == "" {
		return nil, errors.New("공유에 접속할 Windows 사용자 계정을 입력하세요.")
	}
	sid, _, kind, err := windows.LookupSID("", account)
	if err != nil {
		return nil, fmt.Errorf("Windows 사용자 계정을 찾을 수 없습니다 (%s): %w", account, err)
	}
	if kind != windows.SidTypeUser {
		return nil, errors.New("공유에 접속할 개별 사용자 계정을 선택하세요.")
	}
	return sid, nil
}
func shareSecurity(s managedShare) (*windows.SECURITY_DESCRIPTOR, error) {
	sid, err := accountSID(s.Principal)
	if err != nil {
		return nil, err
	}
	mask := "0x1200a9"
	if s.Write {
		mask = "0x1301bf"
	}
	return windows.SecurityDescriptorFromString("D:P(A;;FA;;;SY)(A;;FA;;;BA)(A;;" + mask + ";;;" + sid.String() + ")")
}
func existingShare(name string) (path, mark string, found bool, err error) {
	var raw *shareInfo502
	n := wide(name)
	code, _, _ := shareRead.Call(0, uintptr(unsafe.Pointer(n)), 502, uintptr(unsafe.Pointer(&raw)))
	runtime.KeepAlive(n)
	if code == 2310 {
		return "", "", false, nil
	}
	if code != 0 {
		return "", "", false, syscall.Errno(code)
	}
	defer netFree.Call(uintptr(unsafe.Pointer(raw)))
	return windows.UTF16PtrToString(raw.Path), windows.UTF16PtrToString(raw.Remark), true, nil
}
func createShare(s managedShare) error {
	security, e := shareSecurity(s)
	if e != nil {
		return e
	}
	n, p, m := wide(s.Name), wide(s.Path), wide(s.Mark)
	info := shareInfo502{Name: n, Remark: m, Path: p, MaxUses: 0xffffffff, Security: security}
	var field uint32
	code, _, _ := shareAdd.Call(0, 502, uintptr(unsafe.Pointer(&info)), uintptr(unsafe.Pointer(&field)))
	runtime.KeepAlive(info)
	runtime.KeepAlive(security)
	if code != 0 {
		return fmt.Errorf("%s: %w", s.Name, syscall.Errno(code))
	}
	return nil
}
func removeShare(s managedShare) error {
	p, m, found, e := existingShare(s.Name)
	if e != nil || !found {
		return e
	}
	if m != s.Mark || library.PathKey(p) != library.PathKey(s.Path) {
		return fmt.Errorf("다른 공유가 이름을 사용하고 있습니다 (%s).", s.Name)
	}
	n := wide(s.Name)
	code, _, _ := shareDrop.Call(0, uintptr(unsafe.Pointer(n)), 0)
	runtime.KeepAlive(n)
	if code != 0 && code != 2310 {
		return syscall.Errno(code)
	}
	return nil
}
func applyShares(kind string, old, next library.Feature) (result error) {
	before, after := shareList(kind, old), shareList(kind, next)
	if len(after) > 0 {
		if _, e := accountSID(next.Account); e != nil {
			return e
		}
		for _, s := range after {
			if strings.HasPrefix(s.Path, `\\`) {
				return errors.New("서버에는 이 PC의 로컬 드라이브를 선택하세요.")
			}
		}
	}
	// Preflight every name before changing share definitions. Never claim or delete a foreign share.
	owned := map[string]managedShare{}
	for _, s := range before {
		owned[s.Name] = s
	}
	for _, s := range append(append([]managedShare{}, before...), after...) {
		p, m, found, e := existingShare(s.Name)
		if e != nil {
			return e
		}
		if !found {
			continue
		}
		previous, ok := owned[s.Name]
		if !ok || previous.Mark != m || library.PathKey(previous.Path) != library.PathKey(p) {
			return fmt.Errorf("기존 공유 이름 또는 위치가 다릅니다 (%s).", s.Name)
		}
	}
	if next.Enabled && kind == "photos" {
		root, e := os.OpenRoot(next.Folder)
		if e != nil {
			return e
		}
		defer root.Close()
		for _, sub := range []string{"Incoming", "Albums"} {
			if e = root.MkdirAll(sub, 0700); e != nil {
				return e
			}
			real, e := library.Directory(filepath.Join(next.Folder, sub))
			if e != nil || !library.Contains(next.Folder, real) {
				return errors.New("사진 폴더의 실제 경로를 확인하세요.")
			}
		}
	}
	var removed, created []managedShare
	defer func() {
		if result == nil {
			return
		}
		for _, s := range created {
			result = errors.Join(result, removeShare(s))
		}
		for _, s := range removed {
			result = errors.Join(result, createShare(s))
		}
	}()
	retained := map[string]bool{}
	for _, s := range before {
		_, _, found, e := existingShare(s.Name)
		if e != nil {
			return e
		}
		if !found {
			continue
		}
		keep := false
		for _, a := range after {
			if a == s {
				keep = true
				retained[a.Name] = true
				break
			}
		}
		if keep {
			continue
		}
		if e = removeShare(s); e != nil {
			return e
		}
		removed = append(removed, s)
	}
	for _, s := range after {
		if retained[s.Name] {
			continue
		}
		if e := createShare(s); e != nil {
			return e
		}
		created = append(created, s)
	}
	return nil
}
