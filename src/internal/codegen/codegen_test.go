package codegen

import (
	"flag"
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

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport/curl"
	"github.com/acoradd/otter/src/internal/resolve"
)

var update = flag.Bool("update", false, "rewrite the golden files")

// cases are the requests every language is checked on.
func cases() map[string]Request {
	headers := func(extra ...Header) []Header {
		return append([]Header{
			{"Authorization", "Bearer tok'en\"x"},
			{"Accept", "*/*"},
			{"Accept-Encoding", "gzip, deflate, br"},
		}, extra...)
	}
	return map[string]Request{
		"get": {
			Method: "GET", URL: "https://api.test/v1/users?page=2&q=a%20b", BodyType: "none", Headers: headers(),
			Settings: Settings{FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000},
		},
		"json": {
			Method: "POST", URL: "https://api.test/v1/users", BodyType: "json",
			Body:     "{\n  \"name\": \"Ada \\\"the\\\" Lovelace\",\n  \"note\": \"it's $HOME & 100% <ok> \\\\ é\"\n}",
			Headers:  headers(Header{"Content-Type", "application/json"}),
			Settings: Settings{FollowRedirects: true, MaxRedirects: 5, TimeoutMS: 2500},
		},
		"form": {
			Method: "POST", URL: "https://api.test/login", BodyType: "form-urlencoded", Body: "user=ada&pass=p%26ss+word",
			Headers:  []Header{{"Content-Type", "application/x-www-form-urlencoded"}},
			Settings: Settings{FollowRedirects: false, TimeoutMS: 30000},
		},
		"multipart": {
			Method: "POST", URL: "https://api.test/upload", BodyType: "multipart",
			Fields: []Field{
				{Key: "name", Value: "Ada"},
				{Key: "avatar", Value: "/home/ada/me.png", File: true},
				{Key: "meta", Value: `{"a":1}`, ContentType: "application/json"},
			},
			Headers:  []Header{{"X-Upload", "1"}},
			Settings: Settings{FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 60000},
		},
		"binary": {
			Method: "PUT", URL: "https://api.test/files/export.bin", BodyType: "binary", BodyFile: `C:\data\export.bin`,
			Headers:  []Header{{"Content-Type", "application/octet-stream"}},
			Settings: Settings{FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000},
		},
		"kept-variables": {
			Method: "DELETE", URL: "{{baseUrl}}/items/{{id}}?tags[]=a", BodyType: "none",
			Headers:  []Header{{"Authorization", "Bearer {{token}}"}, {"X-Empty", ""}},
			Settings: Settings{FollowRedirects: false},
		},
	}
}

