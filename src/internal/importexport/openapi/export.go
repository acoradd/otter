package openapi

import (
	"bytes"
	"encoding/json"
	"net/url"
	"reflect"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// ExportOptions shape an OpenAPI export.
type ExportOptions struct {
	// YAML writes YAML, else JSON.
	YAML bool
	// Examples puts request bodies as examples.
	Examples bool
	// Servers writes the environments as servers.
	Servers bool
}

// Ordered types keep the document in the usual order.
type document struct {
	OpenAPI    string                       `json:"openapi" yaml:"openapi"`
	Info       info                         `json:"info" yaml:"info"`
	Servers    []serverOut                  `json:"servers,omitempty" yaml:"servers,omitempty"`
	Tags       []tag                        `json:"tags,omitempty" yaml:"tags,omitempty"`
	Paths      map[string]map[string]*opOut `json:"paths" yaml:"paths"`
	Components *components                  `json:"components,omitempty" yaml:"components,omitempty"`
	Security   []map[string][]string        `json:"security,omitempty" yaml:"security,omitempty"`
}

type info struct {
	Title   string `json:"title" yaml:"title"`
	Version string `json:"version" yaml:"version"`
}

type serverOut struct {
	URL         string `json:"url" yaml:"url"`
	Description string `json:"description,omitempty" yaml:"description,omitempty"`
}

type tag struct {
	Name string `json:"name" yaml:"name"`
}

type components struct {
	SecuritySchemes map[string]securityScheme `json:"securitySchemes" yaml:"securitySchemes"`
}

type securityScheme struct {
	Type   string `json:"type" yaml:"type"`
	Scheme string `json:"scheme" yaml:"scheme"`
}

type opOut struct {
	Tags        []string               `json:"tags,omitempty" yaml:"tags,omitempty"`
	Summary     string                 `json:"summary,omitempty" yaml:"summary,omitempty"`
	Parameters  []paramOut             `json:"parameters,omitempty" yaml:"parameters,omitempty"`
	RequestBody *bodyOut               `json:"requestBody,omitempty" yaml:"requestBody,omitempty"`
	Security    *[]map[string][]string `json:"security,omitempty" yaml:"security,omitempty"`
	Responses   map[string]response    `json:"responses" yaml:"responses"`
}

type response struct {
	Description string `json:"description" yaml:"description"`
}

type paramOut struct {
	Name     string         `json:"name" yaml:"name"`
	In       string         `json:"in" yaml:"in"`
	Required bool           `json:"required,omitempty" yaml:"required,omitempty"`
	Schema   map[string]any `json:"schema" yaml:"schema"`
	Example  any            `json:"example,omitempty" yaml:"example,omitempty"`
}

type bodyOut struct {
	Content map[string]mediaOut `json:"content" yaml:"content"`
}

type mediaOut struct {
	Schema  map[string]any `json:"schema" yaml:"schema"`
	Example any            `json:"example,omitempty" yaml:"example,omitempty"`
}

var (
	leadingVar = regexp.MustCompile(`^\{\{\s*([\w.\-]+)\s*\}\}`)
	pathVar    = regexp.MustCompile(`\{\{\s*([\w.\-]+)\s*\}\}`)
)

// skippedHeaders are described elsewhere in OpenAPI (media types, security).
var skippedHeaders = map[string]bool{"accept": true, "content-type": true, "authorization": true}

// Export writes a collection as OpenAPI 3.1. Folders become tags,
// requests operations (the same method and path merged).
func Export(c store.Collection, opts ExportOptions) ([]byte, []importexport.Warning) {
	var w importexport.Warnings
	doc := document{OpenAPI: "3.1.0", Info: info{Title: c.Name, Version: "1.0.0"}, Paths: map[string]map[string]*opOut{}}
	x := exporter{doc: &doc, w: &w, opts: opts, origins: map[string]bool{}, prefixVars: map[string]bool{}, schemes: map[string]securityScheme{}}
	// The root's auth is the document's; operations say when they differ.
	x.rootSecurity = x.security(layer(nil, c.Root.Headers))
	doc.Security = x.rootSecurity
	x.folder(c.Root, nil, nil)

	if opts.Servers {
		seen := map[string]bool{}
		for _, e := range c.Environments {
			for _, v := range e.Vars {
				if x.prefixVars[v.Key] && v.Enabled && v.Value != "" && !seen[v.Value] {
					seen[v.Value] = true
					doc.Servers = append(doc.Servers, serverOut{URL: v.Value, Description: e.Name})
				}
			}
		}
		for _, o := range sortedKeys(x.origins) {
			if !seen[o] {
				seen[o] = true
				doc.Servers = append(doc.Servers, serverOut{URL: o})
			}
		}
	}
	if len(x.schemes) > 0 {
		doc.Components = &components{SecuritySchemes: x.schemes}
	}
	if x.merged > 0 {
		w.AddN(WarnMergedOperations, x.merged)
	}

	var out []byte
	if opts.YAML {
		var b bytes.Buffer
		enc := yaml.NewEncoder(&b)
		enc.SetIndent(2)
		_ = enc.Encode(doc)
		_ = enc.Close()
		out = b.Bytes()
	} else {
		out, _ = json.MarshalIndent(doc, "", "  ")
		out = append(out, '\n')
	}
	return out, w.List()
}

type exporter struct {
	doc        *document
	w          *importexport.Warnings
	opts       ExportOptions
	origins    map[string]bool // absolute origins of request URLs
	prefixVars map[string]bool // variables a URL starts with ({{baseUrl}})
	schemes    map[string]securityScheme
	tags       map[string]bool
	merged     int
	// rootSecurity is the document's security requirement.
	rootSecurity []map[string][]string
}

// security maps an Authorization header to a security requirement,
// declaring its scheme.
func (x *exporter) security(headers []store.Header) []map[string][]string {
	for _, h := range headers {
		if !strings.EqualFold(h.Key, "Authorization") {
			continue
		}
		switch strings.ToLower(strings.SplitN(strings.TrimSpace(h.Value), " ", 2)[0]) {
		case "bearer":
			x.schemes["bearerAuth"] = securityScheme{Type: "http", Scheme: "bearer"}
			return []map[string][]string{{"bearerAuth": {}}}
		case "basic":
			x.schemes["basicAuth"] = securityScheme{Type: "http", Scheme: "basic"}
			return []map[string][]string{{"basicAuth": {}}}
		}
	}
	return nil
}

func (x *exporter) folder(f store.CollectionFolder, path []string, inherited []store.Header) {
	headers := layer(inherited, f.Headers)
	if len(f.Vars) > 0 {
		x.w.Add(WarnVariablesLost)
	}
	countIgnored(f.Headers, x.w)
	tagName := strings.Join(path, " / ")
	for _, r := range f.Requests {
		x.request(r, tagName, headers)
	}
	for _, sub := range f.Folders {
		x.folder(sub, append(append([]string{}, path...), sub.Name), headers)
	}
}

func countIgnored(headers []store.Header, w *importexport.Warnings) {
	for _, h := range headers {
		if h.Ignore && h.Enabled {
			w.Add(WarnIgnoredHeaderLost)
		}
	}
}

// layer puts a folder's or request's headers over the inherited ones.
func layer(base, own []store.Header) []store.Header {
	out := append([]store.Header{}, base...)
	for _, h := range own {
		if !h.Enabled {
			continue
		}
		kept := out[:0]
		for _, b := range out {
			if !strings.EqualFold(b.Key, h.Key) {
				kept = append(kept, b)
			}
		}
		out = kept
		if !h.Ignore {
			out = append(out, h)
		}
	}
	return out
}

func (x *exporter) request(r store.CollectionRequest, tagName string, inherited []store.Header) {
	e := r.RequestEdit
	if strings.TrimSpace(e.URL) == "" {
		x.w.Add(WarnRequestWithoutPath)
		return
	}
	if strings.TrimSpace(e.PreScript) != "" {
		x.w.Add(WarnScriptLost, "kind", "prerequest")
	}
	if strings.TrimSpace(e.PostScript) != "" {
		x.w.Add(WarnScriptLost, "kind", "post")
	}
	countIgnored(e.Headers, x.w)

	raw, _, _ := strings.Cut(e.URL, "?")
	path := raw
	if mm := leadingVar.FindStringSubmatch(raw); mm != nil {
		x.prefixVars[mm[1]] = true
		path = raw[len(mm[0]):]
	} else if u, err := url.Parse(raw); err == nil && u.Scheme != "" && u.Host != "" {
		x.origins[u.Scheme+"://"+u.Host] = true
		path = u.EscapedPath()
		if p, err := url.PathUnescape(path); err == nil {
			path = p
		}
	}
	if !strings.HasPrefix(path, "/") {
		path = "/" + path
	}
	values := map[string]string{}
	for _, v := range e.Vars {
		values[v.Key] = v.Value
	}
	var params []paramOut
	path = pathVar.ReplaceAllStringFunc(path, func(s string) string {
		n := pathVar.FindStringSubmatch(s)[1]
		p := paramOut{Name: n, In: "path", Required: true, Schema: map[string]any{"type": "string"}}
		if v := values[n]; v != "" {
			p.Example = v
		}
		params = append(params, p)
		return "{" + n + "}"
	})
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
		p := paramOut{Name: k, In: "query", Schema: map[string]any{"type": "string"}}
		if v != "" && !pathVar.MatchString(v) {
			p.Example = v
		}
		params = append(params, p)
	}
	effective := layer(inherited, e.Headers)
	var security *[]map[string][]string
	if own := x.security(effective); !reflect.DeepEqual(own, x.rootSecurity) {
		if own == nil {
			own = []map[string][]string{}
		}
		security = &own
	}
	for _, h := range effective {
		lower := strings.ToLower(h.Key)
		if skippedHeaders[lower] {
			continue
		}
		p := paramOut{Name: h.Key, In: "header", Schema: map[string]any{"type": "string"}}
		if h.Value != "" && !pathVar.MatchString(h.Value) {
			p.Example = h.Value
		}
		params = append(params, p)
	}

	op := &opOut{Summary: r.Name, Parameters: params, Security: security, Responses: map[string]response{"default": {Description: "Response"}}}
	if tagName != "" {
		op.Tags = []string{tagName}
		x.addTag(tagName)
	}
	if body := x.body(e); body != nil {
		op.RequestBody = body
	}

	method := strings.ToLower(e.Method)
	item := x.doc.Paths[path]
	if item == nil {
		item = map[string]*opOut{}
		x.doc.Paths[path] = item
	}
	if prev, ok := item[method]; ok {
		x.merged++
		mergeOp(prev, op)
		return
	}
	item[method] = op
}

