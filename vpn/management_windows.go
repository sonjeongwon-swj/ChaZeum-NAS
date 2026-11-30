package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

//go:embed system-report.ps1
var systemScript string

type nodeState struct{ Name, State string }
type adapterState struct {
	Name, Link             string
	Received, Sent, Rx, Tx *int64
}
type serverSnapshot struct {
	HostName   string
	CPU        *int
	Processor  string
	Threads    int
	Graphics   []string
	RAM, Used  int64
	Adapters   []adapterState
	Multi      *bool
	HyperV     string
	VMs        []nodeState
	Docker     string
	Containers []nodeState
}

func dockerInventory(ctx context.Context) (string, []nodeState) {
	programs, err := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if err != nil {
		return "설치 위치 조회 불가", nil
	}
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return "설치 위치 조회 불가", nil
	}
	var cli string
	for _, p := range []string{filepath.Join(programs, "Docker", "Docker", "resources", "bin", "docker.exe"), filepath.Join(programs, "Docker", "docker.exe"), filepath.Join(system, "docker.exe")} {
		if f, e := os.Stat(p); e == nil && f.Mode().IsRegular() {
			cli = p
			break
		}
	}
	if cli == "" {
		return "표준 설치 위치에 Docker CLI 없음", nil
	}
	limited, stop := context.WithTimeout(ctx, 6*time.Second)
	defer stop()
	cmd := exec.CommandContext(limited, cli, "--host", "npipe:////./pipe/docker_engine", "container", "ls", "--all", "--format", "{{json .}}")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	out, err := cmd.Output()
	if err != nil {
		return "로컬 Docker 엔진 조회 불가", nil
	}
	rows := make([]nodeState, 0)
	for _, line := range bytes.Split(bytes.TrimSpace(out), []byte{'\n'}) {
		if len(line) == 0 {
			continue
		}
		var r struct{ Names, State string }
		if json.Unmarshal(line, &r) != nil || r.Names == "" {
			return "컨테이너 목록을 읽을 수 없음", nil
		}
		rows = append(rows, nodeState{r.Names, r.State})
	}
	return "로컬 엔진 연결됨", rows
}
func hyperVState(code string) string {
	switch code {
	case "2":
		return "실행 중"
	case "3":
		return "꺼짐"
	case "4":
		return "종료 중"
	case "6":
		return "오프라인"
	case "9", "32768":
		return "일시 중지"
	case "32769":
		return "저장됨"
	case "32770", "10":
		return "시작 중"
	case "32773":
		return "저장 중"
	case "32774":
		return "중지 중"
	case "32776":
		return "일시 중지 중"
	case "32777":
		return "다시 시작 중"
	default:
		return "상태 코드 " + code
	}
}

