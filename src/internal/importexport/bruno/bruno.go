// Package bruno reads and writes Bruno collections in the YAML
// OpenCollection format (Bruno 3 and later): a folder with
// opencollection.yml, a folder.yml per folder, one .yml per request and
// environments/*.yml.
package bruno

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"path"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// changesRequest finds a script that changes the request (Bruno's req API).
var changesRequest = regexp.MustCompile(`\breq\.set[A-Z]\w*\s*\(`)

// RootFile marks the root of a collection.
const RootFile = "opencollection.yml"

// Warning codes.
const (
	WarnScriptNotRun = "SCRIPT_NOT_CONVERTED" // kind: test, folder, hooks
	// WarnPreScriptChangesRequest: a pre-request script calls req.set…;
	// Otter's sets variables the request uses, it does not change it.
	WarnPreScriptChangesRequest = "PRE_SCRIPT_CHANGES_REQUEST"
	WarnAssertions              = "ASSERTIONS_NOT_CONVERTED"
	WarnAuthNotSupported        = "AUTH_NOT_SUPPORTED" // type
	WarnBasicAuthVars           = "BASIC_AUTH_VARIABLES"
	WarnExamplesSkipped         = "EXAMPLES_SKIPPED" // saved examples (responses)
	WarnDocsSkipped             = "DOCS_SKIPPED"
	WarnGraphQLAsJSON           = "GRAPHQL_AS_JSON"
	WarnRequestUnsupported      = "REQUEST_NOT_SUPPORTED" // type: grpc, ws…
	WarnInvalidFile             = "FILE_SKIPPED"          // path: a file that does not parse
	WarnIgnoredHeaderLost       = "IGNORED_HEADER_LOST"
	WarnVarsLost                = "VARIABLES_LOST" // level: request
)

// Files is a collection folder in memory: slash paths relative to its root.
type Files map[string][]byte

// Root finds the collection in a set of files (a folder or a zip, read
// whole): the folder holding opencollection.yml, the shallowest one. It
// returns the files relative to it.
func Root(files Files) (Files, bool) {
	best := ""
	found := false
	for p := range files {
		if path.Base(p) != RootFile {
			continue
		}
		dir := path.Dir(p)
		if dir == "." {
			dir = ""
		}
		if !found || strings.Count(dir, "/") < strings.Count(best, "/") {
			best, found = dir, true
		}
	}
	if !found {
		return nil, false
	}
	out := Files{}
	prefix := ""
	if best != "" {
		prefix = best + "/"
	}
	for p, b := range files {
		if strings.HasPrefix(p, prefix) {
			out[strings.TrimPrefix(p, prefix)] = b
		}
	}
	return out, true
}

// IsBruLang tells an older Bruno collection, in .bru files.
func IsBruLang(files Files) bool {
	for p := range files {
		if path.Base(p) == "bruno.json" || strings.HasSuffix(p, ".bru") {
			return true
		}
	}
	return false
}

// --- YAML shapes ------------------------------------------------------------

type kv struct {
	Name        string `yaml:"name"`
	Value       any    `yaml:"value,omitempty"`
	Type        string `yaml:"type,omitempty"`
	Description string `yaml:"description,omitempty"`
	Disabled    bool   `yaml:"disabled,omitempty"`
	Enabled     *bool  `yaml:"enabled,omitempty"`
	Secret      bool   `yaml:"secret,omitempty"`
	ContentType string `yaml:"contentType,omitempty"`
}

func (v kv) on() bool { return !v.Disabled && (v.Enabled == nil || *v.Enabled) }

type script struct {
	Type string `yaml:"type"`
	Code string `yaml:"code"`
}

type defaults struct {
	Headers   []kv      `yaml:"headers,omitempty"`
	Auth      any       `yaml:"auth,omitempty"`
	Variables []kv      `yaml:"variables,omitempty"`
	Scripts   []script  `yaml:"scripts,omitempty"`
	Settings  yaml.Node `yaml:"settings,omitempty"`
}

type info struct {
	Name string `yaml:"name"`
	Type string `yaml:"type,omitempty"`
	Seq  *int   `yaml:"seq,omitempty"`
}

type rootFile struct {
	Info    info      `yaml:"info"`
	Request *defaults `yaml:"request"`
	Docs    any       `yaml:"docs"`
}

