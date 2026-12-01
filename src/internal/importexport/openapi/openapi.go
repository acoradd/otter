// Package openapi reads OpenAPI 3.0, 3.1 and Swagger 2.0 documents (YAML
// or JSON) into a collection, and writes a collection as OpenAPI 3.1
// (docs/specs/scope-v1.md, section 12).
package openapi

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/url"
	"regexp"
	"sort"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// Warning codes.
const (
	WarnOAuthManual        = "OAUTH_MANUAL"              // scheme: OAuth2 / OpenID Connect, the token is set by hand
	WarnAuthNotSupported   = "AUTH_NOT_SUPPORTED"        // type
	WarnExternalRef        = "EXTERNAL_REF"              // ref: a $ref to another file, left out
	WarnOptionalQuerySkip  = "OPTIONAL_QUERY_SKIPPED"    // optional query parameters left out of URLs
	WarnNoServer           = "NO_SERVER"                 // no server: set baseUrl by hand
	WarnRelativeServer     = "RELATIVE_SERVER"           // url: a server URL relative to the document
	WarnMergedOperations   = "MERGED_OPERATIONS"         // export: requests with the same method and path, merged
	WarnScriptLost         = "SCRIPT_NOT_CONVERTED"      // kind: post
	WarnIgnoredHeaderLost  = "IGNORED_HEADER_LOST"       // export
	WarnVariablesLost      = "VARIABLE_INHERITANCE_LOST" // export
	WarnRequestWithoutPath = "REQUEST_WITHOUT_URL"       // export: a request with no URL, left out
)

var methods = []string{"get", "put", "post", "delete", "options", "head", "patch", "trace"}

// Is tells an OpenAPI or Swagger document, in YAML or JSON.
func Is(data []byte) bool {
	var probe struct {
		OpenAPI string `yaml:"openapi"`
		Swagger string `yaml:"swagger"`
	}
	if yaml.Unmarshal(data, &probe) != nil {
		return false
	}
	return strings.HasPrefix(probe.OpenAPI, "3.") || strings.HasPrefix(probe.Swagger, "2.")
}

// Hash fingerprints a document: an unchanged document needs no resync.
func Hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Parse reads a document. source is the URL it came from, "" for a file:
// relative server URLs are resolved against it.
func Parse(data []byte, source string) (store.Collection, []importexport.Warning, error) {
	var raw any
	if err := yaml.Unmarshal(data, &raw); err != nil {
		return store.Collection{}, nil, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "yaml")
	}
	doc, ok := normalize(raw).(map[string]any)
	if !ok {
		return store.Collection{}, nil, apperr.New(importexport.CodeInvalidFile).With("reason", "openapi")
	}
	p := &parser{doc: doc, source: source, swagger: str(doc["swagger"]) != ""}
	if !p.swagger && !strings.HasPrefix(str(doc["openapi"]), "3.") {
		return store.Collection{}, nil, apperr.New(importexport.CodeInvalidFile).With("reason", "openapi")
	}
	c := p.collection()
	return c, p.w.List(), nil
}

type parser struct {
	doc     map[string]any
	source  string
	swagger bool
	w       importexport.Warnings
	schemes map[string]scheme
	// optionalQuery counts optional query parameters left out.
	optionalQuery int
}

// scheme is a security scheme mapped to a header or a query parameter.
type scheme struct {
	header, value string // header name and value, or
	query         string // "name={{var}}" for the query
	variable      string // the variable it uses
	ok            bool
}

