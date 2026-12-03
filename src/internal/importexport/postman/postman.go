// Package postman reads Postman collections (v2.0, v2.1) and environments,
// and writes collections v2.1.
package postman

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// SchemaV21 is the schema a written collection declares.
const SchemaV21 = "https://schema.getpostman.com/json/collection/v2.1.0/collection.json"

// Warning codes.
const (
	WarnAuthNotSupported  = "AUTH_NOT_SUPPORTED"   // type
	WarnBasicAuthVars     = "BASIC_AUTH_VARIABLES" // basic auth built from variables: set the header by hand
	WarnScriptNotRun      = "SCRIPT_NOT_CONVERTED" // kind: test, prerequest
	WarnGraphQLAsJSON     = "GRAPHQL_AS_JSON"
	WarnIgnoredHeaderLost = "IGNORED_HEADER_LOST"
	WarnVarsLost          = "VARIABLES_LOST" // level: request, folder
	WarnEnvironmentsLost  = "ENVIRONMENTS_LOST"
	WarnFileNotFound      = "FILE_PATH_MISSING"
)

type collection struct {
	Info     info     `json:"info"`
	Item     []item   `json:"item"`
	Variable []kv     `json:"variable,omitempty"`
	Auth     *auth    `json:"auth,omitempty"`
	Event    []event  `json:"event,omitempty"`
	Requests []any    `json:"requests,omitempty"` // v1 only: to tell it
	Order    []string `json:"order,omitempty"`
}

type info struct {
	ID     string `json:"_postman_id,omitempty"`
	Name   string `json:"name"`
	Schema string `json:"schema"`
}

type item struct {
	Name     string    `json:"name"`
	Item     *[]item   `json:"item,omitempty"`
	Request  *request  `json:"request,omitempty"`
	Auth     *auth     `json:"auth,omitempty"`
	Event    []event   `json:"event,omitempty"`
	Variable []kv      `json:"variable,omitempty"`
	Response []any     `json:"response,omitempty"`
	Behavior *behavior `json:"protocolProfileBehavior,omitempty"`
}

type behavior struct {
	FollowRedirects    *bool `json:"followRedirects,omitempty"`
	MaxRedirects       *int  `json:"maxRedirects,omitempty"`
	DisableURLEncoding *bool `json:"disableUrlEncoding,omitempty"`
}

type kv struct {
	Key         string `json:"key"`
	Value       any    `json:"value"`
	Disabled    bool   `json:"disabled,omitempty"`
	Type        string `json:"type,omitempty"`
	Description any    `json:"description,omitempty"`
}

type request struct {
	Method string `json:"method"`
	Header []kv   `json:"header"`
	URL    rawURL `json:"url"`
	Body   *body  `json:"body,omitempty"`
	Auth   *auth  `json:"auth,omitempty"`
}

// rawURL is a URL written as a string or as an object.
type rawURL struct {
	Raw   string `json:"raw"`
	Host  any    `json:"host,omitempty"`
	Path  any    `json:"path,omitempty"`
	Query []kv   `json:"query,omitempty"`
}

func (u *rawURL) UnmarshalJSON(b []byte) error {
	var s string
	if json.Unmarshal(b, &s) == nil {
		u.Raw = s
		return nil
	}
	type plain rawURL
	return json.Unmarshal(b, (*plain)(u))
}

type body struct {
	Mode       string       `json:"mode"`
	Raw        string       `json:"raw,omitempty"`
	URLEncoded []formField  `json:"urlencoded,omitempty"`
	FormData   []formField  `json:"formdata,omitempty"`
	File       *fileRef     `json:"file,omitempty"`
	GraphQL    *graphQL     `json:"graphql,omitempty"`
	Options    *bodyOptions `json:"options,omitempty"`
	Disabled   bool         `json:"disabled,omitempty"`
}

type bodyOptions struct {
	Raw struct {
		Language string `json:"language"`
	} `json:"raw"`
}

