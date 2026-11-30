package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"unsafe"

	"chazeum.local/nas/vpn/library"
	"golang.org/x/sys/windows"
)

// A drive letter can be reassigned while the server is online. Publish the
// chosen folder through a mount point owned by the installed server instead.
func boundSharePath(root, folder, expected string) (string, string, error) {
	base, id, err := volumeLocation(folder)
	if err != nil || !strings.EqualFold(id, expected) {
		return "", "", errors.New("선택한 디스크가 바뀌었습니다. 연결된 디스크에서 공유 폴더를 다시 선택하세요.")
	}
	const prefix = "\\\\?\\volume"
	name, ok := strings.CutPrefix(strings.ToLower(id), prefix)
	name = strings.TrimSuffix(name, "\\")
	guid, err := windows.GUIDFromString(name)
	if !ok || err != nil || !strings.EqualFold(name, guid.String()) {
		return "", "", errors.New("Windows 볼륨 식별자를 확인할 수 없습니다.")
	}
	rel, err := filepath.Rel(base, folder)
	if err != nil || !filepath.IsLocal(rel) || strings.Contains(rel, ":") {
		return "", "", errors.New("선택한 디스크 안의 폴더를 고르세요.")
	}
	mount := filepath.Join(root, "mounted", name)
	return mount, filepath.Join(mount, rel), nil
}

func mountBoundShare(root string, f library.Feature) error {
	mount, share, err := boundSharePath(root, f.Folder, f.BoundVolume)
	if err != nil {
		return err
	}
	if !strings.EqualFold(share, f.BoundShare) {
		return errors.New("공유 위치가 변경되었습니다.")
	}
	parent := filepath.Dir(mount)
	for _, dir := range []string{parent, mount} {
		if e := os.Mkdir(dir, 0755); e != nil && !os.IsExist(e) {
			return e
		}
		attr, e := windows.GetFileAttributes(wide(dir))
		if e != nil {
			return e
		}
		if attr&windows.FILE_ATTRIBUTE_DIRECTORY == 0 || dir == parent && attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			return errors.New("서버의 볼륨 연결 폴더를 확인하세요.")
		}
		if dir == mount && attr&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0 {
			var mounted [64]uint16
			if e = windows.GetVolumeNameForVolumeMountPoint(wide(mount+"\\"), &mounted[0], uint32(len(mounted))); e != nil || !strings.EqualFold(windows.UTF16ToString(mounted[:]), f.BoundVolume) {
				return errors.New("공유 연결 지점에 다른 볼륨이 있습니다.")
			}
			return nil
		}
	}
	// SetVolumeMountPointW only accepts an empty directory.
	rc, _, e := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetVolumeMountPointW").Call(uintptr(unsafe.Pointer(wide(mount+"\\"))), uintptr(unsafe.Pointer(wide(f.BoundVolume))))
	if rc == 0 {
		return e
	}
	return nil
}
