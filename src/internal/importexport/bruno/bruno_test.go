package bruno

import (
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// readDir reads testdata/<name> as an exported zip would hold it: under a
// top folder.
func readDir(t *testing.T, name string) Files {
	t.Helper()
	files := Files{}
	root := filepath.Join("testdata", name)
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		rel, _ := filepath.Rel("testdata", p)
		files[filepath.ToSlash(rel)] = b
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	return files
}

func shop(t *testing.T) (store.Collection, []importexport.Warning) {
	t.Helper()
	files, ok := Root(readDir(t, "shop"))
	if !ok {
		t.Fatal("no opencollection.yml")
	}
	c, w, err := Parse(files)
	if err != nil {
		t.Fatal(err)
	}
	return c, w
}

func find(t *testing.T, f store.CollectionFolder, name string) store.CollectionRequest {
	t.Helper()
	for _, r := range f.Requests {
		if r.Name == name {
			return r
		}
	}
	t.Fatalf("no %q in %s", name, f.Name)
	return store.CollectionRequest{}
}

func TestRoot(t *testing.T) {
	files := Files{"export/opencollection.yml": nil, "export/a/b.yml": nil, "export/sub/opencollection.yml": nil, "other.txt": nil}
	root, ok := Root(files)
	if !ok || len(root) != 3 || root["a/b.yml"] == nil && len(root) != 3 {
		t.Errorf("root = %v", root)
	}
	if _, ok := root["sub/opencollection.yml"]; !ok {
		t.Error("the shallowest opencollection.yml is the root")
	}
	if _, ok := Root(Files{"bruno.json": nil, "a.bru": nil}); ok {
		t.Error("no root without opencollection.yml")
	}
	if !IsBruLang(Files{"x/bruno.json": nil}) || IsBruLang(files) {
		t.Error("IsBruLang")
	}
}

func TestParse(t *testing.T) {
	c, warnings := shop(t)
	if c.Name != "Shop" || len(c.Root.Requests) != 0 {
		t.Errorf("collection = %q, %d requests at the root", c.Name, len(c.Root.Requests))
	}
	root := c.Root
	if !reflect.DeepEqual(root.Vars, []store.Var{{Key: "version", Value: "v2", Enabled: true}}) {
		t.Errorf("root vars = %+v", root.Vars)
	}
	if !reflect.DeepEqual(root.Headers, []store.Header{
		{Key: "X-Client", Value: "otter-test", Enabled: true},
		{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true},
	}) {
		t.Errorf("root headers = %+v", root.Headers)
	}
	// users has a seq, files none: users first.
	if len(root.Folders) != 2 || root.Folders[0].Name != "Users" || root.Folders[1].Name != "files" {
		t.Fatalf("folders = %+v", root.Folders)
	}
	users := root.Folders[0]
	if !reflect.DeepEqual(users.Vars, []store.Var{{Key: "baseUrl", Value: "{{SHOP_URL}}/{{version}}", Enabled: true}}) {
		t.Errorf("users vars = %+v", users.Vars)
	}
	if len(users.Requests) != 2 || users.Requests[0].Name != "Create user" {
		t.Errorf("requests follow seq: %+v", users.Requests)
	}

	if get := find(t, users, "Get user"); !reflect.DeepEqual(get.DisabledParams, []store.QueryParam{{Key: "debug", Value: "1", At: 1}}) {
		t.Errorf("a disabled query parameter is kept aside: %+v", get.DisabledParams)
	}
	get := find(t, users, "Get user")
	if get.Method != "GET" || get.URL != "{{baseUrl}}/users/{{id}}?expand=roles" {
		t.Errorf("get = %s %s", get.Method, get.URL)
	}
	if !reflect.DeepEqual(get.Vars, []store.Var{{Key: "id", Value: "42", Enabled: true}}) {
		t.Errorf("get vars = %+v", get.Vars)
	}
	if !reflect.DeepEqual(get.Headers, []store.Header{{Key: "Accept", Value: "application/json", Enabled: true}, {Key: "X-Trace", Value: "1"}}) {
		t.Errorf("get headers = %+v", get.Headers)
	}
	if get.PreScript != "bru.setVar(\"trace\", uuid());\nreq.setHeader(\"X-Trace\", bru.getVar(\"trace\"));" {
		t.Errorf("pre-request script = %q", get.PreScript)
	}
	if get.PostScript != `bru.setVar("userId", res.getBody().id);` || get.EncodeURL || get.FollowRedirects || get.MaxRedirects != 3 || get.TimeoutMS != 30000 {
		t.Errorf("get = %+v", get.RequestEdit)
	}

	create := find(t, users, "Create user")
	if create.URL != "{{baseUrl}}/users?notify=true" || create.BodyType != store.BodyJSON || create.Body != "{\n  \"name\": \"Ada\"\n}" || create.TimeoutMS != 5000 {
		t.Errorf("create = %+v", create.RequestEdit)
	}
	if !reflect.DeepEqual(create.Headers, []store.Header{{Key: "Authorization", Ignore: true, Enabled: true}}) {
		t.Errorf("auth none under a bearer removes the header: %+v", create.Headers)
	}

	ban := find(t, users.Folders[0], "Ban")
	if ban.URL != "{{baseUrl}}/users/{{id}}/ban" || ban.BodyType != store.BodyXML || ban.Body != "<reason>spam</reason>" ||
		!reflect.DeepEqual(ban.Headers, []store.Header{{Key: "Authorization", Value: "Basic YWRtaW46c2VjcmV0", Enabled: true}}) {
		t.Errorf("ban = %+v", ban.RequestEdit)
	}

	files := root.Folders[1]
	if len(files.Requests) != 4 {
		t.Fatalf("files = %+v (grpc and broken files left out)", files.Requests)
	}
	upload := find(t, files, "Upload")
	if upload.URL != "{{SHOP_URL}}/files?api_key={{apiKey}}" || upload.BodyType != store.BodyMultipart ||
		!reflect.DeepEqual(upload.BodyFields, []store.BodyField{
			{Key: "doc", File: true, Value: "/home/me/a.pdf", ContentType: "application/pdf", Enabled: true},
			{Key: "note", Value: "hello", Enabled: true},
		}) {
		t.Errorf("upload = %+v", upload.RequestEdit)
	}
	login := find(t, files, "Login")
	if login.BodyType != store.BodyForm || !reflect.DeepEqual(login.BodyFields, []store.BodyField{
		{Key: "user", Value: "ada", Enabled: true}, {Key: "remember", Value: "true"},
	}) {
		t.Errorf("login = %+v", login.RequestEdit)
	}
	blob := find(t, files, "Blob")
	if blob.BodyType != store.BodyBinaryFile || blob.BodyFile != "/home/me/b.bin" ||
		!reflect.DeepEqual(blob.Headers, []store.Header{{Key: "Content-Type", Value: "application/octet-stream", Enabled: true}}) {
		t.Errorf("blob = %+v", blob.RequestEdit)
	}
	graph := find(t, files, "Graph")
	if graph.BodyType != store.BodyJSON || graph.Body != "{\n  \"query\": \"{ me { id } }\",\n  \"variables\": {\n    \"a\": 1\n  }\n}" {
		t.Errorf("graph = %q", graph.Body)
	}

	want := []store.CollectionEnv{{Name: "Dev", Vars: []store.EnvVar{
		{Key: "SHOP_URL", Value: "http://localhost:8080", Enabled: true},
		{Key: "old", Value: "x"},
		{Key: "token", Secret: true, Enabled: true},
	}}}
	if !reflect.DeepEqual(c.Environments, want) {
		t.Errorf("environments = %+v", c.Environments)
	}

	codes := map[string]int{}
	for _, w := range warnings {
		codes[w.Code+" "+w.Params["kind"]+w.Params["type"]+w.Params["path"]] = w.Count
	}
	for _, k := range []string{
		"SCRIPT_NOT_CONVERTED folder", "SCRIPT_NOT_CONVERTED test", "PRE_SCRIPT_CHANGES_REQUEST ", "ASSERTIONS_NOT_CONVERTED ",
		"AUTH_NOT_SUPPORTED oauth2", "GRAPHQL_AS_JSON ", "REQUEST_NOT_SUPPORTED grpc",
		"FILE_SKIPPED files/broken.yml", "EXAMPLES_SKIPPED ", "DOCS_SKIPPED ",
	} {
		if codes[k] == 0 {
			t.Errorf("missing warning %q in %v", k, codes)
		}
	}
}

func TestExportThenParse(t *testing.T) {
	c, _ := shop(t)
	out, warnings := Export(c)
	back, _, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(back.Root, c.Root) {
		t.Errorf("round trip:\n got %+v\nwant %+v", back.Root, c.Root)
	}
	if !reflect.DeepEqual(back.Environments, c.Environments) {
		t.Errorf("environments = %+v", back.Environments)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %+v", warnings)
	}
	if !strings.Contains(string(out["Users/Create user.yml"]), "auth: none") {
		t.Errorf("an ignored Authorization is auth none:\n%s", out["Users/Create user.yml"])
	}
	for _, p := range []string{"opencollection.yml", "Users/folder.yml", "Users/Get user.yml", "Users/admin/folder.yml", "files/Upload.yml", "environments/Dev.yml"} {
		if _, ok := out[p]; !ok {
			t.Errorf("no %s in %v", p, keys(out))
		}
	}
	get := string(out["Users/Get user.yml"])
	for _, want := range []string{"url: '{{baseUrl}}/users/:id?expand=roles'", "type: path", "type: before-request", "type: after-response", "auth: inherit"} {
		if !strings.Contains(get, want) {
			t.Errorf("missing %q in:\n%s", want, get)
		}
	}
}

func TestExportNames(t *testing.T) {
	r := store.CollectionRequest{Name: "a/b: c?", RequestEdit: store.RequestEdit{Method: "GET", URL: "/x/{{other}}", Vars: []store.Var{{Key: "unused", Value: "1"}}}}
	long := r
	long.Name = strings.Repeat("é", 200)
	c := store.Collection{Name: "T", Root: store.CollectionFolder{Folders: []store.CollectionFolder{{Name: "F", Requests: []store.CollectionRequest{r, r, long, {Name: "folder", RequestEdit: r.RequestEdit}}}}}}
	out, warnings := Export(c)
	for _, p := range []string{"F/a-b- c.yml", "F/a-b- c (2).yml", "F/folder (2).yml"} {
		if _, ok := out[p]; !ok {
			t.Errorf("no %s in %v", p, keys(out))
		}
	}
	for p := range out {
		if len(filepath.Base(p)) > 255 {
			t.Errorf("name too long: %d bytes", len(filepath.Base(p)))
		}
	}
	if !strings.Contains(string(out["F/a-b- c.yml"]), "url: /x/{{other}}") && !strings.Contains(string(out["F/a-b- c.yml"]), "url: '/x/{{other}}'") {
		t.Errorf("a variable that is not the request's stays: %s", out["F/a-b- c.yml"])
	}
	if len(warnings) != 1 || warnings[0].Code != WarnVarsLost {
		t.Errorf("warnings = %+v", warnings)
	}
}

func keys(f Files) []string {
	var out []string
	for k := range f {
		out = append(out, k)
	}
	return out
}
