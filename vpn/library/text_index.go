package library

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
)

// One authenticated server request at a time owns an index. Entries hold no filenames.
const indexBudget = 8 << 20
const indexEntryBudget = 256 << 10
const indexEntries = 4096

type textEntry struct {
	Key  string `json:"key"`
	Text string `json:"text"`
}

type TextIndex struct {
	scope   string
	entries []textEntry
	lookup  map[string]string
	size    int
	dirty   bool
}

func NewTextIndex(scope string, data []byte) *TextIndex {
	idx := &TextIndex{scope: scope, lookup: make(map[string]string)}
	var disk struct {
		Scope   string
		Entries []textEntry
	}
	if len(data) > 32<<20 || json.Unmarshal(data, &disk) != nil || disk.Scope != scope {
		return idx
	}
	for _, entry := range disk.Entries {
		if _, present := idx.lookup[entry.Key]; !present && len(entry.Key) < 80 {
			idx.add(entry.Key, entry.Text)
		}
	}
	idx.dirty = false
	return idx
}
func (idx *TextIndex) add(key, text string) {
	if len(text) > indexEntryBudget {
		return
	}
	for len(idx.entries) >= indexEntries || idx.size+len(text) > indexBudget {
		old := idx.entries[0]
		delete(idx.lookup, old.Key)
		idx.size -= len(old.Text)
		idx.entries[0] = textEntry{}
		idx.entries = idx.entries[1:]
	}
	idx.entries = append(idx.entries, textEntry{key, text})
	idx.lookup[key] = text
	idx.size += len(text)
	idx.dirty = true
}

// The caller has already opened this document as the requesting Windows user.
// A cache hit still requires reading exactly its current contents and format.
func (idx *TextIndex) Extract(ctx context.Context, source io.ReaderAt, size int64, ext string, parse func(context.Context, []byte, string) (string, error)) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if size < 0 || size > MaxDocumentBytes {
		return "", errLarge
	}
	data, err := io.ReadAll(readContext{ctx, io.NewSectionReader(source, 0, size)})
	if err != nil {
		return "", err
	}
	if int64(len(data)) != size {
		return "", io.ErrUnexpectedEOF
	}
	sum := sha256.Sum256(data)
	key := ext + ":" + hex.EncodeToString(sum[:])
	if text, ok := idx.lookup[key]; ok {
		return text, nil
	}
	text, err := parse(ctx, data, ext)
	if err == nil && ctx.Err() == nil {
		idx.add(key, text)
	}
	return text, err
}
func (idx *TextIndex) Dirty() bool { return idx.dirty }
func (idx *TextIndex) Saved()      { idx.dirty = false }
func (idx *TextIndex) Encode() ([]byte, error) {
	if idx.scope == "" {
		return nil, errors.New("검색 범위를 확인할 수 없습니다.")
	}
	var data bytes.Buffer
	enc := json.NewEncoder(&data)
	enc.SetEscapeHTML(false)
	err := enc.Encode(struct {
		Scope   string
		Entries []textEntry
	}{idx.scope, idx.entries})
	return data.Bytes(), err
}
