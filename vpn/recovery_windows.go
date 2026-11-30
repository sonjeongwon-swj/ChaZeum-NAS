package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

//go:embed recovery-storage.ps1
var recoveryStorage string

//go:embed recovery-form.ps1
var recoveryForm string

//go:embed drive-plan.ps1
var drivePlan string

//go:embed drive-storage.ps1
var driveStorage string

//go:embed drive-form.ps1
var driveForm string

type recoveryRequest struct {
	Disks         []string `json:"disks,omitempty"`
	ExpectedSizes []uint64 `json:"expectedSizes,omitempty"`
	Layout        string   `json:"layout,omitempty"`
	Gib           uint64   `json:"gib,omitempty"`
	RequestID     string   `json:"requestId,omitempty"`
	Action        string   `json:"action"`
	Hours         *int     `json:"hours,omitempty"`
	Pool          string   `json:"pool"`
	Failed        string   `json:"failed"`
	Spare         string   `json:"spare"`
	Volume        string   `json:"volume"`
	Snapshot      string   `json:"snapshot"`
	Source        string   `json:"source"`
	Destination   string   `json:"destination"`
}

func storageProvider(parent context.Context, vault string, r recoveryRequest) ([]byte, error) {
	ps, err := powershellPath()
	if err != nil {
		return nil, err
	}
	raw, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(parent, 4*time.Minute)
	defer cancel()
	program := recoveryStorage
	if r.Action == "drive-list" || r.Action == "drive-prepare" {
		program = drivePlan + "\n" + driveStorage + "\n" + program
	}
	cmd := exec.CommandContext(ctx, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", program)
	cmd.Stdin = bytes.NewReader(raw)
	cmd.Env = append(os.Environ(), "CZ_RECOVERY_VAULT="+vault)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	var msg bytes.Buffer
	cmd.Stderr = &msg
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, errors.New("Windows 저장소 응답 시간이 지났습니다. 현재 상태를 다시 조회하세요.")
	}
	if err != nil {
		if s := strings.TrimSpace(msg.String()); s != "" {
			return nil, errors.New(s)
		}
		return nil, err
	}
	out = bytes.TrimPrefix(bytes.TrimSpace(out), []byte{0xef, 0xbb, 0xbf})
	if !json.Valid(out) {
		return nil, errors.New("Windows 저장소 상태를 읽을 수 없습니다.")
	}
	return out, nil
}

func recoveryCLI(root string) error {
	if !server() || !windows.GetCurrentProcessToken().IsElevated() {
		return errors.New("저장소 복구는 서버 관리자만 실행할 수 있습니다.")
	}
	data, err := io.ReadAll(io.LimitReader(os.Stdin, 65537))
	if err != nil || len(data) > 65536 {
		return errors.New("복구 요청이 너무 크거나 읽을 수 없습니다.")
	}
	var req recoveryRequest
	if err = json.Unmarshal(data, &req); err != nil {
		return err
	}
	vault, err := secretDir(root)
	if err != nil {
		return err
	}
	switch req.Action {
	case "drive-prepare", "raid-start", "raid-finish", "snapshot-create", "snapshot-policy":
		name := "raid"
		if req.Action == "snapshot-create" || req.Action == "snapshot-policy" {
			name = "vss"
		}
		h, err := operationLock(vault, name)
		if err != nil {
			return fmt.Errorf("다른 저장소 작업 또는 잠금 오류: %w", err)
		}
		defer windows.CloseHandle(h)
	case "snapshot-restore":
		req.Action = "snapshot-source"
	case "drive-list", "raid-list", "volumes", "snapshots":
	default:
		return errors.New("지원하지 않는 저장소 작업입니다.")
	}
	out, err := storageProvider(context.Background(), vault, req)
	if err != nil {
		return err
	}
	if req.Action == "snapshot-source" {
		var selected struct {
			Drive    string
			Snapshot struct{ ID, Volume, Device string }
		}
		if err = json.Unmarshal(out, &selected); err != nil {
			return err
		}
		if !strings.EqualFold(selected.Snapshot.ID, req.Snapshot) || !strings.EqualFold(selected.Snapshot.Volume, req.Volume) {
			return errors.New("선택한 스냅샷의 식별자가 달라졌습니다.")
		}
		result, err := restoreShadow(selected.Drive, selected.Snapshot.Device, req.Source, req.Destination)
		if err != nil {
			return err
		}
		return json.NewEncoder(os.Stdout).Encode(result)
	}
	if req.Action == "snapshots" || req.Action == "snapshot-policy" {
		out, err = attachShadowPolicy(out, library.Store{Directory: vault}, req)
		if err != nil {
			return err
		}
	}
	_, err = os.Stdout.Write(out)
	return err
}

func recoveryPanel(root, mode, selected string, chooseFolder bool) (*driveRow, error) {
	if !server() || !windows.GetCurrentProcessToken().IsElevated() {
		return nil, errors.New("저장소 복구 화면은 서버 관리자용입니다.")
	}
	ps, err := powershellPath()
	if err != nil {
		return nil, err
	}
	form := recoveryForm
	if mode == "drive-panel" || mode == "drive-raid-panel" {
		form = drivePlan + "\n" + driveForm
	}
	cmd := exec.Command(ps, "-NoLogo", "-NoProfile", "-STA", "-Command", form)
	// No console is needed. SW_HIDE also hides the first top-level WinForms window.
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "CZ_RECOVERY_APP="+filepath.Join(root, "ChaZeumVPN.exe"), "CZ_RECOVERY_PAGE="+mode, "CZ_SELECTED_DISK="+selected)
	if chooseFolder {
		cmd.Env = append(cmd.Env, "CZ_DRIVE_CHOOSE_FOLDER=1")
	} else {
		cmd.Env = append(cmd.Env, "CZ_DRIVE_CHOOSE_FOLDER=0")
	}
	var detail bytes.Buffer
	cmd.Stderr = &detail
	out, err := cmd.Output()
	if err != nil {
		if message := strings.TrimSpace(detail.String()); message != "" {
			return nil, errors.New(message)
		}
		return nil, err
	}
	if chooseFolder && len(bytes.TrimSpace(out)) > 0 {
		var selected struct{ Root, ID string }
		if err := json.Unmarshal(bytes.TrimSpace(out), &selected); err != nil {
			return nil, err
		}
		if len(selected.Root) != 3 || selected.Root[0] < 'A' || selected.Root[0] > 'Z' || selected.Root[1:] != ":\\" || selected.ID == "" {
			return nil, errors.New("새 드라이브의 위치를 다시 확인하세요.")
		}
		return &driveRow{Type: "volume", Root: selected.Root, ID: selected.ID, Present: true}, nil
	}
	return nil, nil
}
