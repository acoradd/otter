package main

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/importexport/curl"
	"github.com/acoradd/otter/src/internal/store"
)

// fakeFetch serves documents by URL.
type fakeFetch map[string]string

func (f fakeFetch) fetch(_ context.Context, rawURL string, _ httpx.Network) ([]byte, error) {
	doc, ok := f[rawURL]
	if !ok {
		return nil, apperr.New(httpx.CodeFetchStatus).With("status", "404")
	}
	return []byte(doc), nil
}

func importService(db *store.DB, docs fakeFetch, e *emitted, keyring bool) *ImportService {
	if e == nil {
		e = &emitted{}
	}
	clock := func() time.Time { return time.UnixMilli(1_700_000_000_000) }
	return NewImportService(db, e.emit, clock, &fakeDialogs{}, docs.fetch, func() bool { return keyring })
}

func TestParseCurl(t *testing.T) {
	s := importService(openDB(t), nil, nil, true)
	got := must(s.ParseCurl(`curl -k -L --max-time 3 -H 'X-A: 1' -F 'f=@/tmp/a.png' https://api.test/up`))
	want := CurlDraft{
		Draft: RequestDraft{
			Method: "POST", URL: "https://api.test/up", BodyType: "multipart", EncodeURL: true, FollowRedirects: true,
			MaxRedirects: 10, TimeoutMS: 3000, Vars: []VarRow{},
			Headers:        []HeaderRow{{Key: "X-A", Value: "1", Enabled: true}},
			BodyFields:     []BodyFieldRow{{Key: "f", Value: "/tmp/a.png", File: true, Enabled: true}},
			DisabledParams: []ParamRow{},
		},
		Ignored: []string{"-k"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got  %+v\nwant %+v", got, want)
	}
	if d := must(s.ParseCurl("curl https://h")).Draft; d.TimeoutMS != 30000 || d.FollowRedirects {
		t.Errorf("defaults: %+v", d)
	}
	_, err := s.ParseCurl("not curl")
	wantCode(t, err, curl.CodeInvalid)
}

func names(t *testing.T, db *store.DB, ws, folder int64) []string {
	t.Helper()
	var out []string
	for _, n := range must(db.Children(ctx, ws, folder)) {
		out = append(out, n.Name)
	}
	return out
}

func TestImportCurlText(t *testing.T) {
	db := openDB(t)
	e := &emitted{}
	s := importService(db, nil, e, true)
	a := must(s.AnalyzeImport(ctx, ImportInput{Text: "curl https://api.test/users\ncurl -X POST https://api.test/users -d 'a=1'"}))
	if a.Format != FormatCurl || a.Requests != 2 || a.Folders != 0 || a.Name != "cURL" {
		t.Fatalf("analysis = %+v", a)
	}
	ws := must(db.CreateWorkspace(ctx, "Mine"))
	done := must(s.RunImport(ctx, a.Token, ImportDestination{WorkspaceID: ws, Name: "Pasted"}))
	if got := names(t, db, ws, 0); !reflect.DeepEqual(got, []string{"Pasted"}) {
		t.Errorf("root = %v", got)
	}
	if got := names(t, db, ws, done.FolderID); !reflect.DeepEqual(got, []string{"GET /users", "POST /users"}) {
		t.Errorf("requests = %v", got)
	}
	if !reflect.DeepEqual(e.names(), []string{EventTreeChanged}) {
		t.Errorf("events = %v", e.names())
	}
	_, err := s.RunImport(ctx, a.Token, ImportDestination{WorkspaceID: ws})
	wantCode(t, err, CodeImportExpired)
	_, err = s.AnalyzeImport(ctx, ImportInput{Text: "hello"})
	wantCode(t, err, importexport.CodeUnknownFormat)
	_, err = s.AnalyzeImport(ctx, ImportInput{})
	wantCode(t, err, CodeImportEmpty)
}

const postmanDir = "../../internal/importexport/postman/testdata/"

func TestImportPostmanFiles(t *testing.T) {
	db := openDB(t)
	e := &emitted{}
	s := importService(db, nil, e, false)
	a := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "shop.postman_collection.json", postmanDir + "dev.postman_environment.json"}}))
	if a.Format != FormatPostman || a.Name != "Shop API" || a.Requests != 7 || a.Folders != 2 ||
		!reflect.DeepEqual(a.Environments, []string{"Dev"}) || a.Secrets != 1 || !a.NoKeyring || len(a.Warnings) != 3 { // GraphQL bodies are no longer a warning
		t.Fatalf("analysis = %+v", a)
	}
	done := must(s.RunImport(ctx, a.Token, ImportDestination{}))
	if done.FolderID == 0 {
		t.Error("a collection with variables at its root is one folder")
	}
	ws := must(db.Workspace(ctx, done.WorkspaceID))
	if ws.Name != "Shop API" || ws.ActiveEnvironmentID == 0 {
		t.Errorf("workspace = %+v", ws)
	}
	if !reflect.DeepEqual(e.names(), []string{EventWorkspacesChanged}) {
		t.Errorf("events = %v", e.names())
	}

	_, err := s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "shop.postman_collection.json", postmanDir + "shop.postman_collection.json"}})
	wantCode(t, err, CodeSeveralCollections)
	_, err = s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "missing.json"}})
	wantCode(t, err, CodeFileUnreadable)

	// Environments alone go to a workspace, without a folder.
	envOnly := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "dev.postman_environment.json"}}))
	must(s.RunImport(ctx, envOnly.Token, ImportDestination{WorkspaceID: done.WorkspaceID}))
	envs := must(db.Environments(ctx, done.WorkspaceID))
	if len(envs) != 2 || envs[1].Name != "Dev (2)" {
		t.Errorf("environments = %+v", envs)
	}
	if got := names(t, db, done.WorkspaceID, 0); len(got) != 1 {
		t.Errorf("root = %v", got)
	}
}

