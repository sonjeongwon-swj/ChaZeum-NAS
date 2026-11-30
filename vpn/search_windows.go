package main

import (
	"context"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"runtime"
	"strings"
	"time"
	"unicode"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

const searchPipe = "ChaZeumNAS6Documents"

// Generic read/write file rights except FILE_APPEND_DATA, which on a named
// pipe also permits creating a server instance. Include the file attributes
// required by Windows clients to open and query a duplex byte pipe.
const pipeAccess = windows.FILE_GENERIC_READ | windows.FILE_GENERIC_WRITE&^windows.FILE_APPEND_DATA

type searchReply struct {
	library.SearchResults
	Mode  string `json:"mode"`
	Error string `json:"error,omitempty"`
}

func shareHost(path string) (string, error) {
	fields := strings.Split(strings.TrimPrefix(strings.TrimRight(path, `\`), `\\`), `\`)
	if !strings.HasPrefix(path, `\\`) || len(fields) != 2 || !strings.EqualFold(fields[1], "CZ-Search") {
		return "", errors.New(`서버의 \\서버이름\CZ-Search 공유를 선택하세요.`)
	}
	host := fields[0]
	if host == "" || host == "." || host == ".." || strings.HasPrefix(host, "-") || strings.ContainsFunc(host, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '.' && r != '-' }) {
		return "", errors.New("서버 이름을 확인하세요.")
	}
	return host, nil
}

// An event per operation allows a service stop or a disconnected client to
// cancel a pending connect, read or write without closing handles in use.
func pipeOperation(ctx context.Context, h windows.Handle, issue func(*windows.Overlapped) error) (uint32, error) {
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	event, e := windows.CreateEvent(nil, 1, 0, nil)
	if e != nil {
		return 0, e
	}
	defer windows.CloseHandle(event)
	ov := windows.Overlapped{HEvent: event}
	e = issue(&ov)
	if errors.Is(e, windows.ERROR_PIPE_CONNECTED) {
		return 0, nil
	}
	if e != nil && !errors.Is(e, windows.ERROR_IO_PENDING) {
		return 0, e
	}
	var n uint32
	if errors.Is(e, windows.ERROR_IO_PENDING) {
		for {
			state, err := windows.WaitForSingleObject(event, 150)
			if err != nil || ctx.Err() != nil {
				_ = windows.CancelIoEx(h, &ov)
				_ = windows.GetOverlappedResult(h, &ov, &n, true)
				if ctx.Err() != nil {
					return 0, ctx.Err()
				}
				return 0, err
			}
			if state == windows.WAIT_OBJECT_0 {
				break
			}
		}
	}
	e = windows.GetOverlappedResult(h, &ov, &n, false)
	return n, e
}
func pipeBytes(ctx context.Context, h windows.Handle, p []byte, write bool) error {
	for len(p) > 0 {
		n, e := pipeOperation(ctx, h, func(ov *windows.Overlapped) error {
			if write {
				return windows.WriteFile(h, p, nil, ov)
			}
			return windows.ReadFile(h, p, nil, ov)
		})
		runtime.KeepAlive(p)
		if e != nil {
			return e
		}
		if n == 0 {
			return io.ErrUnexpectedEOF
		}
		p = p[n:]
	}
	return nil
}
func pipeSend(ctx context.Context, h windows.Handle, value any) error {
	data, e := json.Marshal(value)
	if e != nil {
		return e
	}
	var head [4]byte
	binary.LittleEndian.PutUint32(head[:], uint32(len(data)))
	if e = pipeBytes(ctx, h, head[:], true); e != nil {
		return e
	}
	return pipeBytes(ctx, h, data, true)
}
func pipeRead(ctx context.Context, h windows.Handle, limit uint32, value any) error {
	var head [4]byte
	if e := pipeBytes(ctx, h, head[:], false); e != nil {
		return e
	}
	n := binary.LittleEndian.Uint32(head[:])
	if n == 0 || n > limit {
		return errors.New("문서 검색 메시지 크기를 확인하세요.")
	}
	p := make([]byte, n)
	if e := pipeBytes(ctx, h, p, false); e != nil {
		return e
	}
	return json.Unmarshal(p, value)
}

func searchAsCaller(ctx context.Context, h windows.Handle, folder, query string, allowed *windows.SID, index *library.TextIndex) (library.SearchResults, error) {
	var result library.SearchResults
	runtime.LockOSThread()
	// In the exceptional case that reverting fails, terminate this locked worker
	// thread when the goroutine returns; never put it back into the Go thread pool.
	unlock := true
	defer func() {
		if unlock {
			runtime.UnlockOSThread()
		}
	}()
	ok, _, e := windows.NewLazySystemDLL("advapi32.dll").NewProc("ImpersonateNamedPipeClient").Call(uintptr(h))
	if ok == 0 {
		return result, e
	}
	defer func() {
		if windows.RevertToSelf() != nil {
			unlock = false
		}
	}()
	var token windows.Token
	if err := windows.OpenThreadToken(windows.CurrentThread(), windows.TOKEN_QUERY, true, &token); err != nil {
		return result, err
	}
	defer token.Close()
	who, err := token.GetTokenUser()
	if err != nil {
		return result, err
	}
	if !who.User.Sid.Equals(allowed) {
		admins, err := windows.CreateWellKnownSid(windows.WinBuiltinAdministratorsSid)
		if err != nil {
			return result, err
		}
		member, err := token.IsMember(admins)
		if err != nil || !member {
			return result, os.ErrPermission
		}
	}
	return library.SearchWithReader(ctx, folder, query, indexedReader(index))
}
func serveSearchRequest(ctx context.Context, h windows.Handle, st library.Store, feature library.Feature, sid *windows.SID, index *library.TextIndex) {
	session, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	var query string
	if e := pipeRead(session, h, 2048, &query); e != nil {
		return
	}
	response := searchReply{Mode: "서버 검색"}
	cfg, e := st.Load()
	if e != nil || !cfg.Features["search"].Equal(feature) {
		return
	}
	// Only the dedicated goroutine ever impersonates. All service/database and
	// transport operations remain on service threads.
	done := make(chan error, 1)
	scan, stopScan := context.WithTimeout(session, 40*time.Second)
	defer stopScan()
	go func() {
		var err error
		response.SearchResults, err = searchAsCaller(scan, h, feature.Folder, query, sid, index)
		done <- err
	}()
	if err := <-done; err != nil {
		response.Error = "선택한 공유를 읽을 권한 또는 검색어를 확인하세요."
	}
	cfg, e = st.Load()
	if e != nil || !cfg.Features["search"].Equal(feature) {
		return
	}
	if err := saveDocumentIndex(st.Directory, index); err != nil {
		_ = st.Report("search-index", "문서 색인 저장을 확인하세요: "+err.Error(), false)
	}
	if pipeSend(session, h, response) == nil {
		var ack [1]byte
		_ = pipeBytes(session, h, ack[:], false)
	}
}
func serveDocuments(ctx context.Context, st library.Store, f library.Feature) error {
	sid, e := accountSID(f.Account)
	if e != nil {
		return e
	}
	sd, e := windows.SecurityDescriptorFromString(fmt.Sprintf("O:SYG:SYD:P(A;;GA;;;SY)(A;;0x%x;;;BA)(A;;0x%x;;;%s)S:(ML;;NW;;;ME)", pipeAccess, pipeAccess, sid.String()))
	if e != nil {
		return e
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	path := wide(`\\.\pipe\` + searchPipe)
	h, e := windows.CreateNamedPipe(path, windows.PIPE_ACCESS_DUPLEX|windows.FILE_FLAG_OVERLAPPED|windows.FILE_FLAG_FIRST_PIPE_INSTANCE, windows.PIPE_TYPE_BYTE, 1, 65536, 4096, 1000, &sa)
	if e != nil {
		return e
	}
	defer windows.CloseHandle(h)
	index := loadDocumentIndex(st.Directory, "v1\n"+library.PathKey(f.Folder)+"\n"+sid.String())
	_ = st.Report("search", "연결 대기 · CZ-Search", true)
	for ctx.Err() == nil {
		_, e = pipeOperation(ctx, h, func(ov *windows.Overlapped) error { return windows.ConnectNamedPipe(h, ov) })
		if e != nil {
			return e
		}
		serveSearchRequest(ctx, h, st, f, sid, index)
		_ = windows.DisconnectNamedPipe(h)
	}
	return ctx.Err()
}
func watchDocuments(ctx context.Context, st library.Store) {
	var current library.Feature
	var cancel context.CancelFunc
	var done chan error
	stop := func() {
		if cancel != nil {
			cancel()
			<-done
			cancel = nil
			done = nil
		}
	}
	defer stop()
	ticker := time.NewTicker(2 * time.Second)
	defer ticker.Stop()
	for {
		cfg, e := st.Load()
		if e == nil {
			f := cfg.Features["search"]
			if !f.Equal(current) {
				stop()
				current = f
			}
			if f.Enabled && cancel == nil {
				var live context.Context
				live, cancel = context.WithCancel(ctx)
				done = make(chan error, 1)
				go func() { done <- serveDocuments(live, st, f) }()
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		case err := <-done:
			cancel()
			cancel = nil
			done = nil
			if err != nil && ctx.Err() == nil {
				_ = st.Report("search", err.Error(), false)
			}
			select {
			case <-ctx.Done():
				return
			case <-ticker.C:
			}
		}
	}
}

func queryPipe(ctx context.Context, host, query string) (searchReply, error) {
	var out searchReply
	path := wide(`\\` + host + `\pipe\` + searchPipe)
	var h windows.Handle
	var e error
	until := time.Now().Add(4 * time.Second)
	for {
		h, e = windows.CreateFile(path, pipeAccess, 0, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OVERLAPPED|windows.SECURITY_SQOS_PRESENT|windows.SECURITY_IMPERSONATION, 0)
		if e == nil {
			break
		}
		if (!errors.Is(e, windows.ERROR_PIPE_BUSY) && !errors.Is(e, windows.ERROR_FILE_NOT_FOUND)) || time.Now().After(until) {
			return out, e
		}
		select {
		case <-ctx.Done():
			return out, ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
	defer windows.CloseHandle(h)
	// Verify the service's SYSTEM ownership before sending the first message.
	// An unprivileged process cannot create a pipe with this owner.
	sd, e := windows.GetSecurityInfo(h, windows.SE_KERNEL_OBJECT, windows.OWNER_SECURITY_INFORMATION)
	if e != nil {
		return out, e
	}
	owner, _, e := sd.Owner()
	if e != nil || !owner.IsWellKnown(windows.WinLocalSystemSid) {
		return out, os.ErrPermission
	}
	if e = pipeSend(ctx, h, query); e != nil {
		return out, e
	}
	if e = pipeRead(ctx, h, 4<<20, &out); e != nil {
		return out, e
	}
	if e = pipeBytes(ctx, h, []byte{1}, true); e != nil {
		return out, e
	}
	if out.Error != "" {
		return out, errors.New(out.Error)
	}
	return out, nil
}
func queryDocuments(ctx context.Context, folder, query string, local bool) (searchReply, error) {
	var out searchReply
	host := "."
	var e error
	if !local {
		host, e = shareHost(folder)
		if e != nil {
			return out, e
		}
	}
	// A user may first establish this normal authenticated SMB session in Explorer.
	ctx, cancel := context.WithTimeout(ctx, 65*time.Second)
	defer cancel()
	out, e = queryPipe(ctx, host, query)
	if e == nil || out.Error != "" || ctx.Err() != nil {
		return out, e
	}
	if local {
		return out, fmt.Errorf("검색 서버를 확인하세요: %w", e)
	}
	// Some SMB servers or site policies disallow named pipes. Traverse the same
	// read-only share as the signed-in user; every match still requires file read access.
	if _, err := os.Stat(folder); err != nil {
		return out, fmt.Errorf("Windows 계정으로 검색 공유를 먼저 연결하세요: %w", err)
	}
	out = searchReply{Mode: "SMB 공유 검색"}
	out.SearchResults, e = library.SearchWithReader(ctx, folder, query, readDocument)
	return out, e
}