type folderFile struct {
	Info    info      `yaml:"info"`
	Request *defaults `yaml:"request"`
	Docs    any       `yaml:"docs"`
}

type requestFile struct {
	Info struct {
		Name string `yaml:"name"`
		Type string `yaml:"type"`
		Seq  *int   `yaml:"seq"`
	} `yaml:"info"`
	HTTP *struct {
		Method  string `yaml:"method"`
		URL     string `yaml:"url"`
		Headers []kv   `yaml:"headers"`
		Params  []kv   `yaml:"params"`
		Body    *struct {
			Type string `yaml:"type"`
			Data any    `yaml:"data"`
		} `yaml:"body"`
		Auth any `yaml:"auth"`
	} `yaml:"http"`
	Runtime *struct {
		Variables  []kv     `yaml:"variables"`
		Scripts    []script `yaml:"scripts"`
		Assertions []any    `yaml:"assertions"`
	} `yaml:"runtime"`
	Settings *struct {
		EncodeURL       *bool `yaml:"encodeUrl"`
		Timeout         *int  `yaml:"timeout"`
		FollowRedirects *bool `yaml:"followRedirects"`
		MaxRedirects    *int  `yaml:"maxRedirects"`
	} `yaml:"settings"`
	Examples []any `yaml:"examples"`
	Docs     any   `yaml:"docs"`
}

type envFile struct {
	Name      string `yaml:"name"`
	Variables []kv   `yaml:"variables"`
}

// --- Import -----------------------------------------------------------------

// Parse reads a collection rooted at opencollection.yml.
func Parse(files Files) (store.Collection, []importexport.Warning, error) {
	var root rootFile
	if err := yaml.Unmarshal(files[RootFile], &root); err != nil {
		return store.Collection{}, nil, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "yaml")
	}
	p := &parser{files: files}
	name := strings.TrimSpace(root.Info.Name)
	if name == "" {
		name = "Bruno"
	}
	top := p.folder("", name, root.Request, inherited{})
	c := store.Collection{Name: name, Root: top, Environments: p.environments()}
	if p.examples > 0 {
		p.w.AddN(WarnExamplesSkipped, p.examples)
	}
	if p.docs > 0 || root.Docs != nil {
		p.w.AddN(WarnDocsSkipped, max(p.docs, 1))
	}
	return c, p.w.List(), nil
}

type parser struct {
	files          Files
	w              importexport.Warnings
	examples, docs int
}

// inherited is the auth a folder passes down.
type inherited struct {
	header bool   // an Authorization (or API key) header is set above
	query  string // an API key for the query, "name=value"
}

type entry struct {
	seq  int
	has  bool
	name string
}

// order sorts by seq (those with one first), then by name.
func order[T any](items []T, key func(T) entry) {
	sort.SliceStable(items, func(i, j int) bool {
		a, b := key(items[i]), key(items[j])
		if a.has != b.has {
			return a.has
		}
		if a.has && a.seq != b.seq {
			return a.seq < b.seq
		}
		return strings.ToLower(a.name) < strings.ToLower(b.name)
	})
}

