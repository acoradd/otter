package bruno

import (
	"bytes"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// Output shapes, in Bruno's order.
type outInfo struct {
	Name string `yaml:"name"`
	Type string `yaml:"type,omitempty"`
	Seq  int    `yaml:"seq,omitempty"`
}

type outKV struct {
	Name     string `yaml:"name"`
	Value    string `yaml:"value"`
	Type     string `yaml:"type,omitempty"`
	Disabled bool   `yaml:"disabled,omitempty"`
}

type outField struct {
	Name        string `yaml:"name"`
	Type        string `yaml:"type"`
	Value       any    `yaml:"value"`
	ContentType string `yaml:"contentType,omitempty"`
	Disabled    bool   `yaml:"disabled,omitempty"`
}

type outFile struct {
	FilePath    string `yaml:"filePath"`
	ContentType string `yaml:"contentType"`
	Selected    bool   `yaml:"selected"`
}

type outBody struct {
	Type string `yaml:"type"`
	Data any    `yaml:"data"`
}

type outDefaults struct {
	Headers   []outKV `yaml:"headers,omitempty"`
	Auth      string  `yaml:"auth"`
	Variables []outKV `yaml:"variables,omitempty"`
}

type outRoot struct {
	OpenCollection string       `yaml:"opencollection"`
	Info           outInfo      `yaml:"info"`
	Request        *outDefaults `yaml:"request,omitempty"`
	Bundled        bool         `yaml:"bundled"`
}

type outFolder struct {
	Info    outInfo      `yaml:"info"`
	Request *outDefaults `yaml:"request,omitempty"`
}

type outHTTP struct {
	Method  string   `yaml:"method"`
	URL     string   `yaml:"url"`
	Headers []outKV  `yaml:"headers,omitempty"`
	Params  []outKV  `yaml:"params,omitempty"`
	Body    *outBody `yaml:"body,omitempty"`
	Auth    string   `yaml:"auth"`
}

type outRuntime struct {
	Scripts []script `yaml:"scripts"`
}

type outSettings struct {
	EncodeURL       bool `yaml:"encodeUrl"`
	Timeout         int  `yaml:"timeout"`
	FollowRedirects bool `yaml:"followRedirects"`
	MaxRedirects    int  `yaml:"maxRedirects"`
}

type outRequest struct {
	Info     outInfo     `yaml:"info"`
	HTTP     outHTTP     `yaml:"http"`
	Runtime  *outRuntime `yaml:"runtime,omitempty"`
	Settings outSettings `yaml:"settings"`
}

type outEnvVar struct {
	Name     string `yaml:"name"`
	Value    string `yaml:"value,omitempty"`
	Secret   bool   `yaml:"secret,omitempty"`
	Disabled bool   `yaml:"disabled,omitempty"`
}

type outEnv struct {
	Name      string      `yaml:"name"`
	Variables []outEnvVar `yaml:"variables"`
}

// Export writes a collection as a Bruno collection folder. Path
// variables become :params; other request variables and ignored headers
// have no Bruno equivalent.
func Export(c store.Collection) (Files, []importexport.Warning) {
	var w importexport.Warnings
	files := Files{}
	root := outRoot{OpenCollection: "1.0.0", Info: outInfo{Name: c.Name}}
	if d := defaultsOf(c.Root, &w); d != nil {
		root.Request = d
	}
	files[RootFile] = marshal(root)
	writeFolder(files, "", c.Root, &w)

	taken := map[string]bool{}
	for _, e := range c.Environments {
		out := outEnv{Name: e.Name, Variables: []outEnvVar{}}
		for _, v := range e.Vars {
			out.Variables = append(out.Variables, outEnvVar{Name: v.Key, Value: v.Value, Secret: v.Secret, Disabled: !v.Enabled})
		}
		files["environments/"+unique(fileName(e.Name), taken)+".yml"] = marshal(out)
	}
	return files, w.List()
}

func defaultsOf(f store.CollectionFolder, w *importexport.Warnings) *outDefaults {
	if len(f.Vars) == 0 && len(f.Headers) == 0 {
		return nil
	}
	d := &outDefaults{Auth: authOf(f.Headers), Headers: headers(f.Headers, w)}
	for _, v := range f.Vars {
		d.Variables = append(d.Variables, outKV{Name: v.Key, Value: v.Value, Disabled: !v.Enabled})
	}
	return d
}

// authOf is "none" when the headers drop an inherited Authorization,
// Bruno's equivalent, else "inherit".
func authOf(list []store.Header) string {
	for _, h := range list {
		if h.Ignore && h.Enabled && strings.EqualFold(h.Key, "Authorization") {
			return "none"
		}
	}
	return "inherit"
}

func headers(list []store.Header, w *importexport.Warnings) []outKV {
	var out []outKV
	for _, h := range list {
		if h.Ignore && h.Enabled && strings.EqualFold(h.Key, "Authorization") {
			continue // auth: none
		}
		if h.Ignore {
			if h.Enabled {
				w.Add(WarnIgnoredHeaderLost)
			}
			continue
		}
		out = append(out, outKV{Name: h.Key, Value: h.Value, Disabled: !h.Enabled})
	}
	return out
}

func writeFolder(files Files, dir string, f store.CollectionFolder, w *importexport.Warnings) {
	taken := map[string]bool{"folder": true, "environments": dir == "", "opencollection": dir == ""}
	for i, sub := range f.Folders {
		name := unique(fileName(sub.Name), taken)
		p := join(dir, name)
		files[p+"/folder.yml"] = marshal(outFolder{Info: outInfo{Name: sub.Name, Type: "folder", Seq: i + 1}, Request: defaultsOf(sub, w)})
		writeFolder(files, p, sub, w)
	}
	for i, r := range f.Requests {
		name := unique(fileName(r.Name), taken)
		files[join(dir, name)+".yml"] = marshal(request(r, i+1, w))
	}
}

var segmentVar = regexp.MustCompile(`/\{\{\s*([\w.\-]+)\s*\}\}`)

func request(r store.CollectionRequest, seq int, w *importexport.Warnings) outRequest {
	e := r.RequestEdit
	out := outRequest{
		Info:     outInfo{Name: r.Name, Type: "http", Seq: seq},
		HTTP:     outHTTP{Method: e.Method, Auth: authOf(e.Headers), Headers: headers(e.Headers, w)},
		Settings: outSettings{EncodeURL: e.EncodeURL, Timeout: e.TimeoutMS, FollowRedirects: e.FollowRedirects, MaxRedirects: e.MaxRedirects},
	}
	values := map[string]store.Var{}
	for _, v := range e.Vars {
		values[v.Key] = v
	}
	// A request variable used as a whole path segment is a :param.
	base, query, hasQuery := strings.Cut(e.URL, "?")
	used := map[string]bool{}
	base = segmentVar.ReplaceAllStringFunc(base, func(s string) string {
		n := segmentVar.FindStringSubmatch(s)[1]
		v, ok := values[n]
		if !ok {
			return s // an environment or folder variable: kept
		}
		if !used[n] {
			used[n] = true
			out.HTTP.Params = append(out.HTTP.Params, outKV{Name: n, Value: v.Value, Type: "path"})
		}
		return "/:" + n
	})
	out.HTTP.URL = base
	if hasQuery {
		out.HTTP.URL += "?" + query
	}
	for _, q := range importexport.QueryParams(e) {
		k, v := q.Key, q.Value
		if k == "" {
			continue
		}
		if uk, err := url.QueryUnescape(k); err == nil {
			k = uk
		}
		if uv, err := url.QueryUnescape(v); err == nil {
			v = uv
		}
		out.HTTP.Params = append(out.HTTP.Params, outKV{Name: k, Value: v, Type: "query", Disabled: !q.Enabled})
	}
	for _, v := range e.Vars {
		if !used[v.Key] {
			w.Add(WarnVarsLost, "level", "request")
			break
		}
	}

	switch e.BodyType {
	case store.BodyJSON, store.BodyXML, store.BodyText:
		t := map[string]string{store.BodyJSON: "json", store.BodyXML: "xml", store.BodyText: "text"}[e.BodyType]
		out.HTTP.Body = &outBody{Type: t, Data: e.Body}
	case store.BodyGraphQL:
		data := map[string]string{"query": e.Body}
		if strings.TrimSpace(e.GraphQLVariables) != "" {
			data["variables"] = e.GraphQLVariables
		}
		out.HTTP.Body = &outBody{Type: "graphql", Data: data}
	case store.BodyForm, store.BodyMultipart:
		if e.BodyType == store.BodyForm {
			list := []outKV{}
			for _, f := range e.BodyFields {
				list = append(list, outKV{Name: f.Key, Value: f.Value, Disabled: !f.Enabled})
			}
			out.HTTP.Body = &outBody{Type: "form-urlencoded", Data: list}
			break
		}
		list := []outField{}
		for _, f := range e.BodyFields {
			field := outField{Name: f.Key, Type: "text", Value: f.Value, ContentType: f.ContentType, Disabled: !f.Enabled}
			if f.File {
				field.Type, field.Value = "file", []string{}
				if f.Value != "" {
					field.Value = []string{f.Value}
				}
			}
			list = append(list, field)
		}
		out.HTTP.Body = &outBody{Type: "multipart-form", Data: list}
	case store.BodyBinaryFile:
		out.HTTP.Body = &outBody{Type: "file", Data: []outFile{{FilePath: e.BodyFile, ContentType: "", Selected: true}}}
	}
	var scripts []script
	if strings.TrimSpace(e.PreScript) != "" {
		scripts = append(scripts, script{Type: "before-request", Code: e.PreScript})
	}
	if strings.TrimSpace(e.PostScript) != "" {
		scripts = append(scripts, script{Type: "after-response", Code: e.PostScript})
	}
	if len(scripts) > 0 {
		out.Runtime = &outRuntime{Scripts: scripts}
	}
	return out
}

func marshal(v any) []byte {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	_ = enc.Encode(v)
	_ = enc.Close()
	return b.Bytes()
}

func join(dir, name string) string {
	if dir == "" {
		return name
	}
	return dir + "/" + name
}

var unsafeChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// maxName keeps file names short enough for every file system (255 bytes),
// the ".yml" and a " (2)" included.
const maxName = 120

// fileName makes a name safe as a file name.
func fileName(name string) string {
	n := strings.Trim(unsafeChars.ReplaceAllString(name, "-"), " .-")
	for len(n) > maxName {
		_, size := utf8.DecodeLastRuneInString(n)
		n = n[:len(n)-size]
	}
	n = strings.TrimRight(n, " .-")
	if n == "" {
		return "untitled"
	}
	return n
}

// unique returns name, or "name (2)"… when taken in the folder (case
// ignored: Windows and macOS file systems), and takes it.
func unique(name string, taken map[string]bool) string {
	out := name
	for i := 2; taken[strings.ToLower(out)]; i++ {
		out = name + " (" + strconv.Itoa(i) + ")"
	}
	taken[strings.ToLower(out)] = true
	return out
}
