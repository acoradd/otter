package syncdir

import (
	"reflect"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

func req(uid, name, method, url string) store.CollectionRequest {
	return store.CollectionRequest{UID: uid, Name: name, RequestEdit: store.RequestEdit{
		Method: method, URL: url, BodyType: store.BodyNone, EncodeURL: true, FollowRedirects: true,
		MaxRedirects: 10, TimeoutMS: 30000, Vars: []store.Var{}, Headers: []store.Header{}, BodyFields: []store.BodyField{},
	}}
}

func folder(uid, name string, folders []store.CollectionFolder, reqs ...store.CollectionRequest) store.CollectionFolder {
	if folders == nil {
		folders = []store.CollectionFolder{}
	}
	if reqs == nil {
		reqs = []store.CollectionRequest{}
	}
	return store.CollectionFolder{UID: uid, Name: name, Vars: []store.Var{}, Headers: []store.Header{}, Folders: folders, Requests: reqs}
}

func sampleTree() Tree {
	post := req("r1", "POST /users/:id", "POST", "{{baseUrl}}/users/{{id}}?x=1")
	post.BodyType, post.Body = store.BodyJSON, "{\n  \"name\": \"Ada\"\n}"
	post.Headers = []store.Header{{Key: "X-Trace", Value: "{{$uuid}}", Enabled: true}, {Key: "Accept", Ignore: true, Enabled: true}}
	post.Vars = []store.Var{{Key: "id", Value: "42", Enabled: false}}
	post.PreScript = "bru.setVar('n', uuid());\nconsole.log(req.url);"
	post.PostScript = `bru.setVar("id", res.body.id)`
	post.DisabledParams = []store.QueryParam{{Key: "debug", Value: "1", At: 1}}
	post.EncodeURL, post.FollowRedirects, post.MaxRedirects, post.TimeoutMS = false, false, 3, 5000
	up := req("r2", "Upload", "POST", "/files")
	up.BodyType = store.BodyMultipart
	up.BodyFields = []store.BodyField{{Key: "doc", File: true, Value: "/tmp/a b.pdf", ContentType: "application/pdf", Enabled: true}, {Key: "note", Value: "a: b", Enabled: false}}
	bin := req("r3", "Raw", "PUT", "/raw")
	bin.BodyType, bin.BodyFile = store.BodyBinaryFile, "C:\\data\\x.bin"
	gql := req("r7", "Me", "POST", "/graphql")
	gql.BodyType, gql.Body, gql.GraphQLVariables = store.BodyGraphQL, "query Me {\n  me { id }\n}", "{\"a\": 1}"
	txt := req("r4", "trailing  ", "POST", "/t")
	txt.BodyType, txt.Body = store.BodyText, "line with space \nnext"
	users := folder("f1", "Users", []store.CollectionFolder{folder("f2", "Admin", nil, req("r5", "Ban", "DELETE", "/ban"))}, post, req("r6", "users", "GET", "/u"))
	users.Vars = []store.Var{{Key: "tenant", Value: "acme", Enabled: true}}
	users.Headers = []store.Header{{Key: "Authorization", Value: "Bearer {{token}}", Enabled: true}}
	return Tree{
		Name: "Shop",
		Root: store.CollectionFolder{Folders: []store.CollectionFolder{users, folder("f3", "Files: a/b", nil, up, bin, txt, gql), folder("f4", "environments", nil)}},
		Envs: []store.CollectionEnv{
			{Name: "dev", Color: "green", Vars: []store.EnvVar{{Key: "baseUrl", Value: "http://localhost", Enabled: true}, {Key: "token", Secret: true, Enabled: true}}},
			{Name: "prod/eu", Vars: []store.EnvVar{}},
		},
	}
}

func TestRenderThenBuild(t *testing.T) {
	want := sampleTree()
	files := Render(want)
	set := map[string][]byte{}
	var paths []string
	for _, f := range files {
		set[f.Path] = f.Data
		paths = append(paths, f.Path)
	}
	wantPaths := []string{
		"otter.yml", "Users/folder.yml", "Users/POST -users--id.yml", "Users/users.yml",
		"Users/Admin/folder.yml", "Users/Admin/Ban.yml",
		"Files- a-b/folder.yml", "Files- a-b/Upload.yml", "Files- a-b/Raw.yml", "Files- a-b/trailing.yml", "Files- a-b/Me.yml",
		"environments (2)/folder.yml", "environments/dev.yml", "environments/prod-eu.yml",
	}
	if !reflect.DeepEqual(paths, wantPaths) {
		t.Errorf("paths:\n%q\nwant\n%q", paths, wantPaths)
	}
	got, problems := Build(set)
	if len(problems) != 0 {
		t.Fatalf("problems %+v", problems)
	}
	want.Root.Name = "Shop"
	want.Root.Vars, want.Root.Headers, want.Root.Requests = []store.Var{}, []store.Header{}, []store.CollectionRequest{}
	if !reflect.DeepEqual(got.Root, want.Root) {
		t.Errorf("root:\n got %+v\nwant %+v", got.Root, want.Root)
	}
	if !reflect.DeepEqual(got.Envs, want.Envs) || got.Name != "Shop" {
		t.Errorf("envs %+v", got.Envs)
	}

	// Rendering is stable: the same tree gives the same bytes.
	again := Render(got)
	for i := range files {
		if string(again[i].Data) != string(files[i].Data) {
			t.Errorf("%s differs:\n%s\n---\n%s", files[i].Path, files[i].Data, again[i].Data)
		}
	}
}

func TestRequestFileIsReadable(t *testing.T) {
	q := sampleTree().Root.Folders[0].Requests[0]
	got := string(EncodeRequest(q))
	want := `uid: r1
name: POST /users/:id
method: POST
url: '{{baseUrl}}/users/{{id}}?x=1'
disabledParams:
  - {key: debug, value: "1", at: 1}
vars:
  - {key: id, value: "42", enabled: false}
headers:
  - {key: X-Trace, value: '{{$uuid}}'}
  - {key: Accept, ignore: true}
body:
  type: json
  text: |-
    {
      "name": "Ada"
    }
scripts:
  pre: |-
    bru.setVar('n', uuid());
    console.log(req.url);
  post: bru.setVar("id", res.body.id)
settings:
  encodeUrl: false
  followRedirects: false
  maxRedirects: 3
  timeoutMs: 5000
`
	if got != want {
		t.Errorf("got:\n%s", got)
	}
	if s := string(EncodeEnv(sampleTree().Envs[0])); strings.Contains(s, "value: \"\"") || !strings.Contains(s, "{key: token, secret: true}") {
		t.Errorf("a secret is written without its value:\n%s", s)
	}
}

func TestBuildProblemsAndOrder(t *testing.T) {
	set := map[string][]byte{
		"otter.yml":          []byte("otter: 1\nname: W\norder: [B, A]\n"),
		"A/folder.yml":       []byte("uid: a\nname: A\norder: [z]\n"),
		"A/z.yml":            []byte("uid: z\nname: Z\n"),
		"A/b.yml":            []byte("uid: b\nname: B\n"),
		"A/broken.yml":       []byte("<<<<<<< HEAD\nuid: c\n=======\nuid: d\n>>>>>>> other\n"),
		"A/bad.yml":          []byte("uid: [\n"),
		"B/Hand made/x.yml":  []byte("uid: x\nname: X\n"),
		"stray.yml":          []byte("uid: s\n"),
		"environments/e.yml": []byte("name: e\nvars:\n  - {key: k, value: v}\n"),
	}
	got, problems := Build(set)
	var names []string
	for _, f := range got.Root.Folders {
		names = append(names, f.Name)
		for _, sub := range f.Folders {
			names = append(names, " "+sub.Name+"("+sub.UID+")")
			for _, q := range sub.Requests {
				names = append(names, "  "+q.Name)
			}
		}
		for _, q := range f.Requests {
			names = append(names, "  "+q.Name)
		}
	}
	if want := []string{"B", " Hand made()", "  X", "A", "  Z", "  B"}; !reflect.DeepEqual(names, want) {
		t.Errorf("tree %q", names)
	}
	codes := map[string]string{}
	for _, p := range problems {
		codes[p.Path] = p.Code
	}
	want := map[string]string{"A/broken.yml": ProblemConflict, "A/bad.yml": ProblemInvalid, "stray.yml": ProblemOutside}
	if !reflect.DeepEqual(codes, want) {
		t.Errorf("problems %+v", codes)
	}
	if len(got.Envs) != 1 || got.Envs[0].Vars[0].Value != "v" {
		t.Errorf("envs %+v", got.Envs)
	}
}

func TestSafeName(t *testing.T) {
	for in, want := range map[string]string{
		"GET /users/:id": "GET -users--id", "  spaced. ": "spaced", "CON": "CON_", "nul.txt": "nul.txt_",
		"": "_", ".hidden": "_.hidden", "a\tb": "a-b", "Ünïcode ✓": "Ünïcode ✓",
	} {
		if got := SafeName(in); got != want {
			t.Errorf("SafeName(%q) = %q, want %q", in, got, want)
		}
	}
	n := namer{}
	if a, b, c := n.take("Users"), n.take("users"), n.take("USERS"); a != "Users" || b != "users (2)" || c != "USERS (3)" {
		t.Errorf("collisions: %q %q %q", a, b, c)
	}
}
