package main

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

var gui = windows.NewLazySystemDLL("user32.dll")
var gdi = windows.NewLazySystemDLL("gdi32.dll")
var shell = windows.NewLazySystemDLL("shell32.dll")
var ole = windows.NewLazySystemDLL("ole32.dll")
var winCreate = gui.NewProc("CreateWindowExW")
var winSend = gui.NewProc("SendMessageW")
var winPost = gui.NewProc("PostMessageW")

type windowClass struct {
	Size, Style                        uint32
	Proc                               uintptr
	ClassExtra, WindowExtra            int32
	Instance, Icon, Cursor, Background uintptr
	Menu, Class                        *uint16
	SmallIcon                          uintptr
}
type windowMsg struct {
	Window  uintptr
	ID      uint32
	W, L    uintptr
	Time    uint32
	X, Y    int32
	Private uint32
}
type rect struct{ Left, Top, Right, Bottom int32 }
type paintData struct {
	DC                 uintptr
	Erase              int32
	Area               rect
	Restore, IncUpdate int32
	Reserved           [32]byte
}
type browseInfo struct {
	Owner, Root     uintptr
	Display, Title  *uint16
	Flags           uint32
	Callback, Param uintptr
	Image           int32
}

var board *dashWindow
var dispatch = syscall.NewCallback(func(h uintptr, msg uint32, w, l uintptr) uintptr {
	if board != nil && board.h == h {
		if value, handled := board.message(msg, w, l); handled {
			return value
		}
	}
	r, _, _ := gui.NewProc("DefWindowProcW").Call(h, uintptr(msg), w, l)
	return r
})

func rgb(r, g, b byte) uintptr { return uintptr(r) | uintptr(g)<<8 | uintptr(b)<<16 }

var paper = rgb(244, 247, 250)
var ink = rgb(20, 38, 61)
var nav = rgb(20, 38, 61)
var softInk = rgb(70, 86, 105)