func (p *parser) collection() store.Collection {
	title := strings.TrimSpace(str(m(p.doc["info"])["title"]))
	if title == "" {
		title = "OpenAPI"
	}
	root := store.CollectionFolder{Name: title, Vars: []store.Var{}, Headers: []store.Header{}, Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{}}
	c := store.Collection{Name: title, Environments: []store.CollectionEnv{}}

	p.schemes = p.securitySchemes()
	rootScheme := p.requirement(p.doc["security"])
	if s, ok := p.schemes[rootScheme]; ok && s.header != "" {
		root.Headers = append(root.Headers, store.Header{Key: s.header, Value: s.value, Enabled: true})
	}

	var secretVars []string
	seen := map[string]bool{}
	for _, name := range sortedKeys(p.schemes) {
		if v := p.schemes[name].variable; v != "" && !seen[v] {
			seen[v] = true
			secretVars = append(secretVars, v)
		}
	}
	for _, s := range p.servers() {
		vars := []store.EnvVar{{Key: "baseUrl", Value: s.url, Enabled: true}}
		for _, v := range secretVars {
			vars = append(vars, store.EnvVar{Key: v, Secret: true, Enabled: true})
		}
		c.Environments = append(c.Environments, store.CollectionEnv{Name: s.name, Vars: vars})
	}
	if len(c.Environments) == 0 {
		p.w.Add(WarnNoServer)
		root.Vars = append(root.Vars, store.Var{Key: "baseUrl", Value: "", Enabled: true})
	}

	folders := map[string]int{}
	paths := m(p.doc["paths"])
	for _, path := range sortedKeys(paths) {
		item := p.resolve(paths[path])
		common := list(item["parameters"])
		for _, method := range methods {
			op, ok := item[method].(map[string]any)
			if !ok {
				continue
			}
			r := p.operation(path, method, op, common, rootScheme)
			tag := ""
			if tags := list(op["tags"]); len(tags) > 0 {
				tag = strings.TrimSpace(str(tags[0]))
			}
			if tag == "" {
				root.Requests = append(root.Requests, r)
				continue
			}
			i, ok := folders[tag]
			if !ok {
				i = len(root.Folders)
				folders[tag] = i
				root.Folders = append(root.Folders, store.CollectionFolder{Name: tag, Vars: []store.Var{}, Headers: []store.Header{}, Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{}})
			}
			root.Folders[i].Requests = append(root.Folders[i].Requests, r)
		}
	}
	// Folders in the order of the document's tags, then the others.
	order := map[string]int{}
	for i, t := range list(p.doc["tags"]) {
		order[str(m(t)["name"])] = i + 1
	}
	sort.SliceStable(root.Folders, func(i, j int) bool {
		oi, oj := order[root.Folders[i].Name], order[root.Folders[j].Name]
		if oi == 0 || oj == 0 {
			return oi != 0 && oj == 0
		}
		return oi < oj
	})
	if p.optionalQuery > 0 {
		p.w.AddN(WarnOptionalQuerySkip, p.optionalQuery)
	}
	c.Root = root
	return c
}

// Key is the resync key of an operation: method and path.
func Key(method, path string) string { return strings.ToUpper(method) + " " + path }

var pathParam = regexp.MustCompile(`\{([^{}]+)\}`)