func (x *exporter) addTag(name string) {
	if x.tags == nil {
		x.tags = map[string]bool{}
	}
	if !x.tags[name] {
		x.tags[name] = true
		x.doc.Tags = append(x.doc.Tags, tag{Name: name})
	}
}

// mergeOp adds to an operation the parameters and media types of another
// request with the same method and path.
func mergeOp(into, from *opOut) {
	have := map[string]bool{}
	for _, p := range into.Parameters {
		have[p.In+"\x00"+p.Name] = true
	}
	for _, p := range from.Parameters {
		if !have[p.In+"\x00"+p.Name] {
			into.Parameters = append(into.Parameters, p)
		}
	}
	if from.RequestBody != nil {
		if into.RequestBody == nil {
			into.RequestBody = from.RequestBody
		} else {
			for k, v := range from.RequestBody.Content {
				if _, ok := into.RequestBody.Content[k]; !ok {
					into.RequestBody.Content[k] = v
				}
			}
		}
	}
	if into.Security == nil {
		into.Security = from.Security
	}
}

func (x *exporter) body(e store.RequestEdit) *bodyOut {
	media := ""
	var mt mediaOut
	for _, h := range e.Headers {
		if strings.EqualFold(h.Key, "Content-Type") && h.Enabled && !h.Ignore && !pathVar.MatchString(h.Value) {
			media = strings.TrimSpace(h.Value)
		}
	}
	if e.BodyType == store.BodyGraphQL { // a JSON body: {"query", "variables"}
		ex := map[string]any{"query": e.Body}
		var vars any
		if json.Unmarshal([]byte(e.GraphQLVariables), &vars) == nil {
			ex["variables"] = vars
		}
		e.BodyType, e.Body = store.BodyJSON, ""
		if b, err := json.Marshal(ex); err == nil {
			e.Body = string(b)
		}
	}
	switch e.BodyType {
	case store.BodyNone:
		return nil
	case store.BodyJSON:
		if media == "" {
			media = "application/json"
		}
		var v any
		if json.Unmarshal([]byte(e.Body), &v) == nil {
			mt.Schema = inferSchema(v)
			if x.opts.Examples {
				mt.Example = v
			}
		} else {
			mt.Schema = map[string]any{}
			if x.opts.Examples && strings.TrimSpace(e.Body) != "" {
				mt.Example = e.Body // holds {{variables}}: kept as text
			}
		}
	case store.BodyXML, store.BodyText:
		if media == "" {
			media = map[string]string{store.BodyXML: "application/xml", store.BodyText: "text/plain"}[e.BodyType]
		}
		mt.Schema = map[string]any{"type": "string"}
		if x.opts.Examples && e.Body != "" {
			mt.Example = e.Body
		}
	case store.BodyForm, store.BodyMultipart:
		media = "application/x-www-form-urlencoded"
		if e.BodyType == store.BodyMultipart {
			media = "multipart/form-data"
		}
		props := map[string]any{}
		example := map[string]any{}
		for _, f := range e.BodyFields {
			if f.File {
				props[f.Key] = map[string]any{"type": "string", "format": "binary"}
				continue
			}
			props[f.Key] = map[string]any{"type": "string"}
			if f.Value != "" {
				example[f.Key] = f.Value
			}
		}
		mt.Schema = map[string]any{"type": "object", "properties": props}
		if x.opts.Examples && len(example) > 0 {
			mt.Example = example
		}
	case store.BodyBinaryFile:
		if media == "" {
			media = "application/octet-stream"
		}
		mt.Schema = map[string]any{"type": "string", "format": "binary"}
	}
	return &bodyOut{Content: map[string]mediaOut{media: mt}}
}

// inferSchema describes a JSON value.
func inferSchema(v any) map[string]any {
	switch x := v.(type) {
	case map[string]any:
		props := map[string]any{}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			props[k] = inferSchema(x[k])
		}
		return map[string]any{"type": "object", "properties": props}
	case []any:
		if len(x) == 0 {
			return map[string]any{"type": "array", "items": map[string]any{}}
		}
		return map[string]any{"type": "array", "items": inferSchema(x[0])}
	case string:
		return map[string]any{"type": "string"}
	case float64:
		if x == float64(int64(x)) {
			return map[string]any{"type": "integer"}
		}
		return map[string]any{"type": "number"}
	case bool:
		return map[string]any{"type": "boolean"}
	}
	return map[string]any{"type": "null"}
}
