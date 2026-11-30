package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const drivesMessage = doneMessage + 1
const diskSpaceMessage = drivesMessage + 1

type driveRow struct {
	Type, ID, Name, Layout, Filesystem, Root, Pool string
	Number                                         int
	Size, Free                                     uint64
	Blank, System, Present, Offline                bool
}
type driveInventory struct {
	Rows              []driveRow
	Raw, Usable, Free uint64
}
type driveResult struct {
	inventory driveInventory
	err       error
}
type driveView struct {
	inventory                       driveInventory
	plain, details, renderedDetails bool
	updates                         chan driveResult
	rows                            []driveRow
	loading, pending                bool
	last                            time.Time
	status                          string
	space                           chan string
	spaceBusy                       bool
	lastSpace                       time.Time
}

func (d *dashWindow) refreshDiskSpace(force bool) {
	if d.h == 0 || d.drives.spaceBusy || !force && time.Since(d.drives.lastSpace) < 20*time.Second {
		return
	}
	d.drives.spaceBusy = true
	d.drives.lastSpace = time.Now()
	window, ch := d.h, d.drives.space
	go func() { ch <- diskText(); winPost.Call(window, diskSpaceMessage, 0, 0) }()
}

func (d *dashWindow) refreshDrives(force bool) {
	if d.h == 0 || d.pages[d.selected].ID != "drives" {
		return
	}
	if d.drives.loading {
		if force {
			d.drives.pending = true
		}
		return
	}
	if !force && time.Since(d.drives.last) < 10*time.Second {
		return
	}
	d.drives.loading = true
	if len(d.drives.rows) == 0 {
		d.drives.status = "Windows에서 연결된 디스크를 확인하고 있습니다…"
	}
	window, results, vault := d.h, d.drives.updates, d.store.Directory
	go func() {
		raw, err := storageProvider(context.Background(), vault, recoveryRequest{Action: "drive-list"})
		result := driveResult{err: err}
		if err == nil {
			result.err = json.Unmarshal(raw, &result.inventory)
		}
		results <- result
		winPost.Call(window, drivesMessage, 0, 0)
	}()
}
func (d *dashWindow) selectedDrive() *driveRow {
	box := d.controls[driveListID]
	if box == 0 {
		return nil
	}
	index, _, _ := winSend.Call(box, 0x188, 0, 0)
	if index >= uintptr(len(d.drives.rows)) {
		return nil
	}
	return &d.drives.rows[index]
}
func (d *dashWindow) driveButtons() {
	row := d.selectedDrive()
	canUse := !d.busy && row != nil && row.Type == "volume" && row.Present && !row.Offline && row.Root != ""
	enable(d.controls[driveOpenID], canUse)
	enable(d.controls[driveFolderID], canUse && !row.System)
}
func driveLabel(row driveRow) string {
	mode := row.Layout
	switch mode {
	case "Mirror":
		mode = "미러"
	case "Parity":
		mode = "패리티"
	case "StripedMirror":
		mode = "스트라이프 미러"
	case "TripleMirror":
		mode = "3중 미러"
	case "DualParity":
		mode = "이중 패리티"
	case "Standalone":
		mode = "단독"
	case "Member":
		mode = "풀 구성원 · " + row.Pool
	}
	if row.System {
		mode = "Windows 시스템"
	}
	state := ""
	switch {
	case !row.Present:
		state = " · 분리됨"
	case row.Offline:
		state = " · 오프라인"
	case row.Blank:
		state = " · 빈 디스크"
	}
	if row.Type == "volume" {
		return fmt.Sprintf("     %s  %s  ·  %s  ·  %s  ·  %s 여유", row.Root, row.Name, row.Filesystem, capacity(row.Size), capacity(row.Free)) + state
	}
	name := row.Name
	if row.Type == "disk" {
		name = fmt.Sprintf("디스크 %d  %s", row.Number, name)
	}
	return fmt.Sprintf("%s  ·  %s  ·  %s", name, mode, capacity(row.Size)) + state
}
func (d *dashWindow) changeDriveView() {
	d.renderDriveRows()
	d.layout()
	d.transientStatus = false
	d.status()
	if d.drives.plain {
		gui.NewProc("SetFocus").Call(d.controls[driveListID])
	}
}

