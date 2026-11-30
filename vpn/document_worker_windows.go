package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"os/exec"
	"runtime"
	"syscall"
	"time"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

func readDocument(ctx context.Context, source io.ReaderAt, size int64, ext string) (string, error) {
	if ext != ".pdf" && ext != ".hwp" {
		return library.DocumentText(ctx, source, size, ext)
	}
	if size < 0 || size > library.MaxDocumentBytes {
		return "", errors.New("문서 크기 제한을 초과했습니다.")
	}
	// Read the caller-authorized handle on the impersonating thread. Pass only
	// these bytes and the fixed format to the parser, never a path or a query.
	data, e := io.ReadAll(io.NewSectionReader(source, 0, size))
	if e != nil {
		return "", e
	}
	if e = ctx.Err(); e != nil {
		return "", e
	}
	return parseDocumentData(ctx, data, ext)
}
func parseDocumentData(ctx context.Context, data []byte, ext string) (string, error) {
	if ext != ".pdf" && ext != ".hwp" {
		return library.DocumentText(ctx, bytes.NewReader(data), int64(len(data)), ext)
	}
	self, e := os.Executable()
	if e != nil {
		return "", e
	}
	limited, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	type extraction struct {
		text string
		err  error
	}
	done := make(chan extraction, 1)
	go func() {
		cmd := exec.CommandContext(limited, self, "document-text", ext)
		cmd.Stdin = bytes.NewReader(data)
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		out, err := cmd.Output()
		done <- extraction{string(out), err}
	}()
	select {
	case result := <-done:
		return result.text, result.err
	case <-limited.Done():
		return "", limited.Err()
	}
}
func documentWorker(ext string) error {
	if ext != ".pdf" && ext != ".hwp" {
		return errors.New("본문 형식을 확인하세요.")
	}
	job, e := windows.CreateJobObject(nil, nil)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(job)
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_ACTIVE_PROCESS | windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
	limits.BasicLimitInformation.ActiveProcessLimit = 1
	limits.ProcessMemoryLimit = 256 << 20
	if _, e = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); e != nil {
		return e
	}
	if e = windows.AssignProcessToJobObject(job, windows.CurrentProcess()); e != nil {
		return e
	}
	runtime.LockOSThread() // This short-lived process exits on this thread.
	if e = windows.ImpersonateSelf(windows.SecurityImpersonation); e != nil {
		return e
	}
	var token windows.Token
	if e = windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_IMPERSONATE, true, &token); e != nil {
		return e
	}
	defer token.Close()
	admin, e := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
	if e != nil {
		return e
	}
	restricted, e := windows.CreateWellKnownSid(windows.WinRestrictedCodeSid)
	if e != nil {
		return e
	}
	deny := windows.SIDAndAttributes{Sid: admin}
	restrict := windows.SIDAndAttributes{Sid: restricted}
	var filtered windows.Token
	ok, _, e := windows.NewLazySystemDLL("advapi32.dll").NewProc("CreateRestrictedToken").Call(uintptr(token), 1, 1, uintptr(unsafe.Pointer(&deny)), 0, 0, 1, uintptr(unsafe.Pointer(&restrict)), uintptr(unsafe.Pointer(&filtered)))
	runtime.KeepAlive(deny)
	runtime.KeepAlive(restrict)
	if ok == 0 {
		return e
	}
	defer filtered.Close()
	if e = windows.SetThreadToken(nil, filtered); e != nil {
		return e
	}
	data, e := io.ReadAll(io.LimitReader(os.Stdin, library.MaxDocumentBytes+1))
	if e != nil {
		return e
	}
	body, e := library.DocumentText(context.Background(), bytes.NewReader(data), int64(len(data)), ext)
	if e != nil {
		return e
	}
	_, e = io.WriteString(os.Stdout, body)
	return e
}
