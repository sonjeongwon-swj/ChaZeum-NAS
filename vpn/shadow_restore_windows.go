package main

import (
	"crypto/rand"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"syscall"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

var shadowDevice = regexp.MustCompile(`(?i)^\\\\\?\\GLOBALROOT\\Device\\HarddiskVolumeShadowCopy[0-9]+$`)
var copyShadowFile = windows.NewLazySystemDLL("kernel32.dll").NewProc("CopyFileW")

type restoreResult struct {
	Path    string `json:"path"`
	Files   int64  `json:"files"`
	Bytes   int64  `json:"bytes"`
	Skipped int64  `json:"skipped"`
}

func localDrivePath(path string) bool {
	volume := filepath.VolumeName(path)
	return filepath.IsAbs(path) && len(volume) == 2 && volume[1] == ':' && strings.IndexByte(path, 0) < 0 && !strings.Contains(path[2:], ":")
}

func allowedRelative(path string) bool {
	return path == "." || (filepath.IsLocal(path) && strings.IndexByte(path, 0) < 0 && !strings.Contains(path, ":") && filepath.Clean(path) == path)
}

// Hold each directory without FILE_SHARE_DELETE for the duration of publication.
func holdDestination(path string) (func(), error) {
	if !localDrivePath(path) || filepath.Clean(path) != path {
		return nil, errors.New("복원 사본을 둘 로컬 폴더를 선택하세요.")
	}
	root := filepath.VolumeName(path) + `\`
	if windows.GetDriveType(wide(root)) != windows.DRIVE_FIXED {
		return nil, errors.New("복원 사본은 로컬 고정 디스크에 저장하세요.")
	}
	var handles []windows.Handle
	release := func() {
		for i := len(handles) - 1; i >= 0; i-- {
			windows.CloseHandle(handles[i])
		}
	}
	current := root
	for _, component := range append([]string{""}, strings.FieldsFunc(path[len(root):], func(r rune) bool { return r == '\\' })...) {
		if component != "" {
			current = filepath.Join(current, component)
		}
		h, err := windows.CreateFile(wide(current), windows.FILE_READ_ATTRIBUTES, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_OPEN_REPARSE_POINT|windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			release()
			return nil, err
		}
		handles = append(handles, h)
		var info windows.ByHandleFileInformation
		if err = windows.GetFileInformationByHandle(h, &info); err != nil {
			release()
			return nil, err
		}
		if info.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 || info.FileAttributes&windows.FILE_ATTRIBUTE_DIRECTORY == 0 {
			release()
			return nil, errors.New("복원 위치에는 연결 지점 또는 바로 가기를 사용할 수 없습니다.")
		}
	}
	return release, nil
}

func fileDigest(path string) ([sha256.Size]byte, int64, error) {
	var result [sha256.Size]byte
	f, err := os.Open(path)
	if err != nil {
		return result, 0, err
	}
	defer f.Close()
	hash := sha256.New()
	n, err := io.Copy(hash, f)
	copy(result[:], hash.Sum(nil))
	return result, n, err
}

func copyDACL(from, to string) error {
	sd, err := windows.GetNamedSecurityInfo(from, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		return err
	}
	acl, _, err := sd.DACL()
	if err != nil {
		return err
	}
	return windows.SetNamedSecurityInfo(to, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, acl, nil)
}

func longFileName(p string) string {
	if localDrivePath(p) {
		return `\\?\` + p
	}
	return p
}

func rootMetadata(s string) bool {
	switch strings.ToLower(s) {
	case "system volume information", "$recycle.bin", "pagefile.sys", "swapfile.sys", "hiberfil.sys", "dumpstack.log.tmp":
		return true
	}
	return false
}

func (result *restoreResult) copyTree(from, to string, volumeRoot bool) error {
	info, err := os.Lstat(from)
	if err != nil {
		return err
	}
	raw, ok := info.Sys().(*syscall.Win32FileAttributeData)
	if !ok {
		return errors.New("Windows 파일 속성을 확인할 수 없습니다.")
	}
	if raw.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
		result.Skipped++
		return nil
	}
	if info.IsDir() {
		if err = os.Mkdir(to, 0700); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, entry := range entries {
			if volumeRoot && rootMetadata(entry.Name()) {
				result.Skipped++
				continue
			}
			if err = result.copyTree(filepath.Join(from, entry.Name()), filepath.Join(to, entry.Name()), false); err != nil {
				return fmt.Errorf("%s: %w", entry.Name(), err)
			}
		}
		if err = os.Chtimes(to, info.ModTime(), info.ModTime()); err != nil {
			return err
		}
	} else {
		if !info.Mode().IsRegular() {
			return fmt.Errorf("지원하지 않는 파일입니다: %s", info.Name())
		}
		ok, _, e := copyShadowFile.Call(uintptr(unsafe.Pointer(wide(from))), uintptr(unsafe.Pointer(wide(longFileName(to)))), 1)
		if ok == 0 {
			return e
		}
		before, n, err := fileDigest(from)
		if err != nil {
			return err
		}
		after, written, err := fileDigest(to)
		if err != nil {
			return err
		}
		if n != info.Size() || written != n || before != after {
			return fmt.Errorf("복원 파일 검증에 실패했습니다: %s", info.Name())
		}
		result.Files++
		result.Bytes += n
	}
	return copyDACL(from, longFileName(to))
}

func restoreShadow(drive, device, relative, destination string) (restoreResult, error) {
	var result restoreResult
	if !shadowDevice.MatchString(device) || len(drive) != 2 || drive[1] != ':' || !allowedRelative(relative) {
		return result, errors.New("복원할 스냅샷과 그 안의 상대 경로를 확인하세요.")
	}
	release, err := holdDestination(destination)
	if err != nil {
		return result, err
	}
	defer release()
	source := device + `\`
	if relative != "." {
		for _, part := range strings.Split(relative, `\`) {
			source = filepath.Join(source, part)
			attr, err := windows.GetFileAttributes(wide(source))
			if err != nil {
				return result, err
			}
			if attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
				return result, errors.New("스냅샷 밖을 가리킬 수 있는 연결 지점은 복원할 수 없습니다.")
			}
		}
	}
	live := filepath.Join(drive+`\`, relative)
	if rel, err := filepath.Rel(live, destination); err == nil && (rel == "." || filepath.IsLocal(rel)) {
		return result, errors.New("복원할 원본 경로 밖에 있는 다른 폴더를 선택하세요.")
	}
	var id [12]byte
	if _, err = rand.Read(id[:]); err != nil {
		return result, err
	}
	name := fmt.Sprintf("차즘-복원-%s-%x", time.Now().Format("20060102-150405"), id)
	stage := filepath.Join(destination, name+".partial")
	final := filepath.Join(destination, name)
	sd, err := windows.SecurityDescriptorFromString("D:P(A;OICI;FA;;;SY)(A;OICI;FA;;;BA)")
	if err != nil {
		return result, err
	}
	sa := windows.SecurityAttributes{Length: uint32(unsafe.Sizeof(windows.SecurityAttributes{})), SecurityDescriptor: sd}
	if err = windows.CreateDirectory(wide(longFileName(stage)), &sa); err != nil {
		return result, err
	}
	payload := "내용"
	info, err := os.Stat(source)
	if err == nil && !info.IsDir() {
		payload = filepath.Base(relative)
	}
	if err == nil {
		err = result.copyTree(source, filepath.Join(stage, payload), relative == ".")
	}
	if err != nil {
		return result, fmt.Errorf("복원이 중단되었습니다. 미완료 사본 %s: %w", stage, err)
	}
	if err = windows.MoveFileEx(wide(longFileName(stage)), wide(longFileName(final)), windows.MOVEFILE_WRITE_THROUGH); err != nil {
		return result, fmt.Errorf("검증된 사본의 게시 실패 (%s): %w", stage, err)
	}
	result.Path = filepath.Join(final, payload)
	return result, nil
}
