package main

import (
	"context"
	"io"
	"os"
	"path/filepath"

	"chazeum.local/nas/vpn/library"
)

// Index I/O takes place on the service thread. The impersonated worker handles only
// bytes read under the client's own ACL and a bounded, request-exclusive memory index.
func loadDocumentIndex(vault, scope string) *library.TextIndex {
	var clear []byte
	f, err := os.Open(filepath.Join(vault, "document-index.dpapi"))
	if err == nil {
		sealed, readErr := io.ReadAll(io.LimitReader(f, 32<<20+1))
		f.Close()
		if readErr == nil && len(sealed) <= 32<<20 {
			clear, _ = crypt(sealed, false)
		}
	}
	return library.NewTextIndex(scope, clear)
}

func saveDocumentIndex(vault string, index *library.TextIndex) error {
	if !index.Dirty() {
		return nil
	}
	data, err := index.Encode()
	if err != nil {
		return err
	}
	sealed, err := crypt(data, true)
	if err != nil {
		return err
	}
	if err = atomicFile(filepath.Join(vault, "document-index.dpapi"), sealed); err == nil {
		index.Saved()
	}
	return err
}

func indexedReader(index *library.TextIndex) func(context.Context, io.ReaderAt, int64, string) (string, error) {
	return func(ctx context.Context, source io.ReaderAt, size int64, ext string) (string, error) {
		return index.Extract(ctx, source, size, ext, parseDocumentData)
	}
}
