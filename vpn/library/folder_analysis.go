package library

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
)

type SizedFile struct {
	Name  string
	Bytes int64
}
type DuplicateGroup struct {
	Names []string
	Count int
	Bytes int64
}
type FolderUsage struct {
	Files, Skipped  int
	Bytes           int64
	Largest         []SizedFile
	Duplicates      []DuplicateGroup
	DuplicateGroups int
}

// Hash only nonempty files that share a length. This inventory never writes to the chosen folder.
func AnalyzeFolder(ctx context.Context, directory string) (FolderUsage, error) {
	var result FolderUsage
	root, err := openDir(directory)
	if err != nil {
		return result, err
	}
	defer root.Close()
	type file struct {
		name string
		info fs.FileInfo
	}
	bySize := make(map[int64][]file)
	err = fs.WalkDir(root.FS(), ".", func(name string, d fs.DirEntry, walkErr error) error {
		if err := ctx.Err(); err != nil {
			return err
		}
		if walkErr != nil {
			if name == "." {
				return walkErr
			}
			result.Skipped++
			if d != nil && d.IsDir() {
				return fs.SkipDir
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
		if d.IsDir() || !d.Type().IsRegular() {
			return nil
		}
		info, err := d.Info()
		if err != nil {
			result.Skipped++
			return nil
		}
		result.Files++
		result.Bytes += info.Size()
		big := SizedFile{name, info.Size()}
		at := sort.Search(len(result.Largest), func(i int) bool {
			v := result.Largest[i]
			return v.Bytes < big.Bytes || v.Bytes == big.Bytes && v.Name >= big.Name
		})
		if at < 10 {
			result.Largest = append(result.Largest, SizedFile{})
			copy(result.Largest[at+1:], result.Largest[at:])
			result.Largest[at] = big
			if len(result.Largest) > 10 {
				result.Largest = result.Largest[:10]
			}
		}
		if info.Size() > 0 {
			bySize[info.Size()] = append(bySize[info.Size()], file{name, info})
		}
		return nil
	})
	if err != nil {
		return result, err
	}
	for size, files := range bySize {
		if err := ctx.Err(); err != nil {
			return result, err
		}
		if len(files) < 2 {
			continue
		}
		groups := map[string][]string{}
		for _, entry := range files {
			f, e := root.Open(filepath.FromSlash(entry.name))
			if e != nil {
				result.Skipped++
				continue
			}
			before, e := f.Stat()
			if e != nil || !before.Mode().IsRegular() || !os.SameFile(before, entry.info) || before.Size() != size {
				f.Close()
				result.Skipped++
				continue
			}
			hash := sha256.New()
			n, e := io.Copy(hash, readContext{ctx, f})
			after, statErr := f.Stat()
			f.Close()
			if errors.Is(e, context.Canceled) {
				return result, e
			}
			if e != nil || statErr != nil || n != size || after.Size() != size || !after.ModTime().Equal(before.ModTime()) {
				result.Skipped++
				continue
			}
			key := hex.EncodeToString(hash.Sum(nil))
			groups[key] = append(groups[key], entry.name)
		}
		for _, names := range groups {
			if len(names) < 2 {
				continue
			}
			count := len(names)
			if count > 10 {
				names = names[:10]
			}
			result.DuplicateGroups++
			result.Duplicates = append(result.Duplicates, DuplicateGroup{names, count, size})
		}
	}
	sort.Slice(result.Duplicates, func(i, j int) bool {
		a, b := result.Duplicates[i], result.Duplicates[j]
		if a.Bytes != b.Bytes {
			return a.Bytes > b.Bytes
		}
		return a.Names[0] < b.Names[0]
	})
	if len(result.Duplicates) > 10 {
		result.Duplicates = result.Duplicates[:10]
	}
	return result, nil
}
