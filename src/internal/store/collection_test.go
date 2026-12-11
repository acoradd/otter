package store

import (
	"context"
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/apperr"
)

func req(name, method, url string) CollectionRequest {
	return CollectionRequest{Name: name, RequestEdit: RequestEdit{
		Method: method, URL: url, BodyType: BodyNone, EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []Var{}, Headers: []Header{}, BodyFields: []BodyField{},
	}}
}

func sample() Collection {
	post := req("Create user", "post", "{{baseUrl}}/users")
	post.BodyType, post.Body = BodyJSON, `{"name":"Ada"}`
	post.Headers = []Header{{Key: "X-Trace", Value: "1", Enabled: true}, {Key: "Accept", Ignore: true, Enabled: true}}
	post.Vars = []Var{{Key: "id", Value: "42", Enabled: false}}
	post.PostScript = `bru.setVar("id", res.body.id)`
	upload := req("Upload", "POST", "{{baseUrl}}/files")
	post.PreScript = `bru.setVar("n", 1)`
	upload.BodyType = BodyMultipart
	upload.BodyFields = []BodyField{{Key: "doc", File: true, Value: "/tmp/a.pdf", ContentType: "application/pdf", Enabled: true}, {Key: "note", Value: "hi", Enabled: true}}
	return Collection{
		Name: "Shop",
		Root: CollectionFolder{
			Name: "Shop",
			Folders: []CollectionFolder{
				{
					Name:     "Users",
					Vars:     []Var{{Key: "tenant", Value: "acme", Enabled: true}},
					Headers:  []Header{{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true}},
					Folders:  []CollectionFolder{{Name: "Admin", Requests: []CollectionRequest{req("Ban", "DELETE", "{{baseUrl}}/users/{{id}}")}}},
					Requests: []CollectionRequest{post, req("List users", "GET", "{{baseUrl}}/users")},
				},
				{Name: "Files", Requests: []CollectionRequest{upload}},
			},
		},
		Environments: []CollectionEnv{
			{Name: "dev", Vars: []EnvVar{{Key: "baseUrl", Value: "http://localhost", Enabled: true}, {Key: "token", Value: "s3cret", Secret: true, Enabled: true}}},
			{Name: "prod", Vars: []EnvVar{{Key: "baseUrl", Value: "https://shop.test", Enabled: true}}},
		},
	}
}

// normalized fills the empty lists the way an export returns them.
func normalized(f CollectionFolder) CollectionFolder {
	if f.Vars == nil {
		f.Vars = []Var{}
	}
	if f.Headers == nil {
		f.Headers = []Header{}
	}
	if f.Requests == nil {
		f.Requests = []CollectionRequest{}
	}
	for i := range f.Requests {
		f.Requests[i].Method = upper(f.Requests[i].Method)
	}
	folders := []CollectionFolder{}
	for _, c := range f.Folders {
		folders = append(folders, normalized(c))
	}
	f.Folders = folders
	return f
}

func upper(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'a' && c <= 'z' {
			b[i] = c - 32
		}
	}
	return string(b)
}

