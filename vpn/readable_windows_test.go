package main

import (
	"fmt"
	"os"
	"runtime"
	"strconv"
	"testing"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

// Exercise WM_DPICHANGED in the owning UI thread, as on a monitor transition.
// The hidden window uses production controls and a new, empty test database.
func TestDashboardScale(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	contextProc := gui.NewProc("SetThreadDpiAwarenessContext")
	previous, _, _ := contextProc.Call(^uintptr(3))
	if previous != 0 {
		defer contextProc.Call(previous)
	}
	dpis := []int{96, 120, 144, 192}
	if wanted := os.Getenv("CZ_LAYOUT_DPI"); wanted != "" {
		n, e := strconv.Atoi(wanted)
		if e != nil {
			t.Fatal(e)
		}
		dpis = []int{n}
	}
	inst, _, _ := windows.NewLazySystemDLL("kernel32.dll").NewProc("GetModuleHandleW").Call(0)
	cls := wide("ChaZeumTestDashboardText")
	class := windowClass{Instance: inst, Class: cls, Proc: dispatch}
	class.Size = uint32(unsafe.Sizeof(class))
	if a, _, e := gui.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&class))); a == 0 {
		t.Fatal(e)
	}
	defer gui.NewProc("UnregisterClassW").Call(uintptr(unsafe.Pointer(cls)), inst)
	originalRole := role
	defer func() { role = originalRole }()
	for _, which := range []string{"Server", "Client"} {
		role = which
		func() {
			directory := t.TempDir()
			d := newDash(directory, library.Store{Directory: directory})
			d.dpi = 96
			d.instance = inst
			d.baseBrush = createBrush(paper)
			d.navBrush = createBrush(nav)
			d.drives.loading = true
			board = d
			h, _, e := winCreate.Call(0, uintptr(unsafe.Pointer(cls)), uintptr(unsafe.Pointer(wide("layout"))), 0x02ff0000, 0, 0, 1080, 800, 0, 0, inst, 0)
			if h == 0 {
				t.Fatal(e)
			}
			d.h = h
			defer func() {
				board = nil
				gui.NewProc("DestroyWindow").Call(h)
				for _, obj := range append(d.fonts, d.baseBrush, d.navBrush) {
					gdi.NewProc("DeleteObject").Call(obj)
				}
			}()
			if e := d.setup(); e != nil {
				t.Fatal(e)
			}
			for _, dpi := range dpis {
				r := rect{Left: 10, Top: 10, Right: 1110, Bottom: 810}
				winSend.Call(h, 0x2e0, uintptr(dpi|(dpi<<16)), uintptr(unsafe.Pointer(&r)))
				if d.dpi != dpi {
					t.Fatalf("DPI message not applied: %d", dpi)
				}
				count := 0
				for _, width := range []int{1080, 620} {
					height := 800
					if width == 620 {
						height = 445
					}
					gui.NewProc("SetWindowPos").Call(h, 0, 0, 0, uintptr(d.px(width)), uintptr(d.px(height)), 0x16)
					for i, p := range d.pages {
						d.selected = i
						if e := d.reload(); e != nil {
							t.Fatal(e)
						}
						for j, page := range d.pages {
							setText(d.controls[100+j], page.Name+"  ·  켜짐")
						}
						d.layout()
						ids := []int{pageID, descriptionID, folderLabel, peerLabel, extraLabel, connectHelpID, driveTotalsID, driveUseHintID, driveProtectHintID, folderBrowse, peerBrowse, applyID, runID, actionID, restoreID, helpID, legacyID, refreshID, supporterID, openResultID, registerDeviceID, driveOpenID, driveFolderID, driveUseID, driveDetailsID, systemReportID, analyzeID, versionFindID, versionRestoreID}
						for j := range d.pages {
							ids = append(ids, 100+j)
						}
						for _, id := range ids {
							child := d.controls[id]
							style, _, _ := gui.NewProc("GetWindowLongPtrW").Call(child, ^uintptr(15))
							if style&0x10000000 == 0 {
								continue
							}
							label := winText(child)
							if label == "" {
								continue
							}
							var bounds rect
							gui.NewProc("GetClientRect").Call(child, uintptr(unsafe.Pointer(&bounds)))
							face, _, _ := winSend.Call(child, 0x31, 0, 0)
							if face == 0 {
								t.Fatalf("Missing control font %d", id)
							}
							box := bounds
							if id >= 100 || id == helpID || id == legacyID || id == supporterID {
								box.Right -= int32(d.px(18) + d.px(4))
							}
							fitWidth := 0
							switch id {
							case descriptionID, folderLabel, peerLabel, extraLabel, connectHelpID, driveUseHintID, driveProtectHintID, driveTotalsID:
								fitWidth = int(box.Right) * 96 / dpi
							}
							tw, th := d.textSize(label, face, fitWidth)
							if d.px(tw) > int(box.Right)+d.px(1) || d.px(th) > int(bounds.Bottom)+d.px(1) {
								t.Fatalf("%s %s %d DPI #%d [%s] needs %dx%d; has %dx%d", which, p.ID, dpi, id, label, d.px(tw), d.px(th), box.Right, bounds.Bottom)
							}
							count++
						}
						if width == 620 {
							d.scroll(0, 7)
							d.scroll(1, 7)
							if d.scrollX == 0 || d.scrollY == 0 {
								t.Fatalf("Cannot reach bottom/right on %s", p.ID)
							}
							d.scroll(0, 6)
							d.scroll(1, 6)
						}
					}
				}
				t.Log(fmt.Sprintf("READABLE %s DPI=%d pages=%d widths=2 checks=%d", which, dpi, len(d.pages), count))
			}
		}()
	}
}
