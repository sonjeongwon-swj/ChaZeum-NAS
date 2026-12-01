package main

import (
	"chazeum.local/nas/vpn/supporter"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"syscall"
	"time"
)

//go:embed supporter.ps1
var supporterForm string

func supporterStatus() (supporter.Status, error) {
	st, err := supporter.Local()
	if err != nil {
		return supporter.Status{}, err
	}
	return st.Status(time.Now())
}

func supporterCommand(self string, args []string) error {
	if len(args) == 0 {
		ps, err := powershellPath()
		if err != nil {
			return err
		}
		cmd := exec.Command(ps, "-NoLogo", "-NoProfile", "-STA", "-Command", supporterForm)
		cmd.Env = append(os.Environ(), "CZ_SUPPORT_HOST="+self)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		return cmd.Run()
	}
	if len(args) != 1 {
		return errors.New("후원 등록 명령을 확인하세요.")
	}
	var status supporter.Status
	var err error
	switch args[0] {
	case "status":
		status, err = supporterStatus()
	case "register":
		var req struct{ Email, Serial string }
		data, e := io.ReadAll(io.LimitReader(os.Stdin, 4097))
		if e != nil || len(data) > 4096 || json.Unmarshal(data, &req) != nil {
			return errors.New("이메일과 시리얼을 확인하세요.")
		}
		st, e := supporter.Local()
		if e != nil {
			return e
		}
		status, err = st.Register(time.Now(), req.Email, req.Serial)
	default:
		return errors.New("지원하지 않는 후원 등록 명령입니다.")
	}
	if err == nil {
		fmt.Println(status.Label())
	}
	return err
}