func TestImportThenExportIsLossless(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	c := sample()
	res, err := db.ImportCollection(ctx, ImportTarget{}, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.FolderID != 0 {
		t.Errorf("a root of folders only goes to the workspace root, got folder %d", res.FolderID)
	}
	ws, _ := db.Workspace(ctx, res.WorkspaceID)
	if ws.Name != "Shop" || ws.ActiveEnvironmentID == 0 {
		t.Errorf("workspace = %+v", ws)
	}

	out, err := db.ExportCollection(ctx, res.WorkspaceID, 0, true)
	if err != nil {
		t.Fatal(err)
	}
	want := normalized(sample().Root)
	if !reflect.DeepEqual(out.Root.WithoutUIDs(), want) {
		t.Errorf("root:\n got %+v\nwant %+v", out.Root, want)
	}
	if !reflect.DeepEqual(out.Environments, sample().Environments) {
		t.Errorf("environments = %+v", out.Environments)
	}

	noSecrets, _ := db.ExportCollection(ctx, res.WorkspaceID, 0, false)
	if v := noSecrets.Environments[0].Vars[1]; v.Value != "" || !v.Secret {
		t.Errorf("secret exported without asking: %+v", v)
	}

	// Again, into a folder of the same workspace: one folder, environments
	// renamed.
	again, err := db.ImportCollection(ctx, ImportTarget{WorkspaceID: res.WorkspaceID}, c, nil)
	if err != nil {
		t.Fatal(err)
	}
	if again.FolderID == 0 {
		t.Fatal("an import into a workspace makes a folder")
	}
	envs, _ := db.Environments(ctx, res.WorkspaceID)
	var names []string
	for _, e := range envs {
		names = append(names, e.Name)
	}
	if !reflect.DeepEqual(names, []string{"dev", "prod", "dev (2)", "prod (2)"}) {
		t.Errorf("environments = %v", names)
	}
	folder, _ := db.ExportCollection(ctx, res.WorkspaceID, again.FolderID, true)
	if folder.Name != "Shop" || len(folder.Root.Folders) != 2 {
		t.Errorf("folder export = %+v", folder.Root)
	}
}

func TestImportChecksEverythingFirst(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	c := sample()
	c.Root.Folders[1].Requests[0].Method = "NOT A METHOD"
	_, err := db.ImportCollection(ctx, ImportTarget{}, c, nil)
	wantCode(t, err, CodeInvalidMethod)
	if list, _ := db.Workspaces(ctx); len(list) != 0 {
		t.Errorf("nothing is written on error, got %v", list)
	}
}

func TestImportEncryptsSecrets(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	db.SetCipher(rot{})
	res, err := db.ImportCollection(ctx, ImportTarget{}, sample(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if got := rawValue(t, db, "token"); got != "enc:terc3s" {
		t.Errorf("stored token = %q", got)
	}
	if res.SecretsDropped != 0 {
		t.Errorf("dropped = %d", res.SecretsDropped)
	}

	db2 := open(t)
	db2.SetCipher(rot{broken: true})
	res, err = db2.ImportCollection(ctx, ImportTarget{}, sample(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if res.SecretsDropped != 1 || rawValue(t, db2, "token") != "" {
		t.Errorf("without a keyring a secret is left empty, never in clear: %d %q", res.SecretsDropped, rawValue(t, db2, "token"))
	}
}

func TestResync(t *testing.T) {
	ctx := context.Background()
	db := open(t)
	ws, _ := db.CreateWorkspace(ctx, "W")
	list := req("List pets", "GET", "{{baseUrl}}/pets")
	list.Key = "GET /pets"
	get := req("Get pet", "GET", "{{baseUrl}}/pets/{{petId}}")
	get.Key = "GET /pets/{petId}"
	del := req("Delete pet", "DELETE", "{{baseUrl}}/pets/{{petId}}")
	del.Key = "DELETE /pets/{petId}"
	gone := req("Gone", "GET", "{{baseUrl}}/gone")
	gone.Key = "GET /gone"
	c := Collection{Name: "Petstore", Root: CollectionFolder{Name: "Petstore", Folders: []CollectionFolder{
		{Name: "pets", Requests: []CollectionRequest{list, get, del, gone}},
	}}}
	res, err := db.ImportCollection(ctx, ImportTarget{WorkspaceID: ws}, c, &ImportSource{Kind: "openapi", URL: "https://x.test/openapi.json", LastHash: "h1", LastSyncAt: 1})
	if err != nil {
		t.Fatal(err)
	}
	src, err := db.ImportSourceOf(ctx, res.FolderID)
	if err != nil || src.URL != "https://x.test/openapi.json" || src.LastHash != "h1" {
		t.Fatalf("source = %+v, %v", src, err)
	}
	items, _ := db.ImportItems(ctx, src.ID)
	if len(items) != 4 {
		t.Fatalf("items = %+v", items)
	}
	for _, it := range items {
		if it.Hash != it.CurrentHash {
			t.Errorf("%s: an untouched request keeps its hash (%s, %s)", it.Key, it.Hash, it.CurrentHash)
		}
	}

	// Edit "Get pet" locally, delete "Delete pet".
	r, _ := db.LoadRequest(ctx, items[1].RequestID)
	r.URL += "?expand=1"
	if err := db.SaveRequest(ctx, r.Ref.ID, r.RequestEdit); err != nil {
		t.Fatal(err)
	}
	if err := db.DeleteRequest(ctx, items[2].RequestID); err != nil {
		t.Fatal(err)
	}
	items, _ = db.ImportItems(ctx, src.ID)
	if items[1].Hash == items[1].CurrentHash {
		t.Error("an edited request changes hash")
	}
	if items[2].RequestID != 0 {
		t.Error("a deleted request keeps its item, without request")
	}

	newList := list
	newList.Name = "List all pets"
	add := req("Add pet", "POST", "{{baseUrl}}/pets")
	add.Key = "POST /pets"
	err = db.ApplyResync(ctx, src.ID,
		[]ResyncAdd{{Path: []string{"pets"}, Request: add}, {Path: []string{"store", "orders"}, Request: req("Order", "GET", "{{baseUrl}}/orders")}},
		[]ResyncUpdate{{RequestID: items[0].RequestID, Request: newList}}, "h2", 2)
	if err != nil {
		t.Fatal(err)
	}
	r, _ = db.LoadRequest(ctx, items[0].RequestID)
	if r.Ref.Name != "List all pets" {
		t.Errorf("updated name = %q", r.Ref.Name)
	}
	kids, _ := db.Children(ctx, ws, res.FolderID)
	if len(kids) != 2 || kids[0].Name != "pets" || kids[1].Name != "store" {
		t.Errorf("children = %+v", kids)
	}
	pets, _ := db.Children(ctx, ws, kids[0].ID)
	if len(pets) != 4 || pets[3].Name != "Add pet" {
		t.Errorf("pets = %+v", pets)
	}
	src, _ = db.ImportSourceOf(ctx, res.FolderID)
	if src.LastHash != "h2" || src.LastSyncAt != 2 {
		t.Errorf("source = %+v", src)
	}
	items, _ = db.ImportItems(ctx, src.ID)
	if len(items) != 5 || items[0].Hash != items[0].CurrentHash {
		t.Errorf("items after resync = %+v", items)
	}

	_, err = db.ImportSourceOf(ctx, kids[0].ID)
	wantCode(t, err, apperr.NotFound)
	if err := db.DeleteFolder(ctx, res.FolderID); err != nil {
		t.Fatal(err)
	}
	_, err = db.ImportSourceOf(ctx, res.FolderID)
	wantCode(t, err, apperr.NotFound)
}
