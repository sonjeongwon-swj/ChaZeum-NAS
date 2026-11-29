package library

import (
	"archive/zip"
	"bufio"
	"bytes"
	"compress/flate"
	"context"
	"encoding/binary"
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/ledongthuc/pdf"
	"github.com/richardlehane/mscfb"
)

const MaxDocumentBytes = 32 << 20
const maxText = 8 << 20

var errLarge = errors.New("본문 추출 범위를 초과한 문서입니다.")

type SearchResults struct {
	Files   []string `json:"files"`
	Skipped int      `json:"skipped"`
	Partial bool     `json:"partial"`
}

func SearchDocuments(ctx context.Context, folder, query string) (SearchResults, error) {
	return SearchWithReader(ctx, folder, query, DocumentText)
}

// Callers may run complex document formats in a time- and memory-limited reader.
func SearchWithReader(ctx context.Context, folder, query string, extract func(context.Context, io.ReaderAt, int64, string) (string, error)) (SearchResults, error) {
	var result SearchResults
	query = strings.ToLower(strings.Join(strings.Fields(query), " "))
	if query == "" || utf8.RuneCountInString(query) > 150 {
		return result, errors.New("검색어는 1~150자로 입력하세요.")
	}
	root, err := openDir(folder)
	if err != nil {
		return result, err
	}
	defer root.Close()
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, walkErr error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if walkErr != nil {
			if name == "." {
				return walkErr
			}
			return nil
		}
		if name == "." {
			return nil
		}
		if !localName(name) || internalName(d.Name()) || d.Type()&os.ModeSymlink != 0 {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		ext := strings.ToLower(filepath.Ext(name))
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		switch ext {
		case ".txt", ".hwpx", ".hwp", ".docx", ".pdf":
		default:
			return nil
		}
		// Opening is mandatory even for a filename match. The service calls this walk
		// on the authenticated client's locked Windows thread.
		f, e := root.Open(filepath.FromSlash(name))
		if e != nil {
			return nil
		}
		defer f.Close()
		info, e := f.Stat()
		if e != nil || !info.Mode().IsRegular() {
			return nil
		}
		match := strings.Contains(strings.ToLower(name), query)
		if !match {
			if info.Size() > MaxDocumentBytes {
				result.Skipped++
				return nil
			}
			content, e := extract(ctx, f, info.Size(), ext)
			if e != nil {
				if ctx.Err() != nil {
					return ctx.Err()
				}
				result.Skipped++
				return nil
			}
			match = strings.Contains(strings.ToLower(strings.Join(strings.Fields(content), " ")), query)
		}
		if match {
			result.Files = append(result.Files, name)
			if len(result.Files) >= 100 {
				result.Partial = true
				return fs.SkipAll
			}
		}
		return nil
	})
	if errors.Is(err, context.DeadlineExceeded) {
		result.Partial = true
		err = nil
	}
	return result, err
}

func DocumentText(ctx context.Context, f io.ReaderAt, size int64, ext string) (text string, err error) {
	// Format errors in third-party readers may be reported as panics.
	defer func() {
		if recover() != nil {
			text = ""
			err = errors.New("문서 본문을 읽을 수 없습니다.")
		}
	}()
	if size < 0 || size > MaxDocumentBytes {
		return "", errLarge
	}
	in := io.NewSectionReader(f, 0, size)
	switch ext {
	case ".txt":
		b, e := bounded(readContext{ctx, in}, maxText)
		if e != nil {
			return "", e
		}
		if len(b) >= 2 && (b[0] == 0xff && b[1] == 0xfe || b[0] == 0xfe && b[1] == 0xff) {
			var order binary.ByteOrder = binary.LittleEndian
			if b[0] == 0xfe {
				order = binary.BigEndian
			}
			chars := make([]uint16, (len(b)-2)/2)
			for i := range chars {
				chars[i] = order.Uint16(b[2+2*i:])
			}
			return string(utf16.Decode(chars)), nil
		}
		return strings.TrimPrefix(string(b), "\ufeff"), nil
	case ".docx", ".hwpx":
		z, e := zip.NewReader(f, size)
		if e != nil {
			return "", e
		}
		var out strings.Builder
		budget := int64(maxText)
		found := false
		for _, part := range z.File {
			n := strings.ToLower(part.Name)
			if !(ext == ".docx" && n == "word/document.xml" || ext == ".hwpx" && strings.HasPrefix(n, "contents/section") && strings.HasSuffix(n, ".xml")) {
				continue
			}
			found = true
			if part.UncompressedSize64 > uint64(budget) {
				return "", errLarge
			}
			rr, e := part.Open()
			if e != nil {
				return "", e
			}
			data, e := bounded(readContext{ctx, rr}, budget)
			rr.Close()
			if e != nil {
				return "", e
			}
			budget -= int64(len(data))
			dec := xml.NewDecoder(bytes.NewReader(data))
			textDepth := 0
			for {
				if ctx.Err() != nil {
					return "", ctx.Err()
				}
				token, e := dec.Token()
				if e == io.EOF {
					break
				}
				if e != nil {
					return "", e
				}
				switch t := token.(type) {
				case xml.StartElement:
					if t.Name.Local == "t" {
						textDepth++
					}
					if t.Name.Local == "tab" || t.Name.Local == "br" {
						out.WriteByte(' ')
					}
				case xml.CharData:
					if textDepth > 0 {
						out.Write(t)
					}
				case xml.EndElement:
					if t.Name.Local == "t" {
						textDepth--
					}
					if t.Name.Local == "p" {
						out.WriteByte('\n')
					}
				}
			}
		}
		if !found {
			return "", errors.New("본문 부분을 찾지 못했습니다.")
		}
		return out.String(), nil
	case ".pdf":
		doc, e := pdf.NewReader(f, size)
		if e != nil {
			return "", e
		}
		var out strings.Builder
		n := doc.NumPage()
		if n > 1500 {
			return "", errLarge
		}
		for i := 1; i <= n; i++ {
			if ctx.Err() != nil {
				return "", ctx.Err()
			}
			s, e := doc.Page(i).GetPlainText(nil)
			if e != nil {
				return "", e
			}
			if out.Len()+len(s) > maxText {
				return "", errLarge
			}
			out.WriteString(s)
			out.WriteByte('\n')
		}
		if strings.TrimSpace(out.String()) == "" {
			return "", errors.New("검색 가능한 PDF 텍스트가 없습니다.")
		}
		return out.String(), nil
	case ".hwp":
		return hwpText(ctx, f)
	}
	return "", errors.New("지원하지 않는 문서입니다.")
}

