package syncdir

import (
	"path"
	"runtime"
	"sort"
	"strconv"
	"sync"
	"strings"
	"unicode/utf8"

	"github.com/acoradd/otter/src/internal/store"
)

// File is a file of a synced folder: its path (relative, forward slashes),
// the uid of the folder or request it holds ("" for otter.yml and the
// environments) and its content.
type File struct {
	Path string
	UID  string
	Data []byte
}

// Tree is a workspace's collection as a synced folder holds it.
type Tree struct {
	Name string
	// Root holds the top folders; it has no requests of its own.
	Root store.CollectionFolder
	Envs []store.CollectionEnv
}

const maxNameRunes = 100

var reserved = map[string]bool{"con": true, "prn": true, "aux": true, "nul": true}

func init() {
	for i := '1'; i <= '9'; i++ {
		reserved["com"+string(i)] = true
		reserved["lpt"+string(i)] = true
	}
}

// SafeName is a file or directory name for a name: characters that some
// systems refuse are replaced, ends trimmed, reserved names avoided.
func SafeName(name string) string {
	var b strings.Builder
	for _, r := range name {
		switch {
		case r < 0x20 || r == 0x7f || strings.ContainsRune(`/\:*?"<>|`, r):
			b.WriteRune('-')
		default:
			b.WriteRune(r)
		}
	}
	s := strings.TrimRight(strings.TrimSpace(b.String()), ". ")
	if utf8.RuneCountInString(s) > maxNameRunes {
		s = strings.TrimSpace(string([]rune(s)[:maxNameRunes]))
	}
	if s == "" || strings.HasPrefix(s, ".") {
		s = "_" + s
	}
	if reserved[strings.ToLower(strings.SplitN(s, ".", 2)[0])] {
		s += "_"
	}
	return s
}

// namer hands out names in a directory, without two equal ones when case
// is ignored (macOS and Windows): "Users", "Users (2)"…
type namer map[string]bool

func (n namer) take(name string) string {
	base := SafeName(name)
	s := base
	for i := 2; n[strings.ToLower(s)]; i++ {
		s = base + " (" + strconv.Itoa(i) + ")"
	}
	n[strings.ToLower(s)] = true
	return s
}

// Render writes a tree as the files of a synced folder, in a stable order.
// Every folder and request must have a uid.
func Render(t Tree) []File {
	encoded := encodeRequests(t.Root)
	var files []File
	top := namer{EnvDir: true}
	var order []string
	dirs := make([]string, len(t.Root.Folders))
	for i, f := range t.Root.Folders {
		dirs[i] = top.take(f.Name)
		order = append(order, dirs[i])
	}
	files = append(files, File{Path: RootFile, Data: EncodeRoot(RootDoc{Name: t.Name, Order: order})})
	for i, f := range t.Root.Folders {
		files = renderFolder(files, dirs[i], f, encoded)
	}
	envs := namer{}
	for _, e := range t.Envs {
		files = append(files, File{Path: EnvDir + "/" + envs.take(e.Name) + Ext, Data: EncodeEnv(e)})
	}
	return files
}

func renderFolder(files []File, dir string, f store.CollectionFolder, encoded map[*store.CollectionRequest][]byte) []File {
	n := namer{strings.TrimSuffix(FolderFile, Ext): true}
	sub := make([]string, len(f.Folders))
	var order []string
	for i, c := range f.Folders {
		sub[i] = n.take(c.Name)
		order = append(order, sub[i])
	}
	reqs := make([]string, len(f.Requests))
	for i, q := range f.Requests {
		reqs[i] = n.take(q.Name)
		order = append(order, reqs[i])
	}
	files = append(files, File{Path: dir + "/" + FolderFile, UID: f.UID,
		Data: EncodeFolder(FolderDoc{UID: f.UID, Name: f.Name, Order: order, Vars: f.Vars, Headers: f.Headers})})
	for i := range f.Requests {
		q := &f.Requests[i]
		files = append(files, File{Path: dir + "/" + reqs[i] + Ext, UID: q.UID, Data: encoded[q]})
	}
	for i, c := range f.Folders {
		files = renderFolder(files, dir+"/"+sub[i], c, encoded)
	}
	return files
}

// encodeRequests encodes every request of a tree, on every core: most of
// the time of a render, with thousands of requests.
func encodeRequests(root store.CollectionFolder) map[*store.CollectionRequest][]byte {
	var all []*store.CollectionRequest
	var walk func(f store.CollectionFolder)
	walk = func(f store.CollectionFolder) {
		for i := range f.Requests {
			all = append(all, &f.Requests[i])
		}
		for _, c := range f.Folders {
			walk(c)
		}
	}
	walk(root)
	out := make([][]byte, len(all))
	workers := min(runtime.GOMAXPROCS(0), max(1, len(all)/64))
	var wg sync.WaitGroup
	for w := range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := w; i < len(all); i += workers {
				out[i] = EncodeRequest(*all[i])
			}
		}()
	}
	wg.Wait()
	m := make(map[*store.CollectionRequest][]byte, len(all))
	for i, q := range all {
		m[q] = out[i]
	}
	return m
}

