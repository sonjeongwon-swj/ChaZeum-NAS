package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/svc"
	"golang.org/x/sys/windows/svc/mgr"
)

type installedPart struct {
	Name string
	Data []byte
}

func digest(b []byte) string { return fmt.Sprintf("%x", sha256.Sum256(b)) }
func checkedRoleService(root string) (*mgr.Mgr, *mgr.Service, error) {
	m, e := mgr.Connect()
	if e != nil {
		return nil, nil, e
	}
	s, e := m.OpenService(svcName())
	if errors.Is(e, windows.ERROR_SERVICE_DOES_NOT_EXIST) {
		return m, nil, nil
	}
	if e != nil {
		m.Disconnect()
		return nil, nil, e
	}
	cfg, e := s.Config()
	p := filepath.Join(root, "ChaZeumVPN.exe")
	if e == nil && !strings.EqualFold(cfg.BinaryPathName, windows.ComposeCommandLine([]string{p, "service"})) && !strings.EqualFold(cfg.BinaryPathName, "\""+p+"\" service") {
		e = errors.New("기존 서비스 실행 경로를 확인하세요.")
	}
	if e != nil {
		s.Close()
		m.Disconnect()
		return nil, nil, e
	}
	return m, s, nil
}
func stopRole(s *mgr.Service) error {
	if s == nil {
		return nil
	}
	st, e := s.Query()
	if e != nil {
		return e
	}
	if st.State == svc.Stopped {
		return nil
	}
	if st.State != svc.StopPending {
		_, e = s.Control(svc.Stop)
		if e != nil && !errors.Is(e, windows.ERROR_SERVICE_NOT_ACTIVE) {
			return e
		}
	}
	limit := time.Now().Add(35 * time.Second)
	for time.Now().Before(limit) {
		st, e = s.Query()
		if e != nil {
			return e
		}
		if st.State == svc.Stopped {
			return nil
		}
		time.Sleep(150 * time.Millisecond)
	}
	return errors.New("서비스의 현재 작업이 끝나면 설치를 다시 시도하세요.")
}

// Install only known product files. Journal a copy before swapping files so an interrupted
// update can be rolled back on the next launch. No share path is part of this transaction.
func applyVersion(root string, parts []installedPart, finish func() error) (result error) {
	vault, e := secretDir(root)
	if e != nil {
		return e
	}
	lock, e := windows.CreateFile(wide(filepath.Join(vault, "install.lock")), windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(lock)
	m, svcHandle, e := checkedRoleService(root)
	if e != nil {
		return e
	}
	defer m.Disconnect()
	if svcHandle != nil {
		defer svcHandle.Close()
	}
	marker := filepath.Join(vault, "installed-files.json")
	previous := map[string]string{}
	b, e := os.ReadFile(marker)
	if e == nil {
		if e = json.Unmarshal(b, &previous); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	stage := filepath.Join(vault, "install-recovery")
	journal := filepath.Join(stage, "files.json")
	known := map[string]bool{}
	for _, p := range parts {
		known[p.Name] = true
	}
	recoverParts := func(j map[string]bool) error {
		for name, exists := range j {
			if !known[name] {
				return errors.New("설치 복구 목록을 확인할 수 없습니다.")
			}
			target := filepath.Join(root, name)
			if exists {
				old, e := os.ReadFile(filepath.Join(stage, name))
				if e != nil {
					return e
				}
				if cur, _ := os.ReadFile(target); bytes.Equal(old, cur) {
					continue
				}
				if e = atomicFile(target, old); e != nil {
					return e
				}
			} else if e := os.Remove(target); e != nil && !os.IsNotExist(e) {
				return e
			}
		}
		return nil
	}
	if old, e := os.ReadFile(journal); e == nil {
		j := map[string]bool{}
		if e = json.Unmarshal(old, &j); e != nil {
			return e
		}
		if e = stopRole(svcHandle); e != nil {
			return e
		}
		if e = recoverParts(j); e != nil {
			return e
		}
		if e = os.Remove(journal); e != nil {
			return e
		}
	} else if !os.IsNotExist(e) {
		return e
	}
	if e = os.MkdirAll(stage, 0700); e != nil {
		return e
	}
	next := map[string]string{}
	changed := map[string]bool{}
	previewHost := "3414591f4771974ef3176cab2274e962bf11725fb58c5ca56a0671f4ac84c014"
	previewUI := "9484b6e17ffdadccf4dabb169651126d60b3e0bfb3cbd558826a462ed630f27e"
	if server() {
		previewHost = "b2dc049052257b5e8a018dda20d23282c078ea3c7d2a21b9052573283d49244a"
		previewUI = "e80613014c379a9cae55fad3af2b02943d5555d6444cbe9aa176fcdd8aec28ff"
	}
	prior, _ := os.ReadFile(filepath.Join(root, "ChaZeumVPN.exe"))
	legacy := digest(prior) == previewHost && svcHandle != nil
	for _, part := range parts {
		target := filepath.Join(root, part.Name)
		next[part.Name] = digest(part.Data)
		if attr, e := windows.GetFileAttributes(wide(target)); e == nil && attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("설치 파일의 실제 경로를 확인하세요.")
		}
		body, e := os.ReadFile(target)
		if e != nil && !os.IsNotExist(e) {
			return e
		}
		exists := e == nil
		if exists && bytes.Equal(body, part.Data) {
			continue
		}
		if exists {
			hash := digest(body)
			allowed := previous[part.Name] == hash || legacy && (part.Name == "ChaZeumVPN.exe" && hash == previewHost || part.Name == desktopName() && hash == previewUI || part.Name == "wintun.dll" && hash == driverHash || part.Name == "NOTICE.txt")
			if !allowed {
				return fmt.Errorf("기존 파일을 다른 곳에 보관한 뒤 다시 시도하세요 (%s).", part.Name)
			}
			if e = atomicFile(filepath.Join(stage, part.Name), body); e != nil {
				return e
			}
		}
		changed[part.Name] = exists
	}
	var running bool
	if svcHandle != nil {
		st, e := svcHandle.Query()
		if e != nil {
			return e
		}
		running = st.State != svc.Stopped
	}
	if len(changed) > 0 {
		if e = stopRole(svcHandle); e != nil {
			return e
		}
		j, _ := json.Marshal(changed)
		if e = atomicFile(journal, j); e != nil {
			if running {
				_ = svcHandle.Start()
			}
			return e
		}
		defer func() {
			if result != nil {
				m, s, err := checkedRoleService(root)
				if err == nil {
					err = stopRole(s)
					if s != nil {
						if err == nil && svcHandle == nil {
							err = s.Delete()
						}
						s.Close()
					}
					m.Disconnect()
				}
				if err == nil {
					err = recoverParts(changed)
				}
				if err == nil {
					err = os.Remove(journal)
				}
				if err == nil && running {
					err = svcHandle.Start()
				}
				result = errors.Join(result, err)
			}
		}()
		for _, part := range parts {
			if _, yes := changed[part.Name]; yes {
				if e = atomicFile(filepath.Join(root, part.Name), part.Data); e != nil {
					return e
				}
			}
		}
	}
	if e = finish(); e != nil {
		return e
	}
	raw, _ := json.Marshal(next)
	if e = atomicFile(marker, raw); e != nil {
		return e
	}
	if len(changed) > 0 {
		if e = os.Remove(journal); e != nil {
			return e
		}
	}
	for _, part := range parts {
		_ = os.Remove(filepath.Join(stage, part.Name))
	}
	_ = os.Remove(stage)
	return nil
}
