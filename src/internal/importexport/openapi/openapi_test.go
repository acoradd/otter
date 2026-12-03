package openapi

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

func find(t *testing.T, f store.CollectionFolder, key string) store.CollectionRequest {
	t.Helper()
	for _, r := range f.Requests {
		if r.Key == key {
			return r
		}
	}
	t.Fatalf("no request %q in %s", key, f.Name)
	return store.CollectionRequest{}
}

func TestIs(t *testing.T) {
	if !Is(read(t, "petstore.yaml")) || !Is(read(t, "swagger.json")) {
		t.Error("documents not told")
	}
	if Is([]byte(`{"info":{"schema":"postman"}}`)) || Is([]byte("openapi: 2.0")) || Is([]byte("not: [yaml")) {
		t.Error("false positive")
	}
}

func TestParseOpenAPI3(t *testing.T) {
	c, warnings, err := Parse(read(t, "petstore.yaml"), "")
	if err != nil {
		t.Fatal(err)
	}
	if c.Name != "Petstore" {
		t.Errorf("name = %q", c.Name)
	}
	secrets := []store.EnvVar{{Key: "apiKey", Secret: true, Enabled: true}, {Key: "token", Secret: true, Enabled: true}, {Key: "accessToken", Secret: true, Enabled: true}}
	want := []store.CollectionEnv{
		{Name: "Production", Vars: append([]store.EnvVar{{Key: "baseUrl", Value: "https://eu.petstore.test/v1", Enabled: true}}, secrets...)},
		{Name: "localhost:8080", Vars: append([]store.EnvVar{{Key: "baseUrl", Value: "http://localhost:8080/v1", Enabled: true}}, secrets...)},
	}
	if !reflect.DeepEqual(c.Environments, want) {
		t.Errorf("environments = %+v", c.Environments)
	}
	root := c.Root
	if !reflect.DeepEqual(root.Headers, []store.Header{{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true}}) {
		t.Errorf("root headers = %+v", root.Headers)
	}
	if len(root.Folders) != 2 || root.Folders[0].Name != "store" || root.Folders[1].Name != "pets" {
		t.Fatalf("folders = %+v", root.Folders)
	}
	pets := root.Folders[1]

	list := find(t, pets, "GET /pets")
	if list.Name != "List pets" || list.URL != "{{baseUrl}}/pets?status=available" {
		t.Errorf("list = %q %q", list.Name, list.URL)
	}
	if !reflect.DeepEqual(list.DisabledParams, []store.QueryParam{{Key: "limit", At: 0}}) {
		t.Errorf("an optional query parameter is there, turned off: %+v", list.DisabledParams)
	}
	if !reflect.DeepEqual(list.Headers, []store.Header{{Key: "X-Trace-Id", Value: ""}}) {
		t.Errorf("an optional header parameter is disabled: %+v", list.Headers)
	}

	create := find(t, pets, "POST /pets")
	if create.Name != "createPet" || create.BodyType != store.BodyJSON {
		t.Errorf("create = %+v", create)
	}
	wantBody := "{\n  \"born\": \"2024-01-01\",\n  \"name\": \"Rex\",\n  \"parent\": null,\n  \"tags\": [\n    {\n      \"label\": \"string\"\n    }\n  ]\n}"
	if create.Body != wantBody {
		t.Errorf("generated body =\n%s", create.Body)
	}

	get := find(t, pets, "GET /pets/{petId}")
	if get.URL != "{{baseUrl}}/pets/{{petId}}" || !reflect.DeepEqual(get.Vars, []store.Var{{Key: "petId", Value: "42", Enabled: true}}) {
		t.Errorf("get = %q %+v", get.URL, get.Vars)
	}
	if !reflect.DeepEqual(get.Headers, []store.Header{{Key: "Authorization", Ignore: true, Enabled: true}}) {
		t.Errorf("security: [] removes the inherited auth: %+v", get.Headers)
	}

	put := find(t, pets, "PUT /pets/{petId}")
	if put.BodyType != store.BodyXML || put.Body != "<NewPet>\n  <born>2024-01-01</born>\n  <name>Rex</name>\n  <parent></parent>\n  <tags>\n    <label>string</label>\n  </tags>\n</NewPet>" {
		t.Errorf("xml body =\n%s", put.Body)
	}

	photo := find(t, pets, "POST /pets/{petId}/photo")
	if !reflect.DeepEqual(photo.Headers, []store.Header{{Key: "Authorization", Ignore: true, Enabled: true}, {Key: "X-API-Key", Value: "{{apiKey}}", Enabled: true}}) {
		t.Errorf("photo headers = %+v", photo.Headers)
	}
	if photo.BodyType != store.BodyMultipart || !reflect.DeepEqual(photo.BodyFields, []store.BodyField{
		{Key: "caption", Value: "Rex", Enabled: true}, {Key: "file", File: true, Enabled: true},
	}) {
		t.Errorf("photo fields = %+v", photo.BodyFields)
	}

	order := find(t, root.Folders[0], "POST /store/orders")
	if order.BodyType != store.BodyJSON || order.Body != "{\n  \"petId\": 42,\n  \"quantity\": 1\n}" ||
		!reflect.DeepEqual(order.Headers, []store.Header{{Key: "Content-Type", Value: "application/vnd.shop+json", Enabled: true}}) {
		t.Errorf("order = %+v", order.RequestEdit)
	}

	health := find(t, root, "GET /health")
	if !reflect.DeepEqual(health.Headers, []store.Header{{Key: "Authorization", Value: "Bearer {{accessToken}}", Enabled: true}}) {
		t.Errorf("health headers = %+v", health.Headers)
	}

	wantWarnings := []importexport.Warning{
		{Code: WarnOAuthManual, Params: map[string]string{"scheme": "oauth"}, Count: 1},
	}
	if !reflect.DeepEqual(warnings, wantWarnings) {
		t.Errorf("warnings = %+v", warnings)
	}
}

