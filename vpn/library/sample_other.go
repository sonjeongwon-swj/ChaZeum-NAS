//go:build !windows

package library

import (
	"os"
	"path/filepath"
)

func sampleFile(directory, name string) (*os.File, error) {
	p := filepath.Join(directory, name)
	f, e := os.OpenFile(p, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0600)
	if e != nil {
		return nil, e
	}
	if e = os.Remove(p); e != nil {
		f.Close()
		return nil, e
	}
	return f, nil
}