func (d *dashWindow) layoutDrives(x, y, w, height int) int {
	row := d.selectedDrive()
	if d.drives.plain {
		setText(d.controls[pageID], "디스크 그대로 쓰기")
		setText(d.controls[descriptionID], "사용할 드라이브를 고르세요. 파일이 있는 디스크는 바로 열거나 공유할 폴더를 선택할 수 있습니다.")
		setText(d.controls[driveUseID], "‹ 디스크 홈")
		d.place(driveUseID, x, y, 114, 34)
		y += 45
	} else {
		p := d.pages[d.selected]
		setText(d.controls[pageID], p.Name)
		setText(d.controls[descriptionID], p.Summary)
		setText(d.controls[driveUseID], "디스크 그대로 쓰기")
		setText(d.controls[actionID], "여러 디스크로 보호하기 (RAID)")
		if w >= 2*max(d.fittedButton(driveUseID, 0), d.fittedButton(actionID, 0))+14 {
			half := (w - 14) / 2
			d.place(driveUseID, x, y, half, 43)
			d.place(actionID, x+half+14, y, w-half-14, 43)
			d.place(driveUseHintID, x+3, y+48, half-3, 23)
			d.place(driveProtectHintID, x+half+17, y+48, w-half-17, 23)
			y += 81
		} else {
			d.place(driveUseID, x, y, w, 36)
			d.place(driveUseHintID, x, y+38, w, 23)
			d.place(actionID, x, y+66, w, 36)
			d.place(driveProtectHintID, x, y+104, w, 23)
			y += 136
		}
	}
	totalsH := d.captionHeight(driveTotalsID, w, 30)
	d.place(driveTotalsID, x, y, w, totalsH)
	y += totalsH + 5
	listHeight := max(63, min(201, height-y-180))
	d.place(driveListID, x, y, w, listHeight)
	y += listHeight + 10
	if d.drives.plain {
		if row != nil && row.Blank {
			setText(d.controls[actionID], "이 빈 디스크 준비")
			d.place(actionID, x, y, min(w, 185), 37)
		} else {
			d.place(driveFolderID, x, y, min(w, 143), 37)
			d.place(driveOpenID, x+150, y, 98, 37)
		}
	} else {
		label := "모든 장치 보기"
		if d.drives.details {
			label = "사용할 디스크만 보기"
		}
		setText(d.controls[driveDetailsID], label)
		d.place(driveDetailsID, x, y, min(w, 180), 32)
	}
	return y + 47
}

func (d *dashWindow) driveHint() string {
	if d.drives.status != "" {
		return d.drives.status
	}
	if !d.drives.plain {
		return ""
	}
	if r := d.selectedDrive(); r != nil {
		if r.Blank {
			return "처음 쓰는 빈 디스크입니다. 준비가 끝나면 공유할 폴더를 고를 수 있습니다."
		}
		return "공유할 폴더와 사용할 Windows 계정은 직접 선택합니다."
	}
	if len(d.drives.rows) == 0 {
		return "사용할 데이터 디스크를 연결하면 여기에 표시됩니다."
	}
	return "목록에서 사용할 디스크를 선택하세요."
}

func simpleDrive(row driveRow) bool {
	if !row.Present || row.System || row.Offline {
		return false
	}
	return row.Type == "volume" && row.Root != "" || row.Type == "disk" && row.Blank && row.ID != ""
}

func simpleDriveLabel(row driveRow) string {
	if row.Blank {
		return fmt.Sprintf("디스크 %d  %s  ·  %s  ·  빈 디스크", row.Number, row.Name, capacity(row.Size))
	}
	name := row.Name
	if name == "" {
		name = "데이터 드라이브"
	}
	return fmt.Sprintf("%s   %s  ·  %s  ·  %s 여유", row.Root, name, capacity(row.Size), capacity(row.Free))
}