func TestGolden(t *testing.T) {
	for name, r := range cases() {
		for _, lang := range Languages {
			t.Run(name+"/"+lang.ID, func(t *testing.T) {
				got, err := Generate(lang.ID, r)
				if err != nil {
					t.Fatal(err)
				}
				path := filepath.Join("testdata", name, lang.ID+lang.Extension)
				if *update {
					os.MkdirAll(filepath.Dir(path), 0o755)
					if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				want, err := os.ReadFile(path)
				if err != nil {
					t.Fatalf("%v (run go test ./internal/codegen -update)", err)
				}
				if got != string(want) {
					t.Errorf("%s differs from the golden file:\n%s", path, got)
				}
			})
		}
	}
}

func TestUnknownLanguage(t *testing.T) {
	_, err := Generate("cobol", Request{})
	if apperr.CodeOf(err) != CodeUnknownLanguage {
		t.Fatalf("error = %v", err)
	}
}

// The generated curl commands read back to the same request.
func TestCurlRoundTrip(t *testing.T) {
	for name, r := range cases() {
		for _, lang := range []string{"curl", "curl-cmd"} {
			t.Run(name+"/"+lang, func(t *testing.T) {
				code, _ := Generate(lang, r)
				back, err := curl.Parse(code)
				if err != nil {
					t.Fatalf("%v\n%s", err, code)
				}
				if back.URL != r.URL || back.Method != methodAsCurl(r) || back.FollowRedirects != r.FollowRedirects {
					t.Errorf("read back %s %s follow=%v\n%s", back.Method, back.URL, back.FollowRedirects, code)
				}
				for _, h := range r.Headers {
					if !strings.EqualFold(h.Key, "Content-Type") && !hasHeader(back.Headers, h) {
						t.Errorf("header %+v lost: %+v", h, back.Headers)
					}
				}
				switch r.BodyType {
				case "json":
					if back.Body != r.Body {
						t.Errorf("body %q, want %q", back.Body, r.Body)
					}
				case "binary":
					if back.BodyFile != r.BodyFile {
						t.Errorf("file %q", back.BodyFile)
					}
				case "multipart":
					if len(back.Fields) != len(r.Fields) {
						t.Errorf("fields %+v", back.Fields)
					}
				}
			})
		}
	}
}

func methodAsCurl(r Request) string { return r.Method }

func hasHeader(list []curl.Header, h Header) bool {
	for _, x := range list {
		if strings.EqualFold(x.Key, h.Key) && x.Value == h.Value {
			return true
		}
	}
	return false
}

// The bash command, run for real, sends what Otter sends.
func TestCurlBashRuns(t *testing.T) {
	if _, err := exec.LookPath("curl"); err != nil {
		t.Skip("curl not installed")
	}
	if _, err := exec.LookPath("bash"); err != nil {
		t.Skip("bash not installed")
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
	}))
	defer srv.Close()

	dir := t.TempDir()
	avatar := filepath.Join(dir, "me.png")
	os.WriteFile(avatar, []byte("PNG"), 0o644)

	for _, name := range []string{"json", "form", "multipart"} {
		t.Run(name, func(t *testing.T) {
			r := cases()[name]
			r.URL = strings.Replace(r.URL, "https://api.test", srv.URL, 1)
			for i := range r.Fields {
				if r.Fields[i].File {
					r.Fields[i].Value = avatar
				}
			}
			code, _ := Generate("curl", r)
			cmd := exec.Command("bash", "-c", code)
			cmd.Env = append(os.Environ(), "NO_PROXY=*", "no_proxy=*")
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
			case "multipart":
				_, params, _ := mime.ParseMediaType(g.header.Get("Content-Type"))
				mr := multipart.NewReader(strings.NewReader(string(g.body)), params["boundary"])
				var parts []string
				for {
					p, err := mr.NextPart()
					if err != nil {
						break
					}
					data, _ := io.ReadAll(p)
					parts = append(parts, p.FormName()+"="+string(data)+"|"+p.Header.Get("Content-Type"))
				}
				want := []string{"name=Ada|", "avatar=PNG|image/png", `meta={"a":1}|application/json`}
				if !reflect.DeepEqual(parts, want) {
					t.Errorf("parts %q", parts)
				}
			}
		})
	}
}

func valueOf(headers []Header, key string) string {
	for _, h := range headers {
		if h.Key == key {
			return h.Value
		}
	}
	return ""
}

func TestFromPreview(t *testing.T) {
	p := resolve.Resolve(resolve.Input{OS: "linux", Request: &resolve.Request{
		Method: "POST", URL: "https://api.test/u", BodyType: "multipart",
		Fields:  []resolve.Field{{Key: "a", Value: "1", Enabled: true}},
		Headers: []resolve.Header{{Key: "Accept", Ignore: true, Enabled: true}, {Key: "X-A", Value: "1", Enabled: true}},
	}})
	r := FromPreview(p, Settings{FollowRedirects: true, MaxRedirects: 3, TimeoutMS: 100})
	var keys []string
	for _, h := range r.Headers {
		keys = append(keys, h.Key)
	}
	// No ignored header, no computed one (Host, Content-Length, the multipart Content-Type).
	if want := []string{"User-Agent", "Accept-Encoding", "X-A"}; !reflect.DeepEqual(keys, want) {
		t.Errorf("headers = %v, want %v", keys, want)
	}
	if len(r.Fields) != 1 || r.MaxRedirects != 3 {
		t.Errorf("request = %+v", r)
	}
}
