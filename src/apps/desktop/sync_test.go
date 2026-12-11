package main

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

type syncFixture struct {
	db     *store.DB
	s      *SyncService
	tree   *TreeService
	editor *EditorService
	ws     int64
	users  int64 // folder
	list   int64 // request
	dir    string
}

func newSyncFixture(t *testing.T) syncFixture {
	t.Helper()
	db := openDB(t)
	quiet := func(string, any) {}
	workspaces := NewWorkspaceService(db, quiet)
	tree := NewTreeService(db, quiet)
	editor := NewEditorService(db, quiet, &fakeDialogs{})
	ws := must(workspaces.CreateWorkspace(ctx, "Shop"))
	env := must(workspaces.CreateEnvironment(ctx, ws, "dev"))
	if err := workspaces.SaveEnvironmentVars(ctx, env, []EnvVarRow{
		{Key: "baseUrl", Value: "http://localhost", Enabled: true},
		{Key: "token", Value: "s3cr3t", Secret: true, Enabled: true},
	}); err != nil {
		t.Fatal(err)
	}
	users := must(tree.CreateFolder(ctx, ws, 0, "Users"))
	list := must(tree.CreateRequest(ctx, users, "List users"))
	d := must(editor.GetRequestView(ctx, list)).Draft
	d.URL = "{{baseUrl}}/users"
	if err := editor.SaveRequest(ctx, list, d); err != nil {
		t.Fatal(err)
	}
	s := NewSyncService(db, quiet, fixedClock(), &fakeDialogs{})
	return syncFixture{db: db, s: s, tree: tree, editor: editor, ws: ws, users: users, list: list, dir: t.TempDir()}
}

func (f syncFixture) read(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(f.dir, rel))
	if err != nil {
		t.Fatalf("%s: %v", rel, err)
	}
	return string(b)
}

