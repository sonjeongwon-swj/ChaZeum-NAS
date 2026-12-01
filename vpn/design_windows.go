package main

import (
	"unicode/utf16"
	"unsafe"
)

type drawItem struct {
	Type, ID, Item, Action, State uint32
	Window, DC                    uintptr
	Bounds                        rect
	Data                          uintptr
}
type point struct{ X, Y int32 }

var white = rgb(255, 255, 255)
var orange = rgb(242, 112, 56)
var actionBlue = rgb(33, 78, 145)
var selectedNav = rgb(42, 64, 94)

func stockWhite() uintptr { b, _, _ := gdi.NewProc("GetStockObject").Call(0); return b }
func fill(dc uintptr, r rect, color uintptr) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	b := createBrush(color)
	gui.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), b)
	gdi.NewProc("DeleteObject").Call(b)
}
func rounded(dc uintptr, r rect, bg, edge uintptr, radius int) {
	if r.Right <= r.Left || r.Bottom <= r.Top {
		return
	}
	brush := createBrush(bg)
	pen, _, _ := gdi.NewProc("CreatePen").Call(0, 1, edge)
	oldB, _, _ := gdi.NewProc("SelectObject").Call(dc, brush)
	oldP, _, _ := gdi.NewProc("SelectObject").Call(dc, pen)
	gdi.NewProc("RoundRect").Call(dc, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right), uintptr(r.Bottom), uintptr(radius), uintptr(radius))
	gdi.NewProc("SelectObject").Call(dc, oldP)
	gdi.NewProc("SelectObject").Call(dc, oldB)
	gdi.NewProc("DeleteObject").Call(pen)
	gdi.NewProc("DeleteObject").Call(brush)
}
func (d *dashWindow) paintPanels(dc uintptr, area rect) {
	gui.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&area)), d.baseBrush)
	left := area
	left.Right = int32(d.px(d.side))
	gui.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&left)), d.navBrush)
	// The three polygons and their proportions come from brand/symbol.svg.
	for i, coords := range [][]point{{{265, 120}, {755, 120}, {755, 230}, {385, 230}, {385, 575}, {265, 640}}, {{795, 350}, {915, 290}, {915, 830}, {555, 830}, {555, 720}, {795, 720}}, {{65, 830}, {405, 830}, {755, 490}, {755, 465}}} {
		color := white
		if i == 2 {
			color = orange
		}
		for k := range coords {
			coords[k].X = int32(d.px(20 + int(coords[k].X)*34/1000))
			coords[k].Y = int32(d.px(23 + int(coords[k].Y)*34/1000))
		}
		b := createBrush(color)
		sel, _, _ := gdi.NewProc("SelectObject").Call(dc, b)
		nullPen, _, _ := gdi.NewProc("GetStockObject").Call(8)
		old, _, _ := gdi.NewProc("SelectObject").Call(dc, nullPen)
		gdi.NewProc("Polygon").Call(dc, uintptr(unsafe.Pointer(&coords[0])), uintptr(len(coords)))
		gdi.NewProc("SelectObject").Call(dc, old)
		gdi.NewProc("SelectObject").Call(dc, sel)
		gdi.NewProc("DeleteObject").Call(b)
	}
	border := rgb(218, 225, 235)
	fill(dc, rect{int32(d.px(19)), int32(d.px(94)), int32(d.px(d.side - 19)), int32(d.px(95))}, rgb(59, 78, 98))
	fill(dc, rect{int32(d.px(d.side + 36)), int32(d.px(19)), int32(d.px(d.side + 66)), int32(d.px(22))}, orange)
	card := rect{int32(d.px(d.side + 18)), int32(d.px(d.cardTop)), area.Right - int32(d.px(16)), int32(d.px(d.cardBottom + 1))}
	shadow := rect{card.Left, card.Top + int32(d.px(3)), card.Right, card.Bottom + int32(d.px(3))}
	rounded(dc, shadow, rgb(231, 236, 243), rgb(231, 236, 243), d.px(20))
	rounded(dc, card, white, border, d.px(20))
}
func (d *dashWindow) drawButton(param uintptr) bool {
	if param == 0 {
		return false
	}
	item := (*drawItem)(unsafe.Pointer(param))
	if item.Type != 4 {
		return false
	}
	id := int(item.ID)
	box := item.Bounds
	isNav := id >= 100 && id < 100+len(d.pages)
	sidebar := isNav || id == helpID || id == legacyID || id == supporterID
	bg, border, fg := white, rgb(192, 205, 218), ink
	align := uintptr(1)
	if sidebar {
		bg, border, fg = nav, nav, rgb(224, 232, 240)
		align = 0
		if isNav && id-100 == d.selected {
			bg = selectedNav
			border = bg
			fg = white
		}
	} else if id == driveFolderID || id == driveUseID && !d.drives.plain || id == applyID || id == actionID && !server() || id == runID && d.pages[d.selected].ID == "search" {
		bg, border, fg = actionBlue, actionBlue, white
	}
	if item.State&1 != 0 {
		bg = rgb(64, 84, 106)
		fg = white
	}
	if item.State&4 != 0 {
		bg, border, fg = rgb(241, 244, 248), rgb(218, 225, 235), rgb(74, 87, 103)
		if sidebar {
			bg, border, fg = nav, nav, rgb(171, 188, 209)
		}
	}
	// Owner-drawn controls paint their whole surface, including the area
	// outside the rounded outline. Match the surrounding panel there.
	surface := stockWhite()
	if sidebar {
		surface = d.navBrush
	} else if id == refreshID {
		surface = d.baseBrush
	}
	gui.NewProc("FillRect").Call(item.DC, uintptr(unsafe.Pointer(&box)), surface)
	rounded(item.DC, box, bg, border, d.px(12))
	if isNav && id-100 == d.selected {
		fill(item.DC, rect{box.Left + int32(d.px(4)), box.Top + int32(d.px(9)), box.Left + int32(d.px(7)), box.Bottom - int32(d.px(9))}, orange)
	}
	if sidebar {
		box.Left += int32(d.px(18))
		box.Right -= int32(d.px(4))
	}
	old, _, _ := gdi.NewProc("SelectObject").Call(item.DC, d.fonts[3])
	gdi.NewProc("SetTextColor").Call(item.DC, fg)
	gdi.NewProc("SetBkMode").Call(item.DC, 1)
	label := winText(item.Window)
	gui.NewProc("DrawTextW").Call(item.DC, uintptr(unsafe.Pointer(wide(label))), uintptr(len(utf16.Encode([]rune(label)))), uintptr(unsafe.Pointer(&box)), align|4|0x20|0x800)
	gdi.NewProc("SelectObject").Call(item.DC, old)
	if item.State&0x10 != 0 && item.State&0x200 == 0 {
		r := item.Bounds
		r.Left += int32(d.px(3))
		r.Right -= int32(d.px(3))
		r.Top += int32(d.px(3))
		r.Bottom -= int32(d.px(3))
		focus := rgb(20, 83, 153)
		if sidebar || bg == actionBlue || item.State&1 != 0 {
			focus = white
		}
		t := int32(d.px(2))
		fill(item.DC, rect{r.Left, r.Top, r.Right, r.Top + t}, focus)
		fill(item.DC, rect{r.Left, r.Bottom - t, r.Right, r.Bottom}, focus)
		fill(item.DC, rect{r.Left, r.Top, r.Left + t, r.Bottom}, focus)
		fill(item.DC, rect{r.Right - t, r.Top, r.Right, r.Bottom}, focus)
	}
	return true
}
