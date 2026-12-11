package syncdir

import (
	"path"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/store"
)

// DiskFile is a file found in a synced folder.
type DiskFile struct {
	Path  string
	MTime int64 // Unix nanoseconds
	Size  int64
	// Hash and Data: Data is nil when the file was not read (same date and
	// size as in the base): Hash is then the base's.
	Hash string
	Data []byte
}

// Input is what a plan compares: the base (the files as last written or
// read), the disk now, and the database rendered as files.
type Input struct {
	Base map[string]store.SyncFile
	Disk map[string]DiskFile
	DB   []File
	// NewUID gives uids to files that lack one or share one (copied by hand).
	NewUID func() string
}

// Plan is what to do so that the disk and the database agree again.
type Plan struct {
	// Write are files to write: the database's version, or a file given a uid.
	Write []File
	// Remove are files to remove (the database deleted or moved them).
	Remove []string
	// Final is the folder once the plan is carried out, by path: what the
	// base becomes, and what the database is rebuilt from when FromDisk.
	Final map[string]File
	// FromDisk: the database must take changes from the disk.
	FromDisk bool
	// Changed are the uids whose content comes from the disk.
	Changed map[string]bool
	// RootChanged, EnvsChanged: otter.yml or an environment came from the disk.
	RootChanged, EnvsChanged bool
	// Conflicts are files changed on both sides: the disk's version won.
	Conflicts []string
	// Problems are files that could not be read; Keep are their paths:
	// neither written nor removed, their base left as it is.
	Problems []Problem
	Keep     map[string]bool
}

// side is one version of a file of a node.
type side struct {
	path string
	hash string
	uid  string
	data []byte
}

func key(p, uid string) string {
	if uid != "" {
		return "u:" + uid
	}
	return "p:" + p
}

// uidOf reads the uid of a folder or request file.
func uidOf(data []byte) (string, error) {
	if hasConflictMarkers(data) {
		return "", ErrConflict
	}
	var d struct {
		UID string `yaml:"uid"`
	}
	if err := yaml.Unmarshal(data, &d); err != nil {
		return "", err
	}
	return d.UID, nil
}

// hasUID: folders and requests carry a uid; otter.yml and environments not.
func hasUID(p string) bool {
	return p != RootFile && path.Dir(p) != EnvDir
}

// withUID rewrites a folder or request file with another uid.
func withUID(p string, data []byte, uid string) ([]byte, error) {
	if path.Base(p) == FolderFile {
		d, err := DecodeFolder(data)
		if err != nil {
			return nil, err
		}
		d.UID = uid
		return EncodeFolder(d), nil
	}
	q, err := DecodeRequest(data)
	if err != nil {
		return nil, err
	}
	q.UID = uid
	return EncodeRequest(q), nil
}