func (f syncFixture) write(t *testing.T, rel, content string) {
	t.Helper()
	p := filepath.Join(f.dir, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func listFiles(t *testing.T, dir string) []string {
	t.Helper()
	var out []string
	_ = filepath.WalkDir(dir, func(p string, e os.DirEntry, err error) error {
		if err == nil && !e.IsDir() {
			rel, _ := filepath.Rel(dir, p)
			out = append(out, filepath.ToSlash(rel))
		}
		return nil
	})
	sort.Strings(out)
	return out
}

func TestSyncLinkWritesTheCollection(t *testing.T) {
	f := newSyncFixture(t)
	st := must(f.s.LinkFolder(ctx, f.ws, f.dir))
	if st.Error != "" || st.Path != f.dir {
		t.Fatalf("status %+v", st)
	}
	want := []string{"Users/List users.yml", "Users/folder.yml", "environments/dev.yml", "otter.yml"}
	if got := listFiles(t, f.dir); strings.Join(got, ",") != strings.Join(want, ",") {
		t.Errorf("files %v", got)
	}
	if s := f.read(t, "environments/dev.yml"); strings.Contains(s, "s3cr3t") || !strings.Contains(s, "{key: token, secret: true}") {
		t.Errorf("a secret value reached the folder:\n%s", s)
	}
	if s := f.read(t, "Users/List users.yml"); !strings.Contains(s, "url: '{{baseUrl}}/users'") {
		t.Errorf("request file:\n%s", s)
	}

	// A save in Otter is written; nothing else changes.
	d := must(f.editor.GetRequestView(ctx, f.list)).Draft
	d.Method = "POST"
	if err := f.editor.SaveRequest(ctx, f.list, d); err != nil {
		t.Fatal(err)
	}
	if err := f.tree.RenameNode(ctx, NodeFolder, f.users, "People"); err != nil {
		t.Fatal(err)
	}
	must(f.s.Sync(ctx, f.ws))
	if got := listFiles(t, f.dir); strings.Join(got, ",") != "People/List users.yml,People/folder.yml,environments/dev.yml,otter.yml" {
		t.Errorf("after rename %v", got)
	}
	if s := f.read(t, "People/List users.yml"); !strings.Contains(s, "method: POST") {
		t.Errorf("save not written:\n%s", s)
	}
	// Syncing again changes nothing.
	before := f.read(t, "People/folder.yml")
	if st := must(f.s.Sync(ctx, f.ws)); st.Added+st.Updated+st.Moved+st.Deleted != 0 || before != f.read(t, "People/folder.yml") {
		t.Errorf("second sync %+v", st)
	}
}

func TestSyncTakesChangesFromDisk(t *testing.T) {
	f := newSyncFixture(t)
	must(f.s.LinkFolder(ctx, f.ws, f.dir))
	req := f.read(t, "Users/List users.yml")

	// A pull: the request edited and moved to a new folder, a new one added.
	if err := os.Remove(filepath.Join(f.dir, "Users/List users.yml")); err != nil {
		t.Fatal(err)
	}
	f.write(t, "Admin/List users.yml", strings.Replace(req, "/users", "/v2/users", 1))
	f.write(t, "Admin/Ban.yml", "name: Ban user\nmethod: DELETE\nurl: /ban\n")
	f.write(t, "environments/dev.yml", "name: dev\nvars:\n  - {key: baseUrl, value: 'https://api.test'}\n  - {key: token, secret: true}\n")

	st := must(f.s.Sync(ctx, f.ws))
	if st.Error != "" || st.Added != 1 || st.Moved != 1 || st.Updated != 1 {
		t.Fatalf("status %+v", st)
	}
	r := must(f.db.Request(ctx, f.list))
	if r.Name != "List users" {
		t.Errorf("the moved request keeps its ID: %+v", r)
	}
	view := must(f.editor.GetRequestView(ctx, f.list))
	if view.Draft.URL != "{{baseUrl}}/v2/users" {
		t.Errorf("url %q", view.Draft.URL)
	}
	// The hand-made file got a uid, and Admin a folder.yml.
	if s := f.read(t, "Admin/Ban user.yml"); !strings.Contains(s, "uid: ") {
		t.Errorf("Ban:\n%s", s)
	}
	if _, err := os.Stat(filepath.Join(f.dir, "Admin/Ban.yml")); err == nil {
		t.Errorf("the file was renamed after its name")
	}
	if _, err := os.Stat(filepath.Join(f.dir, "Admin/folder.yml")); err != nil {
		t.Errorf("no folder.yml for Admin")
	}
	vars := must(f.db.EnvVars(ctx, must(f.db.Environments(ctx, f.ws))[0].ID))
	if vars[0].Value != "https://api.test" || !vars[1].Secret || vars[1].Value == "" {
		t.Errorf("env vars %+v: the secret keeps its value", vars)
	}
}

func TestSyncConflictMarkersAreReported(t *testing.T) {
	f := newSyncFixture(t)
	must(f.s.LinkFolder(ctx, f.ws, f.dir))
	f.write(t, "Users/List users.yml", "<<<<<<< HEAD\nurl: /a\n=======\nurl: /b\n>>>>>>> main\n")
	st := must(f.s.Sync(ctx, f.ws))
	if len(st.Problems) != 1 || st.Problems[0].Code != "CONFLICT_MARKERS" || st.Problems[0].Path != "Users/List users.yml" {
		t.Errorf("problems %+v", st.Problems)
	}
	if _, err := f.db.Request(ctx, f.list); err != nil {
		t.Errorf("the request stays: %v", err)
	}
	if s := f.read(t, "Users/List users.yml"); !strings.HasPrefix(s, "<<<<<<<") {
		t.Errorf("the file is left alone:\n%s", s)
	}
}

func TestSyncOpenFolderAndRefusals(t *testing.T) {
	f := newSyncFixture(t)
	must(f.s.LinkFolder(ctx, f.ws, f.dir))

	f.s.dialogs = &fakeDialogs{folder: f.dir}
	ws := must(f.s.OpenFolder(ctx))
	c := must(f.db.ExportCollection(ctx, ws, 0, false))
	if c.Name != "Shop" || len(c.Root.Folders) != 1 || c.Root.Folders[0].Requests[0].URL != "{{baseUrl}}/users" || len(c.Environments) != 1 {
		t.Errorf("opened %+v", c)
	}

	other := t.TempDir()
	if err := os.WriteFile(filepath.Join(other, "docker-compose.yml"), []byte("x: 1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := f.s.LinkFolder(ctx, f.ws, other); err == nil || !strings.Contains(err.Error(), "SYNC_FOLDER_NOT_EMPTY") {
		t.Errorf("a folder with other files is refused: %v", err)
	}
	f.s.dialogs = &fakeDialogs{folder: other}
	if _, err := f.s.OpenFolder(ctx); err == nil {
		t.Errorf("not a collection")
	}

	if err := f.s.UnlinkFolder(ctx, f.ws); err != nil {
		t.Fatal(err)
	}
	if st := must(f.s.Sync(ctx, f.ws)); st.Path != "" {
		t.Errorf("unlinked %+v", st)
	}
}