// folder reads the folder at dir ("" for the root) and everything below.
func (p *parser) folder(dir, name string, d *defaults, in inherited) store.CollectionFolder {
	f := store.CollectionFolder{Name: name, Vars: []store.Var{}, Headers: []store.Header{}, Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{}}
	sub := in
	if d != nil {
		for _, v := range d.Variables {
			f.Vars = append(f.Vars, store.Var{Key: v.Name, Value: scalar(v.Value), Enabled: v.on()})
		}
		for _, h := range d.Headers {
			f.Headers = append(f.Headers, store.Header{Key: h.Name, Value: scalar(h.Value), Enabled: h.on()})
		}
		var headers []store.Header
		headers, sub = p.auth(d.Auth, in)
		f.Headers = append(f.Headers, headers...)
		for _, h := range d.Headers {
			if strings.EqualFold(h.Name, "Authorization") && h.on() {
				sub.header = true // an auth written as a header
			}
		}
		for _, s := range d.Scripts {
			if strings.TrimSpace(s.Code) != "" {
				p.w.Add(WarnScriptNotRun, "kind", "folder")
			}
		}
	}

	type sortedFolder struct {
		e entry
		f store.CollectionFolder
	}
	type sortedRequest struct {
		e entry
		r store.CollectionRequest
	}
	var folders []sortedFolder
	var requests []sortedRequest
	for _, child := range p.children(dir) {
		if child.dir {
			if dir == "" && (child.name == "environments" || child.name == "node_modules" || strings.HasPrefix(child.name, ".")) {
				continue
			}
			var ff folderFile
			sub2 := path.Join(dir, child.name)
			if b, ok := p.files[path.Join(sub2, "folder.yml")]; ok {
				if err := yaml.Unmarshal(b, &ff); err != nil {
					p.w.Add(WarnInvalidFile, "path", path.Join(sub2, "folder.yml"))
				}
			}
			if ff.Docs != nil {
				p.docs++
			}
			n := strings.TrimSpace(ff.Info.Name)
			if n == "" {
				n = child.name
			}
			e := entry{name: n}
			if ff.Info.Seq != nil {
				e.seq, e.has = *ff.Info.Seq, true
			}
			folders = append(folders, sortedFolder{e, p.folder(sub2, n, ff.Request, sub)})
			continue
		}
		if !strings.HasSuffix(child.name, ".yml") || child.name == "folder.yml" || (dir == "" && child.name == RootFile) {
			continue
		}
		full := path.Join(dir, child.name)
		var rf requestFile
		if err := yaml.Unmarshal(p.files[full], &rf); err != nil {
			p.w.Add(WarnInvalidFile, "path", full)
			continue
		}
		if rf.HTTP == nil {
			t := rf.Info.Type
			if t == "" {
				t = "unknown"
			}
			p.w.Add(WarnRequestUnsupported, "type", t)
			continue
		}
		r := p.request(rf, strings.TrimSuffix(child.name, ".yml"), sub)
		e := entry{name: r.Name}
		if rf.Info.Seq != nil {
			e.seq, e.has = *rf.Info.Seq, true
		}
		requests = append(requests, sortedRequest{e, r})
	}
	order(folders, func(s sortedFolder) entry { return s.e })
	order(requests, func(s sortedRequest) entry { return s.e })
	for _, s := range folders {
		f.Folders = append(f.Folders, s.f)
	}
	for _, s := range requests {
		f.Requests = append(f.Requests, s.r)
	}
	return f
}

type child struct {
	name string
	dir  bool
}

// children lists the direct files and folders of dir.
func (p *parser) children(dir string) []child {
	prefix := ""
	if dir != "" {
		prefix = dir + "/"
	}
	seen := map[string]bool{}
	var out []child
	for f := range p.files {
		if !strings.HasPrefix(f, prefix) {
			continue
		}
		rest := strings.TrimPrefix(f, prefix)
		name, more, isDir := strings.Cut(rest, "/")
		_ = more
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, child{name: name, dir: isDir})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].name < out[j].name })
	return out
}

var pathParam = regexp.MustCompile(`/:([A-Za-z_][\w.\-]*)`)

