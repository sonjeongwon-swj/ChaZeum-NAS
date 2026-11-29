package library

import (
	"archive/zip"
	"bytes"
	"compress/flate"
	"context"
	"crypto/sha256"
	"encoding/binary"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"
)

func TestDiskAlarms(t *testing.T) {
	temp, wear, bad := 61, 91, uint64(2)
	detail, alarm := DescribeDisks([]DiskReading{{Volume: "A", Total: 100, Free: 10, State: 1, Temperature: &temp, Wear: &wear, Errors: &bad}, {Volume: "B", Total: 100, Free: 80}})
	for _, expected := range []string{"공간 부족", "고온", "마모 경고", "디스크 오류", "Windows 디스크 상태 경고"} {
		if !strings.Contains(alarm, expected) {
			t.Fatal(alarm)
		}
	}
	if !strings.Contains(detail, "장치 센서 미제공") || strings.Contains(alarm, "B") {
		t.Fatal(detail, alarm)
	}
	_, alarm = DescribeDisks([]DiskReading{{Volume: "A", Total: 100, Free: 11}})
	if alarm != "" {
		t.Fatal(alarm)
	}
	_, alarm = DescribeDisks([]DiskReading{{Volume: "B", Problem: "unavailable"}})
	if !strings.Contains(alarm, "확인 실패") {
		t.Fatal(alarm)
	}
}
func TestRestoreSample(t *testing.T) {
	s := Store{t.TempDir()}
	source, repo, scratch := t.TempDir(), t.TempDir(), t.TempDir()
	stamp := time.Now()
	put(t, source, "a.txt", "one", stamp)
	put(t, source, "b.txt", "two", stamp)
	put(t, scratch, "keep", "existing", stamp)
	_, e := Backup(source, repo)
	must(t, e)
	put(t, source, "a.txt", "later", stamp.Add(time.Hour))
	for _, name := range []string{"a.txt", "b.txt"} {
		msg, e := s.VerifySample(context.Background(), repo, scratch)
		must(t, e)
		if !strings.Contains(msg, name) {
			t.Fatal(msg)
		}
	}
	sum := fmt.Sprintf("%x", sha256.Sum256([]byte("one")))
	must(t, os.WriteFile(filepath.Join(repo, "objects", sum[:2], sum), []byte("bad"), 0600))
	if _, e = s.VerifySample(context.Background(), repo, scratch); e == nil {
		t.Fatal("corrupt sample accepted")
	}
	left, e := os.ReadDir(scratch)
	must(t, e)
	if len(left) != 1 || left[0].Name() != "keep" {
		t.Fatal(left)
	}
	content(t, filepath.Join(scratch, "keep"), "existing")
	if _, e = s.VerifySample(context.Background(), repo, repo); e == nil {
		t.Fatal("overlap")
	}
}
func officeFixture(t *testing.T, where, part, xml string) {
	f, e := os.Create(where)
	must(t, e)
	z := zip.NewWriter(f)
	w, e := z.Create(part)
	must(t, e)
	_, e = w.Write([]byte(xml))
	must(t, e)
	must(t, z.Close())
	must(t, f.Close())
}
func pdfFixture(term string) []byte {
	var b bytes.Buffer
	b.WriteString("%PDF-1.4\n")
	text := "BT /F1 12 Tf 20 40 Td (" + term + ") Tj ET"
	objects := []string{"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Count 1 /Kids [3 0 R] >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 200] /Resources << /Font << /F1 4 0 R >> >> /Contents 5 0 R >>", "<< /Type /Font /Subtype /Type1 /BaseFont /Helvetica >>", fmt.Sprintf("<< /Length %d >>\nstream\n%s\nendstream", len(text), text)}
	offsets := []int{0}
	for i, obj := range objects {
		offsets = append(offsets, b.Len())
		fmt.Fprintf(&b, "%d 0 obj\n%s\nendobj\n", i+1, obj)
	}
	x := b.Len()
	fmt.Fprintf(&b, "xref\n0 6\n0000000000 65535 f \n")
	for _, off := range offsets[1:] {
		fmt.Fprintf(&b, "%010d 00000 n \n", off)
	}
	fmt.Fprintf(&b, "trailer\n<< /Root 1 0 R /Size 6 >>\nstartxref\n%d\n%%%%EOF\n", x)
	return b.Bytes()
}