// MakePlan compares the three versions of every node, by uid (by path for
// otter.yml and the environments):
//   - changed on neither side: nothing;
//   - changed in the database only: the database's version is written;
//   - changed on the disk (a pull, an edit): the disk's version wins, and
//     is a conflict when the database changed too.
func MakePlan(in Input) Plan {
	p := Plan{Final: map[string]File{}, Changed: map[string]bool{}, Keep: map[string]bool{}}

	base := map[string]side{}
	for _, f := range in.Base {
		base[key(f.Path, f.UID)] = side{path: f.Path, hash: f.Hash, uid: f.UID}
	}
	db := map[string]side{}
	for _, f := range in.DB {
		db[key(f.Path, f.UID)] = side{path: f.Path, hash: Hash(f.Data), uid: f.UID, data: f.Data}
	}

	// The disk: uids of the files read, problems, uids given.
	disk := map[string]side{}
	type found struct {
		path string
		data []byte // nil: not read
		hash string
	}
	byUID := map[string][]found{}
	var paths []string
	for p := range in.Disk {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	for _, fp := range paths {
		f := in.Disk[fp]
		if f.Data == nil { // not read: as in the base
			b := in.Base[fp]
			if b.UID != "" {
				byUID[b.UID] = append(byUID[b.UID], found{fp, nil, b.Hash})
			} else {
				disk[key(fp, "")] = side{path: fp, hash: b.Hash}
			}
			continue
		}
		if !hasUID(fp) {
			if hasConflictMarkers(f.Data) {
				p.keep(fp, ProblemConflict, in.Base, disk)
				continue
			}
			disk[key(fp, "")] = side{path: fp, hash: f.Hash, data: f.Data}
			continue
		}
		uid, err := uidOf(f.Data)
		if err != nil {
			p.keep(fp, problemOf(fp, err).Code, in.Base, disk)
			continue
		}
		byUID[uid] = append(byUID[uid], found{fp, f.Data, f.Hash})
	}
	// A uid shared by several files keeps the one at its base path (else
	// the first); the others, and files without one, get a new uid.
	var uids []string
	for u := range byUID {
		uids = append(uids, u)
	}
	sort.Strings(uids)
	for _, uid := range uids {
		list := byUID[uid]
		keepAt := 0
		if b, ok := base[key("", uid)]; ok && uid != "" {
			for i, f := range list {
				if f.path == b.path {
					keepAt = i
				}
			}
		}
		for i, f := range list {
			if uid != "" && i == keepAt {
				disk[key(f.path, uid)] = side{path: f.path, hash: f.hash, uid: uid, data: f.data}
				continue
			}
			if f.data == nil { // cannot happen: an unread file is at its base path
				continue
			}
			nu := in.NewUID()
			data, err := withUID(f.path, f.data, nu)
			if err != nil {
				p.keep(f.path, ProblemInvalid, in.Base, disk)
				continue
			}
			p.Write = append(p.Write, File{Path: f.path, UID: nu, Data: data})
			disk[key(f.path, nu)] = side{path: f.path, hash: Hash(data), uid: nu, data: data}
		}
	}
	// A directory made by hand, without folder.yml, becomes a folder.
	dirs := map[string]bool{}
	for _, s := range disk {
		for d := path.Dir(s.path); d != "." && d != EnvDir; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	for fp := range p.Keep {
		for d := path.Dir(fp); d != "." && d != EnvDir; d = path.Dir(d) {
			dirs[d] = true
		}
	}
	var dirList []string
	for d := range dirs {
		dirList = append(dirList, d)
	}
	sort.Strings(dirList)
	for _, d := range dirList {
		fp := d + "/" + FolderFile
		if _, ok := in.Disk[fp]; ok {
			continue
		}
		if b, ok := in.Base[fp]; ok && b.UID != "" { // gone alone: kept as it was
			disk[key(fp, b.UID)] = side{path: fp, hash: b.Hash, uid: b.UID}
			continue
		}
		nu := in.NewUID()
		data := EncodeFolder(FolderDoc{UID: nu, Name: path.Base(d)})
		p.Write = append(p.Write, File{Path: fp, UID: nu, Data: data})
		disk[key(fp, nu)] = side{path: fp, hash: Hash(data), uid: nu, data: data}
	}

	// Three ways.
	keys := map[string]bool{}
	for k := range base {
		keys[k] = true
	}
	for k := range disk {
		keys[k] = true
	}
	for k := range db {
		keys[k] = true
	}
	var order []string
	for k := range keys {
		order = append(order, k)
	}
	sort.Strings(order)
	same := func(a, b side, aok, bok bool) bool {
		return aok == bok && (!aok || (a.path == b.path && a.hash == b.hash))
	}
	for _, k := range order {
		b, bok := base[k]
		d, dok := disk[k]
		o, ook := db[k]
		diskChanged := !same(b, d, bok, dok)
		dbChanged := !same(b, o, bok, ook)
		switch {
		case !diskChanged && !dbChanged:
			if dok {
				if d.data == nil {
					d.data = o.data // same hash
				}
				p.Final[d.path] = File{Path: d.path, UID: d.uid, Data: d.data}
			}
		case !diskChanged: // the database's version
			if ook {
				// A file that cannot be read is not written over; the
				// database keeps its version.
				p.Final[o.path] = File{Path: o.path, UID: o.uid, Data: o.data}
				if p.Keep[o.path] {
					continue
				}
				p.Write = append(p.Write, File{Path: o.path, UID: o.uid, Data: o.data})
			}
			if dok && (!ook || d.path != o.path) && !p.Keep[d.path] {
				p.Remove = append(p.Remove, d.path)
			}
		default: // the disk's version
			if dbChanged && (dok || ook) && !(dok && ook && d.hash == o.hash && d.path == o.path) {
				c := d.path
				if !dok {
					c = o.path
				}
				p.Conflicts = append(p.Conflicts, c)
			}
			if dok {
				if d.data == nil { // unread but moved: cannot happen, a new path is read
					d.data = o.data
				}
				p.Final[d.path] = File{Path: d.path, UID: d.uid, Data: d.data}
			}
			switch {
			case k == "p:"+RootFile:
				p.RootChanged = true
			case strings.HasPrefix(k, "p:"+EnvDir+"/"):
				p.EnvsChanged = true
			default:
				p.FromDisk = true
				if dok && (!bok || d.hash != b.hash) {
					p.Changed[d.uid] = true
				}
			}
		}
	}
	// A move in the database removes the old file; a file written over it
	// must not be removed afterwards.
	written := map[string]bool{}
	for _, f := range p.Write {
		written[f.Path] = true
		written[strings.ToLower(f.Path)] = true
	}
	var remove []string
	for _, r := range p.Remove {
		// On macOS and Windows, "users.yml" and "Users.yml" are one file.
		if !written[r] && !written[strings.ToLower(r)] {
			remove = append(remove, r)
		}
	}
	p.Remove = remove
	sort.Strings(p.Conflicts)
	return p
}

// keep records a file that cannot be read: its node stays as in the base.
func (p *Plan) keep(fp, code string, base map[string]store.SyncFile, disk map[string]side) {
	p.Problems = append(p.Problems, Problem{Path: fp, Code: code})
	p.Keep[fp] = true
	if b, ok := base[fp]; ok {
		disk[key(fp, b.UID)] = side{path: fp, hash: b.Hash, uid: b.UID}
	}
}
