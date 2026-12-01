package codegen

import (
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

// runner runs a generated program, or says why it cannot here.
type runner struct {
	lang string
	file string
	cmd  func(path string) *exec.Cmd
	skip func() string
}

var runners = []runner{
	{"go", "main.go", func(p string) *exec.Cmd { return exec.Command("go", "run", p) }, func() string { return lookPath("go") }},
	{"fetch", "request.mjs", func(p string) *exec.Cmd { return exec.Command("node", p) }, func() string { return lookPath("node") }},
	{"python", "request.py", func(p string) *exec.Cmd { return exec.Command("python3", p) }, func() string {
		if err := exec.Command("python3", "-c", "import requests").Run(); err != nil {
			return "python3 with requests not installed"
		}
		return ""
	}},
}

func lookPath(name string) string {
	if _, err := exec.LookPath(name); err != nil {
		return name + " not installed"
	}
	return ""
}

// TestGeneratedCodeRuns runs the generated programs against a local server:
// each must send what Otter sends.
func TestGeneratedCodeRuns(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles and runs programs")
	}
	type got struct {
		method string
		header http.Header
		body   []byte
	}
	received := make(chan got, 1)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		received <- got{r.Method, r.Header.Clone(), body}
		io.WriteString(w, "ok")
	}))
	defer srv.Close()
	dir := t.TempDir()
	avatar := filepath.Join(dir, "me.png")
	os.WriteFile(avatar, []byte("PNG"), 0o644)

	for _, rn := range runners {
		for _, name := range []string{"json", "form", "multipart"} {
			t.Run(rn.lang+"/"+name, func(t *testing.T) {
				if why := rn.skip(); why != "" {
					t.Skip(why)
				}
				r := cases()[name]
				r.URL = strings.Replace(r.URL, "https://api.test", srv.URL, 1)
				for i := range r.Fields {
					if r.Fields[i].File {
						r.Fields[i].Value = avatar
					}
				}
				code, _ := Generate(rn.lang, r)
				path := filepath.Join(t.TempDir(), rn.file)
				os.WriteFile(path, []byte(code), 0o644)
				cmd := rn.cmd(path)
				cmd.Env = append(os.Environ(), "NO_PROXY=*", "no_proxy=*", "HTTP_PROXY=", "HTTPS_PROXY=", "http_proxy=", "https_proxy=")
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("%v: %s\n%s", err, out, code)
				}
				g := <-received
				if g.method != r.Method || g.header.Get("Authorization") != valueOf(r.Headers, "Authorization") {
					t.Errorf("method %s, Authorization %q", g.method, g.header.Get("Authorization"))
				}
				switch name {
				case "json", "form":
					if string(g.body) != r.Body {
						t.Errorf("body %q\nwant %q", g.body, r.Body)
					}
					if ct := g.header.Get("Content-Type"); ct != valueOf(r.Headers, "Content-Type") {
						t.Errorf("Content-Type %q", ct)
					}
				case "multipart":
					_, params, _ := mime.ParseMediaType(g.header.Get("Content-Type"))
					mr := multipart.NewReader(strings.NewReader(string(g.body)), params["boundary"])
					parts := map[string]string{}
					for {
						p, err := mr.NextPart()
						if err != nil {
							break
						}
						data, _ := io.ReadAll(p)
						parts[p.FormName()] = string(data) + "|" + p.FileName()
					}
					want := map[string]string{"name": "Ada|", "avatar": "PNG|me.png", "meta": `{"a":1}|`}
					if !reflect.DeepEqual(parts, want) {
						t.Errorf("parts %q", parts)
					}
				}
			})
		}
	}
}
