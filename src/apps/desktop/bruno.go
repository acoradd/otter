package main

import (
	"archive/zip"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/importexport/bruno"
)

// CodeBundleTooLarge is a collection folder or zip too large to read.
const CodeBundleTooLarge apperr.Code = "IMPORT_TOO_LARGE"

// Limits of a Bruno folder or zip read in memory.
const (
	maxBundleFiles = 100_000
	maxBundleBytes = 1 << 30
)

// readBruno reads a Bruno collection given as its folder, a .zip of it or
// its opencollection.yml. ok is false for any other path.
func readBruno(path string) (bruno.Files, bool, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, false, apperr.Wrap(CodeFileUnreadable, err).With("path", path)
	}
	switch {
	case info.IsDir():
		files, err := readFolder(path)
		return files, true, err
	case filepath.Base(path) == bruno.RootFile:
		files, err := readFolder(filepath.Dir(path))
		return files, true, err
	case strings.EqualFold(filepath.Ext(path), ".zip"):
		files, err := readZip(path)
		return files, true, err
	}
	return nil, false, nil
}

// bundle counts what is read, against the limits.
type bundle struct {
	files bruno.Files
	bytes int64
}

func (b *bundle) add(name string, r io.Reader) error {
	if len(b.files) >= maxBundleFiles {
		return apperr.New(CodeBundleTooLarge)
	}
	data, err := io.ReadAll(io.LimitReader(r, maxBundleBytes-b.bytes+1))
	if err != nil {
		return err
	}
	b.bytes += int64(len(data))
	if b.bytes > maxBundleBytes {
		return apperr.New(CodeBundleTooLarge)
	}
	b.files[name] = data
	return nil
}

// wanted keeps the files a collection is made of (and those telling an
// older .bru collection).
func wanted(name string) bool {
	base := filepath.Base(name)
	return strings.HasSuffix(base, ".yml") || base == "bruno.json" || strings.HasSuffix(base, ".bru")
}

func readFolder(dir string) (bruno.Files, error) {
	b := &bundle{files: bruno.Files{}}
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if p != dir && (d.Name() == "node_modules" || strings.HasPrefix(d.Name(), ".")) {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() || !wanted(p) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		f, err := os.Open(p)
		if err != nil {
			return err
		}
		defer f.Close()
		return b.add(filepath.ToSlash(rel), f)
	})
	var coded *apperr.Error
	if err != nil && !errors.As(err, &coded) {
		return nil, apperr.Wrap(CodeFileUnreadable, err).With("path", dir)
	}
	return b.files, err
}

func readZip(path string) (bruno.Files, error) {
	z, err := zip.OpenReader(path)
	if err != nil {
		return nil, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "zip")
	}
	defer z.Close()
	b := &bundle{files: bruno.Files{}}
	for _, f := range z.File {
		if f.FileInfo().IsDir() || !wanted(f.Name) || strings.Contains(f.Name, "node_modules/") {
			continue
		}
		r, err := f.Open()
		if err != nil {
			return nil, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "zip")
		}
		err = b.add(strings.TrimPrefix(filepath.ToSlash(f.Name), "/"), r)
		r.Close()
		if err != nil {
			return nil, err
		}
	}
	return b.files, nil
}

// parseBruno reads a collection found in a folder or a zip.
func parseBruno(files bruno.Files) (pending, []importexport.Warning, error) {
	root, ok := bruno.Root(files)
	if !ok {
		if bruno.IsBruLang(files) {
			return pending{}, nil, apperr.New(importexport.CodeInvalidFile).With("reason", "brunoBru")
		}
		return pending{}, nil, apperr.New(importexport.CodeUnknownFormat)
	}
	c, w, err := bruno.Parse(root)
	return pending{format: FormatBruno, collection: c}, w, err
}