func (p *parser) operation(path, method string, op map[string]any, common []any, rootScheme string) store.CollectionRequest {
	e := store.RequestEdit{
		Method: strings.ToUpper(method), BodyType: store.BodyNone, EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []store.Var{}, Headers: []store.Header{}, BodyFields: []store.BodyField{},
	}
	name := strings.TrimSpace(str(op["summary"]))
	if name == "" {
		name = strings.TrimSpace(str(op["operationId"]))
	}
	if name == "" {
		name = e.Method + " " + path
	}

	params := p.parameters(common, list(op["parameters"]))
	values := map[string]string{}
	var query, cookies []string
	var formParams []map[string]any
	var bodyParam map[string]any
	for _, prm := range params {
		n, in := str(prm["name"]), str(prm["in"])
		required := prm["required"] == true
		value := p.paramExample(prm)
		switch in {
		case "path":
			values[n] = value
		case "query":
			if required {
				query = append(query, url.QueryEscape(n)+"="+value)
			} else {
				p.optionalQuery++
			}
		case "header":
			if strings.EqualFold(n, "Accept") || strings.EqualFold(n, "Content-Type") || strings.EqualFold(n, "Authorization") {
				continue // described by the media types and the security schemes
			}
			e.Headers = append(e.Headers, store.Header{Key: n, Value: value, Enabled: required})
		case "cookie":
			cookies = append(cookies, n+"="+value)
		case "body":
			bodyParam = prm
		case "formData":
			formParams = append(formParams, prm)
		}
	}
	u := "{{baseUrl}}" + pathParam.ReplaceAllStringFunc(path, func(s string) string {
		n := s[1 : len(s)-1]
		if _, ok := values[n]; !ok {
			values[n] = ""
		}
		return "{{" + n + "}}"
	})
	for _, n := range pathParamNames(path) {
		e.Vars = append(e.Vars, store.Var{Key: varName(n), Value: values[n], Enabled: true})
	}
	// Variable names allow [\w.-]: other characters in a path parameter
	// are replaced.
	u = regexp.MustCompile(`\{\{([^{}]+)\}\}`).ReplaceAllStringFunc(u, func(s string) string { return "{{" + varName(s[2:len(s)-2]) + "}}" })
	if len(cookies) > 0 {
		e.Headers = append(e.Headers, store.Header{Key: "Cookie", Value: strings.Join(cookies, "; "), Enabled: true})
	}

	// Security of the operation, when it differs from the document's.
	if sec, ok := op["security"]; ok {
		own := p.requirement(sec)
		if own != rootScheme {
			s, ok := p.schemes[own]
			if r, rok := p.schemes[rootScheme]; rok && r.header != "" && (!ok || !strings.EqualFold(s.header, r.header)) {
				e.Headers = append(e.Headers, store.Header{Key: r.header, Ignore: true, Enabled: true})
			}
			if ok {
				if s.header != "" {
					e.Headers = append(e.Headers, store.Header{Key: s.header, Value: s.value, Enabled: true})
				}
				if s.query != "" {
					query = append(query, s.query)
				}
			}
		} else if s, ok := p.schemes[own]; ok && s.query != "" {
			query = append(query, s.query)
		}
	} else if s, ok := p.schemes[rootScheme]; ok && s.query != "" {
		query = append(query, s.query)
	}
	if len(query) > 0 {
		u += "?" + strings.Join(query, "&")
	}
	e.URL = u

	if p.swagger {
		p.swaggerBody(op, bodyParam, formParams, &e)
	} else if rb := p.resolve(op["requestBody"]); rb != nil {
		p.requestBody(m(rb["content"]), &e)
	}
	return store.CollectionRequest{Name: name, Key: Key(method, path), RequestEdit: e}
}

func pathParamNames(path string) []string {
	var out []string
	for _, mm := range pathParam.FindAllStringSubmatch(path, -1) {
		out = append(out, mm[1])
	}
	return out
}

var notVarChar = regexp.MustCompile(`[^\w.\-]`)

func varName(s string) string { return notVarChar.ReplaceAllString(s, "_") }

// parameters merges path-level and operation-level parameters: the
// operation's win (same name and location).
func (p *parser) parameters(common, own []any) []map[string]any {
	var out []map[string]any
	index := map[string]int{}
	for _, l := range [][]any{common, own} {
		for _, raw := range l {
			prm := p.resolve(raw)
			if prm == nil {
				continue
			}
			k := str(prm["in"]) + "\x00" + str(prm["name"])
			if i, ok := index[k]; ok {
				out[i] = prm
				continue
			}
			index[k] = len(out)
			out = append(out, prm)
		}
	}
	return out
}

// paramExample is the value of a parameter: its example, default or first
// enum value, else empty.
func (p *parser) paramExample(prm map[string]any) string {
	if v, ok := prm["example"]; ok {
		return scalar(v)
	}
	if ex := m(prm["examples"]); len(ex) > 0 {
		if v, ok := p.resolve(ex[sortedKeys(ex)[0]])["value"]; ok {
			return scalar(v)
		}
	}
	schema := p.resolve(prm["schema"])
	if schema == nil {
		schema = prm // Swagger 2.0: the type is on the parameter
	}
	for _, k := range []string{"example", "default"} {
		if v, ok := schema[k]; ok {
			return scalar(v)
		}
	}
	if enum := list(schema["enum"]); len(enum) > 0 {
		return scalar(enum[0])
	}
	return ""
}

