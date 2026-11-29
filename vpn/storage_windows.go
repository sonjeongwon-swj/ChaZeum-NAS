package main

import (
	"encoding/json"
	"errors"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"time"
	"unsafe"
)

var role = "Client"

func server() bool          { return role == "Server" }
func wide(s string) *uint16 { return windows.StringToUTF16Ptr(s) }
func rootDir() (string, error) {
	p, e := windows.KnownFolderPath(windows.FOLDERID_ProgramFiles, 0)
	if e != nil {
		return "", e
	}
	return filepath.Join(p, "ChaZeumNAS6-Preview", role), nil
}
func regKey() string { return `SOFTWARE\ChazeumNAS\SixTransport\` + role }
func regSet(n, v string) error {
	k, _, e := registry.CreateKey(registry.LOCAL_MACHINE, regKey(), registry.SET_VALUE|registry.WOW64_64KEY)
	if e != nil {
		return e
	}
	defer k.Close()
	return k.SetStringValue(n, v)
}
func regRead(n string) (string, error) {
	k, e := registry.OpenKey(registry.LOCAL_MACHINE, regKey(), registry.QUERY_VALUE|registry.WOW64_64KEY)
	if e != nil {
		return "", e
	}
	defer k.Close()
	v, _, e := k.GetStringValue(n)
	return v, e
}
func secretDir(root string) (string, error) {
	path := filepath.Join(root, "vault")
	sd, e := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if e != nil {
		return "", e
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	e = windows.CreateDirectory(wide(path), &sa)
	if e != nil && !errors.Is(e, windows.ERROR_ALREADY_EXISTS) {
		return "", e
	}
	attr, e := windows.GetFileAttributes(wide(path))
	if e != nil {
		return "", e
	}
	if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
		return "", errors.New("보호된 설정 폴더를 확인할 수 없습니다.")
	}
	return path, nil
}
func crypt(b []byte, encode bool) ([]byte, error) {
	if len(b) == 0 {
		return nil, errors.New("빈 설정 파일입니다.")
	}
	in := windows.DataBlob{Size: uint32(len(b)), Data: &b[0]}
	var out windows.DataBlob
	var e error
	if encode {
		e = windows.CryptProtectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_LOCAL_MACHINE|windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	} else {
		e = windows.CryptUnprotectData(&in, nil, nil, 0, nil, windows.CRYPTPROTECT_UI_FORBIDDEN, &out)
	}
	if e != nil {
		return nil, e
	}
	defer windows.LocalFree(windows.Handle(unsafe.Pointer(out.Data)))
	s := unsafe.Slice(out.Data, out.Size)
	v := append([]byte(nil), s...)
	clear(s)
	return v, nil
}
func atomicFile(path string, b []byte) error {
	f, e := os.CreateTemp(filepath.Dir(path), ".cz6-")
	if e != nil {
		return e
	}
	tmp := f.Name()
	defer os.Remove(tmp)
	_, e = f.Write(b)
	if e == nil {
		e = f.Sync()
	}
	closeErr := f.Close()
	if e != nil {
		return e
	}
	if closeErr != nil {
		return closeErr
	}
	return windows.MoveFileEx(wide(tmp), wide(path), windows.MOVEFILE_REPLACE_EXISTING|windows.MOVEFILE_WRITE_THROUGH)
}
func loadConfig(root string) (Config, error) {
	var c Config
	b, e := os.ReadFile(filepath.Join(root, "vault", "config.dpapi"))
	if e != nil {
		return c, e
	}
	plain, e := crypt(b, false)
	if e != nil {
		return c, e
	}
	defer clear(plain)
	e = json.Unmarshal(plain, &c)
	if e == nil && !validKey(pub(c.Secret)) {
		e = errors.New("저장된 기기 키를 확인할 수 없습니다.")
	}
	return c, e
}
func saveConfig(root string, c Config) error {
	path, e := secretDir(root)
	if e != nil {
		return e
	}
	b, e := json.Marshal(c)
	if e != nil {
		return e
	}
	defer clear(b)
	enc, e := crypt(b, true)
	if e != nil {
		return e
	}
	return atomicFile(filepath.Join(path, "config.dpapi"), enc)
}

// Windows qualifies local SMB accounts with the computer's short name.
// Its physical DNS label can be longer or entirely different.
func localAccountDomain() (string, error) {
	var buf [windows.MAX_COMPUTERNAME_LENGTH + 1]uint16
	size := uint32(len(buf))
	if err := windows.GetComputerNameEx(windows.ComputerNamePhysicalNetBIOS, &buf[0], &size); err != nil {
		return "", err
	}
	return windows.UTF16ToString(buf[:size]), nil
}

// Serialize admin edits across processes with an exclusive handle inside the protected vault.
func withConfig(root string, edit func(*Config) error) error {
	p, e := secretDir(root)
	if e != nil {
		return e
	}
	deadline := time.Now().Add(5 * time.Second)
	var h windows.Handle
	for {
		h, e = windows.CreateFile(wide(filepath.Join(p, "edit.lock")), windows.GENERIC_WRITE, 0, nil, windows.OPEN_ALWAYS, windows.FILE_ATTRIBUTE_NORMAL, 0)
		if e == nil {
			break
		}
		if !errors.Is(e, windows.ERROR_SHARING_VIOLATION) || time.Now().After(deadline) {
			return e
		}
		time.Sleep(70 * time.Millisecond)
	}
	defer windows.CloseHandle(h)
	c, e := loadConfig(root)
	newConfig := os.IsNotExist(e)
	if e != nil {
		if !newConfig {
			return e
		}
		c, e = initialConfig(server(), localAccountDomain)
		if e != nil {
			return e
		}
	}
	if edit != nil {
		if e = edit(&c); e != nil {
			return e
		}
	}
	if newConfig || edit != nil {
		if e = saveConfig(root, c); e != nil {
			return e
		}
	}
	own := pub(c.Secret)
	if e = regSet("Request", "CZ6R."+own); e != nil {
		return e
	}
	if server() {
		return regSet("Binding", binding(own, true, c.PC))
	}
	if c.Registration != nil {
		g := c.Registration
		return regSet("Binding", binding(g.Server, false, g.PC))
	}
	return regSet("Binding", "")
}
