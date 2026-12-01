package main

import (
	"context"
	"errors"
	"fmt"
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
	{"files", "폴더 공유", "폴더를 고르고 Windows 계정을 입력한 뒤 공유를 켜세요.", "공유할 폴더 또는 드라이브", ""},
	{"media", "미디어 서버", "같은 네트워크의 TV와 오디오에서 영상과 음악을 찾고 재생합니다.", "미디어를 읽을 폴더", ""},
	{"photos", "사진 서버", "휴대폰에서 올린 원본을 받아 연도와 월별 앨범으로 정리합니다.", "사진 원본과 앨범을 보관할 폴더", ""},
	{"backup", "백업 서버", "15분마다 받은 파일의 변경 내용을 보관하고, 이전 시점을 새 폴더로 복원합니다.", "이전 버전을 보관할 전용 폴더", "PC와 Mac의 파일을 받을 폴더"},
	{"sync", "동기화 서버", "PC와 노트북의 변경을 주고받습니다. 양쪽에서 편집한 파일은 두 사본을 보관합니다.", "기기들이 연결할 동기화 폴더", "서버에서 함께 동기화할 폴더 (선택)"},
	{"vpn", "VPN 서버", "승인한 기기에 이 NAS로 연결되는 암호화 경로를 제공합니다.", "공개 연결 안내를 저장할 폴더", ""},
	{"health", "저장장치 상태", "선택한 드라이브의 여유 공간과 장치가 제공하는 온도·마모·오류를 5분마다 확인합니다.", "감시할 드라이브 또는 폴더 (한 줄에 하나)", ""},
	{"verify", "백업 복원 점검", "매일 최근 백업에서 파일 하나를 번갈아 복원하고, 다시 읽은 SHA-256을 원본 기록과 비교합니다.", "점검할 백업 보관 폴더", "임시 복원 파일을 둘 폴더"},
	{"search", "문서 검색 서버", "선택한 폴더의 한글·Word·PDF·텍스트 문서를 이름이나 본문으로 찾습니다.", "문서를 검색할 폴더", ""},
	{"raid", "RAID 재구축", "미러·패리티 풀의 고장 디스크를 교체하고 Windows 재구축 상태를 확인합니다.", "", ""},
	{"shadows", "볼륨 스냅샷", "볼륨의 복원 시점을 만들고 이전 파일이나 폴더를 새 위치에 복원합니다.", "", ""},
	{"drives", "연결된 디스크", "기존 디스크의 폴더를 공유하거나, 빈 디스크를 모아 고장에 대비할 수 있습니다.", "", ""},
	{"system", "시스템 관리", "CPU·메모리와 네트워크 상태를 확인하거나 직접 고른 폴더의 파일을 분석합니다.", "", ""},
	{"versions", "백업 파일 버전", "백업 당시의 파일 이름이나 상대 경로로 이전 버전을 찾아 원하는 폴더에 사본으로 복원합니다.", "", ""},
}
var clientPages = []featurePage{
	{"files", "NAS에 연결", "서버 주소를 준비하세요. 외부에서 접속할 때는 먼저 기기를 등록하세요.", "", ""},
	{"backup", "내 PC 백업", "로그인 중 15분마다 이 PC의 폴더를 NAS로 보냅니다. 복원 시점은 서버에서 선택합니다.", "이 PC에서 백업할 폴더", "서버의 CZ-Backup-In 공유"},
	{"sync", "내 PC 동기화", "로그인 중 1분마다 이 PC와 NAS 폴더를 동기화합니다.", "이 PC의 동기화 폴더", "서버의 CZ-Sync 공유"},
	{"vpn", "내 기기 등록", "서버 관리자가 발급한 승인 코드로 기기를 등록합니다.", "", ""},
	{"search", "문서 검색", "Windows 계정으로 연결한 NAS에서 읽을 수 있는 문서를 찾습니다.", "NAS의 문서 검색 폴더 (CZ-Search)", ""},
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
	healthPathsID
	queryID
	resultsID
	openResultID
	alertID
	connectHelpID
	registerDeviceID
	driveListID
	driveOpenID
	driveFolderID
	driveTotalsID
	driveUseID
	driveDetailsID
	driveUseHintID
	driveProtectHintID
	systemReportID
	analyzeID
	systemOutputID
	versionPathID
	versionListID
	versionFindID
	versionRestoreID
	supporterID
)
const doneMessage = 0x8000 + 21

type workDone struct {
	message                   string
	err                       error
	kind                      string
	preparedDrive             *driveRow
	search                    *searchReply
	folder                    string
	reloadSettings            bool
	versions                  []library.FileVersion
	versionQuery, versionRepo string
}
type dashWindow struct {
	root                                              string
	store                                             library.Store
	h, instance, baseBrush, navBrush                  uintptr
	fonts                                             []uintptr
	controls                                          map[int]uintptr
	back                                              map[uintptr]int
	pages                                             []featurePage
	selected, dpi                                     int
	side, canvasW, canvasH, scrollX, scrollY, cardTop int
	ready, layingOut                                  bool
	wheel                                             [2]int
	faces                                             map[int]int
	versionRows                                       []library.FileVersion
	versionRepo, versionQuery                         string
	cancelAnalysis                                    context.CancelFunc
	cfg                                               library.Configuration
	complete                                          chan workDone
	busy                                              bool
	resultFolder                                      string
	resultSummary                                     string
	resultFiles                                       []string
	cardBottom                                        int
	drives                                            driveView
	chosenVolume, chosenPath                          string
	transientStatus                                   bool
}