// mediaOrder is the media type picked when a body offers several.
var mediaOrder = []string{"application/json", "application/xml", "application/x-www-form-urlencoded", "multipart/form-data", "application/octet-stream", "text/plain"}

func pickMedia(content map[string]any) string {
	if len(content) == 0 {
		return ""
	}
	keys := sortedKeys(content)
	for _, want := range mediaOrder {
		for _, k := range keys {
			if strings.EqualFold(strings.TrimSpace(strings.Split(k, ";")[0]), want) {
				return k
			}
		}
	}
	for _, k := range keys {
		if strings.HasSuffix(strings.ToLower(k), "+json") {
			return k
		}
	}
	return keys[0]
}

func (p *parser) requestBody(content map[string]any, e *store.RequestEdit) {
	media := pickMedia(content)
	if media == "" {
		return
	}
	mt := p.resolve(content[media])
	schema := p.resolve(mt["schema"])
	var example any
	hasExample := false
	if v, ok := mt["example"]; ok {
		example, hasExample = v, true
	} else if ex := m(mt["examples"]); len(ex) > 0 {
		if v, ok := p.resolve(ex[sortedKeys(ex)[0]])["value"]; ok {
			example, hasExample = v, true
		}
	}
	if !hasExample && schema != nil {
		example = p.example(schema, 0, map[string]bool{})
	}
	p.body(media, schema, example, e)
}

func (p *parser) swaggerBody(op, bodyParam map[string]any, form []map[string]any, e *store.RequestEdit) {
	consumes := list(op["consumes"])
	if consumes == nil {
		consumes = list(p.doc["consumes"])
	}
	if bodyParam != nil {
		media := "application/json"
		content := map[string]any{}
		for _, c := range consumes {
			content[str(c)] = true
		}
		if len(content) > 0 {
			media = pickMedia(content)
		}
		schema := p.resolve(bodyParam["schema"])
		var example any
		if schema != nil {
			example = p.example(schema, 0, map[string]bool{})
		}
		if v, ok := bodyParam["x-example"]; ok {
			example = v
		}
		p.body(media, schema, example, e)
		return
	}
	if len(form) == 0 {
		return
	}
	multipart := false
	for _, c := range consumes {
		multipart = multipart || strings.HasPrefix(str(c), "multipart/")
	}
	for _, f := range form {
		multipart = multipart || str(f["type"]) == "file"
	}
	e.BodyType = store.BodyForm
	if multipart {
		e.BodyType = store.BodyMultipart
	}
	for _, f := range form {
		e.BodyFields = append(e.BodyFields, store.BodyField{Key: str(f["name"]), Value: p.paramExample(f), File: str(f["type"]) == "file", Enabled: true})
	}
}

