package main

import (
	"unicode/utf16"
	"unsafe"
)

// Logical coordinates are 96-DPI units. Measure with the same GDI font used to draw.
func (d *dashWindow) logicalCeil(px int32) int { return (int(px)*96 + d.dpi - 1) / d.dpi }

func (d *dashWindow) textSize(label string, face uintptr, width int) (int, int) {
	if label == "" || face == 0 {
		return 0, 0
	}
	dc, _, _ := gui.NewProc("GetDC").Call(d.h)
	defer gui.NewProc("ReleaseDC").Call(d.h, dc)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, face)
	defer gdi.NewProc("SelectObject").Call(dc, old)
	box := rect{Right: int32(d.px(width))}
	flags := uintptr(0x400 | 0x800) // DT_CALCRECT | DT_NOPREFIX
	if width == 0 {
		flags |= 0x20
	} else {
		flags |= 0x10
	} // single line or word wrap
	gui.NewProc("DrawTextW").Call(dc, uintptr(unsafe.Pointer(wide(label))), uintptr(len(utf16.Encode([]rune(label)))), uintptr(unsafe.Pointer(&box)), flags)
	return d.logicalCeil(box.Right - box.Left), d.logicalCeil(box.Bottom - box.Top)
}
func (d *dashWindow) fittedButton(id, minimum int) int {
	w, _ := d.textSize(winText(d.controls[id]), d.fonts[3], 0)
	return max(minimum, w+20)
}
func (d *dashWindow) captionHeight(id, width, minimum int) int {
	_, h := d.textSize(winText(d.controls[id]), d.fonts[d.faces[id]], max(1, width-4))
	return max(minimum, h+4)
}
func (d *dashWindow) updateFonts() {
	old := d.fonts
	d.fonts = []uintptr{font(d.px(16), 400), font(d.px(25), 700), font(d.px(32), 700), font(d.px(15), 600), font(d.px(14), 400)}
	for id, h := range d.controls {
		winSend.Call(h, 0x30, d.fonts[d.faces[id]], 1)
	}
	buttonWidth, _ := d.textSize(supporterAction, d.fonts[3], 0)
	d.side = max(212, buttonWidth+24+18+12)
	for _, p := range d.pages {
		w, _ := d.textSize(p.Name+"  ·  켜짐", d.fonts[3], 0)
		d.side = max(d.side, w+24+18+12)
	}
	for _, f := range old {
		if f != 0 {
			gdi.NewProc("DeleteObject").Call(f)
		}
	}
}
func (d *dashWindow) setListWidth(id int, rows []string) {
	if d.controls[id] == 0 {
		return
	}
	dc, _, _ := gui.NewProc("GetDC").Call(d.h)
	defer gui.NewProc("ReleaseDC").Call(d.h, dc)
	old, _, _ := gdi.NewProc("SelectObject").Call(dc, d.fonts[d.faces[id]])
	defer gdi.NewProc("SelectObject").Call(dc, old)
	var maximum int32
	for _, s := range rows {
		var size point
		gdi.NewProc("GetTextExtentPoint32W").Call(dc, uintptr(unsafe.Pointer(wide(s))), uintptr(len(utf16.Encode([]rune(s)))), uintptr(unsafe.Pointer(&size)))
		maximum = max(maximum, size.X)
	}
	winSend.Call(d.controls[id], 0x194, uintptr(maximum+int32(d.px(8))), 0) // LB_SETHORIZONTALEXTENT
}

type scrollInfo struct {
	Size, Mask uint32
	Min, Max   int32
	Page       uint32
	Pos, Track int32
}

func (d *dashWindow) viewSize() (int, int) {
	var area rect
	gui.NewProc("GetClientRect").Call(d.h, uintptr(unsafe.Pointer(&area)))
	return int(area.Right) * 96 / d.dpi, int(area.Bottom) * 96 / d.dpi
}
func (d *dashWindow) layout() {
	if !d.ready || d.layingOut {
		return
	}
	d.layingOut = true
	defer func() { d.layingOut = false }()
	for pass := 0; pass < 4; pass++ {
		viewW, viewH := d.viewSize()
		if viewW < 1 || viewH < 1 {
			return
		}
		// Narrow displays can pan the full form. A short display can scroll past every menu and field.
		d.canvasW = max(viewW, d.side+36+460+32)
		d.canvasH = max(viewH, max(644, 232+31*len(d.pages)))
		x, y := d.scrollX, d.scrollY
		d.scrollX = min(x, max(0, d.canvasW-viewW))
		d.scrollY = min(y, max(0, d.canvasH-viewH))
		d.layoutContent(d.canvasW, d.canvasH)
		for axis, size := range []int{d.canvasW, d.canvasH} {
			page, pos := viewW, d.scrollX
			if axis == 1 {
				page, pos = viewH, d.scrollY
			}
			si := scrollInfo{Mask: 7, Max: int32(size - 1), Page: uint32(page), Pos: int32(pos)}
			si.Size = uint32(unsafe.Sizeof(si))
			gui.NewProc("SetScrollInfo").Call(d.h, uintptr(axis), uintptr(unsafe.Pointer(&si)), 1)
		}
		w, h := d.viewSize()
		if w == viewW && h == viewH {
			break
		}
	}
	gui.NewProc("InvalidateRect").Call(d.h, 0, 0)
}
func (d *dashWindow) scroll(axis int, code int) {
	info := scrollInfo{Mask: 0x17}
	info.Size = uint32(unsafe.Sizeof(info))
	ok, _, _ := gui.NewProc("GetScrollInfo").Call(d.h, uintptr(axis), uintptr(unsafe.Pointer(&info)))
	if ok == 0 {
		return
	}
	next := int(info.Pos)
	switch code {
	case 0:
		next -= 36
	case 1:
		next += 36
	case 2:
		next -= int(info.Page)
	case 3:
		next += int(info.Page)
	case 4, 5:
		next = int(info.Track)
	case 6:
		next = 0
	case 7:
		next = int(info.Max)
	default:
		return
	}
	next = max(0, min(next, int(info.Max)-int(info.Page)+1))
	if next == int(info.Pos) {
		return
	}
	if axis == 0 {
		d.scrollX = next
	} else {
		d.scrollY = next
	}
	d.layout()
}
func (d *dashWindow) showFocusedControl() {
	focus, _, _ := gui.NewProc("GetFocus").Call()
	if _, ok := d.back[focus]; !ok {
		return
	}
	var r rect
	gui.NewProc("GetWindowRect").Call(focus, uintptr(unsafe.Pointer(&r)))
	gui.NewProc("MapWindowPoints").Call(0, d.h, uintptr(unsafe.Pointer(&r)), 2)
	w, h := d.viewSize()
	delta := func(start, end int32, span int) int {
		if start < 0 {
			return int(start)*96/d.dpi - 3
		}
		if end > int32(d.px(span)) && end-start <= int32(d.px(span)) {
			return d.logicalCeil(end) - span + 3
		}
		return 0
	}
	dx, dy := delta(r.Left, r.Right, w), delta(r.Top, r.Bottom, h)
	if dx != 0 || dy != 0 {
		d.scrollX = max(0, d.scrollX+dx)
		d.scrollY = max(0, d.scrollY+dy)
		d.layout()
	}
}
func setChanged(h uintptr, s string) {
	if winText(h) != s {
		setText(h, s)
	}
}