const specV1 = `openapi: 3.0.0
info: {title: Pets}
servers: [{url: /v1}]
paths:
  /pets:
    get: {tags: [pets], summary: List pets}
  /pets/{id}:
    get: {tags: [pets], summary: Get pet}
    delete: {tags: [pets], summary: Delete pet}
  /old:
    get: {tags: [pets], summary: Old}
`

const specV2 = `openapi: 3.0.0
info: {title: Pets}
servers: [{url: /v1}]
paths:
  /pets:
    get: {tags: [pets], summary: List all pets}
  /pets/{id}:
    get: {tags: [pets], summary: Get one pet}
    delete: {tags: [pets], summary: Delete pet}
  /orders:
    post: {tags: [store], summary: Order}
`

func TestImportOpenAPIURLAndResync(t *testing.T) {
	db := openDB(t)
	docs := fakeFetch{"https://pets.test/openapi.yaml": specV1}
	e := &emitted{}
	s := importService(db, docs, e, true)
	ws := must(db.CreateWorkspace(ctx, "W"))
	a := must(s.AnalyzeImport(ctx, ImportInput{URL: " https://pets.test/openapi.yaml ", WorkspaceID: ws}))
	if a.Format != FormatOpenAPI || !a.Resyncable || a.Requests != 4 || !reflect.DeepEqual(a.Environments, []string{"pets.test"}) {
		t.Fatalf("analysis = %+v", a)
	}
	done := must(s.RunImport(ctx, a.Token, ImportDestination{WorkspaceID: ws, KeepURL: true}))
	root := must(db.Children(ctx, ws, 0))
	if len(root) != 1 || !root[0].Synced || root[0].ID != done.FolderID {
		t.Fatalf("root = %+v", root)
	}
	env := must(db.EnvVars(ctx, must(db.Environments(ctx, ws))[0].ID))
	if env[0].Value != "https://pets.test/v1" {
		t.Errorf("relative server resolved against the URL: %+v", env)
	}

	// Nothing changed upstream.
	r := must(s.AnalyzeResync(ctx, done.FolderID))
	if !r.Same || r.Unchanged != 4 || len(r.Added)+len(r.Updated)+len(r.Conflicts)+len(r.Removed) != 0 {
		t.Errorf("same document: %+v", r)
	}

	// Edit "Get pet" locally, then the document changes.
	pets := must(db.Children(ctx, ws, done.FolderID))[0]
	reqs := must(db.Children(ctx, ws, pets.ID))
	get := must(db.LoadRequest(ctx, reqs[2].ID)) // Old, List pets, Get pet…
	get.URL += "?mine=1"
	if err := db.SaveRequest(ctx, get.Ref.ID, get.RequestEdit); err != nil {
		t.Fatal(err)
	}
	docs["https://pets.test/openapi.yaml"] = specV2
	r = must(s.AnalyzeResync(ctx, done.FolderID))
	if r.Same || r.Unchanged != 1 ||
		!reflect.DeepEqual(r.Added, []ResyncAdded{{Name: "Order", Key: "POST /orders", Path: []string{"store"}}}) ||
		len(r.Updated) != 1 || r.Updated[0].Name != "List pets" ||
		len(r.Conflicts) != 1 || r.Conflicts[0].Name != "Get pet" ||
		len(r.Removed) != 1 || r.Removed[0].Name != "Old" {
		t.Fatalf("resync = %+v", r)
	}
	e.events = nil
	if err := s.ApplyResync(ctx, r.Token); err != nil {
		t.Fatal(err)
	}
	if got := names(t, db, ws, pets.ID); !reflect.DeepEqual(got, []string{"Old", "List all pets", "Get pet", "Delete pet"}) {
		t.Errorf("pets = %v", got)
	}
	if got := names(t, db, ws, done.FolderID); !reflect.DeepEqual(got, []string{"pets", "store"}) {
		t.Errorf("import folder = %v", got)
	}
	if must(db.LoadRequest(ctx, get.Ref.ID)).URL != get.URL {
		t.Error("a request edited locally is never overwritten")
	}
	if !reflect.DeepEqual(e.names(), []string{EventTreeChanged, EventRequestChanged}) {
		t.Errorf("events = %v", e.names())
	}
	if r := must(s.AnalyzeResync(ctx, done.FolderID)); !r.Same {
		t.Errorf("after a resync the document is the last one: %+v", r)
	}
	_, err := s.AnalyzeResync(ctx, pets.ID)
	wantCode(t, err, apperr.NotFound)
	delete(docs, "https://pets.test/openapi.yaml")
	_, err = s.AnalyzeResync(ctx, done.FolderID)
	wantCode(t, err, httpx.CodeFetchStatus)
}

