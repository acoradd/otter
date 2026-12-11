package syncdir

import (
	"reflect"
	"sort"
	"strconv"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

// world is a folder kept in step: base = disk = database = files.
type world struct {
	base map[string]store.SyncFile
	disk map[string]DiskFile
}

func synced(files []File) world {
	w := world{base: map[string]store.SyncFile{}, disk: map[string]DiskFile{}}
	for i, f := range files {
		w.base[f.Path] = store.SyncFile{Path: f.Path, UID: f.UID, MTime: int64(i), Size: int64(len(f.Data)), Hash: Hash(f.Data)}
		w.disk[f.Path] = DiskFile{Path: f.Path, MTime: int64(i), Size: int64(len(f.Data)), Hash: Hash(f.Data)} // not read
	}
	return w
}

func (w world) edit(p string, data []byte) {
	w.disk[p] = DiskFile{Path: p, MTime: 999, Size: int64(len(data)), Hash: Hash(data), Data: data}
}

func counter() func() string {
	n := 0
	return func() string { n++; return "new" + strconv.Itoa(n) }
}

func paths(files []File) []string {
	var out []string
	for _, f := range files {
		out = append(out, f.Path)
	}
	sort.Strings(out)
	return out
}

func TestPlanNothingToDo(t *testing.T) {
	files := Render(sampleTree())
	w := synced(files)
	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: files, NewUID: counter()})
	if len(p.Write)+len(p.Remove) != 0 || p.FromDisk || p.RootChanged || p.EnvsChanged || len(p.Final) != len(files) {
		t.Errorf("plan = %+v", p)
	}
}

func TestPlanFirstLinkWritesEverything(t *testing.T) {
	files := Render(sampleTree())
	p := MakePlan(Input{Base: map[string]store.SyncFile{}, Disk: map[string]DiskFile{}, DB: files, NewUID: counter()})
	if !reflect.DeepEqual(paths(p.Write), paths(files)) || p.FromDisk {
		t.Errorf("write %v", paths(p.Write))
	}
}

func TestPlanDatabaseChanges(t *testing.T) {
	tree := sampleTree()
	files := Render(tree)
	w := synced(files)
	// Renamed "Ban" and edited "users" in Otter; deleted "Upload".
	tree.Root.Folders[0].Folders[0].Requests[0].Name = "Ban user"
	tree.Root.Folders[0].Requests[1].URL = "/users"
	tree.Root.Folders[1].Requests = tree.Root.Folders[1].Requests[1:]
	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: Render(tree), NewUID: counter()})
	if want := []string{"Files- a-b/folder.yml", "Users/Admin/Ban user.yml", "Users/Admin/folder.yml", "Users/users.yml"}; !reflect.DeepEqual(paths(p.Write), want) {
		t.Errorf("write %v", paths(p.Write))
	}
	sort.Strings(p.Remove)
	if want := []string{"Files- a-b/Upload.yml", "Users/Admin/Ban.yml"}; !reflect.DeepEqual(p.Remove, want) {
		t.Errorf("remove %v", p.Remove)
	}
	if p.FromDisk || len(p.Conflicts) != 0 {
		t.Errorf("plan = %+v", p)
	}
}

