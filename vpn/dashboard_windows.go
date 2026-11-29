package main

import (
	"errors"
	"fmt"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

type featurePage struct{ ID, Name, Summary, Folder, Peer string }

var serverPages = []featurePage{
	{"files", "파일 서버", "Windows 탐색기, iPhone·iPad 파일 앱과 Mac Finder에서 같은 폴더를 엽니다.", "공유할 폴더 또는 드라이브", ""},
	{"media", "미디어 서버", "같은 네트워크의 TV와 오디오에서 영상과 음악을 찾고 재생합니다.", "미디어를 읽을 폴더", ""},
	{"photos", "사진 서버", "휴대폰에서 올린 원본을 받아 연도와 월별 앨범으로 정리합니다.", "사진 원본과 앨범을 보관할 폴더", ""},
	{"backup", "백업 서버", "15분마다 받은 파일의 변경 내용을 보관하고, 이전 시점을 새 폴더로 복원합니다.", "이전 버전을 보관할 전용 폴더", "PC와 Mac의 파일을 받을 폴더"},
	{"sync", "동기화 서버", "PC와 노트북의 변경을 주고받습니다. 양쪽에서 편집한 파일은 두 사본을 보관합니다.", "기기들이 연결할 동기화 폴더", "서버에서 함께 동기화할 폴더 (선택)"},
	{"vpn", "VPN 서버", "승인한 기기에 이 NAS로 연결되는 암호화 경로를 제공합니다.", "공개 연결 안내를 저장할 폴더", ""},
}
var clientPages = []featurePage{
	{"files", "파일 연결", "서버에 등록한 계정으로 NAS 공유를 열거나 드라이브 문자를 지정합니다.", "", ""},
	{"backup", "내 PC 백업", "로그인 중 15분마다 이 PC의 폴더를 NAS로 보냅니다. 복원 시점은 서버에서 선택합니다.", "이 PC에서 백업할 폴더", "서버의 CZ-Backup-In 공유"},
	{"sync", "내 PC 동기화", "로그인 중 1분마다 이 PC와 NAS 폴더를 동기화합니다.", "이 PC의 동기화 폴더", "서버의 CZ-Sync 공유"},
	{"vpn", "내 기기 등록", "서버 관리자가 발급한 승인 코드로 기기를 등록합니다.", "", ""},
}

const (
	brandID = 1 + iota
	roleID
	disksID
	pageID
	descriptionID
	toggleID
	folderLabel
	folderID
	folderBrowse
	peerLabel
	peerID
	peerBrowse
	extraLabel
	accountID
	addressID
	applyID
	runID
	actionID
	snapshotID
	restoreID
	statusID
	helpID
	legacyID
	refreshID
)
const doneMessage = 0x8000 + 21

type workDone struct {
	message string
	err     error
	kind    string
}
type dashWindow struct {
	root                             string
	store                            library.Store
	h, instance, baseBrush, navBrush uintptr
	fonts                            []uintptr
	controls                         map[int]uintptr
	back                             map[uintptr]int
	pages                            []featurePage
	selected, dpi                    int
	cfg                              library.Configuration
	complete                         chan workDone
	busy                             bool
}

func newDash(root string, st library.Store) *dashWindow {
	pages := clientPages
	if server() {
		pages = serverPages
	}
	return &dashWindow{root: root, store: st, controls: map[int]uintptr{}, back: map[uintptr]int{}, pages: pages, complete: make(chan workDone, 1)}
}
func (d *dashWindow) px(n int) int { return (n*d.dpi + 48) / 96 }
func capacity(n uint64) string {
	if n >= 1000*1000*1000*1000 {
		return fmt.Sprintf("%.1f TB", float64(n)/1e12)
	}
	return fmt.Sprintf("%.0f GB", float64(n)/1e9)
}
func (d *dashWindow) add(id int, class, title string, style, ex uintptr, whichFont int) error {
	h, _, e := winCreate.Call(ex, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(title))), 0x40000000|style, 0, 0, 1, 1, d.h, uintptr(id), d.instance, 0)
	if h == 0 {
		return e
	}
	d.controls[id] = h
	d.back[h] = id
	winSend.Call(h, 0x30, d.fonts[whichFont], 1)
	return nil
}
func (d *dashWindow) setup() error {
	d.fonts = []uintptr{font(d.px(16), 400), font(d.px(25), 700), font(d.px(32), 700), font(d.px(15), 600), font(d.px(14), 400)}
	type widget struct {
		id        int
		cls, name string
		style, ex uintptr
		f         int
	}
	items := []widget{{brandID, "STATIC", "차즘 NAS", 0, 0, 1}, {roleID, "STATIC", "", 0, 0, 3}, {disksID, "STATIC", diskText(), 0, 0, 4}, {pageID, "STATIC", "", 0, 0, 2}, {descriptionID, "STATIC", "", 0, 0, 0}, {toggleID, "BUTTON", "서비스 사용", 0x10003, 0, 3}, {folderLabel, "STATIC", "", 0, 0, 3}, {folderID, "EDIT", "", 0x10080, 0x200, 0}, {folderBrowse, "BUTTON", "찾아보기", 0x10000, 0, 0}, {peerLabel, "STATIC", "", 0, 0, 3}, {peerID, "EDIT", "", 0x10080, 0x200, 0}, {peerBrowse, "BUTTON", "찾아보기", 0x10000, 0, 0}, {extraLabel, "STATIC", "", 0, 0, 3}, {accountID, "EDIT", "", 0x10080, 0x200, 0}, {addressID, "COMBOBOX", "", 0x210003, 0, 0}, {applyID, "BUTTON", "설정 저장", 0x10001, 0, 3}, {runID, "BUTTON", "지금 실행", 0x10000, 0, 0}, {actionID, "BUTTON", "", 0x10000, 0, 0}, {snapshotID, "COMBOBOX", "", 0x210003, 0, 4}, {restoreID, "BUTTON", "선택 시점 복원", 0x10000, 0, 0}, {statusID, "STATIC", "", 0, 0, 4}, {helpID, "BUTTON", "사용 안내", 0x10000, 0, 0}, {legacyID, "BUTTON", "", 0x10000, 0, 0}, {refreshID, "BUTTON", "새로 고침", 0x10000, 0, 0}}
	for _, w := range items {
		if e := d.add(w.id, w.cls, w.name, w.style, w.ex, w.f); e != nil {
			return e
		}
	}
	for i, p := range d.pages {
		if e := d.add(100+i, "BUTTON", p.Name, 0x10000, 0, 3); e != nil {
			return e
		}
	}
	which := "사용자용"
	legacy := "드라이브 연결"
	if server() {
		which = "서버용"
		legacy = "계정·공유 관리"
	}
	setText(d.controls[roleID], which+"  /  6.1")
	setText(d.controls[legacyID], legacy)
	addresses, _ := net.InterfaceAddrs()
	for _, a := range addresses {
		p, e := netip.ParsePrefix(a.String())
		if e == nil && p.Addr().Is4() && p.Addr().IsPrivate() {
			winSend.Call(d.controls[addressID], 0x143, 0, uintptr(unsafe.Pointer(wide(p.Addr().String()))))
		}
	}
	return d.reload()
}
func (d *dashWindow) place(id, x, y, w, h int) {
	win := d.controls[id]
	move(win, d.px(x), d.px(y), d.px(w), d.px(h))
	show(win, true)
}
func (d *dashWindow) layout() {
	if len(d.controls) < len(d.pages)+24 {
		return
	}
	var area rect
	gui.NewProc("GetClientRect").Call(d.h, uintptr(unsafe.Pointer(&area)))
	width := int(area.Right) * 96 / d.dpi
	height := int(area.Bottom) * 96 / d.dpi
	side := 170
	x := side + 24
	w := max(200, width-x-24)
	p := d.pages[d.selected]
	configurable := server() || p.ID == "backup" || p.ID == "sync"
	for _, id := range []int{toggleID, folderLabel, folderID, folderBrowse, peerLabel, peerID, peerBrowse, extraLabel, accountID, addressID, applyID, runID, actionID, snapshotID, restoreID} {
		show(d.controls[id], false)
	}
	d.place(brandID, 18, 23, 145, 38)
	d.place(roleID, 20, 64, 145, 24)
	for i := range d.pages {
		d.place(100+i, 14, 110+i*48, 142, 39)
	}
	d.place(legacyID, 14, height-92, 142, 33)
	d.place(helpID, 14, height-48, 142, 33)
	d.place(pageID, x, 23, w-108, 48)
	d.place(refreshID, x+w-94, 27, 94, 33)
	d.place(descriptionID, x, 84, w, 50)
	y := 142
	if configurable {
		d.place(toggleID, x, y, 148, 31)
		y += 46
		d.place(folderLabel, x, y, w, 23)
		y += 25
		d.place(folderID, x, y, w-100, 33)
		d.place(folderBrowse, x+w-92, y, 92, 33)
		y += 46
		if p.Peer != "" {
			d.place(peerLabel, x, y, w, 23)
			y += 25
			d.place(peerID, x, y, w-100, 33)
			d.place(peerBrowse, x+w-92, y, 92, 33)
			y += 46
		}
		if server() && p.ID != "vpn" {
			d.place(extraLabel, x, y, w, 23)
			y += 25
			if p.ID == "media" {
				d.place(addressID, x, y, w, 190)
			} else {
				d.place(accountID, x, y, w, 33)
			}
			y += 48
		}
		d.place(applyID, x, y, 104, 36)
		xx := x + 114
		if slices.Contains([]string{"photos", "backup", "sync"}, p.ID) {
			d.place(runID, xx, y, 104, 36)
			xx += 114
		}
		if p.ID == "vpn" || p.ID == "backup" && server() || p.ID == "photos" {
			d.place(actionID, xx, y, 146, 36)
		}
		y += 48
		if p.ID == "backup" && server() {
			d.place(snapshotID, x, y, w-154, 230)
			d.place(restoreID, x+w-146, y, 146, 32)
			y += 44
		}
	} else {
		d.place(actionID, x, y, 170, 40)
		y += 58
	}
	d.place(statusID, x, y+4, w, max(43, min(92, height-y-46)))
	d.place(disksID, x, max(y+54, height-34), w, 27)
	enable(d.controls[applyID], !d.busy)
	enable(d.controls[runID], !d.busy)
	enable(d.controls[restoreID], !d.busy)
}
func (d *dashWindow) setStatus(s string) { setText(d.controls[statusID], s) }
func (d *dashWindow) reload() error {
	cfg, e := d.store.Load()
	if e != nil {
		return e
	}
	d.cfg = cfg
	p := d.pages[d.selected]
	f := cfg.Features[p.ID]
	setText(d.controls[pageID], p.Name)
	setText(d.controls[descriptionID], p.Summary)
	check := uintptr(0)
	if f.Enabled {
		check = 1
	}
	winSend.Call(d.controls[toggleID], 0xf1, check, 0)
	setText(d.controls[folderLabel], p.Folder)
	setText(d.controls[peerLabel], p.Peer)
	setText(d.controls[folderID], f.Folder)
	setText(d.controls[peerID], f.Peer)
	setText(d.controls[accountID], f.Account)
	setText(d.controls[extraLabel], "공유에 접속할 Windows 사용자 계정")
	if p.ID == "media" {
		setText(d.controls[extraLabel], "TV·오디오와 연결된 서버의 LAN 주소")
		winSend.Call(d.controls[addressID], 0x14e, ^uintptr(0), 0)
		if f.Address != "" {
			winSend.Call(d.controls[addressID], 0x14d, ^uintptr(0), uintptr(unsafe.Pointer(wide(f.Address))))
		}
	}
	action := "공유 열기"
	if p.ID == "vpn" {
		action = "기기 등록·관리"
	} else if p.ID == "backup" {
		action = "Mac 도우미 저장"
	} else if p.ID == "photos" {
		action = "앨범 폴더 열기"
	}
	setText(d.controls[actionID], action)
	if p.ID == "backup" && server() {
		box := d.controls[snapshotID]
		winSend.Call(box, 0x14b, 0, 0)
		if f.Enabled {
			ids, err := library.SnapshotIDs(f.Folder)
			if err != nil {
				return err
			}
			for i := len(ids) - 1; i >= 0; i-- {
				winSend.Call(box, 0x143, 0, uintptr(unsafe.Pointer(wide(ids[i]))))
			}
			if len(ids) > 0 {
				winSend.Call(box, 0x14e, 0, 0)
			}
		}
	}
	for i, page := range d.pages {
		label := page.Name
		if cfg.Features[page.ID].Enabled {
			label += "  ·  켜짐"
		}
		setText(d.controls[100+i], label)
	}
	d.layout()
	d.status()
	return nil
}
func (d *dashWindow) status() {
	if server() {
		state := "중지"
		if serviceRunning() {
			state = "실행 중"
		}
		setText(d.controls[roleID], "서버 서비스 · "+state)
	}
	if d.busy {
		return
	}
	p := d.pages[d.selected]
	f := d.cfg.Features[p.ID]
	if !server() && (p.ID == "files" || p.ID == "vpn") {
		d.setStatus("서버에 등록한 Windows 계정과 기기 승인 정보를 사용합니다.")
		return
	}
	if !f.Enabled {
		if server() && p.ID == "vpn" && !f.Configured && d.store.LegacyVPN() {
			if c, e := loadConfig(d.root); e == nil && len(c.Peers) > 0 {
				d.setStatus("이전 버전에 등록한 기기의 VPN 설정을 사용 중입니다.")
				return
			}
		}
		d.setStatus("꺼짐 · 폴더를 선택하고 ‘서비스 사용’을 켠 뒤 저장하세요.")
		return
	}
	host, _ := os.Hostname()
	paths := map[string]string{"files": "CZ-Files", "photos": "CZ-Photo-In", "backup": "CZ-Backup-In", "sync": "CZ-Sync"}
	message := "켜짐"
	if server() && paths[p.ID] != "" {
		message += "  ·  " + `\\` + host + `\` + paths[p.ID]
	}
	if p.ID == "vpn" {
		if detail, e := regRead("Detail"); e == nil && detail != "" {
			message += "  ·  " + detail
		}
	}
	if s, e := d.store.Last(p.ID); e == nil && !s.Time.IsZero() {
		message += "\r\n" + s.Time.Local().Format("01/02 15:04") + "  " + s.Message
	}
	d.setStatus(message)
}
func (d *dashWindow) background(kind string, work func() (string, error)) {
	if d.busy {
		return
	}
	d.busy = true
	d.layout()
	d.setStatus("작업을 진행하고 있습니다…")
	h := d.h
	go func() { v, e := work(); d.complete <- workDone{v, e, kind}; winPost.Call(h, doneMessage, 0, 0) }()
}
func (d *dashWindow) notifyError(e error) {
	if e != nil {
		d.setStatus(e.Error())
		windows.MessageBox(windows.HWND(d.h), wide(e.Error()), wide("차즘 NAS"), 0x30)
	}
}
func (d *dashWindow) click(id int) {
	p := d.pages[d.selected]
	f := d.cfg.Features[p.ID]
	switch {
	case id >= 100 && id < 100+len(d.pages):
		d.selected = id - 100
		d.notifyError(d.reload())
		return
	case id == folderBrowse || id == peerBrowse:
		target := folderID
		title := p.Folder
		if id == peerBrowse {
			target = peerID
			title = p.Peer
		}
		if dir := chooseFolder(d.h, title); dir != "" {
			setText(d.controls[target], dir)
		}
	case id == refreshID:
		d.notifyError(d.reload())
	case id == helpID:
		d.notifyError(openPath(filepath.Join(d.root, "사용 안내.txt")))
	case id == legacyID:
		d.notifyError(openRole(d.root, "legacy"))
	case id == applyID:
		check, _, _ := winSend.Call(d.controls[toggleID], 0xf0, 0, 0)
		next := library.Feature{Enabled: check == 1, Folder: strings.TrimSpace(winText(d.controls[folderID])), Peer: strings.TrimSpace(winText(d.controls[peerID])), Account: strings.TrimSpace(winText(d.controls[accountID])), Address: winText(d.controls[addressID])}
		if p.ID != "media" {
			next.Address = ""
		}
		if p.ID == "media" || p.ID == "vpn" || !server() {
			next.Account = ""
		}
		version := d.cfg.Revision
		d.background(p.ID, func() (string, error) {
			e := saveFeature(d.root, p.ID, next, version)
			return "설정을 저장했습니다.", e
		})
	case id == runID:
		d.background(p.ID, func() (string, error) { return usefulJob(d.store, p.ID) })
	case id == restoreID:
		id := winText(d.controls[snapshotID])
		if id == "" {
			d.notifyError(errors.New("복원할 백업 시점을 선택하세요."))
			return
		}
		if dest := chooseFolder(d.h, "새 복원 사본을 만들 폴더"); dest != "" {
			d.background(p.ID, func() (string, error) { return restoreSelection(d.store, id, dest) })
		}
	case id == actionID:
		switch p.ID {
		case "files":
			d.notifyError(openRole(d.root, "legacy"))
		case "vpn":
			d.notifyError(openRole(d.root, "settings"))
		case "photos":
			if !f.Enabled {
				d.notifyError(errors.New("사진 서버를 먼저 켜세요."))
				return
			}
			d.notifyError(openPath(filepath.Join(f.Folder, "Albums")))
		case "backup":
			if dest := chooseFolder(d.h, "Mac용 백업 도우미를 저장할 폴더"); dest != "" {
				d.notifyError(exportDocument(dest, "차즘-Mac-백업.sh", macHelper))
			}
		}
	}
}
func (d *dashWindow) message(msg uint32, w, l uintptr) (uintptr, bool) {
	switch msg {
	case 5:
		if d.h != 0 {
			d.layout()
		}
		return 0, true
	case 0x111:
		if w>>16 == 0 {
			d.click(int(w & 0xffff))
		}
		return 0, true
	case 0x113:
		if !d.busy {
			d.status()
		}
		return 0, true
	case doneMessage:
		r := <-d.complete
		d.busy = false
		d.notifyError(d.reload())
		if r.err != nil {
			d.notifyError(r.err)
		} else if d.pages[d.selected].ID == r.kind {
			d.setStatus(r.message)
		}
		return 0, true
	case 0x138:
		id := d.back[l]
		color, bg, brush := ink, paper, d.baseBrush
		if id == brandID || id == roleID {
			color, bg, brush = activeInk, nav, d.navBrush
		}
		if id == descriptionID || id == statusID || id == disksID {
			color = softInk
		}
		gdi.NewProc("SetTextColor").Call(w, color)
		gdi.NewProc("SetBkColor").Call(w, bg)
		return brush, true
	case 0xf:
		var data paintData
		dc, _, _ := gui.NewProc("BeginPaint").Call(d.h, uintptr(unsafe.Pointer(&data)))
		var r rect
		gui.NewProc("GetClientRect").Call(d.h, uintptr(unsafe.Pointer(&r)))
		gui.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), d.baseBrush)
		r.Right = int32(d.px(170))
		gui.NewProc("FillRect").Call(dc, uintptr(unsafe.Pointer(&r)), d.navBrush)
		gui.NewProc("EndPaint").Call(d.h, uintptr(unsafe.Pointer(&data)))
		return 0, true
	case 0x10:
		if d.busy {
			d.setStatus("현재 작업을 마친 뒤 창을 닫을 수 있습니다.")
			return 0, true
		}
		gui.NewProc("DestroyWindow").Call(d.h)
		return 0, true
	case 2:
		gui.NewProc("PostQuitMessage").Call(0)
		return 0, true
	}
	return 0, false
}
func exportDocument(dir, name string, b []byte) error {
	dir, e := library.Directory(dir)
	if e != nil {
		return e
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return e
	}
	defer root.Close()
	f, e := root.OpenFile(name, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if e != nil {
		return e
	}
	_, e = f.Write(b)
	closed := f.Close()
	if e != nil {
		root.Remove(name)
		return e
	}
	return closed
}
