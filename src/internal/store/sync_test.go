package store

import (
	"context"
	"reflect"
	"sort"
	"testing"
)

func TestApplySync(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	res, err := db.ImportCollection(ctx, ImportTarget{}, sample(), nil)
	if err != nil {
		t.Fatal(err)
	}
	ws := res.WorkspaceID
	before, _ := db.ExportCollection(ctx, ws, 0, false)
	users, files := before.Root.Folders[0], before.Root.Folders[1]
	admin := users.Folders[0]
	ids := map[string]int64{}
	for _, n := range []string{"Create user", "List users", "Ban", "Upload"} {
		ids[n] = requestID(t, db, ws, n)
	}

	// What a pull brings: "List users" renamed and moved to Files, "Ban"
	// deleted with Admin, "Upload" changed, a new folder with a request.
	list := users.Requests[1]
	list.Name = "All users"
	upload := files.Requests[0]
	upload.URL = "{{baseUrl}}/v2/files"
	root := CollectionFolder{Folders: []CollectionFolder{
		{UID: users.UID, Name: "Users", Vars: users.Vars, Headers: users.Headers, Requests: []CollectionRequest{users.Requests[0]}},
		{UID: files.UID, Name: "Files", Requests: []CollectionRequest{upload, list}},
		{UID: "01900000-0000-7000-8000-000000000001", Name: "Orders", Requests: []CollectionRequest{
			{UID: "01900000-0000-7000-8000-000000000002", Name: "Create order", RequestEdit: RequestEdit{Method: "POST", URL: "/orders", BodyType: BodyNone, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000}},
		}},
	}}
	ch, err := db.ApplySync(ctx, ws, root, map[string]bool{upload.UID: true})
	if err != nil {
		t.Fatal(err)
	}
	if ch.Added != 1 || ch.Updated != 2 || ch.Moved != 1 || ch.Deleted != 1 {
		t.Errorf("changes = %+v", ch)
	}

	after, _ := db.ExportCollection(ctx, ws, 0, false)
	var names []string
	for _, f := range after.Root.Folders {
		names = append(names, f.Name)
		for _, r := range f.Requests {
			names = append(names, "  "+r.Name)
		}
		if len(f.Folders) != 0 {
			t.Errorf("%s keeps subfolders: %+v", f.Name, f.Folders)
		}
	}
	want := []string{"Users", "  Create user", "Files", "  Upload", "  All users", "Orders", "  Create order"}
	if !reflect.DeepEqual(names, want) {
		t.Errorf("tree = %q", names)
	}
	if got := requestID(t, db, ws, "All users"); got != ids["List users"] {
		t.Errorf("a moved request keeps its ID: %d, was %d", got, ids["List users"])
	}
	if got := requestID(t, db, ws, "Upload"); got != ids["Upload"] {
		t.Errorf("an updated request keeps its ID")
	}
	if after.Root.Folders[1].Requests[0].URL != "{{baseUrl}}/v2/files" {
		t.Errorf("upload = %+v", after.Root.Folders[1].Requests[0])
	}
	if _, err := db.Folder(ctx, folderID(t, db, ws, admin.UID)); err == nil {
		t.Errorf("Admin is gone")
	}
	sort.Slice(ch.Folders, func(i, j int) bool { return ch.Folders[i] < ch.Folders[j] })
	if len(ch.Folders) == 0 || len(ch.Requests) != 2 {
		t.Errorf("refresh = %+v", ch)
	}

	// Applying the same tree again changes nothing.
	after2, _ := db.ExportCollection(ctx, ws, 0, false)
	if ch, err := db.ApplySync(ctx, ws, after2.Root, nil); err != nil || ch.Added+ch.Updated+ch.Moved+ch.Deleted != 0 || len(ch.Folders) != 0 {
		t.Errorf("again: %+v, %v", ch, err)
	}
}

func TestSyncFilesAndPath(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	res, _ := db.ImportCollection(ctx, ImportTarget{}, sample(), nil)
	ws := res.WorkspaceID
	if p, _ := db.SyncPath(ctx, ws); p != "" {
		t.Errorf("not linked: %q", p)
	}
	if err := db.SetSyncPath(ctx, ws, "/repo/api"); err != nil {
		t.Fatal(err)
	}
	files := []SyncFile{{Path: "otter.yml", MTime: 1, Size: 2, Hash: "a"}, {Path: "Users/folder.yml", UID: "u", MTime: 3, Size: 4, Hash: "b"}}
	if err := db.UpdateSyncFiles(ctx, ws, files, nil); err != nil {
		t.Fatal(err)
	}
	files[0].Hash = "c"
	if err := db.UpdateSyncFiles(ctx, ws, files[:1], []string{"Users/folder.yml"}); err != nil {
		t.Fatal(err)
	}
	got, _ := db.SyncFiles(ctx, ws)
	if len(got) != 1 || got["otter.yml"].Hash != "c" {
		t.Errorf("files = %+v", got)
	}
	linked, _ := db.SyncedWorkspaces(ctx)
	if linked[ws] != "/repo/api" {
		t.Errorf("linked = %+v", linked)
	}
	if err := db.SetSyncPath(ctx, ws, ""); err != nil {
		t.Fatal(err)
	}
	if got, _ := db.SyncFiles(ctx, ws); len(got) != 0 {
		t.Errorf("unlinking drops the base: %+v", got)
	}
}

func requestID(t *testing.T, db *DB, ws int64, name string) int64 {
	t.Helper()
	var id int64
	if err := db.db.QueryRow(`SELECT r.id FROM request r JOIN folder f ON f.id = r.folder_id WHERE f.workspace_id = ? AND r.name = ?`, ws, name).Scan(&id); err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	return id
}

func folderID(t *testing.T, db *DB, ws int64, uid string) int64 {
	t.Helper()
	var id int64
	_ = db.db.QueryRow(`SELECT id FROM folder WHERE workspace_id = ? AND uid = ?`, ws, uid).Scan(&id)
	return id
}