func (p *parser) request(rf requestFile, fileName string, in inherited) store.CollectionRequest {
	h := rf.HTTP
	e := store.RequestEdit{
		Method: strings.ToUpper(strings.TrimSpace(h.Method)), URL: h.URL, BodyType: store.BodyNone,
		EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []store.Var{}, Headers: []store.Header{}, BodyFields: []store.BodyField{},
	}
	if e.Method == "" {
		e.Method = "GET"
	}
	name := strings.TrimSpace(rf.Info.Name)
	if name == "" {
		name = fileName
	}

	// :param segments become {{param}}, their values request variables.
	values := map[string]kv{}
	var query []string
	at := 0 // the place among the query parameters
	for _, prm := range h.Params {
		switch prm.Type {
		case "path":
			values[prm.Name] = prm
		case "query":
			if !prm.on() {
				e.DisabledParams = append(e.DisabledParams, store.QueryParam{Key: url.QueryEscape(prm.Name), Value: scalar(prm.Value), At: at})
			} else {
				query = append(query, url.QueryEscape(prm.Name)+"="+scalar(prm.Value))
			}
			at++
		}
	}
	base, rawQuery, hasQuery := strings.Cut(e.URL, "?")
	base = pathParam.ReplaceAllStringFunc(base, func(s string) string {
		n := s[2:]
		v := values[n]
		e.Vars = append(e.Vars, store.Var{Key: n, Value: scalar(v.Value), Enabled: true})
		return "/{{" + n + "}}"
	})
	switch {
	case hasQuery:
		e.URL = base + "?" + rawQuery
	case len(query) > 0:
		e.URL = base + "?" + strings.Join(query, "&")
	default:
		e.URL = base
	}

	for _, hd := range h.Headers {
		e.Headers = append(e.Headers, store.Header{Key: hd.Name, Value: scalar(hd.Value), Enabled: hd.on()})
	}
	headers, own := p.auth(h.Auth, in)
	e.Headers = append(e.Headers, headers...)
	if own.query != "" {
		e.URL = addQuery(e.URL, own.query)
	}
	if h.Body != nil {
		p.body(h.Body.Type, h.Body.Data, &e)
	}
	if rt := rf.Runtime; rt != nil {
		for _, v := range rt.Variables {
			e.Vars = append(e.Vars, store.Var{Key: v.Name, Value: scalar(v.Value), Enabled: v.on()})
		}
		var pre, post []string
		for _, s := range rt.Scripts {
			if strings.TrimSpace(s.Code) == "" {
				continue
			}
			switch s.Type {
			case "after-response":
				post = append(post, s.Code)
			case "before-request":
				pre = append(pre, s.Code)
				if changesRequest.MatchString(s.Code) {
					p.w.Add(WarnPreScriptChangesRequest)
				}
			case "tests":
				p.w.Add(WarnScriptNotRun, "kind", "test")
			default:
				p.w.Add(WarnScriptNotRun, "kind", "hooks")
			}
		}
		e.PreScript = strings.Join(pre, "\n\n")
		e.PostScript = strings.Join(post, "\n\n")
		if len(rt.Assertions) > 0 {
			p.w.Add(WarnAssertions)
		}
	}
	if s := rf.Settings; s != nil {
		if s.EncodeURL != nil {
			e.EncodeURL = *s.EncodeURL
		}
		if s.FollowRedirects != nil {
			e.FollowRedirects = *s.FollowRedirects
		}
		if s.MaxRedirects != nil && *s.MaxRedirects >= 0 && *s.MaxRedirects <= 100 {
			e.MaxRedirects = *s.MaxRedirects
		}
		// 0 is no timeout in Bruno: Otter keeps its default.
		if s.Timeout != nil && *s.Timeout > 0 {
			e.TimeoutMS = min(*s.Timeout, 3_600_000)
		}
	}
	if len(rf.Examples) > 0 {
		p.examples++
	}
	if rf.Docs != nil {
		p.docs++
	}
	return store.CollectionRequest{Name: name, RequestEdit: e}
}

func (p *parser) body(kind string, data any, e *store.RequestEdit) {
	switch kind {
	case "json", "xml", "text", "sparql":
		s := scalar(data)
		if s == "" {
			return
		}
		e.Body = s
		e.BodyType = map[string]string{"json": store.BodyJSON, "xml": store.BodyXML}[kind]
		if e.BodyType == "" {
			e.BodyType = store.BodyText
		}
	case "form-urlencoded", "multipart-form":
		e.BodyType = store.BodyForm
		if kind == "multipart-form" {
			e.BodyType = store.BodyMultipart
		}
		for _, f := range fields(data) {
			field := store.BodyField{Key: f.Name, ContentType: f.ContentType, Enabled: f.on()}
			if f.Type == "file" && kind == "multipart-form" {
				field.File = true
				field.Value = firstPath(f.Value)
			} else {
				field.Value = scalar(f.Value)
			}
			e.BodyFields = append(e.BodyFields, field)
		}
	case "file":
		e.BodyType = store.BodyBinaryFile
		list, _ := data.([]any)
		var chosen map[string]any
		for _, item := range list {
			m, _ := item.(map[string]any)
			if chosen == nil || m["selected"] == true {
				chosen = m
			}
			if m["selected"] == true {
				break
			}
		}
		if chosen != nil {
			e.BodyFile = scalar(chosen["filePath"])
			if ct := scalar(chosen["contentType"]); ct != "" {
				e.Headers = append(e.Headers, store.Header{Key: "Content-Type", Value: ct, Enabled: true})
			}
		}
	case "graphql":
		m, _ := data.(map[string]any)
		payload := map[string]any{"query": scalar(m["query"])}
		var vars any
		if s := scalar(m["variables"]); strings.TrimSpace(s) != "" && json.Unmarshal([]byte(s), &vars) == nil {
			payload["variables"] = vars
		}
		out, _ := json.MarshalIndent(payload, "", "  ")
		e.BodyType, e.Body = store.BodyJSON, string(out)
		p.w.Add(WarnGraphQLAsJSON)
	}
}