type formField struct {
	Key         string `json:"key"`
	Value       string `json:"value,omitempty"`
	Type        string `json:"type,omitempty"`
	Src         any    `json:"src,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

type fileRef struct {
	Src string `json:"src"`
}

type graphQL struct {
	Query     string `json:"query"`
	Variables string `json:"variables"`
}

// auth is v2.1 (lists of key/value) or v2.0 (objects).
type auth struct {
	Type   string         `json:"type"`
	Params map[string]any `json:"-"`
}

func (a *auth) UnmarshalJSON(b []byte) error {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(b, &m); err != nil {
		return err
	}
	_ = json.Unmarshal(m["type"], &a.Type)
	a.Params = map[string]any{}
	raw, ok := m[a.Type]
	if !ok {
		return nil
	}
	var list []kv
	if json.Unmarshal(raw, &list) == nil {
		for _, p := range list {
			a.Params[p.Key] = p.Value
		}
		return nil
	}
	var obj map[string]any
	if json.Unmarshal(raw, &obj) == nil {
		a.Params = obj
	}
	return nil
}

func (a auth) MarshalJSON() ([]byte, error) {
	m := map[string]any{"type": a.Type}
	if len(a.Params) > 0 {
		var list []kv
		for _, k := range sortedKeys(a.Params) {
			list = append(list, kv{Key: k, Value: a.Params[k], Type: "string"})
		}
		m[a.Type] = list
	}
	return json.Marshal(m)
}

type event struct {
	Listen string `json:"listen"`
	Script struct {
		Exec any    `json:"exec"`
		Type string `json:"type,omitempty"`
	} `json:"script"`
}

type environment struct {
	Name   string `json:"name"`
	Values []struct {
		Key     string `json:"key"`
		Value   any    `json:"value"`
		Enabled *bool  `json:"enabled"`
		Type    string `json:"type"`
	} `json:"values"`
	Scope string `json:"_postman_variable_scope"`
}

// IsCollection tells a Postman collection file.
func IsCollection(data []byte) bool {
	var probe struct {
		Info *struct {
			Schema string `json:"schema"`
			ID     string `json:"_postman_id"`
		} `json:"info"`
		Order    []any `json:"order"`
		Requests []any `json:"requests"`
	}
	if json.Unmarshal(data, &probe) != nil {
		return false
	}
	if probe.Info != nil {
		return strings.Contains(probe.Info.Schema, "getpostman.com") || probe.Info.ID != ""
	}
	return probe.Order != nil && probe.Requests != nil // v1
}

// IsEnvironment tells a Postman environment file.
func IsEnvironment(data []byte) bool {
	var probe struct {
		Scope  string `json:"_postman_variable_scope"`
		Values []any  `json:"values"`
		Name   string `json:"name"`
	}
	if json.Unmarshal(data, &probe) != nil {
		return false
	}
	return probe.Scope == "environment" || probe.Scope == "globals" || (probe.Values != nil && probe.Name != "" && len(data) > 0 && !strings.Contains(string(data), `"item"`))
}

// ParseEnvironment reads a Postman environment.
func ParseEnvironment(data []byte) (store.CollectionEnv, error) {
	var e environment
	if err := json.Unmarshal(data, &e); err != nil {
		return store.CollectionEnv{}, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "json")
	}
	env := store.CollectionEnv{Name: e.Name, Vars: []store.EnvVar{}}
	if strings.TrimSpace(env.Name) == "" {
		env.Name = "Postman"
	}
	for _, v := range e.Values {
		enabled := v.Enabled == nil || *v.Enabled
		env.Vars = append(env.Vars, store.EnvVar{Key: v.Key, Value: str(v.Value), Secret: v.Type == "secret", Enabled: enabled})
	}
	return env, nil
}

// Parse reads a Postman collection.
func Parse(data []byte) (store.Collection, []importexport.Warning, error) {
	var c collection
	if err := json.Unmarshal(data, &c); err != nil {
		return store.Collection{}, nil, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "json")
	}
	if c.Info.Name == "" && c.Requests != nil {
		return store.Collection{}, nil, apperr.New(importexport.CodeInvalidFile).With("reason", "postmanV1")
	}
	var w importexport.Warnings
	p := parser{w: &w}
	root := store.CollectionFolder{Name: c.Info.Name, Vars: []store.Var{}, Headers: []store.Header{}}
	for _, v := range c.Variable {
		root.Vars = append(root.Vars, store.Var{Key: v.Key, Value: str(v.Value), Enabled: !v.Disabled})
	}
	p.events(c.Event)
	var in inherited
	if c.Auth != nil {
		in = p.folderAuth(c.Auth, &root, in)
	}
	p.items(c.Item, &root, in)
	return store.Collection{Name: c.Info.Name, Root: root, Environments: []store.CollectionEnv{}}, w.List(), nil
}

type parser struct {
	w *importexport.Warnings
}

// inherited is the auth a folder passes down.
type inherited struct {
	// header: an Authorization (or API key) header is set above.
	header bool
	// query is an API key to add to every request URL below ("key=value").
	query string
}

// folderAuth puts a folder's auth on the folder and returns what its
// children inherit.
func (p parser) folderAuth(a *auth, f *store.CollectionFolder, in inherited) inherited {
	switch a.Type {
	case "inherit":
		return in
	case "noauth":
		if in.header {
			f.Headers = append(f.Headers, store.Header{Key: "Authorization", Ignore: true, Enabled: true})
		}
		return inherited{}
	}
	headers, query := p.auth(a)
	f.Headers = append(f.Headers, headers...)
	return inherited{header: len(headers) > 0, query: query}
}

func (p parser) items(items []item, into *store.CollectionFolder, in inherited) {
	into.Folders, into.Requests = []store.CollectionFolder{}, []store.CollectionRequest{}
	for _, it := range items {
		if it.Item != nil || it.Request == nil {
			f := store.CollectionFolder{Name: it.Name, Vars: []store.Var{}, Headers: []store.Header{}}
			for _, v := range it.Variable {
				f.Vars = append(f.Vars, store.Var{Key: v.Key, Value: str(v.Value), Enabled: !v.Disabled})
			}
			p.events(it.Event)
			sub := in
			if it.Auth != nil {
				sub = p.folderAuth(it.Auth, &f, in)
			}
			var children []item
			if it.Item != nil {
				children = *it.Item
			}
			p.items(children, &f, sub)
			into.Folders = append(into.Folders, f)
			continue
		}
		into.Requests = append(into.Requests, p.request(it, in))
	}
}

func (p parser) request(it item, in inherited) store.CollectionRequest {
	r := it.Request
	e := store.RequestEdit{
		Method: strings.ToUpper(strings.TrimSpace(r.Method)), URL: r.URL.Raw, BodyType: store.BodyNone,
		EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []store.Var{}, Headers: []store.Header{}, BodyFields: []store.BodyField{},
	}
	if e.Method == "" {
		e.Method = "GET"
	}
	if e.URL == "" {
		e.URL = buildURL(r.URL)
	}
	for i, q := range r.URL.Query {
		if q.Disabled {
			e.DisabledParams = append(e.DisabledParams, store.QueryParam{Key: q.Key, Value: str(q.Value), At: i})
		}
	}
	for _, h := range r.Header {
		e.Headers = append(e.Headers, store.Header{Key: h.Key, Value: str(h.Value), Enabled: !h.Disabled})
	}
	query := in.query
	if a := r.Auth; a != nil && a.Type != "inherit" {
		query = ""
		if a.Type == "noauth" {
			if in.header {
				e.Headers = append(e.Headers, store.Header{Key: "Authorization", Ignore: true, Enabled: true})
			}
		} else {
			var headers []store.Header
			headers, query = p.auth(a)
			e.Headers = append(e.Headers, headers...)
		}
	}
	if query != "" {
		e.URL = addQuery(e.URL, query)
	}
	for _, v := range it.Variable {
		e.Vars = append(e.Vars, store.Var{Key: v.Key, Value: str(v.Value), Enabled: !v.Disabled})
	}
	if b := r.Body; b != nil && !b.Disabled {
		p.body(b, &e)
	}
	if bh := it.Behavior; bh != nil {
		if bh.FollowRedirects != nil {
			e.FollowRedirects = *bh.FollowRedirects
		}
		if bh.MaxRedirects != nil && *bh.MaxRedirects >= 0 && *bh.MaxRedirects <= 100 {
			e.MaxRedirects = *bh.MaxRedirects
		}
		if bh.DisableURLEncoding != nil {
			e.EncodeURL = !*bh.DisableURLEncoding
		}
	}
	p.events(it.Event)
	name := it.Name
	if strings.TrimSpace(name) == "" {
		name = e.Method + " " + e.URL
	}
	return store.CollectionRequest{Name: name, RequestEdit: e}
}

func (p parser) body(b *body, e *store.RequestEdit) {
	switch b.Mode {
	case "raw":
		if b.Raw == "" {
			return
		}
		e.Body = b.Raw
		lang := ""
		if b.Options != nil {
			lang = b.Options.Raw.Language
		}
		ct := strings.ToLower(headerValue(e.Headers, "Content-Type"))
		switch {
		case lang == "json" || strings.Contains(ct, "json"):
			e.BodyType = store.BodyJSON
		case lang == "xml" || strings.Contains(ct, "xml"):
			e.BodyType = store.BodyXML
		default:
			e.BodyType = store.BodyText
		}
	case "urlencoded":
		e.BodyType = store.BodyForm
		for _, f := range b.URLEncoded {
			e.BodyFields = append(e.BodyFields, store.BodyField{Key: f.Key, Value: f.Value, Enabled: !f.Disabled})
		}
	case "formdata":
		e.BodyType = store.BodyMultipart
		for _, f := range b.FormData {
			field := store.BodyField{Key: f.Key, Value: f.Value, ContentType: f.ContentType, Enabled: !f.Disabled}
			if f.Type == "file" {
				field.File = true
				field.Value = firstSrc(f.Src)
				if field.Value == "" {
					p.w.Add(WarnFileNotFound)
				}
			}
			e.BodyFields = append(e.BodyFields, field)
		}
	case "file":
		e.BodyType = store.BodyBinaryFile
		if b.File != nil {
			e.BodyFile = b.File.Src
		}
		if e.BodyFile == "" {
			p.w.Add(WarnFileNotFound)
		}
	case "graphql":
		if b.GraphQL == nil {
			return
		}
		payload := map[string]any{"query": b.GraphQL.Query}
		var vars any
		if strings.TrimSpace(b.GraphQL.Variables) != "" && json.Unmarshal([]byte(b.GraphQL.Variables), &vars) == nil {
			payload["variables"] = vars
		}
		out, _ := json.MarshalIndent(payload, "", "  ")
		e.BodyType, e.Body = store.BodyJSON, string(out)
		p.w.Add(WarnGraphQLAsJSON)
	}
}

// auth maps an auth (other than inherit and noauth) to headers, or to an
// API key for the query ("key=value").
func (p parser) auth(a *auth) (headers []store.Header, query string) {
	get := func(k string) string { return str(a.Params[k]) }
	switch a.Type {
	case "", "noauth", "inherit":
		return nil, ""
	case "bearer":
		return []store.Header{{Key: "Authorization", Value: "Bearer " + get("token"), Enabled: true}}, ""
	case "basic":
		user, pass := get("username"), get("password")
		if strings.Contains(user+pass, "{{") {
			p.w.Add(WarnBasicAuthVars)
			return []store.Header{{Key: "Authorization", Value: "Basic {{basicAuth}}", Enabled: true}}, ""
		}
		return []store.Header{{Key: "Authorization", Value: "Basic " + base64.StdEncoding.EncodeToString([]byte(user+":"+pass)), Enabled: true}}, ""
	case "apikey":
		key, value := get("key"), get("value")
		if key == "" {
			key = "X-API-Key"
		}
		if get("in") == "query" {
			return nil, url.QueryEscape(key) + "=" + value
		}
		return []store.Header{{Key: key, Value: value, Enabled: true}}, ""
	}
	p.w.Add(WarnAuthNotSupported, "type", a.Type)
	return nil, ""
}

func (p parser) events(events []event) {
	for _, ev := range events {
		if strings.TrimSpace(strings.Join(lines(ev.Script.Exec), "")) != "" {
			p.w.Add(WarnScriptNotRun, "kind", ev.Listen)
		}
	}
}

func buildURL(u rawURL) string {
	var b strings.Builder
	switch h := u.Host.(type) {
	case string:
		b.WriteString(h)
	case []any:
		parts := make([]string, len(h))
		for i, p := range h {
			parts[i] = str(p)
		}
		b.WriteString(strings.Join(parts, "."))
	}
	switch p := u.Path.(type) {
	case string:
		b.WriteString("/" + strings.TrimPrefix(p, "/"))
	case []any:
		for _, s := range p {
			b.WriteString("/" + str(s))
		}
	}
	sep := "?"
	for _, q := range u.Query {
		if q.Disabled {
			continue
		}
		b.WriteString(sep + q.Key + "=" + str(q.Value))
		sep = "&"
	}
	return b.String()
}

func addQuery(u, pair string) string {
	if strings.Contains(u, "?") {
		return u + "&" + pair
	}
	return u + "?" + pair
}

func headerValue(headers []store.Header, name string) string {
	for _, h := range headers {
		if strings.EqualFold(h.Key, name) && h.Enabled && !h.Ignore {
			return h.Value
		}
	}
	return ""
}

func firstSrc(src any) string {
	switch s := src.(type) {
	case string:
		return s
	case []any:
		if len(s) > 0 {
			return str(s[0])
		}
	}
	return ""
}

func lines(exec any) []string {
	switch e := exec.(type) {
	case string:
		return []string{e}
	case []any:
		out := make([]string, len(e))
		for i, l := range e {
			out[i] = str(l)
		}
		return out
	}
	return nil
}

// str turns a JSON value into text: strings as they are, numbers and
// booleans written out.
func str(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	b, _ := json.Marshal(v)
	return string(b)
}
