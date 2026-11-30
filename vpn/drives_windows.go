package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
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
	updates          chan driveResult
	rows             []driveRow
	loading, pending bool
	last             time.Time
	status           string
	space            chan string
	spaceBusy        bool
	lastSpace        time.Time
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
func (d *dashWindow) finishDrives() {
	var result driveResult
	select {
	case result = <-d.drives.updates:
	default:
		return
	}
	d.drives.loading = false
	d.drives.last = time.Now()
	selected := d.selectedDrive()
	box := d.controls[driveListID]
	winSend.Call(box, 0xb, 0, 0)
	winSend.Call(box, 0x184, 0, 0)
	d.drives.rows = nil
	if result.err != nil {
		d.drives.status = result.err.Error()
		setText(d.controls[driveTotalsID], "디스크 용량을 확인할 수 없습니다.")
	} else {
		inv := result.inventory
		d.drives.rows = inv.Rows
		for i, row := range inv.Rows {
			winSend.Call(box, 0x180, 0, uintptr(unsafe.Pointer(wide(driveLabel(row)))))
			if selected != nil && row.ID != "" && strings.EqualFold(row.ID, selected.ID) && row.Type == selected.Type {
				winSend.Call(box, 0x186, uintptr(i), 0)
			}
		}
		setText(d.controls[driveTotalsID], fmt.Sprintf("데이터 디스크 %s   ·   마운트한 볼륨 %s   ·   여유 %s", capacity(inv.Raw), capacity(inv.Usable), capacity(inv.Free)))
		d.drives.status = "연결된 디스크를 확인했습니다. 빈 디스크는 단독·미러·패리티 중에서 준비할 수 있습니다."
	}
	winSend.Call(box, 0xb, 1, 0)
	gui.NewProc("InvalidateRect").Call(box, 0, 1)
	d.driveButtons()
	if d.pages[d.selected].ID == "drives" {
		d.setStatus(d.drives.status)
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
func (d *dashWindow) useDrive(pick bool) error {
	row := d.selectedDrive()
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