// body sets the body of a request from a media type and an example.
func (p *parser) body(media string, schema map[string]any, example any, e *store.RequestEdit) {
	base := strings.ToLower(strings.TrimSpace(strings.Split(media, ";")[0]))
	switch {
	case base == "application/json" || strings.HasSuffix(base, "+json"):
		e.BodyType = store.BodyJSON
		if s, ok := example.(string); ok && looksJSON(s) {
			e.Body = s
		} else if example != nil {
			e.Body = toJSON(example)
		}
		if base != "application/json" {
			e.Headers = append(e.Headers, store.Header{Key: "Content-Type", Value: media, Enabled: true})
		}
	case base == "application/xml" || base == "text/xml" || strings.HasSuffix(base, "+xml"):
		e.BodyType = store.BodyXML
		if s, ok := example.(string); ok {
			e.Body = s
		} else if example != nil {
			root := "root"
			if schema != nil {
				if n := str(m(schema["xml"])["name"]); n != "" {
					root = n
				} else if n := str(schema["x-otter-ref-name"]); n != "" {
					root = n
				}
			}
			e.Body = toXML(root, example)
		}
		if base != "application/xml" {
			e.Headers = append(e.Headers, store.Header{Key: "Content-Type", Value: media, Enabled: true})
		}
	case base == "application/x-www-form-urlencoded" || base == "multipart/form-data":
		e.BodyType = store.BodyForm
		if base == "multipart/form-data" {
			e.BodyType = store.BodyMultipart
		}
		props := map[string]any{}
		if schema != nil {
			props = p.properties(schema, map[string]bool{})
		}
		values, _ := example.(map[string]any)
		keys := sortedKeys(props)
		if len(keys) == 0 {
			keys = sortedKeys(values)
		}
		for _, k := range keys {
			prop := p.resolve(props[k])
			file := e.BodyType == store.BodyMultipart && prop != nil && (str(prop["format"]) == "binary" || str(prop["format"]) == "base64" || prop["contentMediaType"] != nil)
			f := store.BodyField{Key: k, File: file, Enabled: true}
			if !file {
				f.Value = scalar(values[k])
			}
			e.BodyFields = append(e.BodyFields, f)
		}
	case base == "application/octet-stream" || strings.HasPrefix(base, "image/") || strings.HasPrefix(base, "audio/") || strings.HasPrefix(base, "video/") || base == "application/pdf":
		e.BodyType = store.BodyBinaryFile
		if base != "application/octet-stream" {
			e.Headers = append(e.Headers, store.Header{Key: "Content-Type", Value: media, Enabled: true})
		}
	default:
		e.BodyType = store.BodyText
		if example != nil {
			if s, ok := example.(string); ok {
				e.Body = s
			} else {
				e.Body = toJSON(example)
			}
		}
		if base != "text/plain" {
			e.Headers = append(e.Headers, store.Header{Key: "Content-Type", Value: media, Enabled: true})
		}
	}
}

type server struct{ name, url string }

func (p *parser) servers() []server {
	var out []server
	names := map[string]bool{}
	add := func(name, u string) {
		u = strings.TrimRight(u, "/")
		if strings.HasPrefix(u, "/") || (!strings.Contains(u, "://") && u != "") {
			if p.source == "" {
				p.w.Add(WarnRelativeServer, "url", u)
			} else if base, err := url.Parse(p.source); err == nil {
				if ref, err := url.Parse(u); err == nil {
					u = strings.TrimRight(base.ResolveReference(ref).String(), "/")
				}
			}
		}
		if name == "" {
			name = u
			if pu, err := url.Parse(u); err == nil && pu.Host != "" {
				name = pu.Host
			}
		}
		if name == "" {
			name = "default"
		}
		base := name
		for i := 2; names[strings.ToLower(name)]; i++ {
			name = fmt.Sprintf("%s (%d)", base, i)
		}
		names[strings.ToLower(name)] = true
		out = append(out, server{name: name, url: u})
	}
	if p.swagger {
		host := str(p.doc["host"])
		schemes := list(p.doc["schemes"])
		scheme := "https"
		if len(schemes) > 0 {
			scheme = str(schemes[0])
		}
		if host == "" && p.source != "" {
			if su, err := url.Parse(p.source); err == nil {
				host = su.Host
				if len(schemes) == 0 {
					scheme = su.Scheme
				}
			}
		}
		if host == "" {
			return nil
		}
		add("", scheme+"://"+host+str(p.doc["basePath"]))
		return out
	}
	for _, raw := range list(p.doc["servers"]) {
		s := m(raw)
		u := str(s["url"])
		vars := m(s["variables"])
		u = pathParam.ReplaceAllStringFunc(u, func(t string) string {
			if v, ok := vars[t[1:len(t)-1]]; ok {
				return str(m(v)["default"])
			}
			return t
		})
		add(strings.TrimSpace(str(s["description"])), u)
	}
	return out
}