func TestExport(t *testing.T) {
	db := openDB(t)
	s := importService(db, nil, nil, true)
	a := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "shop.postman_collection.json", postmanDir + "dev.postman_environment.json"}}))
	done := must(s.RunImport(ctx, a.Token, ImportDestination{}))

	out := t.TempDir()
	dialogs := &fakeDialogs{save: filepath.Join(out, "shop.otter.json")}
	x := NewExportService(db, dialogs)
	res := must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatOtter}))
	if res.Path != dialogs.save || len(res.Warnings) != 0 || dialogs.names[0] != "Shop API.otter.json" || dialogs.dirs[0] != "" {
		t.Errorf("export = %+v, dialog %v %v", res, dialogs.names, dialogs.dirs)
	}
	data := string(must(os.ReadFile(res.Path)))
	if strings.Contains(data, `"abc"`) {
		t.Error("secrets are left out unless asked for")
	}
	// Reimported, it is the same workspace.
	b := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{res.Path}}))
	again := must(s.RunImport(ctx, b.Token, ImportDestination{}))
	first := must(db.ExportCollection(ctx, done.WorkspaceID, 0, true))
	second := must(db.ExportCollection(ctx, again.WorkspaceID, 0, true))
	first.Environments[0].Vars[1].Value = "" // the secret was not exported
	first.Root, second.Root = first.Root.WithoutUIDs(), second.Root.WithoutUIDs()
	if !reflect.DeepEqual(first, second) {
		t.Errorf("round trip:\n%+v\n%+v", first, second)
	}

	dialogs.save = filepath.Join(out, "shop.openapi.yaml")
	res = must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, FolderID: done.FolderID, Format: FormatOpenAPI, YAML: true, Servers: true, IncludeSecrets: true}))
	if dialogs.dirs[1] != out || dialogs.names[1] != "Shop API.openapi.yaml" || len(res.Warnings) == 0 {
		t.Errorf("the last folder is remembered: %v %v %+v", dialogs.dirs, dialogs.names, res)
	}
	if !strings.HasPrefix(string(must(os.ReadFile(res.Path))), "openapi: 3.1.0") {
		t.Error("YAML")
	}

	dialogs.save = ""
	res = must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatPostman}))
	if res.Path != "" {
		t.Errorf("cancelled: %+v", res)
	}
	_, err := x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: "insomnia"})
	wantCode(t, err, CodeExportFormat)
	if fileName(`a/b:c*`) != "a-b-c" || fileName("..") != "otter" {
		t.Error("fileName")
	}
}

func TestExportToAPath(t *testing.T) {
	db := openDB(t)
	s := importService(db, nil, nil, true)
	a := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "shop.postman_collection.json"}}))
	done := must(s.RunImport(ctx, a.Token, ImportDestination{}))
	out := t.TempDir()
	if err := db.SetSetting(ctx, settingExportDir, out); err != nil {
		t.Fatal(err)
	}
	dialogs := &fakeDialogs{save: filepath.Join(out, "picked.json"), folder: out}
	x := NewExportService(db, dialogs)
	r := ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatOpenAPI, YAML: true}

	// The suggested path: the last folder, the name and the format's extension.
	if p := must(x.SuggestExportPath(ctx, r)); p != filepath.Join(out, "Shop API.openapi.yaml") {
		t.Errorf("suggested %q", p)
	}
	if p := must(x.SuggestExportPath(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, FolderID: done.FolderID, Format: FormatBruno})); p != out {
		t.Errorf("Bruno: the folder, %q", p)
	}
	// Browsing starts from the field's path.
	r.Path = filepath.Join(out, "api.yaml")
	if p := must(x.ChooseExportPath(ctx, r)); p != dialogs.save || dialogs.dirs[0] != out || dialogs.names[0] != "api.yaml" {
		t.Errorf("chosen %q, dialog %v %v", p, dialogs.dirs, dialogs.names)
	}
	// A path given: written there, no dialog.
	res := must(x.Export(ctx, r))
	if res.Path != r.Path || len(dialogs.names) != 1 {
		t.Errorf("export = %+v, dialogs %v", res, dialogs.names)
	}
	if _, err := os.Stat(r.Path); err != nil {
		t.Error(err)
	}
	b := must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatBruno, Path: out}))
	if b.Path != filepath.Join(out, "Shop API") {
		t.Errorf("bruno = %+v", b)
	}
	_, err := x.SuggestExportPath(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: "insomnia"})
	wantCode(t, err, CodeExportFormat)
}