// fields reads a list of form fields.
func fields(data any) []kv {
	b, err := yaml.Marshal(data)
	if err != nil {
		return nil
	}
	var out []kv
	_ = yaml.Unmarshal(b, &out)
	return out
}

func firstPath(v any) string {
	switch x := v.(type) {
	case string:
		return x
	case []any:
		if len(x) > 0 {
			return scalar(x[0])
		}
	}
	return ""
}

// auth maps an auth block: inherit keeps the parent's, none removes it.
func (p *parser) auth(a any, in inherited) ([]store.Header, inherited) {
	var m map[string]any
	switch x := a.(type) {
	case nil:
		return nil, in
	case string:
		if x == "inherit" {
			return nil, in
		}
		m = map[string]any{"type": x}
	case map[string]any:
		m = x
	default:
		return nil, in
	}
	get := func(k string) string {
		if v, ok := m[k]; ok {
			return scalar(v)
		}
		if nested, ok := m[scalar(m["type"])].(map[string]any); ok { // basic: {username, password}
			return scalar(nested[k])
		}
		return ""
	}
	switch t := scalar(m["type"]); t {
	case "inherit":
		return nil, in
	case "none", "":
		if in.header {
			return []store.Header{{Key: "Authorization", Ignore: true, Enabled: true}}, inherited{}
		}
		return nil, inherited{}
	case "bearer":
		return []store.Header{{Key: "Authorization", Value: "Bearer " + get("token"), Enabled: true}}, inherited{header: true}
	case "basic":
		user, pass := get("username"), get("password")
		if strings.Contains(user+pass, "{{") {
			p.w.Add(WarnBasicAuthVars)
			return []store.Header{{Key: "Authorization", Value: "Basic {{basicAuth}}", Enabled: true}}, inherited{header: true}
		}
		return []store.Header{{Key: "Authorization", Value: "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)), Enabled: true}}, inherited{header: true}
	case "apikey":
		key, value := get("key"), get("value")
		if key == "" {
			key = "X-API-Key"
		}
		if get("placement") == "query" {
			return nil, inherited{query: url.QueryEscape(key) + "=" + value}
		}
		return []store.Header{{Key: key, Value: value, Enabled: true}}, inherited{header: true}
	default:
		p.w.Add(WarnAuthNotSupported, "type", t)
		return nil, in
	}
}

func addQuery(u, pair string) string {
	if strings.Contains(u, "?") {
		return u + "&" + pair
	}
	return u + "?" + pair
}

func (p *parser) environments() []store.CollectionEnv {
	var names []string
	for f := range p.files {
		if strings.HasPrefix(f, "environments/") && strings.HasSuffix(f, ".yml") && !strings.Contains(strings.TrimPrefix(f, "environments/"), "/") {
			names = append(names, f)
		}
	}
	sort.Strings(names)
	envs := []store.CollectionEnv{}
	for _, f := range names {
		var ef envFile
		if err := yaml.Unmarshal(p.files[f], &ef); err != nil {
			p.w.Add(WarnInvalidFile, "path", f)
			continue
		}
		env := store.CollectionEnv{Name: strings.TrimSpace(ef.Name), Vars: []store.EnvVar{}}
		if env.Name == "" {
			env.Name = strings.TrimSuffix(path.Base(f), ".yml")
		}
		for _, v := range ef.Variables {
			env.Vars = append(env.Vars, store.EnvVar{Key: v.Name, Value: scalar(v.Value), Secret: v.Secret, Enabled: v.on()})
		}
		envs = append(envs, env)
	}
	return envs
}

// scalar writes a YAML value as text.
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	case []any, map[string]any:
		b, _ := json.Marshal(x)
		return string(b)
	}
	b, _ := json.Marshal(v)
	return strings.Trim(string(b), `"`)
}
