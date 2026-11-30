package main

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestManagementAvailability(t *testing.T) {
	for code, want := range map[string]string{"2": "실행 중", "3": "꺼짐", "32768": "일시 중지", "32769": "저장됨", "54321": "상태 코드 54321"} {
		if got := hyperVState(code); got != want {
			t.Fatalf("state %s: %q, want %q", code, got, want)
		}
	}
	for _, tc := range []struct {
		status string
		rows   []nodeState
		want   string
	}{
		{"로컬 Docker 엔진 조회 불가", nil, ""},
		{"로컬 엔진 연결됨", []nodeState{}, "컨테이너 0개"},
		{"로컬 엔진 연결됨", []nodeState{{Name: "sample", State: "running"}}, "컨테이너 1개"},
	} {
		v := serverSnapshot{Docker: tc.status, Containers: tc.rows}
		raw, err := json.Marshal(v)
		if err != nil {
			t.Fatal(err)
		}
		var roundTrip serverSnapshot
		if err := json.Unmarshal(raw, &roundTrip); err != nil {
			t.Fatal(err)
		}
		got := roundTrip.display()
		if !strings.Contains(got, tc.status) || !strings.Contains(got, "CPU 사용률  조회 불가") || (tc.rows == nil) != (roundTrip.Containers == nil) {
			t.Fatalf("unavailable or empty value lost: %s", got)
		}
		if tc.want == "" && strings.Contains(got, "컨테이너 ") || tc.want != "" && !strings.Contains(got, tc.want) {
			t.Fatalf("unexpected count: %s", got)
		}
		zero := 0
		v.CPU = &zero
		if !strings.Contains(v.display(), "CPU 사용률  0%") {
			t.Fatal("idle CPU misreported")
		}
	}
}
