package main

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"time"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

func operationLock(vault, name string) (windows.Handle, error) {
	return windows.CreateFile(wide(filepath.Join(vault, name+"-operation.lock")), windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
}

func attachShadowPolicy(data []byte, store library.Store, request recoveryRequest) ([]byte, error) {
	var result map[string]json.RawMessage
	if err := json.Unmarshal(data, &result); err != nil {
		return nil, err
	}
	policies, err := store.ShadowPolicies()
	if err != nil {
		return nil, err
	}
	p := policies[strings.ToLower(request.Volume)]
	p.Volume = request.Volume
	if request.Action == "snapshot-policy" {
		if request.Hours == nil {
			return nil, errors.New("저장할 스냅샷 간격을 선택하세요.")
		}
		if p.Hours != *request.Hours {
			p.Hours = *request.Hours
			p.Next = time.Time{}
			p.Problem = ""
			if err = store.SaveShadowPolicy(p); err != nil {
				return nil, err
			}
		}
	}
	result["policy"], err = json.Marshal(p)
	if err != nil {
		return nil, err
	}
	return json.Marshal(result)
}

func captureDueShadow(ctx context.Context, store library.Store, volume string) {
	h, err := operationLock(store.Directory, "vss")
	if err != nil {
		return
	}
	defer windows.CloseHandle(h)
	policies, err := store.ShadowPolicies()
	if err != nil {
		return
	}
	p, ok := policies[volume]
	now := time.Now().UTC()
	if !ok || p.Hours == 0 || p.Next.After(now) || ctx.Err() != nil {
		return
	}
	// Reserve the interval before reaching VSS so that a service restart does
	// not create a second snapshot in the same interval.
	p.Next = now.Add(time.Duration(p.Hours) * time.Hour)
	if store.SaveShadowPolicy(p) != nil {
		return
	}
	data, err := storageProvider(ctx, store.Directory, recoveryRequest{Action: "snapshot-create", Volume: p.Volume})
	if ctx.Err() != nil {
		// VSS may have committed by this point. Keep the existing reservation.
		return
	}
	var response struct{ Snapshot struct{ ID, Volume string } }
	if err == nil {
		err = json.Unmarshal(data, &response)
		if err == nil && (response.Snapshot.ID == "" || !strings.EqualFold(response.Snapshot.Volume, p.Volume)) {
			err = errors.New("Windows VSS 복원 시점을 확인할 수 없습니다.")
		}
	}
	if err != nil {
		p.Problem = err.Error()
		p.Next = time.Now().UTC().Add(10 * time.Minute)
	} else {
		p.Last = time.Now().UTC()
		p.Snapshot = response.Snapshot.ID
		p.Problem = ""
	}
	_ = store.SaveShadowPolicy(p)
}

func watchShadowSchedules(ctx context.Context, store library.Store) {
	ticker := time.NewTicker(20 * time.Second)
	defer ticker.Stop()
	for ctx.Err() == nil {
		policies, err := store.ShadowPolicies()
		if err == nil {
			now := time.Now().UTC()
			for volume, p := range policies {
				if p.Hours != 0 && !p.Next.After(now) {
					captureDueShadow(ctx, store, volume)
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
	}
}
