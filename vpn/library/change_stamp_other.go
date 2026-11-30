//go:build !windows && !linux

package library

import "os"

// Without a trusted change counter, read the file to determine its digest.
func fileChangeStamp(_ *os.File, _ os.FileInfo) string { return "" }
