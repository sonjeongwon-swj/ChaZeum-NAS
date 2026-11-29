package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

// IShellLinkW and IPersistFile are provided by the Windows shell.
type shellLinkObject struct{ table *[21]uintptr }

func (o *shellLinkObject) call(slot int, args ...uintptr) uintptr {
	all := append([]uintptr{uintptr(unsafe.Pointer(o))}, args...)
	hr, _, _ := syscall.SyscallN(o.table[slot], all...)
	runtime.KeepAlive(o)
	return hr
}
func checkCOM(method string, hr uintptr) error {
	if int32(hr) < 0 {
		return fmt.Errorf("시작 메뉴 바로가기 %s (HRESULT 0x%08x)", method, uint32(hr))
	}
	return nil
}
func (o *shellLinkObject) text(slot int, method, value string, rest ...uintptr) error {
	s, e := windows.UTF16PtrFromString(value)
	if e != nil {
		return e
	}
	args := append([]uintptr{uintptr(unsafe.Pointer(s))}, rest...)
	e = checkCOM(method, o.call(slot, args...))
	runtime.KeepAlive(s)
	return e
}
func createShortcut(root string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	hr, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if uint32(hr) != 0x80010106 {
		if e := checkCOM("CoInitializeEx", hr); e != nil {
			return e
		}
		defer ole.NewProc("CoUninitialize").Call()
	}
	class, e := windows.GUIDFromString("{00021401-0000-0000-C000-000000000046}")
	if e != nil {
		return e
	}
	linkID, e := windows.GUIDFromString("{000214F9-0000-0000-C000-000000000046}")
	if e != nil {
		return e
	}
	fileID, e := windows.GUIDFromString("{0000010B-0000-0000-C000-000000000046}")
	if e != nil {
		return e
	}
	var link, persist *shellLinkObject
	hr, _, _ = ole.NewProc("CoCreateInstance").Call(uintptr(unsafe.Pointer(&class)), 0, 1, uintptr(unsafe.Pointer(&linkID)), uintptr(unsafe.Pointer(&link)))
	if e = checkCOM("CoCreateInstance", hr); e != nil {
		return e
	}
	defer link.call(2)
	if e = link.text(20, "SetPath", filepath.Join(root, "ChaZeumVPN.exe")); e != nil {
		return e
	}
	if e = link.text(11, "SetArguments", "dashboard"); e != nil {
		return e
	}
	if e = link.text(9, "SetWorkingDirectory", root); e != nil {
		return e
	}
	if e = link.text(17, "SetIconLocation", filepath.Join(root, desktopName()), 0); e != nil {
		return e
	}
	hr = link.call(0, uintptr(unsafe.Pointer(&fileID)), uintptr(unsafe.Pointer(&persist)))
	if e = checkCOM("IPersistFile", hr); e != nil {
		return e
	}
	defer persist.call(2)
	programs, e := windows.KnownFolderPath(windows.FOLDERID_CommonPrograms, 0)
	if e != nil {
		return e
	}
	if e = os.MkdirAll(programs, 0755); e != nil {
		return e
	}
	name := "차즘 NAS 사용자용.lnk"
	if server() {
		name = "차즘 NAS 서버용.lnk"
	}
	f, e := os.CreateTemp(programs, ".chazeum-shortcut-*.lnk")
	if e != nil {
		return e
	}
	tmp := f.Name()
	e = f.Close()
	defer os.Remove(tmp)
	if e != nil {
		return e
	}
	if e = persist.text(6, "Save", tmp, 1); e != nil {
		return e
	}
	return windows.MoveFileEx(wide(tmp), wide(filepath.Join(programs, name)), windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