func TestParseSwagger2(t *testing.T) {
	c, warnings, err := Parse(read(t, "swagger.json"), "https://legacy.test/docs/swagger.json")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Environments) != 1 || c.Environments[0].Name != "legacy.test" || c.Environments[0].Vars[0].Value != "http://legacy.test/api" {
		t.Errorf("environments = %+v", c.Environments)
	}
	user := find(t, c.Root.Folders[0], "PUT /users/{id}")
	if user.URL != "{{baseUrl}}/users/{{id}}?api_key={{apiKey}}" || user.Vars[0].Value != "7" {
		t.Errorf("user = %q %+v", user.URL, user.Vars)
	}
	if user.BodyType != store.BodyJSON || user.Body != "{\n  \"admin\": true,\n  \"name\": \"string\"\n}" {
		t.Errorf("user body = %s %q", user.BodyType, user.Body)
	}
	avatar := find(t, c.Root, "POST /avatar")
	if avatar.URL != "{{baseUrl}}/avatar" || !reflect.DeepEqual(avatar.Headers, []store.Header{{Key: "Authorization", Value: "Basic {{basicAuth}}", Enabled: true}}) {
		t.Errorf("avatar = %q %+v", avatar.URL, avatar.Headers)
	}
	if avatar.BodyType != store.BodyMultipart || !reflect.DeepEqual(avatar.BodyFields, []store.BodyField{
		{Key: "image", File: true, Enabled: true}, {Key: "alt", Value: "me", Enabled: true},
	}) {
		t.Errorf("avatar fields = %+v", avatar.BodyFields)
	}
	if len(warnings) != 0 {
		t.Errorf("warnings = %+v", warnings)
	}
}

func TestNoServer(t *testing.T) {
	c, warnings, err := Parse([]byte("openapi: 3.1.0\ninfo: {title: T}\nservers: [{url: /api}]\npaths: {}\n"), "")
	if err != nil {
		t.Fatal(err)
	}
	if len(c.Environments) != 1 || c.Environments[0].Vars[0].Value != "/api" || warnings[0].Code != WarnRelativeServer {
		t.Errorf("relative server without a source: %+v %+v", c.Environments, warnings)
	}
	c, _, _ = Parse([]byte("openapi: 3.1.0\ninfo: {title: T}\nservers: [{url: /api}]\npaths: {}\n"), "https://x.test/spec/openapi.yaml")
	if c.Environments[0].Vars[0].Value != "https://x.test/api" {
		t.Errorf("relative server against its URL: %+v", c.Environments)
	}
	c, warnings, _ = Parse([]byte(`{"openapi":"3.0.0","info":{"title":"T"},"paths":{}}`), "")
	if len(c.Environments) != 0 || c.Root.Vars[0].Key != "baseUrl" || warnings[0].Code != WarnNoServer {
		t.Errorf("no server: %+v %+v", c.Root.Vars, warnings)
	}
	if _, _, err := Parse([]byte("openapi: [oops"), ""); err == nil {
		t.Error("invalid YAML")
	}
}