func bounded(in io.Reader, max int64) ([]byte, error) {
	b, e := io.ReadAll(io.LimitReader(in, max+1))
	if e == nil && int64(len(b)) > max {
		return nil, errLarge
	}
	return b, e
}
func hwpText(ctx context.Context, input io.ReaderAt) (string, error) {
	compound, err := mscfb.New(input)
	if err != nil {
		return "", err
	}
	var header [40]byte
	valid := false
	for _, stream := range compound.File {
		if stream.Name == "FileHeader" && len(stream.Path) == 0 {
			if _, err = stream.ReadAt(header[:], 0); err != nil {
				return "", err
			}
			valid = bytes.HasPrefix(header[:32], []byte("HWP Document File")) && header[35] == 5
			break
		}
	}
	flags := binary.LittleEndian.Uint32(header[36:])
	if !valid || flags&6 != 0 {
		return "", errors.New("암호화·배포용 또는 지원하지 않는 한글 문서입니다.")
	}
	var out strings.Builder
	budget := int64(maxText)
	for _, stream := range compound.File {
		if len(stream.Path) != 1 || !strings.EqualFold(stream.Path[0], "BodyText") || !strings.HasPrefix(stream.Name, "Section") {
			continue
		}
		var reader io.Reader = io.NewSectionReader(stream, 0, stream.Size)
		var closer io.Closer
		if flags&1 != 0 {
			rr := flate.NewReader(reader)
			closer = rr
			reader = rr
		}
		data, e := bounded(readContext{ctx, reader}, budget)
		if closer != nil {
			closer.Close()
		}
		if e != nil {
			return "", e
		}
		budget -= int64(len(data))
		if e = paragraphs(data, &out); e != nil {
			return "", e
		}
	}
	if out.Len() == 0 {
		return "", errors.New("한글 본문을 찾지 못했습니다.")
	}
	return out.String(), nil
}
func paragraphs(data []byte, out *strings.Builder) error {
	r := bufio.NewReader(bytes.NewReader(data))
	for {
		var head uint32
		if err := binary.Read(r, binary.LittleEndian, &head); err != nil {
			if err == io.EOF {
				return nil
			}
			return err
		}
		size := head >> 20
		if size == 0xfff {
			if e := binary.Read(r, binary.LittleEndian, &size); e != nil {
				return e
			}
		}
		if size > maxText {
			return errLarge
		}
		if head&0x3ff != 67 {
			if _, e := io.CopyN(io.Discard, r, int64(size)); e != nil {
				return e
			}
			continue
		}
		if size%2 != 0 {
			return io.ErrUnexpectedEOF
		}
		b := make([]byte, size)
		if _, e := io.ReadFull(r, b); e != nil {
			return e
		}
		chars := make([]uint16, 0, len(b)/2)
		for i := 0; i < len(b); i += 2 {
			x := binary.LittleEndian.Uint16(b[i:])
			if x >= 32 {
				chars = append(chars, x)
				continue
			}
			chars = append(chars, ' ')
			if (x >= 1 && x <= 9) || (x >= 11 && x <= 12) || (x >= 14 && x <= 23) {
				i += 14
			}
		}
		out.WriteString(string(utf16.Decode(chars)))
		out.WriteByte('\n')
	}
}
