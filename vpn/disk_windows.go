package main

import (
	"bytes"
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"golang.org/x/sys/windows/svc/eventlog"
)

//go:embed disk-sensors.ps1
var diskSensors string

func readDisks(ctx context.Context, f library.Feature) (string, string, error) {
	var readings []library.DiskReading
	var volumes []string
	where := map[string]int{}
	for _, path := range f.Locations() {
		if err := ctx.Err(); err != nil {
			return "", "", err
		}
		var volume [32768]uint16
		if err := windows.GetVolumePathName(wide(path), &volume[0], uint32(len(volume))); err != nil {
			readings = append(readings, library.DiskReading{Volume: path, Problem: err.Error()})
			continue
		}
		mount := windows.UTF16ToString(volume[:])
		var guid [64]uint16
		id := mount
		if windows.GetVolumeNameForVolumeMountPoint(wide(mount), &guid[0], uint32(len(guid))) == nil {
			id = windows.UTF16ToString(guid[:])
		}
		key := strings.ToLower(id)
		if _, ok := where[key]; ok {
			continue
		}
		r := library.DiskReading{Volume: mount, State: -1}
		var free uint64
		if err := windows.GetDiskFreeSpaceEx(wide(path), &r.Free, &r.Total, &free); err != nil {
			r.Problem = err.Error()
		}
		where[key] = len(readings)
		readings = append(readings, r)
		volumes = append(volumes, id)
	}
	if len(volumes) > 0 {
		input, err := json.Marshal(volumes)
		if err != nil {
			return "", "", err
		}
		limited, cancel := context.WithTimeout(ctx, 22*time.Second)
		defer cancel()
		sysdir, err := windows.GetSystemDirectory()
		if err != nil {
			return "", "", err
		}
		cmd := exec.CommandContext(limited, filepath.Join(sysdir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoProfile", "-NonInteractive", "-Command", diskSensors)
		cmd.Stdin = bytes.NewReader(input)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		output, cmdErr := cmd.Output()
		var sensors []struct {
			ID                string
			State             *int
			Temperature, Wear *int
			Errors            *uint64
		}
		if cmdErr == nil && json.Unmarshal(bytes.TrimPrefix(output, []byte{0xef, 0xbb, 0xbf}), &sensors) == nil {
			for _, s := range sensors {
				if i, ok := where[strings.ToLower(s.ID)]; ok {
					r := &readings[i]
					if s.State != nil {
						r.State = *s.State
					}
					r.Temperature = s.Temperature
					r.Wear = s.Wear
					r.Errors = s.Errors
				}
			}
		}
	}
	if err := ctx.Err(); err != nil {
		return "", "", err
	}
	detail, alarm := library.DescribeDisks(readings)
	return detail, alarm, nil
}

// Persist changes of alarm state separately from the always-fresh measurements.
const alarmSource = "ChaZeum NAS Storage"

func ensureAlarmSource() error {
	key, e := registry.OpenKey(registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Services\EventLog\Application\`+alarmSource, registry.QUERY_VALUE)
	if e == nil {
		key.Close()
		return nil
	}
	if !errors.Is(e, registry.ErrNotExist) {
		return e
	}
	return eventlog.InstallAsEventCreate(alarmSource, eventlog.Info|eventlog.Warning|eventlog.Error)
}
func notifyAlarm(ctx context.Context, st library.Store, health library.Feature, kind, alarm string) error {
	local := recordLocalAlarm(st, kind, alarm)
	if !health.Enabled || health.AlertURL == "" {
		return local
	}
	err := st.SendAlarm(ctx, health.AlertURL, kind, alarm != "", nil)
	result := ""
	if err != nil {
		result = err.Error()
	}
	previous, readErr := st.Last(kind + "-delivery")
	if readErr == nil && previous.Message != result {
		_ = st.Report(kind+"-delivery", result, err == nil)
	}
	return errors.Join(local, err)
}
func recordLocalAlarm(st library.Store, kind, alarm string) error {
	key := kind + "-alarm"
	previous, e := st.Last(key)
	if e != nil {
		return e
	}
	if alarm == previous.Message {
		return nil
	}
	title := map[string]string{"health": "저장장치 알림", "verify": "복원 점검"}[kind]
	log, e := eventlog.Open(alarmSource)
	if e == nil {
		message := title + " · " + alarm
		if alarm != "" {
			e = log.Warning(301, message)
		} else {
			e = log.Info(302, title+" · 정상 복귀")
		}
		log.Close()
	}
	if e != nil {
		return fmt.Errorf("Windows 이벤트 기록: %w", e)
	}
	return st.Report(key, alarm, alarm == "")
}
