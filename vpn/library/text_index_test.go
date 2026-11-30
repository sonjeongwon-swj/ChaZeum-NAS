package library

import (
	"bytes"
	"context"
	"testing"
)

func TestContentIndexPersistenceAndInvalidation(t *testing.T) {
	count := 0
	parse := func(_ context.Context, b []byte, ext string) (string, error) { count++; return ext + string(b), nil }
	idx := NewTextIndex("volume/account", nil)
	lookup := func(value, ext string) string {
		b := []byte(value)
		body, err := idx.Extract(context.Background(), bytes.NewReader(b), int64(len(b)), ext, parse)
		if err != nil {
			t.Fatal(err)
		}
		return body
	}
	if lookup("one", ".pdf") != ".pdfone" || lookup("one", ".pdf") != ".pdfone" || count != 1 {
		t.Fatal("content hit")
	}
	raw, err := idx.Encode()
	if err != nil {
		t.Fatal(err)
	}
	idx = NewTextIndex("volume/account", raw)
	lookup("one", ".pdf")
	if count != 1 || idx.Dirty() {
		t.Fatal("persisted hit")
	}
	if lookup("two", ".pdf") != ".pdftwo" || lookup("two", ".hwp") != ".hwptwo" || count != 3 {
		t.Fatal("same-length edit or format change")
	}
	idx = NewTextIndex("other/account", raw)
	lookup("one", ".pdf")
	if count != 4 {
		t.Fatal("scope change reused previous account index")
	}
}