// A minimal compound HWP 5 document containing a compressed BodyText/Section0.
func hwpFixture(t *testing.T, term string) []byte {
	const free = uint32(0xffffffff)
	const end = uint32(0xfffffffe)
	b := make([]byte, 19*512)
	le := binary.LittleEndian
	copy(b, []byte{0xd0, 0xcf, 0x11, 0xe0, 0xa1, 0xb1, 0x1a, 0xe1})
	le.PutUint16(b[24:], 0x3e)
	le.PutUint16(b[26:], 3)
	le.PutUint16(b[28:], 0xfffe)
	le.PutUint16(b[30:], 9)
	le.PutUint16(b[32:], 6)
	le.PutUint32(b[44:], 1)
	le.PutUint32(b[48:], 1)
	le.PutUint32(b[56:], 4096)
	le.PutUint32(b[60:], end)
	le.PutUint32(b[68:], end)
	for i := 0; i < 109; i++ {
		le.PutUint32(b[76+i*4:], free)
	}
	le.PutUint32(b[76:], 0)
	fat := b[512:1024]
	for i := 0; i < 128; i++ {
		le.PutUint32(fat[4*i:], free)
	}
	le.PutUint32(fat, 0xfffffffd)
	le.PutUint32(fat[4:], end)
	for i := 2; i < 18; i++ {
		next := uint32(i + 1)
		if i == 9 || i == 17 {
			next = end
		}
		le.PutUint32(fat[4*i:], next)
	}
	node := func(i int, name string, kind byte, right, child, start, size uint32) {
		p := b[1024+i*128:]
		u := utf16.Encode([]rune(name))
		for j, x := range u {
			le.PutUint16(p[j*2:], x)
		}
		le.PutUint16(p[64:], uint16(len(u)*2+2))
		p[66] = kind
		p[67] = 1
		le.PutUint32(p[68:], free)
		le.PutUint32(p[72:], right)
		le.PutUint32(p[76:], child)
		le.PutUint32(p[116:], start)
		le.PutUint32(p[120:], size)
	}
	node(0, "Root Entry", 5, free, 1, end, 0)
	node(1, "BodyText", 1, 2, 3, 0, 0)
	node(2, "FileHeader", 2, free, free, 2, 4096)
	node(3, "Section0", 2, free, free, 10, 4096)
	header := b[1536:]
	copy(header, "HWP Document File")
	header[35] = 5
	le.PutUint32(header[36:], 1)
	chars := utf16.Encode([]rune(term))
	var raw bytes.Buffer
	must(t, binary.Write(&raw, le, uint32(67|(len(chars)*2)<<20)))
	must(t, binary.Write(&raw, le, chars))
	var comp bytes.Buffer
	enc, e := flate.NewWriter(&comp, flate.BestSpeed)
	must(t, e)
	_, e = enc.Write(raw.Bytes())
	must(t, e)
	must(t, enc.Close())
	copy(b[11*512:], comp.Bytes())
	return b
}
func makeSearchDocuments(t *testing.T, folder string) {
	const needle = "문서찾기"
	officeFixture(t, filepath.Join(folder, "agenda.hwpx"), "Contents/section0.xml", "<sec><p><t>문서</t><t>찾기</t></p></sec>")
	officeFixture(t, filepath.Join(folder, "meeting.docx"), "word/document.xml", "<document><p><r><t>문서</t></r><r><t>찾기</t></r></p></document>")
	must(t, os.WriteFile(filepath.Join(folder, "archive.hwp"), hwpFixture(t, needle), 0600))
	must(t, os.WriteFile(filepath.Join(folder, "m.pdf"), pdfFixture("fulltextproof"), 0600))
	must(t, os.WriteFile(filepath.Join(folder, "broken.pdf"), []byte("unreadable"), 0600))
}
func TestExportWindowsSearchDocuments(t *testing.T) {
	out := os.Getenv("CZ_WINDOWS_SEARCH_FIXTURES")
	if out == "" {
		t.Skip("only used by the Windows QA artifact build")
	}
	must(t, os.MkdirAll(out, 0700))
	makeSearchDocuments(t, out)
}
func TestDocumentFormats(t *testing.T) {
	folder := t.TempDir()
	makeSearchDocuments(t, folder)
	const needle = "문서찾기"
	res, e := SearchDocuments(context.Background(), folder, needle)
	must(t, e)
	if !slices.Equal(res.Files, []string{"agenda.hwpx", "archive.hwp", "meeting.docx"}) {
		t.Fatalf("actual Korean hits: %#v", res)
	}
	res, e = SearchDocuments(context.Background(), folder, "FULLTEXTPROOF")
	must(t, e)
	if !slices.Equal(res.Files, []string{"m.pdf"}) || res.Skipped < 1 {
		t.Fatal(res)
	}
	if _, e = SearchDocuments(context.Background(), folder, " "); e == nil {
		t.Fatal("empty query")
	}
}