func (d *dashWindow) renderDriveRows() {
	box := d.controls[driveListID]
	if box == 0 {
		return
	}
	selected := d.selectedDrive()
	var rows []driveRow
	detailed := d.drives.details && !d.drives.plain
	for _, r := range d.drives.inventory.Rows {
		if detailed || simpleDrive(r) {
			rows = append(rows, r)
		}
	}
	if slices.Equal(rows, d.drives.rows) && detailed == d.drives.renderedDetails {
		return
	}
	d.drives.renderedDetails = detailed
	scroll, _, _ := winSend.Call(box, 0x18e, 0, 0)
	winSend.Call(box, 0xb, 0, 0)
	winSend.Call(box, 0x184, 0, 0)
	d.drives.rows = rows
	for i, r := range rows {
		label := simpleDriveLabel(r)
		if detailed {
			label = driveLabel(r)
		}
		winSend.Call(box, 0x180, 0, uintptr(unsafe.Pointer(wide(label))))
		if selected != nil && r.ID != "" && strings.EqualFold(r.ID, selected.ID) && r.Type == selected.Type {
			winSend.Call(box, 0x186, uintptr(i), 0)
		}
	}
	d.setListWidth(driveListID, d.driveLabels())
	if scroll < uintptr(len(rows)) {
		winSend.Call(box, 0x197, scroll, 0)
	}
	winSend.Call(box, 0xb, 1, 0)
	gui.NewProc("InvalidateRect").Call(box, 0, 1)
}
func (d *dashWindow) finishDrives() {
	var result driveResult
	select {
	case result = <-d.drives.updates:
	default:
		return
	}
	d.drives.loading = false
	d.drives.last = time.Now()
	d.drives.inventory = result.inventory
	d.drives.status = ""
	if result.err != nil {
		d.drives.status = result.err.Error()
		setText(d.controls[driveTotalsID], "디스크 용량을 확인할 수 없습니다.")
	} else {
		inv := result.inventory
		setText(d.controls[driveTotalsID], fmt.Sprintf("데이터 디스크 %s   ·   사용 중인 볼륨 %s   ·   여유 %s", capacity(inv.Raw), capacity(inv.Usable), capacity(inv.Free)))
	}
	d.renderDriveRows()
	if d.pages[d.selected].ID == "drives" {
		d.layout()
		d.setStatus(d.driveHint())
	}
	again := d.drives.pending
	d.drives.pending = false
	if again {
		d.refreshDrives(true)
	}
}

func volumeLocation(path string) (string, string, error) {
	var root [32768]uint16
	if err := windows.GetVolumePathName(wide(path), &root[0], uint32(len(root))); err != nil {
		return "", "", err
	}
	var guid [64]uint16
	if err := windows.GetVolumeNameForVolumeMountPoint(&root[0], &guid[0], uint32(len(guid))); err != nil {
		return "", "", err
	}
	return windows.UTF16ToString(root[:]), windows.UTF16ToString(guid[:]), nil
}
func (d *dashWindow) openDriveSetup(mode, selected string) {
	root := d.root
	d.startWork(func() workDone {
		volume, err := recoveryPanel(root, mode, selected, true)
		return workDone{kind: "drive-setup", preparedDrive: volume, err: err}
	})
}
func (d *dashWindow) useDrive(pick bool) error {
	return d.useDriveRow(d.selectedDrive(), pick)
}
func (d *dashWindow) useDriveRow(row *driveRow, pick bool) error {
	if row == nil || row.Type != "volume" || row.Offline || !row.Present || row.Root == "" {
		return errors.New("연결된 볼륨을 먼저 선택하세요.")
	}
	path, expected, system := row.Root, row.ID, row.System
	_, id, err := volumeLocation(path)
	if err != nil || !strings.EqualFold(expected, id) {
		return errors.New("선택한 볼륨의 연결이 바뀌었습니다. 목록에서 다시 선택하세요.")
	}
	if !pick {
		return openPath(path)
	}
	if system {
		return errors.New("데이터 볼륨을 선택하세요.")
	}
	folder := chooseFolderAt(d.h, "이 볼륨에서 공유할 폴더를 선택하세요.", path)
	if folder == "" {
		return nil
	}
	_, id, err = volumeLocation(folder)
	if err != nil || !strings.EqualFold(expected, id) {
		return errors.New("처음 선택한 볼륨 안의 폴더를 선택하세요.")
	}
	d.selected = 0
	if err = d.reload(); err != nil {
		return err
	}
	d.chosenVolume, d.chosenPath = id, filepath.Clean(folder)
	setText(d.controls[folderID], d.chosenPath)
	winSend.Call(d.controls[toggleID], 0xf1, 0, 0)
	d.transientStatus = true
	d.setStatus("폴더를 선택했습니다. 사용할 Windows 계정을 입력하고 공유를 켠 뒤 저장하세요.")
	return nil
}

func (d *dashWindow) driveLabels() []string {
	labels := make([]string, len(d.drives.rows))
	for i, r := range d.drives.rows {
		if d.drives.renderedDetails {
			labels[i] = driveLabel(r)
		} else {
			labels[i] = simpleDriveLabel(r)
		}
	}
	return labels
}
func (d *dashWindow) refreshListWidths() {
	d.setListWidth(driveListID, d.driveLabels())
	d.setListWidth(resultsID, d.resultFiles)
	d.setListWidth(versionListID, d.versionLabels())
}