func systemReport(ctx context.Context) (serverSnapshot, error) {
	var v serverSnapshot
	ps, err := powershellPath()
	if err != nil {
		return v, err
	}
	limited, stop := context.WithTimeout(ctx, 25*time.Second)
	defer stop()
	cmd := exec.CommandContext(limited, ps, "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", systemScript)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	data, err := cmd.Output()
	if err != nil {
		return v, fmt.Errorf("Windows 시스템 정보를 읽지 못했습니다. %w", err)
	}
	if err = json.Unmarshal(data, &v); err != nil {
		return v, err
	}
	for i := range v.VMs {
		v.VMs[i].State = hyperVState(v.VMs[i].State)
	}
	v.Docker, v.Containers = dockerInventory(ctx)
	return v, nil
}
func (v serverSnapshot) display() string {
	var b strings.Builder
	cpu := "조회 불가"
	if v.CPU != nil {
		cpu = fmt.Sprintf("%d%%", *v.CPU)
	}
	fmt.Fprintf(&b, "%s   ·   %s\r\nCPU 사용률  %s\r\n메모리  %s 사용 / %s\r\n", v.HostName, time.Now().Format("15:04:05"), cpu, capacity(uint64(v.Used)), capacity(uint64(v.RAM)))
	fmt.Fprintf(&b, "CPU  %s  ·  논리 프로세서 %d개\r\n", v.Processor, v.Threads)
	if len(v.Graphics) > 0 {
		fmt.Fprintf(&b, "그래픽  %s\r\n", strings.Join(v.Graphics, " / "))
	}
	for _, a := range v.Adapters {
		fmt.Fprintf(&b, "\r\n%s   ·   링크 %s", a.Name, a.Link)
		if a.Rx != nil && a.Tx != nil {
			fmt.Fprintf(&b, "   ·   측정 수신 %.1f KB/s / 송신 %.1f KB/s", float64(*a.Rx)/1000, float64(*a.Tx)/1000)
		}
		if a.Received != nil && a.Sent != nil {
			fmt.Fprintf(&b, "   ·   누적 수신 %s / 송신 %s", capacity(uint64(*a.Received)), capacity(uint64(*a.Sent)))
		}
	}
	multi := "조회 불가"
	if v.Multi != nil {
		if *v.Multi {
			multi = "켜짐"
		} else {
			multi = "꺼짐"
		}
	}
	fmt.Fprintf(&b, "\r\nSMB 다중 채널 설정  %s\r\n\r\nDocker  ·  %s", multi, v.Docker)
	if v.Containers != nil {
		fmt.Fprintf(&b, "  ·  컨테이너 %d개", len(v.Containers))
	}
	for _, a := range v.Containers {
		fmt.Fprintf(&b, "\r\n    %s   %s", a.Name, a.State)
	}
	fmt.Fprintf(&b, "\r\nHyper-V  ·  %s", v.HyperV)
	for _, a := range v.VMs {
		fmt.Fprintf(&b, "\r\n    %s   %s", a.Name, a.State)
	}
	return b.String()
}
func (d *dashWindow) systemAction(id int) {
	if id == systemReportID {
		d.startWork(func() workDone {
			v, e := systemReport(context.Background())
			return workDone{kind: "system", message: v.display(), err: e}
		})
		return
	}
	dir := chooseFolder(d.h, "사용량과 같은 내용의 파일을 확인할 폴더")
	if dir == "" {
		return
	}
	ctx, cancel := context.WithCancel(context.Background())
	d.cancelAnalysis = cancel
	setText(d.controls[analyzeID], "분석 취소")
	d.startWork(func() workDone {
		v, err := library.AnalyzeFolder(ctx, dir)
		if errors.Is(err, context.Canceled) {
			return workDone{kind: "system", message: "폴더 분석을 취소했습니다."}
		}
		var b strings.Builder
		fmt.Fprintf(&b, "%s\r\n파일 %d개  ·  합계 %s  ·  읽기 생략 %d건\r\n\r\n큰 파일 (최대 10개)\r\n", dir, v.Files, capacity(uint64(v.Bytes)), v.Skipped)
		for _, f := range v.Largest {
			fmt.Fprintf(&b, "%s   ·   %s\r\n", capacity(uint64(f.Bytes)), f.Name)
		}
		fmt.Fprintf(&b, "\r\nSHA-256이 같은 파일  ·  %d개 묶음 (최대 10묶음, 각 10경로 표시)\r\n", v.DuplicateGroups)
		for _, g := range v.Duplicates {
			fmt.Fprintf(&b, "%s × %d\r\n    %s\r\n", capacity(uint64(g.Bytes)), g.Count, strings.Join(g.Names, "\r\n    "))
		}
		return workDone{kind: "system", message: b.String(), err: err}
	})
}
func (d *dashWindow) versionLabels() []string {
	out := make([]string, len(d.versionRows))
	for i, v := range d.versionRows {
		stamp := v.ID
		if first, _, ok := strings.Cut(v.ID, "-"); ok {
			if t, e := time.Parse("20060102T150405.000000000Z", first); e == nil {
				stamp = t.Local().Format("2006-01-02 15:04:05.000")
			}
		}
		out[i] = fmt.Sprintf("%s   ·   %s   ·   %d바이트", stamp, v.Name, v.Record.Size)
	}
	return out
}
func (d *dashWindow) showVersions(r workDone) {
	d.versionRows, d.versionRepo, d.versionQuery = r.versions, r.versionRepo, r.versionQuery
	box := d.controls[versionListID]
	winSend.Call(box, 0x184, 0, 0)
	labels := d.versionLabels()
	for _, s := range labels {
		winSend.Call(box, 0x180, 0, uintptr(unsafe.Pointer(wide(s))))
	}
	d.setListWidth(versionListID, labels)
	if len(labels) > 0 {
		winSend.Call(box, 0x186, 0, 0)
	}
	d.lockControls()
	d.transientStatus = true
	d.setStatus(fmt.Sprintf("찾은 백업 기록 %d개", len(labels)))
}
func (d *dashWindow) versionAction(id int) {
	query := strings.TrimSpace(winText(d.controls[versionPathID]))
	backup := d.cfg.Features["backup"]
	if !backup.Enabled || backup.Folder == "" {
		d.notifyError(errors.New("백업 서버에서 보관할 폴더를 먼저 설정하세요."))
		return
	}
	if id == versionFindID {
		d.showVersions(workDone{})
		d.startWork(func() workDone {
			rows, e := library.FileVersions(backup.Folder, query)
			return workDone{kind: "versions", versions: rows, versionRepo: backup.Folder, versionQuery: query, err: e}
		})
		return
	}
	i, _, _ := winSend.Call(d.controls[versionListID], 0x188, 0, 0)
	if i >= uintptr(len(d.versionRows)) || query != d.versionQuery || !strings.EqualFold(backup.Folder, d.versionRepo) {
		d.notifyError(errors.New("파일 버전을 다시 찾고 목록에서 선택하세요."))
		return
	}
	v, repo := d.versionRows[i], d.versionRepo
	dst := chooseFolder(d.h, "선택한 버전의 복원 사본을 둘 폴더")
	if dst == "" {
		return
	}
	d.background("versions-restored", func() (string, error) {
		path, e := restoreFromBackup(d.store, v.ID, dst, v.Name, repo)
		return "복원한 파일  " + path, e
	})
}