func TestPlanDiskChanges(t *testing.T) {
	tree := sampleTree()
	files := Render(tree)
	w := synced(files)
	// A pull: "users" edited, "Raw" moved to Users (git mv), "Ban" deleted,
	// a new request, and a copy of "Upload" made by hand (same uid).
	users := tree.Root.Folders[0].Requests[1]
	users.URL = "/v2/users"
	w.edit("Users/users.yml", EncodeRequest(users))
	raw := w.disk["Files- a-b/Raw.yml"]
	delete(w.disk, "Files- a-b/Raw.yml")
	w.edit("Users/Raw.yml", EncodeRequest(tree.Root.Folders[1].Requests[1]))
	_ = raw
	delete(w.disk, "Users/Admin/Ban.yml")
	w.edit("Users/New.yml", []byte("name: New\nmethod: GET\nurl: /new\n"))
	w.edit("Files- a-b/Upload copy.yml", EncodeRequest(tree.Root.Folders[1].Requests[0]))
	w.edit("Hand made/x.yml", []byte("uid: x1\nname: X\n"))

	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: files, NewUID: counter()})
	if !p.FromDisk || len(p.Conflicts) != 0 || len(p.Remove) != 0 {
		t.Fatalf("plan = %+v", p)
	}
	// Given uids: the file without one, the copy, the hand-made folder.
	if want := []string{"Files- a-b/Upload copy.yml", "Hand made/folder.yml", "Users/New.yml"}; !reflect.DeepEqual(paths(p.Write), want) {
		t.Errorf("write %v", paths(p.Write))
	}
	changed := []string{}
	for u := range p.Changed {
		changed = append(changed, u)
	}
	sort.Strings(changed)
	// users edited; the new ones; Raw only moved (same content): not changed.
	if want := []string{"new1", "new2", "new3", "r6", "x1"}; !reflect.DeepEqual(changed, want) {
		t.Errorf("changed %v", changed)
	}
	built, problems := Build(contents(p.Final))
	if len(problems) != 0 {
		t.Fatalf("problems %+v", problems)
	}
	var names []string
	for _, f := range built.Root.Folders {
		for _, q := range f.Requests {
			names = append(names, f.Name+"/"+q.Name)
		}
		if f.Name == "Users" && len(f.Folders[0].Requests) != 0 {
			t.Errorf("Ban is deleted: %+v", f.Folders[0].Requests)
		}
	}
	sort.Strings(names)
	want := []string{"Files: a/b/Me", "Files: a/b/Upload", "Files: a/b/Upload", "Files: a/b/trailing  ", "Hand made/X", "Users/New", "Users/POST /users/:id", "Users/Raw", "Users/users"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("tree %q", names)
	}
}

func TestPlanConflictDiskWins(t *testing.T) {
	tree := sampleTree()
	files := Render(tree)
	w := synced(files)
	mine, theirs := tree.Root.Folders[0].Requests[1], tree.Root.Folders[0].Requests[1]
	theirs.URL = "/theirs"
	w.edit("Users/users.yml", EncodeRequest(theirs))
	mine.URL = "/mine"
	tree.Root.Folders[0].Requests[1] = mine
	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: Render(tree), NewUID: counter()})
	if !reflect.DeepEqual(p.Conflicts, []string{"Users/users.yml"}) || !p.Changed["r6"] || len(p.Write) != 0 {
		t.Errorf("plan = %+v", p)
	}
	if got := string(p.Final["Users/users.yml"].Data); got != string(EncodeRequest(theirs)) {
		t.Errorf("final:\n%s", got)
	}
}

func TestPlanUnreadableFileIsKept(t *testing.T) {
	tree := sampleTree()
	files := Render(tree)
	w := synced(files)
	w.edit("Users/users.yml", []byte("<<<<<<< HEAD\nuid: r6\n=======\nuid: r6\n>>>>>>> b\n"))
	tree.Root.Folders[0].Requests[1].URL = "/changed-here" // must not be written over the conflict
	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: Render(tree), NewUID: counter()})
	if len(p.Problems) != 1 || p.Problems[0].Code != ProblemConflict || !p.Keep["Users/users.yml"] {
		t.Errorf("problems %+v", p.Problems)
	}
	for _, f := range p.Write {
		if f.Path == "Users/users.yml" {
			t.Errorf("a file with conflict markers is written over")
		}
	}
	if _, ok := p.Final["Users/users.yml"]; !ok || p.FromDisk {
		t.Errorf("the database keeps its version: %+v", p)
	}
}

func TestPlanEnvironments(t *testing.T) {
	tree := sampleTree()
	files := Render(tree)
	w := synced(files)
	env := tree.Envs[0]
	env.Vars = append(env.Vars, store.EnvVar{Key: "region", Value: "eu", Enabled: true})
	w.edit("environments/dev.yml", EncodeEnv(env))
	p := MakePlan(Input{Base: w.base, Disk: w.disk, DB: files, NewUID: counter()})
	if !p.EnvsChanged || p.FromDisk {
		t.Errorf("plan = %+v", p)
	}
}

func contents(final map[string]File) map[string][]byte {
	out := map[string][]byte{}
	for p, f := range final {
		out[p] = f.Data
	}
	return out
}
