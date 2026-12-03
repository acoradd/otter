package postman

import (
	"os"
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

func read(t *testing.T, name string) []byte {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestDetect(t *testing.T) {
	col, env := read(t, "shop.postman_collection.json"), read(t, "dev.postman_environment.json")
	if !IsCollection(col) || IsEnvironment(col) {
		t.Error("collection not told")
	}
	if !IsEnvironment(env) || IsCollection(env) {
		t.Error("environment not told")
	}
	if IsCollection([]byte(`{"openapi":"3.1.0"}`)) || IsEnvironment([]byte(`[1]`)) {
		t.Error("false positive")
	}
}

func TestParseCollection(t *testing.T) {
	c, warnings, err := Parse(read(t, "shop.postman_collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Shop API" {
		t.Errorf("name = %q", c.Name)
	}
	root := c.Root
	if want := []store.Var{{Key: "baseUrl", Value: "https://shop.test", Enabled: true}, {Key: "page", Value: "1"}}; !reflect.DeepEqual(root.Vars, want) {
		t.Errorf("collection variables = %+v", root.Vars)
	}
	if want := []store.Header{{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true}}; !reflect.DeepEqual(root.Headers, want) {
		t.Errorf("collection auth = %+v", root.Headers)
	}
	if len(root.Folders) != 2 || len(root.Requests) != 1 {
		t.Fatalf("root = %d folders, %d requests", len(root.Folders), len(root.Requests))
	}

	users := root.Folders[0]
	list := users.Requests[0]
	if list.Method != "GET" || list.URL != "{{baseUrl}}/users?page=2" {
		t.Errorf("list = %s %s", list.Method, list.URL)
	}
	if want := []store.QueryParam{{Key: "sort", Value: "name", At: 0}}; !reflect.DeepEqual(list.DisabledParams, want) {
		t.Errorf("a disabled query parameter is kept aside: %+v", list.DisabledParams)
	}
	if want := []store.Header{{Key: "Accept", Value: "application/json", Enabled: true}, {Key: "X-Debug", Value: "1"}}; !reflect.DeepEqual(list.Headers, want) {
		t.Errorf("list headers = %+v", list.Headers)
	}
	create := users.Requests[1]
	if create.BodyType != store.BodyJSON || create.Body != "{\n  \"name\": \"Ada\"\n}" || create.FollowRedirects || create.EncodeURL {
		t.Errorf("create = %+v", create.RequestEdit)
	}
	avatar := users.Requests[2]
	if want := []store.Header{{Key: "Authorization", Ignore: true, Enabled: true}}; !reflect.DeepEqual(avatar.Headers, want) {
		t.Errorf("noauth under a bearer removes the header: %+v", avatar.Headers)
	}

	files := root.Folders[1]
	if len(files.Headers) != 0 {
		t.Errorf("an API key in the query sets no header: %+v", files.Headers)
	}
	upload := files.Requests[0]
	if upload.URL != "{{baseUrl}}/files?api_key={{apiKey}}" || upload.BodyType != store.BodyMultipart {
		t.Errorf("upload = %s %s", upload.URL, upload.BodyType)
	}
	if want := []store.BodyField{
		{Key: "doc", File: true, Value: "/home/me/a.pdf", ContentType: "application/pdf", Enabled: true},
		{Key: "note", Value: "hello", Enabled: true},
	}; !reflect.DeepEqual(upload.BodyFields, want) {
		t.Errorf("upload fields = %+v", upload.BodyFields)
	}
	login := files.Requests[1]
	if login.URL != "{{baseUrl}}/login" || login.BodyType != store.BodyForm ||
		!reflect.DeepEqual(login.Headers, []store.Header{{Key: "Authorization", Value: "Basic YWRhOnB3", Enabled: true}}) {
		t.Errorf("login = %s %+v", login.URL, login.Headers)
	}
	blob := files.Requests[2]
	if blob.BodyType != store.BodyBinaryFile || blob.BodyFile != "/home/me/b.bin" {
		t.Errorf("blob = %+v", blob.RequestEdit)
	}

	graph := root.Requests[0]
	if graph.BodyType != store.BodyJSON || graph.Body != "{\n  \"query\": \"{ me { id } }\",\n  \"variables\": {\n    \"a\": 1\n  }\n}" {
		t.Errorf("graphql body = %q", graph.Body)
	}

	want := []importexport.Warning{
		{Code: WarnScriptNotRun, Params: map[string]string{"kind": "prerequest"}, Count: 1},
		{Code: WarnScriptNotRun, Params: map[string]string{"kind": "test"}, Count: 1},
		{Code: WarnAuthNotSupported, Params: map[string]string{"type": "oauth2"}, Count: 1},
		{Code: WarnGraphQLAsJSON, Count: 1},
	}
	if !reflect.DeepEqual(warnings, want) {
		t.Errorf("warnings = %+v", warnings)
	}
}

func TestParseEnvironment(t *testing.T) {
	env, err := ParseEnvironment(read(t, "dev.postman_environment.json"))
	if err != nil {
		t.Fatal(err)
	}
	want := store.CollectionEnv{Name: "Dev", Vars: []store.EnvVar{
		{Key: "baseUrl", Value: "http://localhost:8080", Enabled: true},
		{Key: "token", Value: "abc", Secret: true, Enabled: true},
		{Key: "old", Value: "x"},
	}}
	if !reflect.DeepEqual(env, want) {
		t.Errorf("env = %+v", env)
	}
}

func TestExportThenParse(t *testing.T) {
	c, _, err := Parse(read(t, "shop.postman_collection.json"))
	if err != nil {
		t.Fatal(err)
	}
	out, warnings := Marshal(c)
	back, _, err := Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	if back.Name != c.Name || !reflect.DeepEqual(back.Root.Vars, c.Root.Vars) {
		t.Errorf("name or variables lost: %+v", back.Root.Vars)
	}
	// Folder headers are written on each request.
	list := back.Root.Folders[0].Requests[0]
	if want := []store.Header{
		{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true},
		{Key: "Accept", Value: "application/json", Enabled: true},
		{Key: "X-Debug", Value: "1"},
	}; !reflect.DeepEqual(list.Headers, want) {
		t.Errorf("list headers = %+v", list.Headers)
	}
	if list.URL != "{{baseUrl}}/users?page=2" || !reflect.DeepEqual(list.DisabledParams, c.Root.Folders[0].Requests[0].DisabledParams) {
		t.Errorf("list query = %q %+v", list.URL, list.DisabledParams)
	}
	avatar := back.Root.Folders[0].Requests[2]
	if len(avatar.Headers) != 0 {
		t.Errorf("an ignored inherited header is not written: %+v", avatar.Headers)
	}
	for i, r := range c.Root.Folders[1].Requests {
		b := back.Root.Folders[1].Requests[i]
		if b.URL != r.URL || b.BodyType != r.BodyType || b.BodyFile != r.BodyFile || !reflect.DeepEqual(b.BodyFields, r.BodyFields) {
			t.Errorf("%s:\n got %+v\nwant %+v", r.Name, b.RequestEdit, r.RequestEdit)
		}
	}
	create := back.Root.Folders[0].Requests[1]
	if create.FollowRedirects || create.EncodeURL || create.BodyType != store.BodyJSON {
		t.Errorf("create = %+v", create.RequestEdit)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %+v", warnings)
	}

	c.Environments = []store.CollectionEnv{{Name: "dev"}}
	c.Root.Folders[0].Requests[0].PostScript = "bru.setVar('a', 1)"
	_, warnings = Marshal(c)
	if len(warnings) != 2 || warnings[0].Code != WarnScriptNotRun || warnings[1].Code != WarnEnvironmentsLost {
		t.Errorf("warnings = %+v", warnings)
	}
}