// Problem is a file that could not be read: it is left out, and reported.
type Problem struct {
	Path string `json:"path"`
	// Code: CONFLICT_MARKERS, INVALID_FILE, OUTSIDE_FOLDER.
	Code string `json:"code"`
}

// Problem codes.
const (
	ProblemConflict = "CONFLICT_MARKERS"
	ProblemInvalid  = "INVALID_FILE"
	ProblemOutside  = "OUTSIDE_FOLDER"
)

func problemOf(p string, err error) Problem {
	if err == ErrConflict {
		return Problem{Path: p, Code: ProblemConflict}
	}
	return Problem{Path: p, Code: ProblemInvalid}
}

// Build reads a whole set of files (path → content) back into a tree.
// Files that cannot be read are left out and reported. A directory's
// children follow its folder.yml order, the others after, by name.
func Build(files map[string][]byte) (Tree, []Problem) {
	var problems []Problem
	t := Tree{Root: store.CollectionFolder{Vars: []store.Var{}, Headers: []store.Header{}, Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{}}, Envs: []store.CollectionEnv{}}

	var rootOrder []string
	children := map[string][]string{} // dir → entries (dir names, request names)
	isDir := map[string]bool{}
	var paths []string
	for p := range files {
		paths = append(paths, p)
	}
	sort.Strings(paths)
	addDir := func(d string) {
		for d != "" && d != "." && !isDir[d] {
			isDir[d] = true
			parent := path.Dir(d)
			if parent == "." {
				parent = ""
			}
			children[parent] = append(children[parent], path.Base(d))
			d = parent
		}
	}
	for _, p := range paths {
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		base := path.Base(p)
		switch {
		case p == RootFile:
			doc, err := DecodeRoot(files[p])
			if err != nil {
				problems = append(problems, problemOf(p, err))
				continue
			}
			t.Name, t.Root.Name, rootOrder = doc.Name, doc.Name, doc.Order
		case dir == EnvDir:
			e, err := DecodeEnv(files[p])
			if err != nil {
				problems = append(problems, problemOf(p, err))
				continue
			}
			t.Envs = append(t.Envs, e)
		case dir == "":
			problems = append(problems, Problem{Path: p, Code: ProblemOutside})
		case base == FolderFile:
			addDir(dir)
		default:
			addDir(dir)
			children[dir] = append(children[dir], strings.TrimSuffix(base, Ext)+Ext)
		}
	}
	var build func(dir string, order []string) ([]store.CollectionFolder, []store.CollectionRequest)
	build = func(dir string, order []string) ([]store.CollectionFolder, []store.CollectionRequest) {
		entries := children[dir]
		rank := map[string]int{}
		for i, o := range order {
			if _, ok := rank[o]; !ok {
				rank[o] = i
			}
		}
		key := func(e string) string { return strings.TrimSuffix(e, Ext) }
		sort.SliceStable(entries, func(i, j int) bool {
			ri, iok := rank[key(entries[i])]
			rj, jok := rank[key(entries[j])]
			switch {
			case iok && jok:
				return ri < rj
			case iok != jok:
				return iok
			}
			return strings.ToLower(entries[i]) < strings.ToLower(entries[j])
		})
		folders, reqs := []store.CollectionFolder{}, []store.CollectionRequest{}
		for _, e := range entries {
			p := e
			if dir != "" {
				p = dir + "/" + e
			}
			if strings.HasSuffix(e, Ext) {
				q, err := DecodeRequest(files[p])
				if err != nil {
					problems = append(problems, problemOf(p, err))
					continue
				}
				reqs = append(reqs, q)
				continue
			}
			doc := FolderDoc{Name: e}
			if data, ok := files[p+"/"+FolderFile]; ok {
				d, err := DecodeFolder(data)
				if err != nil {
					problems = append(problems, problemOf(p+"/"+FolderFile, err))
					d = FolderDoc{Name: e}
				}
				doc = d
			}
			sub, subReqs := build(p, doc.Order)
			if doc.Vars == nil {
				doc.Vars = []store.Var{}
			}
			if doc.Headers == nil {
				doc.Headers = []store.Header{}
			}
			folders = append(folders, store.CollectionFolder{UID: doc.UID, Name: doc.Name, Vars: doc.Vars, Headers: doc.Headers, Folders: sub, Requests: subReqs})
		}
		return folders, reqs
	}
	t.Root.Folders, _ = build("", rootOrder)
	return t, problems
}
