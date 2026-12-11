package syncdir

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/acoradd/otter/src/internal/store"
)

// tmpPrefix marks a file being written; scans skip it.
const tmpPrefix = ".otter-"

// Scan walks a synced folder. Hidden directories (.git) and files other
// than .yml are skipped. A file with the date and size of the base is not
// read: its hash is the base's.
func Scan(dir string, base map[string]store.SyncFile) (map[string]DiskFile, error) {
	out := map[string]DiskFile{}
	err := filepath.WalkDir(dir, func(p string, e fs.DirEntry, err error) error {
		if err != nil {
			if p == dir {
				return err
			}
			return nil // a file gone meanwhile
		}
		name := e.Name()
		if e.IsDir() {
			if p != dir && strings.HasPrefix(name, ".") {
				return filepath.SkipDir
			}
			return nil
		}
		if !e.Type().IsRegular() || strings.HasPrefix(name, ".") || !strings.HasSuffix(name, Ext) {
			return nil
		}
		rel, err := filepath.Rel(dir, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		info, err := e.Info()
		if err != nil {
			return nil
		}
		f := DiskFile{Path: rel, MTime: info.ModTime().UnixNano(), Size: info.Size()}
		if b, ok := base[rel]; ok && b.MTime == f.MTime && b.Size == f.Size {
			f.Hash = b.Hash
		} else {
			data, err := os.ReadFile(p)
			if err != nil {
				return nil
			}
			f.Data, f.Hash = data, Hash(data)
		}
		out[rel] = f
		return nil
	})
	return out, err
}

// WriteFile writes a file of a synced folder atomically (a temporary file
// in the same directory, then a rename) and returns what the base keeps.
func WriteFile(dir string, f File) (store.SyncFile, error) {
	full := filepath.Join(dir, filepath.FromSlash(f.Path))
	if err := os.MkdirAll(filepath.Dir(full), 0o755); err != nil {
		return store.SyncFile{}, err
	}
	tmp, err := os.CreateTemp(filepath.Dir(full), tmpPrefix+"*")
	if err != nil {
		return store.SyncFile{}, err
	}
	_, werr := tmp.Write(f.Data)
	cerr := tmp.Close()
	if err := errors.Join(werr, cerr); err != nil {
		os.Remove(tmp.Name())
		return store.SyncFile{}, err
	}
	if err := os.Rename(tmp.Name(), full); err != nil {
		os.Remove(tmp.Name())
		return store.SyncFile{}, err
	}
	info, err := os.Stat(full)
	if err != nil {
		return store.SyncFile{}, err
	}
	return store.SyncFile{Path: f.Path, UID: f.UID, MTime: info.ModTime().UnixNano(), Size: info.Size(), Hash: Hash(f.Data)}, nil
}

// RemoveFile removes a file of a synced folder, then the directories it
// leaves empty, up to the folder itself.
func RemoveFile(dir, rel string) error {
	full := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.Remove(full); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	for d := path.Dir(rel); d != "." && d != "/"; d = path.Dir(d) {
		if os.Remove(filepath.Join(dir, filepath.FromSlash(d))) != nil {
			break // not empty (or gone)
		}
	}
	return nil
}

// Stat is what the base keeps of a file on disk.
func Stat(dir string, f File) (store.SyncFile, error) {
	info, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Path)))
	if err != nil {
		return store.SyncFile{}, err
	}
	return store.SyncFile{Path: f.Path, UID: f.UID, MTime: info.ModTime().UnixNano(), Size: info.Size(), Hash: Hash(f.Data)}, nil
}

// IsCollection tells whether a folder holds an Otter collection (otter.yml).
func IsCollection(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, RootFile))
	return err == nil
}

// IsEmpty tells whether a folder has nothing but hidden entries (.git).
func IsEmpty(dir string) (bool, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return false, err
	}
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), ".") {
			return false, nil
		}
	}
	return true, nil
}
