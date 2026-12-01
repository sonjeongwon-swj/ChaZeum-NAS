package main

import (
	"chazeum.local/nas/vpn/supporter"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"syscall"
	"time"
	"unicode/utf16"
	"unsafe"
)

const supportTitle = "차즘 NAS · 이용 상태와 후원 등록"
const (
	supportLabel = 320 + iota
	supportEmail
	supportSerial
	supportNotice
)

// A standard dialog template gives both roles native focus navigation, DPI
// scaling and a modal owner, including on PCs without a PowerShell desktop.
func supporterTemplate() []byte {
	buf := make([]byte, 0, 1100)
	word := func(v uint16) { buf = binary.LittleEndian.AppendUint16(buf, v) }
	dword := func(v uint32) { buf = binary.LittleEndian.AppendUint32(buf, v) }
	caption := func(s string) {
		for _, u := range utf16.Encode([]rune(s)) {
			word(u)
		}
		word(0)
	}
	const (
		button = 0x80
		edit   = 0x81
		label  = 0x82
		tab    = 0x00010000
	)
	type item struct {
		id, class, x, y, w, h uint16
		style, ex             uint32
		text                  string
	}
	items := []item{
		{supportLabel, label, 12, 10, 295, 15, 0, 0, "무료 이용"},
		{0xffff, label, 12, 30, 295, 30, 0, 0, "30일 체험 후에도 모든 기능은 무료입니다. 1만 원 이상 자율 후원하고 이메일로 받은 시리얼을 등록하세요."},
		{0xffff, label, 12, 65, 295, 13, 0, 0, "시리얼을 받은 이메일 주소"},
		{supportEmail, edit, 12, 80, 295, 17, tab | 0x80, 0x200, ""},
		{0xffff, label, 12, 103, 295, 13, 0, 0, "후원자 시리얼"},
		{supportSerial, edit, 12, 118, 295, 17, tab | 0x80, 0x200, ""},
		{supportNotice, label, 12, 142, 295, 24, 0, 0, ""},
		{1, button, 12, 173, 133, 21, tab | 1, 0, "이메일과 시리얼 등록"},
		{2, button, 245, 173, 62, 21, tab, 0, "닫기"},
	}
	dword(0x80c808c0) // WS_POPUP | WS_CAPTION | WS_SYSMENU | DS_CENTER | DS_MODALFRAME | DS_SETFONT
	dword(0)
	word(uint16(len(items)))
	word(0)
	word(0)
	word(320)
	word(205)
	word(0)
	word(0)
	caption(supportTitle)
	word(10)
	caption("맑은 고딕")
	for _, c := range items {
		for len(buf)%4 != 0 {
			buf = append(buf, 0)
		}
		dword(0x50000000 | c.style) // WS_CHILD | WS_VISIBLE
		dword(c.ex)
		word(c.x)
		word(c.y)
		word(c.w)
		word(c.h)
		word(c.id)
		word(0xffff)
		word(c.class)
		caption(c.text)
		word(0)
	}
	return buf
}

var supporterProc = syscall.NewCallback(func(h uintptr, msg uint32, w, l uintptr) uintptr {
	control := func(id int) uintptr { child, _, _ := gui.NewProc("GetDlgItem").Call(h, uintptr(id)); return child }
	switch msg {
	case 0x110: // WM_INITDIALOG
		state, err := supporterStatus()
		if err == nil {
			setText(control(supportLabel), state.Label())
		} else {
			setText(control(supportNotice), "이용 상태를 읽지 못했습니다. NAS 기능은 계속 이용할 수 있습니다.")
		}
		winSend.Call(control(supportEmail), 0xc5, 254, 0)
		winSend.Call(control(supportSerial), 0xc5, 128, 0)
		return 1
	case 0x111: // WM_COMMAND
		switch uint16(w) {
		case 1:
			st, err := supporter.Local()
			if err == nil {
				var state supporter.Status
				state, err = st.Register(time.Now(), winText(control(supportEmail)), winText(control(supportSerial)))
				if err == nil {
					setText(control(supportLabel), state.Label())
					setText(control(supportEmail), "")
					setText(control(supportSerial), "")
					setText(control(supportNotice), "후원자로 등록됐습니다. 차즘 NAS를 응원해 주셔서 고맙습니다.")
				}
			}
			if err != nil {
				setText(control(supportNotice), err.Error())
			}
			return 1
		case 2:
			gui.NewProc("EndDialog").Call(h, 0)
			return 1
		}
	case 0x10:
		gui.NewProc("EndDialog").Call(h, 0)
		return 1
	}
	return 0
})

func showSupporter(owner uintptr) error {
	template := supporterTemplate()
	r, _, err := gui.NewProc("DialogBoxIndirectParamW").Call(0, uintptr(unsafe.Pointer(&template[0])), owner, supporterProc, 0)
	runtime.KeepAlive(template)
	if int32(r) == -1 {
		return fmt.Errorf("후원 등록 창을 열지 못했습니다. %w", err)
	}
	return nil
}

func supporterStatus() (supporter.Status, error) {
	st, err := supporter.Local()
	if err != nil {
		return supporter.Status{}, err
	}
	return st.Status(time.Now())
}

func supporterCommand(args []string) error {
	if len(args) == 0 {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		return showSupporter(0)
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