func createBrush(color uintptr) uintptr {
	b, _, _ := gdi.NewProc("CreateSolidBrush").Call(color)
	return b
}
func font(height, weight int) uintptr {
	h, _, _ := gdi.NewProc("CreateFontW").Call(uintptr(-height), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 5, 0, uintptr(unsafe.Pointer(wide("맑은 고딕"))))
	return h
}
func winText(h uintptr) string {
	n, _, _ := gui.NewProc("GetWindowTextLengthW").Call(h)
	b := make([]uint16, n+1)
	gui.NewProc("GetWindowTextW").Call(h, uintptr(unsafe.Pointer(&b[0])), uintptr(len(b)))
	return windows.UTF16ToString(b)
}
func setText(h uintptr, s string) {
	gui.NewProc("SetWindowTextW").Call(h, uintptr(unsafe.Pointer(wide(s))))
}
func show(h uintptr, yes bool) {
	mode := uintptr(0)
	if yes {
		mode = 5
	}
	gui.NewProc("ShowWindow").Call(h, mode)
}
func enable(h uintptr, yes bool) {
	v := uintptr(0)
	if yes {
		v = 1
	}
	gui.NewProc("EnableWindow").Call(h, v)
}
func move(h uintptr, x, y, w, height int) {
	gui.NewProc("MoveWindow").Call(h, uintptr(x), uintptr(y), uintptr(w), uintptr(height), 1)
}
func chooseFolder(owner uintptr, title string) string {
	return chooseFolderAt(owner, title, "")
}
func chooseFolderAt(owner uintptr, title, start string) string {
	var display, path [32768]uint16
	var parent uintptr
	if start != "" {
		hr, _, _ := shell.NewProc("SHParseDisplayName").Call(uintptr(unsafe.Pointer(wide(start))), 0, uintptr(unsafe.Pointer(&parent)), 0, 0)
		if int32(hr) < 0 || parent == 0 {
			return ""
		}
		defer ole.NewProc("CoTaskMemFree").Call(parent)
	}
	info := browseInfo{Owner: owner, Root: parent, Display: &display[0], Title: wide(title), Flags: 0x51}
	pidl, _, _ := shell.NewProc("SHBrowseForFolderW").Call(uintptr(unsafe.Pointer(&info)))
	if pidl == 0 {
		return ""
	}
	defer ole.NewProc("CoTaskMemFree").Call(pidl)
	ok, _, _ := shell.NewProc("SHGetPathFromIDListEx").Call(pidl, uintptr(unsafe.Pointer(&path[0])), uintptr(len(path)), 0)
	if ok == 0 {
		return ""
	}
	return windows.UTF16ToString(path[:])
}
func openPath(path string) error {
	return windows.ShellExecute(0, wide("open"), wide(path), nil, nil, 1)
}
func openRole(root, action string) error {
	if action == "legacy" {
		return openPath(filepath.Join(root, desktopName()))
	}
	return windows.ShellExecute(0, wide("open"), wide(filepath.Join(root, "ChaZeumVPN.exe")), wide(action), wide(root), 1)
}
func diskText() string {
	mask, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetLogicalDrives").Call()
	var out []string
	for i := 0; i < 26; i++ {
		if mask&(1<<i) == 0 {
			continue
		}
		p := string(rune('A'+i)) + `:\`
		kind := windows.GetDriveType(wide(p))
		if kind != windows.DRIVE_FIXED && kind != windows.DRIVE_REMOVABLE {
			continue
		}
		var free, total, avail uint64
		if windows.GetDiskFreeSpaceEx(wide(p), &avail, &total, &free) == nil {
			out = append(out, p[:2]+" "+capacity(avail)+" 여유")
		}
	}
	return strings.Join(out, "     ·     ")
}
func dashboard(root string) error {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if server() && !windows.GetCurrentProcessToken().IsElevated() {
		self, e := os.Executable()
		if e != nil {
			return e
		}
		return elevate(self, "dashboard")
	}
	st, e := settingsStore(root)
	if e != nil {
		return e
	}
	if set := gui.NewProc("SetThreadDpiAwarenessContext"); set.Find() == nil {
		previous, _, _ := set.Call(^uintptr(3)) // DPI_AWARENESS_CONTEXT_PER_MONITOR_AWARE_V2
		if previous != 0 {
			defer set.Call(previous)
		} else {
			gui.NewProc("SetProcessDPIAware").Call()
		}
	} else {
		gui.NewProc("SetProcessDPIAware").Call()
	}
	result, _, _ := ole.NewProc("CoInitializeEx").Call(0, 2)
	if int32(result) >= 0 {
		defer ole.NewProc("CoUninitialize").Call()
	}
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cursor, _, _ := gui.NewProc("LoadCursorW").Call(0, 32512)
	name := wide("ChaZeumNAS64Dashboard" + role)
	icon, _, _ := gui.NewProc("LoadIconW").Call(inst, 101)
	background := createBrush(paper)
	cl := windowClass{Proc: dispatch, Instance: inst, Icon: icon, SmallIcon: icon, Cursor: cursor, Class: name, Background: background}
	cl.Size = uint32(unsafe.Sizeof(cl))
	if a, _, e := gui.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cl))); a == 0 {
		return e
	}
	defer gui.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(name)), inst)
	title := "차즘 NAS 6.4 · 사용자용"
	if server() {
		title = "차즘 NAS 6.4 · 서버용"
	}
	d := newDash(root, st)
	d.instance = inst
	d.baseBrush = background
	d.navBrush = createBrush(nav)
	board = d
	defer func() {
		board = nil
		for _, object := range append(d.fonts, d.baseBrush, d.navBrush) {
			if object != 0 {
				gdi.NewProc("DeleteObject").Call(object)
			}
		}
	}()
	dpi := uintptr(96)
	if f := gui.NewProc("GetDpiForSystem"); f.Find() == nil {
		dpi, _, _ = f.Call()
	}
	d.dpi = int(dpi)
	if d.dpi < 72 {
		d.dpi = 96
	}
	var area rect
	gui.NewProc("SystemParametersInfoW").Call(48, 0, uintptr(unsafe.Pointer(&area)), 0)
	width, height := min(d.px(1080), int(area.Right-area.Left)), min(d.px(800), int(area.Bottom-area.Top))
	x, y := int(area.Left)+(int(area.Right-area.Left)-width)/2, int(area.Top)+(int(area.Bottom-area.Top)-height)/2
	h, _, err := winCreate.Call(0, uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(wide(title))), 0x00cf0000|0x00300000|0x02000000, uintptr(x), uintptr(y), uintptr(width), uintptr(height), 0, 0, inst, 0)
	if h == 0 {
		return err
	}
	d.h = h
	if get := gui.NewProc("GetDpiForWindow"); get.Find() == nil {
		if current, _, _ := get.Call(h); current >= 72 {
			d.dpi = int(current)
		}
	}
	if e = d.setup(); e != nil {
		gui.NewProc("DestroyWindow").Call(h)
		return e
	}
	gui.NewProc("SetTimer").Call(h, 1, 4000, 0)
	show(h, true)
	gui.NewProc("UpdateWindow").Call(h)
	var msg windowMsg
	for {
		ret, _, _ := gui.NewProc("GetMessageW").Call(uintptr(unsafe.Pointer(&msg)), 0, 0, 0)
		if int32(ret) == -1 {
			return errors.New("창 이벤트를 읽지 못했습니다.")
		}
		if ret == 0 {
			return nil
		}
		if msg.ID == 0x0100 && msg.W == 0x70 {
			d.click(helpID)
			continue
		}
		handled, _, _ := gui.NewProc("IsDialogMessageW").Call(h, uintptr(unsafe.Pointer(&msg)))
		if handled != 0 {
			if msg.ID == 0x100 && msg.W == 9 {
				d.showFocusedControl()
			}
			continue
		}
		gui.NewProc("TranslateMessage").Call(uintptr(unsafe.Pointer(&msg)))
		gui.NewProc("DispatchMessageW").Call(uintptr(unsafe.Pointer(&msg)))
	}
}
