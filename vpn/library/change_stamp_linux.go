package library

import (
	"fmt"
	"os"
	"syscall"
)

func fileChangeStamp(_ *os.File, info os.FileInfo) string {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok || st.Ino == 0 {
		return ""
	}
	return fmt.Sprintf("%x:%x:%x:%x", st.Dev, st.Ino, st.Ctim.Sec, st.Ctim.Nsec)
}