func (p *parser) securitySchemes() map[string]scheme {
	defs := m(m(p.doc["components"])["securitySchemes"])
	if p.swagger {
		defs = m(p.doc["securityDefinitions"])
	}
	apiKeys := 0
	for _, d := range defs {
		if str(m(d)["type"]) == "apiKey" {
			apiKeys++
		}
	}
	out := map[string]scheme{}
	for _, name := range sortedKeys(defs) {
		d := p.resolve(defs[name])
		var s scheme
		switch t := str(d["type"]); t {
		case "http", "basic":
			switch strings.ToLower(str(d["scheme"])) {
			case "bearer":
				s = scheme{header: "Authorization", value: "Bearer {{token}}", variable: "token", ok: true}
			case "basic", "":
				s = scheme{header: "Authorization", value: "Basic {{basicAuth}}", variable: "basicAuth", ok: true}
			default:
				p.w.Add(WarnAuthNotSupported, "type", "http "+str(d["scheme"]))
			}
		case "apiKey":
			v := "apiKey"
			if apiKeys > 1 {
				v = varName(name)
			}
			n := str(d["name"])
			switch str(d["in"]) {
			case "header":
				s = scheme{header: n, value: "{{" + v + "}}", variable: v, ok: true}
			case "query":
				s = scheme{query: url.QueryEscape(n) + "={{" + v + "}}", variable: v, ok: true}
			case "cookie":
				s = scheme{header: "Cookie", value: n + "={{" + v + "}}", variable: v, ok: true}
			}
		case "oauth2", "openIdConnect":
			s = scheme{header: "Authorization", value: "Bearer {{accessToken}}", variable: "accessToken", ok: true}
			p.w.Add(WarnOAuthManual, "scheme", name)
		default:
			p.w.Add(WarnAuthNotSupported, "type", t)
		}
		if s.ok {
			out[name] = s
		}
	}
	return out
}

// requirement returns the first scheme of a security requirement list, ""
// for none.
func (p *parser) requirement(sec any) string {
	for _, r := range list(sec) {
		for _, name := range sortedKeys(m(r)) {
			return name
		}
	}
	return ""
}

// resolve follows a local $ref ("#/components/…") and returns the object;
// nil when it is missing or external.
func (p *parser) resolve(v any) map[string]any {
	seen := 0
	for {
		obj, ok := v.(map[string]any)
		if !ok {
			return nil
		}
		ref, ok := obj["$ref"].(string)
		if !ok {
			return obj
		}
		if seen++; seen > 32 {
			return nil
		}
		if !strings.HasPrefix(ref, "#/") {
			p.w.Add(WarnExternalRef, "ref", ref)
			return nil
		}
		var cur any = p.doc
		for _, part := range strings.Split(ref[2:], "/") {
			part = strings.ReplaceAll(strings.ReplaceAll(part, "~1", "/"), "~0", "~")
			if unescaped, err := url.PathUnescape(part); err == nil {
				part = unescaped
			}
			cur = m(cur)[part]
		}
		if target, ok := cur.(map[string]any); ok && (strings.Contains(ref, "/schemas/") || strings.Contains(ref, "/definitions/")) {
			// Keep the schema's name: an XML example is named after it.
			copied := make(map[string]any, len(target)+1)
			for k, val := range target {
				copied[k] = val
			}
			copied["x-otter-ref-name"] = ref[strings.LastIndex(ref, "/")+1:]
			cur = copied
		}
		v = cur
	}
}

// normalize turns YAML maps with non-string keys (response codes) into
// map[string]any, recursively.
func normalize(v any) any {
	switch x := v.(type) {
	case map[string]any:
		for k, val := range x {
			x[k] = normalize(val)
		}
		return x
	case map[any]any:
		out := make(map[string]any, len(x))
		for k, val := range x {
			out[fmt.Sprint(k)] = normalize(val)
		}
		return out
	case []any:
		for i, val := range x {
			x[i] = normalize(val)
		}
		return x
	}
	return v
}

func m(v any) map[string]any {
	if x, ok := v.(map[string]any); ok {
		return x
	}
	return nil
}

func list(v any) []any {
	if x, ok := v.([]any); ok {
		return x
	}
	return nil
}

func str(v any) string {
	if s, ok := v.(string); ok {
		return s
	}
	return ""
}

// scalar writes a value as text: strings as they are, other values as JSON.
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	return toJSONCompact(v)
}

func sortedKeys[V any](mp map[string]V) []string {
	keys := make([]string, 0, len(mp))
	for k := range mp {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}