func newDash(root string, st library.Store) *dashWindow {
	pages := clientPages
	if server() {
		pages = serverPages
	}
	selected := 0
	if server() {
		for i, p := range pages {
			if p.ID == "drives" {
				selected = i
				break
			}
		}
	}
	return &dashWindow{root: root, store: st, selected: selected, drives: driveView{updates: make(chan driveResult, 1), space: make(chan string, 1)}, faces: map[int]int{}, controls: map[int]uintptr{}, back: map[uintptr]int{}, pages: pages, complete: make(chan workDone, 1)}
}
func (d *dashWindow) px(n int) int { return (n*d.dpi + 48) / 96 }
func capacity(n uint64) string {
	if n >= 1000*1000*1000*1000 {
		return fmt.Sprintf("%.1f TB", float64(n)/1e12)
	}
	if n < 1e9 {
		return fmt.Sprintf("%.0f MB", float64(n)/1e6)
	}
	if n < 1e11 {
		return fmt.Sprintf("%.1f GB", float64(n)/1e9)
	}
	return fmt.Sprintf("%.0f GB", float64(n)/1e9)
}
func (d *dashWindow) add(id int, class, title string, style, ex uintptr, whichFont int) error {
	h, _, e := winCreate.Call(ex, uintptr(unsafe.Pointer(wide(class))), uintptr(unsafe.Pointer(wide(title))), 0x40000000|style, 0, 0, 1, 1, d.h, uintptr(id), d.instance, 0)
	if h == 0 {
		return e
	}
	if class == "BUTTON" && style&15 == 11 {
		whichFont = 3
	}
	d.faces[id] = whichFont
	d.controls[id] = h
	d.back[h] = id
	winSend.Call(h, 0x30, d.fonts[whichFont], 1)
	return nil
}
func (d *dashWindow) setup() error {
	d.updateFonts()
	type widget struct {
		id        int
		cls, name string
		style, ex uintptr
		f         int
	}
	items := []widget{{brandID, "STATIC", "차즘 NAS", 0, 0, 1}, {roleID, "STATIC", "", 0, 0, 3}, {disksID, "EDIT", diskText(), 0x214044, 0, 4}, {pageID, "STATIC", "", 0, 0, 2}, {descriptionID, "STATIC", "", 0, 0, 0}, {folderLabel, "STATIC", "", 0, 0, 3}, {folderID, "EDIT", "", 0x10080, 0x200, 0}, {folderBrowse, "BUTTON", "찾아보기", 0x10000, 0, 0}, {peerLabel, "STATIC", "", 0, 0, 3}, {peerID, "EDIT", "", 0x10080, 0x200, 0}, {peerBrowse, "BUTTON", "찾아보기", 0x10000, 0, 0}, {extraLabel, "STATIC", "", 0, 0, 3}, {accountID, "EDIT", "", 0x10080, 0x200, 0}, {addressID, "COMBOBOX", "", 0x210003, 0, 0}, {toggleID, "BUTTON", "서비스 사용", 0x10003, 0, 3}, {applyID, "BUTTON", "설정 저장", 0x10001, 0, 3}, {runID, "BUTTON", "지금 실행", 0x10000, 0, 0}, {actionID, "BUTTON", "", 0x10000, 0, 0}, {snapshotID, "COMBOBOX", "", 0x210003, 0, 4}, {restoreID, "BUTTON", "선택 시점 복원", 0x10000, 0, 0}, {statusID, "EDIT", "", 0x214044, 0, 4}, {helpID, "BUTTON", "사용 안내 (F1)", 0x10000, 0, 0}, {legacyID, "BUTTON", "", 0x10000, 0, 0}, {refreshID, "BUTTON", "새로 고침", 0x10000, 0, 0}}
	for _, w := range items {
		if w.cls == "BUTTON" && w.id != toggleID {
			w.style = 0x1000b
		}
		if e := d.add(w.id, w.cls, w.name, w.style, w.ex, w.f); e != nil {
			return e
		}
	}
	for i, p := range d.pages {
		if e := d.add(100+i, "BUTTON", p.Name, 0x1000b, 0, 3); e != nil {
			return e
		}
	}
	for _, w := range []widget{
		{supporterID, "BUTTON", "이용 상태 · 후원 등록", 0x1000b, 0, 3},
		{healthPathsID, "EDIT", "", 0x311044, 0x200, 0},
		{queryID, "EDIT", "", 0x10080, 0x200, 0},
		{resultsID, "LISTBOX", "", 0x310101, 0x200, 0},
		{openResultID, "BUTTON", "선택 문서 열기", 0x1000b, 0, 3},
		{alertID, "EDIT", "", 0x214044, 0, 4},
		{connectHelpID, "STATIC", "같은 네트워크에서는 서버 주소로 바로 연결하세요. 밖에서는 ‘내 기기 등록’에서 승인 코드를 먼저 등록하세요.", 0, 0, 0},
		{registerDeviceID, "BUTTON", "내 기기 등록", 0x1000b, 0, 3},
		{driveListID, "LISTBOX", "", 0x310101, 0x200, 0},
		{driveOpenID, "BUTTON", "파일 열기", 0x1000b, 0, 3},
		{driveFolderID, "BUTTON", "공유 폴더 선택", 0x1000b, 0, 3},
		{driveTotalsID, "STATIC", "", 0, 0, 3},
		{driveUseID, "BUTTON", "디스크 그대로 쓰기", 0x1000b, 0, 3},
		{driveDetailsID, "BUTTON", "모든 장치 보기", 0x1000b, 0, 4},
		{driveUseHintID, "STATIC", "기존 파일을 열고 폴더를 공유합니다.", 0, 0, 4},
		{driveProtectHintID, "STATIC", "빈 디스크 2개 이상으로 시작합니다.", 0, 0, 4},
		{systemReportID, "BUTTON", "서버 상태 확인", 0x1000b, 0, 3},
		{analyzeID, "BUTTON", "폴더 사용량 분석", 0x1000b, 0, 3},
		{systemOutputID, "EDIT", "", 0x214044, 0x200, 0},
		{versionPathID, "EDIT", "", 0x10080, 0x200, 0},
		{versionListID, "LISTBOX", "", 0x310101, 0x200, 0},
		{versionFindID, "BUTTON", "버전 찾기", 0x1000b, 0, 3},
		{versionRestoreID, "BUTTON", "선택한 파일 복원", 0x1000b, 0, 3},
	} {
		if e := d.add(w.id, w.cls, w.name, w.style, w.ex, w.f); e != nil {
			return e
		}
	}
	winSend.Call(d.controls[queryID], 0x1501, 1, uintptr(unsafe.Pointer(wide("파일 이름 또는 본문 검색어"))))
	which := "사용자용"
	legacy := "드라이브 연결"
	if server() {
		which = "서버용"
		legacy = "계정·공유 관리"
	}
	setText(d.controls[roleID], which+"  /  6.4")
	setText(d.controls[legacyID], legacy)
	// The first dashboard visit starts the trial. NAS features work even when
	// the optional per-user acknowledgement store is unavailable.
	_, _ = supporterStatus()
	d.ready = true
	return d.reload()
}
func (d *dashWindow) place(id, x, y, w, h int) {
	win := d.controls[id]
	move(win, d.px(x)-d.px(d.scrollX), d.px(y)-d.px(d.scrollY), d.px(w), d.px(h))
	show(win, true)
}
func (d *dashWindow) layoutContent(width, height int) {
	side := d.side
	x := side + 36
	w := max(200, width-x-32)
	p := d.pages[d.selected]
	configurable := (server() && p.ID != "raid" && p.ID != "shadows" && p.ID != "drives" && p.ID != "system" && p.ID != "versions") || p.ID == "backup" || p.ID == "sync" || p.ID == "search"
	for _, id := range []int{toggleID, folderLabel, folderID, folderBrowse, peerLabel, peerID, peerBrowse, extraLabel, accountID, addressID, applyID, runID, actionID, snapshotID, restoreID, healthPathsID, queryID, resultsID, openResultID, alertID, connectHelpID, registerDeviceID, driveListID, driveOpenID, driveFolderID, driveTotalsID, driveUseID, driveDetailsID, driveUseHintID, driveProtectHintID, systemReportID, analyzeID, systemOutputID, versionPathID, versionListID, versionFindID, versionRestoreID} {
		show(d.controls[id], false)
	}
	d.place(brandID, 58, 21, 145, 38)
	d.place(roleID, 22, 65, 182, 24)
	step := max(27, min(43, (height-194)/len(d.pages)))
	driveIndex := slices.IndexFunc(d.pages, func(p featurePage) bool { return p.ID == "drives" })
	for i := range d.pages {
		position := i
		if server() {
			if d.pages[i].ID == "drives" {
				position = 0
			} else if i < driveIndex {
				position = i + 1
			}
		}
		d.place(100+i, 12, 106+position*step, side-24, step-3)
	}
	d.place(legacyID, 12, height-84, side-24, 32)
	d.place(helpID, 12, height-46, side-24, 32)

	d.place(refreshID, x+w-94, 27, 94, 33)
	supportWidth := d.fittedButton(supporterID, 148)
	d.place(supporterID, x+w-102-supportWidth, 27, supportWidth, 33)
	titleWidth := w - 114 - supportWidth
	title, summary := p.Name, p.Summary
	if p.ID == "drives" && d.drives.plain {
		title = "디스크 그대로 쓰기"
		summary = "사용할 드라이브를 고르세요. 파일이 있는 디스크는 바로 열거나 공유할 폴더를 선택할 수 있습니다."
	}
	setChanged(d.controls[pageID], title)
	setChanged(d.controls[descriptionID], summary)
	headerH := d.captionHeight(pageID, titleWidth, 44)
	d.place(pageID, x, 25, titleWidth, headerH)
	descY := max(73, 25+headerH+4)
	descriptionHeight := d.captionHeight(descriptionID, w, 42)
	d.place(descriptionID, x, descY, w, descriptionHeight)
	y := max(133, descY+descriptionHeight+15)
	d.cardTop = y - 13
	if configurable {
		if !(server() && p.ID == "files") {
			d.place(toggleID, x, y, 186, 31)
			y += 37
		}
		captionH := d.captionHeight(folderLabel, w, 23)
		d.place(folderLabel, x, y, w, captionH)
		y += captionH + 2
		fieldHeight := 33
		field := folderID
		if p.ID == "health" {
			field = healthPathsID
			fieldHeight = 64
		}
		d.place(field, x, y, w-104, fieldHeight)
		d.place(folderBrowse, x+w-96, y, 96, 33)
		y += fieldHeight + 12
		if p.Peer != "" {
			captionH := d.captionHeight(peerLabel, w, 23)
			d.place(peerLabel, x, y, w, captionH)
			y += captionH + 2
			d.place(peerID, x, y, w-100, 33)
			d.place(peerBrowse, x+w-92, y, 92, 33)
			y += 46
		}
		if server() && p.ID != "vpn" && p.ID != "verify" {
			captionH := d.captionHeight(extraLabel, w, 23)
			d.place(extraLabel, x, y, w, captionH)
			y += captionH + 2
			if p.ID == "media" {
				d.place(addressID, x, y, w, 190)
			} else {
				d.place(accountID, x, y, w, 33)
			}
			y += 48
		}
		if server() && p.ID == "files" {
			d.place(toggleID, x, y, w, 30)
			y += 39
		}
		d.place(applyID, x, y, 128, 38)
		xx := x + 138
		if slices.Contains([]string{"photos", "backup", "sync", "verify", "health"}, p.ID) {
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
		if p.ID == "search" {
			d.place(queryID, x, y, w-113, 33)
			d.place(runID, x+w-104, y, 104, 33)
			y += 41
			listHeight := max(55, min(130, height-y-146))
			d.place(resultsID, x, y, w, listHeight)
			y += listHeight + 7
			d.place(openResultID, x, y, 135, 31)
			y += 39
			enable(d.controls[openResultID], len(d.resultFiles) > 0)
		}
	} else if p.ID == "system" {
		first := d.fittedButton(systemReportID, 140)
		d.place(systemReportID, x, y, first, 38)
		d.place(analyzeID, x+first+12, y, d.fittedButton(analyzeID, 155), 38)
		y += 50
		h := max(120, height-y-136)
		d.place(systemOutputID, x, y, w, h)
		y += h + 10
	} else if p.ID == "versions" {
		setChanged(d.controls[folderLabel], "백업 당시의 파일 이름 또는 상대 경로")
		d.place(folderLabel, x, y, w, 25)
		y += 29
		bw := d.fittedButton(versionFindID, 112)
		d.place(versionPathID, x, y, w-bw-10, 34)
		d.place(versionFindID, x+w-bw, y, bw, 34)
		y += 45
		h := max(100, min(250, height-y-165))
		d.place(versionListID, x, y, w, h)
		y += h + 10
		d.place(versionRestoreID, x, y, d.fittedButton(versionRestoreID, 165), 36)
		y += 46
	} else if p.ID == "drives" {
		y = d.layoutDrives(x, y, w, height)
	} else {
		d.place(actionID, x, y, 170, 40)
		if p.ID == "files" {
			d.place(registerDeviceID, x+182, y, 130, 40)
			d.place(connectHelpID, x, y+52, w, 55)
			y += 57
		}
		y += 58
	}
	d.cardBottom = y
	hasAlert := server() && p.ID != "health" && p.ID != "verify" && winText(d.controls[alertID]) != ""
	foot := 12
	if p.ID != "drives" {
		foot += 44
	}
	if hasAlert {
		foot += 48
	}
	sh := max(40, min(109, height-y-foot-12))
	d.place(statusID, x, y+6, w, sh)
	if winText(d.controls[statusID]) == "" {
		show(d.controls[statusID], false)
	}
	fy := max(y+sh+12, height-foot)
	if hasAlert {
		d.place(alertID, x, fy, w, 44)
		fy += 48
	}
	if p.ID == "drives" {
		show(d.controls[disksID], false)
	} else {
		d.place(disksID, x, fy, w, 40)
	}
	d.lockControls()
}
func (d *dashWindow) lockControls() {
	for _, id := range []int{toggleID, folderID, folderBrowse, healthPathsID, peerID, peerBrowse, accountID, addressID, snapshotID, queryID, resultsID, applyID, runID, restoreID, refreshID, actionID, registerDeviceID, driveUseID, driveDetailsID, driveListID} {
		enable(d.controls[id], !d.busy)
	}
	for i := range d.pages {
		enable(d.controls[100+i], !d.busy)
	}
	enable(d.controls[openResultID], !d.busy && len(d.resultFiles) > 0)
	d.driveButtons()
	for _, id := range []int{systemReportID, versionFindID, versionPathID, versionListID} {
		enable(d.controls[id], !d.busy)
	}
	enable(d.controls[analyzeID], !d.busy || d.cancelAnalysis != nil)
	enable(d.controls[versionRestoreID], !d.busy && len(d.versionRows) > 0)
}
func (d *dashWindow) setStatus(s string) {
	h := d.controls[statusID]
	if h == 0 {
		return
	}
	if winText(h) != s {
		setText(h, s)
		show(h, s != "")
	}
}
func (d *dashWindow) reload() error {
	cfg, e := d.store.Load()
	if e != nil {
		return e
	}
	d.cfg = cfg
	d.transientStatus = false
	p := d.pages[d.selected]
	f := cfg.Features[p.ID]
	setText(d.controls[pageID], p.Name)
	setText(d.controls[descriptionID], p.Summary)
	setText(d.controls[toggleID], "서비스 사용")
	setText(d.controls[applyID], "설정 저장")
	check := uintptr(0)
	if f.Enabled {
		check = 1
	}
	winSend.Call(d.controls[toggleID], 0xf1, check, 0)
	setText(d.controls[folderLabel], p.Folder)
	setText(d.controls[peerLabel], p.Peer)
	setText(d.controls[folderID], f.Folder)
	if p.ID == "health" {
		setText(d.controls[healthPathsID], strings.Join(f.Locations(), "\r\n"))
	}
	setText(d.controls[folderBrowse], "찾아보기")
	if p.ID == "health" {
		setText(d.controls[folderBrowse], "폴더 추가")
	}
	runLabel := "지금 실행"
	switch p.ID {
	case "search":
		runLabel = "검색"
	case "health", "verify":
		runLabel = "지금 점검"
	}
	setText(d.controls[runID], runLabel)
	if p.ID == "search" && (!f.Enabled || d.resultFolder != f.Folder) {
		d.resultFiles = nil
		d.resultSummary = ""
		winSend.Call(d.controls[resultsID], 0x184, 0, 0)
	}
	setText(d.controls[peerID], f.Peer)
	setText(d.controls[accountID], f.Account)
	setText(d.controls[extraLabel], "공유에 접속할 Windows 사용자 계정")
	if p.ID == "health" {
		setText(d.controls[extraLabel], "원격 경고·정상 복귀를 받을 HTTPS 웹후크 (선택)")
		setText(d.controls[accountID], f.AlertURL)
	}
	if server() && p.ID == "files" {
		setText(d.controls[folderLabel], "1. 공유할 폴더 또는 드라이브")
		setText(d.controls[extraLabel], "2. 공유를 사용할 Windows 계정")
		setText(d.controls[toggleID], "3. 이 폴더의 공유 켜기")
		setText(d.controls[applyID], "공유 설정 저장")
	}
	if p.ID == "media" {
		setText(d.controls[extraLabel], "TV·오디오와 연결된 서버의 LAN 주소")
		addresses, _ := lanCandidates()
		box := d.controls[addressID]
		winSend.Call(box, 0x14b, 0, 0) // CB_RESETCONTENT
		for _, addr := range addresses {
			winSend.Call(box, 0x143, 0, uintptr(unsafe.Pointer(wide(addr))))
		}
		selected := slices.Index(addresses, f.Address)
		if selected < 0 && len(addresses) == 1 {
			selected = 0 // Suggested in the form; only Save changes the service.
		}
		if f.Address != "" && !slices.Contains(addresses, f.Address) {
			setText(d.controls[extraLabel], "주소가 바뀌었습니다. TV가 연결된 새 LAN 주소를 확인하고 저장하세요.")
		}
		winSend.Call(box, 0x14e, uintptr(selected), 0)
	}
	action := "NAS에 연결"
	if p.ID == "vpn" {
		action = "기기 등록·관리"
	} else if p.ID == "backup" {
		action = "Mac 도우미 저장"
	} else if p.ID == "photos" {
		action = "앨범 폴더 열기"
	}
	if p.ID == "drives" {
		action = "여러 디스크로 보호하기 (RAID)"
		d.refreshDrives(true)
	} else if p.ID == "raid" {
		action = "RAID 복구 관리"
	} else if p.ID == "shadows" {
		action = "스냅샷 관리"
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
		setText(d.controls[roleID], "서버 · "+state)
		var alerts []string
		for _, k := range []string{"health", "verify"} {
			if d.cfg.Features[k].Enabled {
				if a, e := d.store.Last(k + "-alarm"); e == nil && a.Message != "" {
					alerts = append(alerts, a.Message)
				}
			}
		}
		if d.cfg.Features["health"].Enabled && d.cfg.Features["health"].AlertURL != "" {
			for _, kind := range []string{"health", "verify"} {
				if v, err := d.store.Last(kind + "-delivery"); err == nil && !v.OK && v.Message != "" {
					alerts = append(alerts, v.Message)
					break
				}
			}
		}
		newAlert := strings.Join(alerts, "  /  ")
		oldAlert := winText(d.controls[alertID])
		if newAlert != oldAlert {
			setText(d.controls[alertID], newAlert)
			if (newAlert == "") != (oldAlert == "") {
				d.layout()
			}
		}
	}
	if d.busy || d.transientStatus {
		return
	}
	p := d.pages[d.selected]
	f := d.cfg.Features[p.ID]
	if p.ID == "system" {
		d.setStatus("서버 상태나 분석 결과를 선택해 복사할 수 있습니다.")
		return
	}
	if p.ID == "versions" {
		d.setStatus("백업 서버에 지정한 보관 폴더에서 파일을 찾습니다.")
		return
	}
	if p.ID == "drives" {
		d.setStatus(d.driveHint())
		return
	}
	if p.ID == "raid" || p.ID == "shadows" {
		d.setStatus("관리 창을 열어 대상 디스크 또는 볼륨을 직접 선택하세요.")
		return
	}
	if p.ID == "search" && f.Enabled && f.Folder == d.resultFolder && d.resultSummary != "" {
		d.setStatus(d.resultSummary)
		return
	}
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
		if server() && p.ID == "files" {
			d.setStatus("아직 공유하지 않고 있어요. 위의 1~3단계를 진행한 뒤 ‘공유 설정 저장’을 누르세요.")
		} else {
			d.setStatus("꺼짐 · 폴더를 선택하고 ‘서비스 사용’을 켠 뒤 저장하세요.")
		}
		return
	}
	host, _ := os.Hostname()
	paths := map[string]string{"files": "CZ-Files", "photos": "CZ-Photo-In", "backup": "CZ-Backup-In", "sync": "CZ-Sync", "search": "CZ-Search"}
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
	d.startWork(func() workDone { v, e := work(); return workDone{message: v, err: e, kind: kind} })
}
func (d *dashWindow) startWork(work func() workDone) {
	if d.busy {
		return
	}
	d.busy = true
	d.lockControls()
	d.setStatus("작업을 진행하고 있습니다…")
	h := d.h
	go func() { d.complete <- work(); winPost.Call(h, doneMessage, 0, 0) }()
}
func (d *dashWindow) notifyError(e error) {
	if e != nil {
		d.transientStatus = true
		d.setStatus(e.Error())
		windows.MessageBox(windows.HWND(d.h), wide(e.Error()), wide("차즘 NAS"), 0x30)
	}
}
func (d *dashWindow) click(id int) {
	p := d.pages[d.selected]
	f := d.cfg.Features[p.ID]
	if d.busy && id == analyzeID && d.cancelAnalysis != nil {
		d.cancelAnalysis()
		return
	}
	if d.busy && id != helpID {
		return
	}
	switch {
	case id >= 100 && id < 100+len(d.pages):
		d.selected = id - 100
		d.scrollX, d.scrollY = 0, 0
		if d.pages[d.selected].ID == "drives" {
			d.drives.plain = false
			d.renderDriveRows()
		}
		d.notifyError(d.reload())
		return
	case p.ID == "system" && (id == systemReportID || id == analyzeID):
		d.systemAction(id)
	case p.ID == "versions" && (id == versionFindID || id == versionRestoreID):
		d.versionAction(id)
	case id == folderBrowse || id == peerBrowse:
		target := folderID
		title := p.Folder
		if id == peerBrowse {
			target = peerID
			title = p.Peer
		}
		if dir := chooseFolder(d.h, title); dir != "" {
			if p.ID == "health" {
				lines := strings.FieldsFunc(winText(d.controls[healthPathsID]), func(r rune) bool { return r == '\r' || r == '\n' })
				if !slices.ContainsFunc(lines, func(s string) bool { return strings.EqualFold(strings.TrimSpace(s), dir) }) {
					lines = append(lines, dir)
				}
				setText(d.controls[healthPathsID], strings.Join(lines, "\r\n"))
			} else {
				setText(d.controls[target], dir)
			}
		}
	case id == driveUseID && p.ID == "drives":
		d.drives.plain = !d.drives.plain
		d.changeDriveView()
	case id == driveDetailsID && p.ID == "drives":
		d.drives.details = !d.drives.details
		d.changeDriveView()
	case id == driveOpenID || id == driveFolderID:
		d.notifyError(d.useDrive(id == driveFolderID))
	case id == refreshID:
		if p.ID == "drives" {
			d.refreshDrives(true)
			return
		}
		d.notifyError(d.reload())
	case id == helpID:
		d.notifyError(openPath(filepath.Join(d.root, "사용 안내.txt")))
	case id == supporterID:
		d.notifyError(openRole(d.root, "supporter"))
	case id == legacyID:
		d.notifyError(openRole(d.root, "legacy"))
	case id == registerDeviceID:
		d.notifyError(openRole(d.root, "settings"))
	case id == applyID:
		check, _, _ := winSend.Call(d.controls[toggleID], 0xf0, 0, 0)
		next := library.Feature{Enabled: check == 1, Folder: strings.TrimSpace(winText(d.controls[folderID])), Peer: strings.TrimSpace(winText(d.controls[peerID])), Account: strings.TrimSpace(winText(d.controls[accountID])), Address: winText(d.controls[addressID])}
		if p.ID == "health" {
			next.Folder = ""
			next.AlertURL = strings.TrimSpace(winText(d.controls[accountID]))
			v := strings.FieldsFunc(winText(d.controls[healthPathsID]), func(r rune) bool { return r == '\r' || r == '\n' })
			if len(v) > 0 {
				next.Folder = v[0]
				next.MoreFolders = v[1:]
			}
		}
		if p.ID != "media" {
			next.Address = ""
		}
		if p.ID == "media" || p.ID == "vpn" || p.ID == "verify" || p.ID == "health" || !server() {
			next.Account = ""
		}
		if server() && p.ID == "files" && next.Enabled && (next.Folder == "" || next.Account == "") {
			d.notifyError(errors.New("먼저 공유할 폴더와 공유를 사용할 Windows 계정을 입력하세요."))
			field := folderID
			if next.Folder != "" {
				field = accountID
			}
			gui.NewProc("SetFocus").Call(d.controls[field])
			return
		}
		if p.ID == "files" && server() {
			if d.chosenVolume != "" && strings.EqualFold(d.chosenPath, next.Folder) {
				next.BoundVolume = d.chosenVolume
			} else if strings.EqualFold(f.Folder, next.Folder) {
				next.BoundVolume = f.BoundVolume
			}
		}
		version := d.cfg.Revision
		d.startWork(func() workDone {
			e := saveFeature(d.root, p.ID, next, version)
			return workDone{message: "설정을 저장했습니다.", err: e, kind: p.ID, reloadSettings: true}
		})
	case id == runID:
		if p.ID == "search" {
			if !f.Enabled {
				d.notifyError(errors.New("문서 검색을 켜고 폴더를 저장하세요."))
				return
			}
			query := strings.TrimSpace(winText(d.controls[queryID]))
			d.startWork(func() workDone {
				out, e := queryDocuments(context.Background(), f.Folder, query, server())
				msg := fmt.Sprintf("%s · 결과 %d개", out.Mode, len(out.Files))
				if out.Skipped > 0 {
					msg += fmt.Sprintf(" · 본문 미확인 %d개", out.Skipped)
				}
				if out.Partial {
					msg += " · 일부 결과, 검색어를 좁혀 주세요."
				}
				return workDone{message: msg, err: e, kind: "search", search: &out, folder: f.Folder}
			})
			return
		}
		d.background(p.ID, func() (string, error) { return usefulJob(d.store, p.ID) })
	case id == openResultID:
		idx, _, _ := winSend.Call(d.controls[resultsID], 0x188, 0, 0)
		if idx < uintptr(len(d.resultFiles)) && d.resultFolder == f.Folder && f.Enabled {
			n := filepath.FromSlash(d.resultFiles[idx])
			if filepath.IsLocal(n) && !strings.Contains(n, ":") && slices.Contains([]string{".docx", ".hwpx", ".hwp", ".pdf", ".txt"}, strings.ToLower(filepath.Ext(n))) {
				d.notifyError(openPath(filepath.Join(f.Folder, n)))
			}
		}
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
		case "drives":
			if !d.drives.plain {
				d.openDriveSetup("drive-raid-panel", "")
			} else if r := d.selectedDrive(); r != nil && r.Blank && r.Present && !r.System && !r.Offline && r.ID != "" {
				d.openDriveSetup("drive-panel", r.ID)
			}
		case "raid":
			d.notifyError(openRole(d.root, "raid-panel"))
		case "shadows":
			d.notifyError(openRole(d.root, "snapshots-panel"))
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
	case 0x2e0:
		dpi := int(w & 0xffff)
		if dpi >= 48 && dpi <= 768 && dpi != d.dpi {
			d.dpi = dpi
			d.updateFonts()
			d.refreshListWidths()
			if l != 0 {
				r := (*rect)(unsafe.Pointer(l))
				gui.NewProc("SetWindowPos").Call(d.h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
			}
			d.layout()
		}
		return 0, true
	case 0x114, 0x115:
		if l == 0 {
			d.scroll(int(msg-0x114), int(w&0xffff))
			return 0, true
		}
	case 0x20a, 0x20e:
		axis := 1
		if msg == 0x20e || w&4 != 0 {
			axis = 0
		}
		delta := int(int16(w >> 16))
		if msg == 0x20e {
			delta = -delta
		}
		d.wheel[axis] += delta
		for d.wheel[axis] >= 120 {
			d.scroll(axis, 0)
			d.wheel[axis] -= 120
		}
		for d.wheel[axis] <= -120 {
			d.scroll(axis, 1)
			d.wheel[axis] += 120
		}
		return 0, true
	case 5:
		if d.h != 0 {
			d.layout()
		}
		return 0, true
	case 0x219:
		if d.pages[d.selected].ID == "drives" {
			d.refreshDrives(true)
		} else {
			d.refreshDiskSpace(true)
		}
		return 0, false
	case diskSpaceMessage:
		select {
		case space := <-d.drives.space:
			setText(d.controls[disksID], space)
			d.drives.spaceBusy = false
		default:
		}
		return 0, true
	case drivesMessage:
		d.finishDrives()
		return 0, true
	case 0x111:
		if int(w&0xffff) == driveListID && w>>16 == 1 {
			d.layout()
			d.status()
			return 0, true
		}
		if int(w&0xffff) == driveListID && w>>16 == 2 {
			if !d.drives.plain {
				d.click(driveUseID)
			} else if r := d.selectedDrive(); r != nil && r.Blank {
				d.click(actionID)
			} else {
				d.click(driveOpenID)
			}
			return 0, true
		}
		if int(w&0xffff) == resultsID && w>>16 == 2 {
			d.click(openResultID)
			return 0, true
		}
		if w>>16 == 0 {
			d.click(int(w & 0xffff))
		}
		return 0, true
	case 0x113:
		if d.pages[d.selected].ID == "drives" {
			d.refreshDrives(false)
		} else {
			d.refreshDiskSpace(false)
		}
		if !d.busy {
			d.status()
		}
		return 0, true
	case doneMessage:
		var r workDone
		select {
		case r = <-d.complete:
		default:
			return 0, true
		}
		d.busy = false
		if d.cancelAnalysis != nil {
			d.cancelAnalysis()
			d.cancelAnalysis = nil
			setText(d.controls[analyzeID], "폴더 사용량 분석")
		}
		d.lockControls()
		// Keep typed settings and the real error visible when an operation fails.
		if r.err != nil {
			d.notifyError(r.err)
			return 0, true
		}
		if r.kind == "system" {
			setText(d.controls[systemOutputID], r.message)
			d.setStatus("확인 완료")
			return 0, true
		}
		if r.kind == "versions-restored" {
			d.transientStatus = true
			d.setStatus(r.message)
			return 0, true
		}
		if r.kind == "versions" {
			d.showVersions(r)
			return 0, true
		}
		if r.kind == "drive-setup" {
			d.refreshDrives(true)
			d.setStatus(d.driveHint())
			if r.preparedDrive != nil {
				d.notifyError(d.useDriveRow(r.preparedDrive, true))
			}
			return 0, true
		}
		// Refresh persisted controls only after saving, not after a search or a routine job.
		if r.reloadSettings {
			if e := d.reload(); e != nil {
				d.notifyError(e)
				return 0, true
			}
		}
		if r.search != nil && d.cfg.Features["search"].Folder == r.folder && d.cfg.Features["search"].Enabled {
			d.resultFiles = r.search.Files
			d.resultFolder = r.folder
			d.resultSummary = ""
			if r.err == nil {
				d.resultSummary = r.message
			}
			box := d.controls[resultsID]
			winSend.Call(box, 0x184, 0, 0)
			for _, n := range d.resultFiles {
				winSend.Call(box, 0x180, 0, uintptr(unsafe.Pointer(wide(n))))
			}
			d.setListWidth(resultsID, d.resultFiles)
			if len(d.resultFiles) > 0 {
				winSend.Call(box, 0x186, 0, 0)
			}
			enable(d.controls[openResultID], len(d.resultFiles) > 0)
		}
		if d.pages[d.selected].ID == r.kind {
			d.transientStatus = true
			d.setStatus(r.message)
		}
		return 0, true
	case 0x133, 0x135, 0x138:
		id := d.back[l]
		color, bg, brush := ink, paper, d.baseBrush
		if id == brandID || id == roleID {
			color, bg, brush = rgb(246, 249, 252), nav, d.navBrush
		}
		if id == systemOutputID || msg == 0x133 {
			bg = white
			brush = stockWhite()
		}
		if id == alertID {
			color = rgb(146, 50, 24)
		}
		if id == driveUseHintID || id == driveProtectHintID || id == driveTotalsID || id == toggleID || id == folderLabel || id == peerLabel || id == extraLabel || id == connectHelpID {
			bg = rgb(255, 255, 255)
			brush = stockWhite()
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
		saved, _, _ := gdi.NewProc("SaveDC").Call(dc)
		gdi.NewProc("SetViewportOrgEx").Call(dc, uintptr(-d.px(d.scrollX)), uintptr(-d.px(d.scrollY)), 0)
		r.Right = int32(d.px(d.canvasW))
		r.Bottom = int32(d.px(d.canvasH))
		d.paintPanels(dc, r)
		gdi.NewProc("RestoreDC").Call(dc, saved)
		gui.NewProc("EndPaint").Call(d.h, uintptr(unsafe.Pointer(&data)))
		return 0, true
	case 0x2b:
		if d.drawButton(l) {
			return 1, true
		}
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
