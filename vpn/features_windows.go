package main

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func settingsStore(root string) (library.Store, error) {
	if server() {
		if !windows.GetCurrentProcessToken().IsElevated() {
			return library.Store{}, errors.New("서버 설정을 열려면 관리자 승인이 필요합니다.")
		}
		p, e := secretDir(root)
		return library.Store{Directory: p}, e
	}
	p, e := os.UserCacheDir()
	if e != nil {
		return library.Store{}, e
	}
	p = filepath.Join(p, "ChaZeumNAS", "Client")
	e = os.MkdirAll(p, 0700)
	return library.Store{Directory: p}, e
}
func featureLock(st library.Store, kind string) (func(), error) {
	if !slices.Contains(library.Kinds, kind) {
		return nil, errors.New("서비스 종류를 확인하세요.")
	}
	var h windows.Handle
	var e error
	deadline := time.Now().Add(1800 * time.Millisecond)
	for {
		h, e = windows.CreateFile(wide(filepath.Join(st.Directory, kind+".lock")), windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if !errors.Is(e, windows.ERROR_SHARING_VIOLATION) {
			break
		}
		if time.Now().After(deadline) {
			return nil, errors.New("이 서비스의 다른 작업이 진행 중입니다.")
		}
		time.Sleep(80 * time.Millisecond)
	}

	if e != nil {
		return nil, e
	}
	return func() { windows.CloseHandle(h) }, nil
}
func userStartup(root string, enable bool) error {
	k, _, e := registry.CreateKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE|registry.SET_VALUE)
	if e != nil {
		return e
	}
	defer k.Close()
	const name = "ChaZeum NAS client tasks"
	target := filepath.Join(root, "ChaZeumVPN.exe")
	command := windows.ComposeCommandLine([]string{target, "client-watch"})
	old, _, e := k.GetStringValue(name)
	if e != nil && !errors.Is(e, registry.ErrNotExist) {
		return e
	}
	if old != "" && old != command {
		return errors.New("다른 자동 실행 항목이 같은 이름을 사용하고 있습니다.")
	}
	if !enable {
		if old == "" {
			return nil
		}
		return k.DeleteValue(name)
	}
	if e = k.SetStringValue(name, command); e != nil {
		return e
	}
	cmd := exec.Command(target, "client-watch")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
	if e = cmd.Start(); e != nil {
		return e
	}
	return cmd.Process.Release()
}
func saveFeature(root, kind string, f library.Feature, revision uint64) error {
	st, e := settingsStore(root)
	if e != nil {
		return e
	}
	unlock, e := featureLock(st, kind)
	if e != nil {
		return e
	}
	defer unlock()
	if !server() && !slices.Contains([]string{"backup", "sync", "search"}, kind) {
		return errors.New("이 기능은 서버용에서 설정하세요.")
	}
	f.BoundShare = ""
	if !server() || kind != "files" || !f.Enabled {
		f.BoundVolume = ""
	}
	if f.BoundVolume != "" {
		_, f.BoundShare, e = boundSharePath(root, f.Folder, f.BoundVolume)
		if e != nil {
			return e
		}
	}
	if f.Enabled && server() {
		for _, value := range append(f.Locations(), f.Peer) {
			if strings.HasPrefix(value, `\\`) {
				return errors.New("서버에는 이 PC에 연결된 로컬 폴더를 선택하세요.")
			}
		}
		if kind == "media" {
			iface, network, err := library.InterfaceFor(f.Address)
			if err != nil {
				return err
			}
			f.MediaInterface = iface.Name
			f.MediaPrefix = network.String()
		}
	}
	if !server() && kind == "search" {
		if f.Enabled {
			if _, e := shareHost(f.Folder); e != nil {
				return e
			}
		}
		return st.Change(kind, f, revision, nil)
	}
	if !server() && f.Enabled && f.Peer == "" {
		return errors.New("접속 가능한 NAS 공유 폴더를 선택하세요.")
	}
	if server() {
		return st.Change(kind, f, revision, func(a, b library.Feature) error {
			if (kind == "health" || kind == "verify") && b.Enabled {
				if e := ensureAlarmSource(); e != nil {
					return e
				}
			}
			if kind == "vpn" && b.Enabled {
				const name = "차즘 NAS VPN 연결 안내.txt"
				const guide = "차즘 NAS 6.1 VPN\r\n사용자용 창에서 요청 코드를 복사해 서버 관리자에게 전달하세요. 서버의 기기 등록·관리에서 발급한 승인 코드를 사용자용에 입력합니다. 등록 코드는 해당 기기에서만 사용할 수 있습니다.\r\n"
				path := filepath.Join(b.Folder, name)
				if current, e := os.ReadFile(path); e == nil {
					if string(current) != guide {
						return errors.New("같은 이름의 안내 파일이 이미 있습니다.")
					}
				} else if os.IsNotExist(e) {
					if e = exportDocument(b.Folder, name, []byte(guide)); e != nil {
						return e
					}
				} else {
					return e
				}
			}
			if b.Enabled && b.BoundVolume != "" {
				if err := mountBoundShare(root, b); err != nil {
					return err
				}
			}
			return applyShares(kind, a, b)
		})
	}
	// Configure the current user's startup entry while the old and new settings are known.
	cfg, e := st.Load()
	if e != nil {
		return e
	}
	if cfg.Revision != revision {
		return errors.New("다른 창에서 설정이 바뀌었습니다. 새로 고치세요.")
	}
	other := "backup"
	if kind == "backup" {
		other = "sync"
	}
	return st.Change(kind, f, revision, func(a, b library.Feature) error { return userStartup(root, b.Enabled || cfg.Features[other].Enabled) })
}
func vpnAllowed(root string) bool {
	if !server() {
		return true
	}
	st, e := settingsStore(root)
	if e != nil {
		return false
	}
	cfg, e := st.Load()
	if e != nil {
		return false
	}
	f := cfg.Features["vpn"]
	if f.Configured {
		return f.Enabled
	}
	return st.LegacyVPN()
}
func usefulJob(st library.Store, kind string) (string, error) {
	return jobContext(context.Background(), st, kind)
}
func jobContext(ctx context.Context, st library.Store, kind string) (string, error) {
	unlock, e := featureLock(st, kind)
	if e != nil {
		return "", e
	}
	defer unlock()
	cfg, e := st.Load()
	if e != nil {
		return "", e
	}
	f := cfg.Features[kind]
	if !f.Enabled {
		return "", errors.New("먼저 이 서비스를 켜고 폴더를 저장하세요.")
	}
	var message string
	switch kind {
	case "health":
		var alarm string
		message, alarm, e = readDisks(ctx, f)
		if e == nil {
			if e = st.Report(kind, message, alarm == ""); e != nil {
				return "", e
			}
			return message, notifyAlarm(ctx, st, cfg.Features["health"], kind, alarm)
		}
	case "verify":
		message, e = st.VerifySample(ctx, f.Folder, f.Peer)
		if ctx.Err() == nil {
			alarm := ""
			if e != nil {
				alarm = e.Error()
			}
			e = errors.Join(e, notifyAlarm(ctx, st, cfg.Features["health"], kind, alarm))
			if scheduleErr := st.Report("verify-schedule", verificationScope(f), e == nil); scheduleErr != nil {
				e = errors.Join(e, scheduleErr)
			}
		}
	case "backup":
		var id string
		if server() {
			id, e = library.BackupContext(ctx, f.Peer, f.Folder)
			message = "백업 시점 " + id
		} else {
			id, e = library.UploadBackupContext(ctx, f.Folder, f.Peer, st.Directory)
			message = "NAS 백업 폴더 " + id
		}
	case "sync":
		if f.Peer == "" && server() {
			message = "CZ-Sync 공유 준비"
		} else {
			e = library.SyncContext(ctx, f.Folder, f.Peer, st.Directory)
			message = "양쪽 폴더 동기화 완료"
		}
	case "photos":
		var n int
		n, e = library.ImportPhotosContext(ctx, f.Folder, st.Directory)
		message = fmt.Sprintf("앨범에 새 사진·영상 %d개 정리", n)
	default:
		return "", errors.New("이 서비스에는 수동 실행 작업이 없습니다.")
	}
	if e != nil {
		_ = st.Report(kind, e.Error(), false)
		return "", e
	}
	return message, st.Report(kind, message, true)
}
func startMedia(ctx context.Context, st library.Store, f library.Feature) (context.CancelFunc, chan error) {
	live, cancel := context.WithCancel(ctx)
	ch := make(chan error, 1)
	go func() {
		ch <- library.RunMedia(live, f, func() { _ = st.Report("media", "DLNA · "+net.JoinHostPort(f.Address, "17610"), true) })
	}()
	return cancel, ch
}
func verificationScope(f library.Feature) string {
	return library.PathKey(f.Folder) + "\n" + library.PathKey(f.Peer)
}
func watchJobs(ctx context.Context, root string) {
	st, e := settingsStore(root)
	if e != nil {
		return
	}
	last := map[string]time.Time{}
	previous := map[string]library.Feature{}
	type activeJob struct {
		kind string
		when time.Time
	}
	var workers sync.WaitGroup
	defer workers.Wait()
	done := make(chan activeJob, 5)
	busy := map[string]bool{}
	if server() {
		workers.Add(2)
		go func() { defer workers.Done(); watchDocuments(ctx, st) }()
		go func() { defer workers.Done(); watchShadowSchedules(ctx, st) }()
	}
	var media library.Feature
	var stopMedia context.CancelFunc
	var mediaDone chan error
	defer func() {
		if stopMedia != nil {
			stopMedia()
			<-mediaDone
		}
	}()
	for ctx.Err() == nil {
		cfg, e := st.Load()
		if e == nil {
			if server() {
				f := cfg.Features["media"]
				if stopMedia != nil {
					select {
					case err := <-mediaDone:
						stopMedia()
						stopMedia = nil
						mediaDone = nil
						if err != nil {
							_ = st.Report("media", err.Error(), false)
						}
						last["media"] = time.Now()
					default:
					}
				}
				if !f.Equal(media) && stopMedia != nil {
					stopMedia()
					<-mediaDone
					stopMedia = nil
					mediaDone = nil
					last["media"] = time.Time{}
				}
				if f.Enabled && stopMedia == nil && (!media.Equal(f) || time.Since(last["media"]) > 30*time.Second) {
					stopMedia, mediaDone = startMedia(ctx, st, f)
				}
				media = f
			}
			for _, kind := range []string{"backup", "sync", "photos", "health", "verify"} {
				f := cfg.Features[kind]
				interval := time.Minute
				if kind == "backup" {
					interval = 15 * time.Minute
				}
				if kind == "health" {
					interval = 5 * time.Minute
				}
				if kind == "verify" {
					interval = 24 * time.Hour
				}
				if !f.Enabled || !server() && kind != "sync" && kind != "backup" || busy[kind] {
					continue
				}
				if kind == "verify" && !f.Equal(previous[kind]) {
					if when, err := st.Last("verify-schedule"); err == nil && when.Message == verificationScope(f) && time.Since(when.Time) < interval {
						previous[kind] = f
						last[kind] = when.Time
						continue
					}
				}
				if f.Equal(previous[kind]) && time.Since(last[kind]) < interval {
					continue
				}
				previous[kind] = f
				busy[kind] = true
				workers.Add(1)
				go func(k string) { defer workers.Done(); _, _ = jobContext(ctx, st, k); done <- activeJob{k, time.Now()} }(kind)
			}
			if !server() && !cfg.Features["backup"].Enabled && !cfg.Features["sync"].Enabled {
				return
			}
		}
		select {
		case <-ctx.Done():
			return
		case j := <-done:
			busy[j.kind] = false
			last[j.kind] = j.when
		case <-time.After(4 * time.Second):
		}
	}
}
func clientWatch(root string) error {
	if server() {
		return errors.New("사용자용 작업입니다.")
	}
	st, e := settingsStore(root)
	if e != nil {
		return e
	}
	h, e := windows.CreateFile(wide(filepath.Join(st.Directory, "session.lock")), windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if errors.Is(e, windows.ERROR_SHARING_VIOLATION) {
		return nil
	}
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	watchJobs(context.Background(), root)
	return nil
}
func restoreSelection(st library.Store, id, target string) (string, error) {
	return restoreFromBackup(st, id, target, "", "")
}
func restoreFromBackup(st library.Store, id, target, name, expectedRepo string) (string, error) {
	if !server() {
		return "", errors.New("복원은 서버 창에서 실행하세요.")
	}
	unlock, e := featureLock(st, "backup")
	if e != nil {
		return "", e
	}
	defer unlock()
	cfg, e := st.Load()
	if e != nil {
		return "", e
	}
	f := cfg.Features["backup"]
	if !f.Enabled {
		return "", errors.New("백업 서비스가 꺼져 있습니다.")
	}
	target, e = library.Directory(target)
	if e != nil {
		return "", e
	}
	_, e = library.ValidateFeature("files", library.Feature{Enabled: true, Folder: target}, cfg, st.Directory)
	if e != nil {
		return "", e
	}
	if library.Overlaps(target, f.Peer) {
		return "", errors.New("백업 원본과 다른 복원 위치를 선택하세요.")
	}
	if name != "" {
		if !strings.EqualFold(filepath.Clean(f.Folder), filepath.Clean(expectedRepo)) {
			return "", errors.New("백업 보관 위치가 바뀌었습니다. 버전을 다시 찾으세요.")
		}
		return library.RestoreFile(f.Folder, id, target, name)
	}
	return library.Restore(f.Folder, id, target)
}
func libraryCLI(root string, args []string) error {
	st, e := settingsStore(root)
	if e != nil {
		return e
	}
	if len(args) == 0 {
		return errors.New("작업을 지정하세요.")
	}
	enc := json.NewEncoder(os.Stdout)
	switch args[0] {
	case "find":
		if len(args) != 3 {
			break
		}
		out, e := queryDocuments(context.Background(), args[1], args[2], false)
		if e != nil {
			return e
		}
		return enc.Encode(out)
	case "get":
		cfg, e := st.Load()
		if e != nil {
			return e
		}
		return enc.Encode(cfg)
	case "set":
		if len(args) != 2 {
			break
		}
		var request struct {
			Revision uint64          `json:"revision"`
			Feature  library.Feature `json:"feature"`
		}
		d := json.NewDecoder(io.LimitReader(os.Stdin, 1<<16))
		d.DisallowUnknownFields()
		if e = d.Decode(&request); e != nil {
			return e
		}
		return saveFeature(root, args[1], request.Feature, request.Revision)
	case "run":
		if len(args) != 2 {
			break
		}
		msg, e := usefulJob(st, args[1])
		if e != nil {
			return e
		}
		return enc.Encode(msg)
	case "status":
		if len(args) != 2 {
			break
		}
		status, e := st.Last(args[1])
		if e != nil {
			return e
		}
		return enc.Encode(status)
	case "system-report":
		if len(args) != 1 || !server() {
			break
		}
		v, err := systemReport(context.Background())
		if err != nil {
			return err
		}
		return enc.Encode(v)
	case "analyze-folder":
		if len(args) != 2 || !server() {
			break
		}
		v, err := library.AnalyzeFolder(context.Background(), args[1])
		if err != nil {
			return err
		}
		return enc.Encode(v)
	case "file-versions":
		if len(args) != 2 || !server() {
			break
		}
		cfg, err := st.Load()
		if err != nil {
			return err
		}
		v, err := library.FileVersions(cfg.Features["backup"].Folder, args[1])
		if err != nil {
			return err
		}
		return enc.Encode(v)
	case "restore-file":
		if len(args) != 5 || !server() {
			break
		}
		p, err := restoreFromBackup(st, args[1], args[2], args[3], args[4])
		if err != nil {
			return err
		}
		return enc.Encode(p)
	case "snapshots":
		cfg, e := st.Load()
		if e != nil {
			return e
		}
		ids, e := library.SnapshotIDs(cfg.Features["backup"].Folder)
		if e != nil {
			return e
		}
		return enc.Encode(ids)
	case "restore":
		if len(args) != 3 {
			break
		}
		p, e := restoreSelection(st, args[1], args[2])
		if e != nil {
			return e
		}
		return enc.Encode(p)
	}
	return errors.New("지원하지 않는 서비스 작업입니다.")
}
