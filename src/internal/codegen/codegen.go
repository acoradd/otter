// Package codegen writes the final request as code, one generator per
// language, from a resolve.Preview: the same request Otter sends. Every
// generator handles the seven body types, redirects and the timeout where
// the language allows, and its own escaping. Golden tests cover each
// language and body type.
package codegen

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/resolve"
)

// CodeUnknownLanguage is a language Otter has no generator for.
const CodeUnknownLanguage apperr.Code = "UNKNOWN_LANGUAGE"

// Settings are the request's own sending settings.
type Settings struct {
	FollowRedirects bool
	MaxRedirects    int
	TimeoutMS       int
}

// Header is a header the request sends.
type Header struct {
	Key   string
	Value string
}

// Field is a body field; a file field holds a path.
type Field struct {
	Key         string
	Value       string
	File        bool
	ContentType string
}

// Request is what a generator writes.
type Request struct {
	Method string
	URL    string
	// Headers are those sent, Content-Type included, in order. A multipart
	// Content-Type is left to the library (it adds the boundary).
	Headers  []Header
	BodyType string
	Body     string
	BodyFile string
	Fields   []Field
	Settings
}

// FromPreview is the request a preview sends.
func FromPreview(p resolve.Preview, s Settings) Request {
	r := Request{Method: p.Method, URL: p.URL, BodyType: p.BodyType, Settings: s}
	for _, h := range p.Headers {
		if h.Ignored || h.ReadOnly || (h.Computed && strings.EqualFold(h.Key, "Content-Type")) {
			continue
		}
		r.Headers = append(r.Headers, Header{Key: h.Key, Value: h.Value})
	}
	switch p.BodyType {
	case "json", "xml", "text", "graphql":
		r.Body = p.Body
	case "form-urlencoded":
		r.Body = resolve.EncodeForm(p.BodyFields)
	case "binary":
		r.BodyFile = p.BodyFile
	case "multipart":
		for _, f := range p.BodyFields {
			r.Fields = append(r.Fields, Field{Key: f.Key, Value: f.Value, File: f.File, ContentType: f.ContentType})
		}
	}
	return r
}

// Language is a generator.
type Language struct {
	ID string `json:"id"`
	// Name is the language's own name ("Python requests"): not translated.
	Name string `json:"name"`
	// Extension of a file holding the code.
	Extension string `json:"extension"`
	// Monaco is the editor language that colours it.
	Monaco   string `json:"monaco"`
	generate func(Request) string
}

// Languages are the generators, in the order the panel lists them.
var Languages = []Language{
	{"curl", "cURL (bash)", ".sh", "shell", curlBash},
	{"curl-cmd", "cURL (Windows cmd)", ".cmd", "bat", curlCmd},
	{"powershell", "PowerShell", ".ps1", "powershell", powerShell},
	{"http", "HTTP", ".http", "plaintext", rawHTTP},
	{"fetch", "JavaScript fetch", ".mjs", "javascript", fetchJS},
	{"python", "Python requests", ".py", "python", pythonRequests},
	{"go", "Go net/http", ".go", "go", goHTTP},
	{"java", "Java HttpClient", ".java", "java", javaHTTP},
	{"csharp", "C# HttpClient", ".cs", "csharp", csharpHTTP},
	{"php", "PHP cURL", ".php", "php", phpCurl},
}

// Generate writes the request in a language.
func Generate(lang string, r Request) (string, error) {
	for _, l := range Languages {
		if l.ID == lang {
			return l.generate(r), nil
		}
	}
	return "", apperr.New(CodeUnknownLanguage).With("language", lang)
}

// --- Shared helpers --------------------------------------------------------

func (r Request) header(key string) (string, bool) {
	for _, h := range r.Headers {
		if strings.EqualFold(h.Key, key) {
			return h.Value, true
		}
	}
	return "", false
}

// otherHeaders are the headers but the named ones.
func (r Request) otherHeaders(skip ...string) []Header {
	var out []Header
next:
	for _, h := range r.Headers {
		for _, s := range skip {
			if strings.EqualFold(h.Key, s) {
				continue next
			}
		}
		out = append(out, h)
	}
	return out
}

func (r Request) hasBody() bool { return r.BodyType != "none" && r.BodyType != "" }

func (r Request) textBody() bool {
	switch r.BodyType {
	case "json", "xml", "text", "graphql", "form-urlencoded":
		return true
	}
	return false
}

func seconds(ms int) string {
	return strconv.FormatFloat(float64(ms)/1000, 'f', -1, 64)
}

// jsonString is a double-quoted string literal JSON, JavaScript, Python,
// Java and C# all read the same way.
func jsonString(s string) string {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return strings.TrimSuffix(b.String(), "\n")
}

// baseName is the last element of a path, / or \ separated.
func baseName(p string) string {
	if i := strings.LastIndexAny(p, `/\`); i >= 0 {
		return p[i+1:]
	}
	return p
}

func fileType(f Field) string {
	if f.ContentType != "" {
		return f.ContentType
	}
	return resolve.FileContentType(f.Value)
}

// lines joins with \n and ends with one.
func lines(l ...string) string { return strings.Join(l, "\n") + "\n" }
