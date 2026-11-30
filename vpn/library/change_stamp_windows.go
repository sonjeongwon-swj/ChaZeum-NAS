package library

import (
	"fmt"
	"os"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
)

// NTFS and ReFS track the last change separately from the user-settable write time.
func fileChangeStamp(file *os.File, _ os.FileInfo) string {
	handle := windows.Handle(file.Fd())
	var id windows.ByHandleFileInformation
	if windows.GetFileInformationByHandle(handle, &id) != nil || id.FileIndexLow == 0 && id.FileIndexHigh == 0 {
		return ""
	}
	var name [32]uint16
	if windows.GetVolumeInformationByHandle(handle, nil, 0, nil, nil, nil, &name[0], uint32(len(name))) != nil {
		return ""
	}
	fs := windows.UTF16ToString(name[:])
	if !strings.EqualFold(fs, "NTFS") && !strings.EqualFold(fs, "ReFS") {
		return ""
	}
	// FILE_BASIC_INFO has four LARGE_INTEGER timestamps followed by the attributes.
	var basic struct {
		Creation, Access, Write, Change int64
		Attributes                      uint32
		Padding                         uint32
	}
	err := windows.GetFileInformationByHandleEx(handle, windows.FileBasicInfo, (*byte)(unsafe.Pointer(&basic)), uint32(unsafe.Sizeof(basic)))
	if err != nil || basic.Change == 0 {
		return ""
	}
	return fmt.Sprintf("%x:%x:%x:%x", id.VolumeSerialNumber, id.FileIndexHigh, id.FileIndexLow, basic.Change)
}
