package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"
)

func ValidAlertURL(raw string) bool {
	if raw == "" {
		return true
	}
	u, err := url.ParseRequestURI(raw)
	return len(raw) <= 2048 && err == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == ""
}

func (s Store) SendAlarm(ctx context.Context, endpoint, kind string, warning bool, transport http.RoundTripper) error {
	if endpoint == "" {
		return nil
	}
	if !ValidAlertURL(endpoint) || (kind != "health" && kind != "verify") {
		return errors.New("알림 받을 HTTPS 주소를 확인하세요.")
	}
	key := "alert-delivered-" + kind
	previous, err := s.Last(key)
	if err != nil {
		return err
	}
	recipient := fmt.Sprintf("%x", sha256.Sum256([]byte(endpoint))) + " "
	state := "recovered"
	if warning {
		state = "warning"
	}
	if previous.Message == recipient+state {
		return nil
	}
	if !warning && !strings.HasPrefix(previous.Message, recipient) {
		return nil
	}
	payload, _ := json.Marshal(map[string]string{"source": "ChaZeum NAS", "event": kind, "state": state, "time": time.Now().UTC().Format(time.RFC3339)})
	request, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
	if err != nil {
		return errors.New("알림 주소를 확인하세요.")
	}
	request.Header.Set("Content-Type", "application/json")
	client := http.Client{Transport: transport, Timeout: 7 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	response, err := client.Do(request)
	if err != nil {
		return errors.New("HTTPS 알림을 전달하지 못했습니다. 연결과 수신처 인증서를 확인하세요.")
	}
	response.Body.Close()
	if response.StatusCode < 200 || response.StatusCode >= 300 {
		return fmt.Errorf("알림 수신처가 HTTP %d 응답을 보냈습니다.", response.StatusCode)
	}
	return s.Report(key, recipient+state, !warning)
}
