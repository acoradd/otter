package postman

import (
	"bytes"
	"encoding/json"
	"sort"
	"strings"

	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// Marshal writes a collection v2.1. Postman has no folder headers: each
// request gets the headers it inherits, as Otter would send them.
// Environments, scripts and variables below the root are not written.
func Marshal(c store.Collection) ([]byte, []importexport.Warning) {
	var w importexport.Warnings
	out := collection{Info: info{Name: c.Name, Schema: SchemaV21}, Item: []item{}}
	for _, v := range c.Root.Vars {
		out.Variable = append(out.Variable, kv{Key: v.Key, Value: v.Value, Disabled: !v.Enabled, Type: "string"})
	}
	out.Item = writeItems(c.Root, inheritHeaders(nil, c.Root.Headers), &w)
	if len(c.Environments) > 0 {
		w.Add(WarnEnvironmentsLost)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "\t")
	_ = enc.Encode(out)
	return b.Bytes(), w.List()
}

// inheritHeaders layers a folder's headers over the inherited ones: same
// name (any case) replaces, an ignore row removes.
func inheritHeaders(base []store.Header, own []store.Header) []store.Header {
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

func writeItems(f store.CollectionFolder, headers []store.Header, w *importexport.Warnings) []item {
	items := []item{}
	for _, sub := range f.Folders {
		children := writeItems(sub, inheritHeaders(headers, sub.Headers), w)
		it := item{Name: sub.Name, Item: &children}
		for _, v := range sub.Vars {
			it.Variable = append(it.Variable, kv{Key: v.Key, Value: v.Value, Disabled: !v.Enabled, Type: "string"})
		}
		if len(sub.Vars) > 0 {
			w.Add(WarnVarsLost, "level", "folder")
		}
		items = append(items, it)
	}
	for _, r := range f.Requests {
		items = append(items, writeRequest(r, headers, w))
	}
	return items
}

func writeRequest(r store.CollectionRequest, inherited []store.Header, w *importexport.Warnings) item {
	e := r.RequestEdit
	req := &request{Method: e.Method, URL: rawURL{Raw: e.URL}, Header: []kv{}}
	if len(e.DisabledParams) > 0 {
		// Postman reads the parameters from the list when there is one.
		for _, q := range importexport.QueryParams(e) {
			if q.Key == "" && q.Value == "" {
				continue
			}
			req.URL.Query = append(req.URL.Query, kv{Key: q.Key, Value: q.Value, Disabled: !q.Enabled})
		}
	}
	// Inherited headers first, then the request's own (disabled ones kept
	// disabled); an ignore row drops the inherited header of that name.
	own := map[string]bool{}
	for _, h := range e.Headers {
		own[strings.ToLower(h.Key)] = own[strings.ToLower(h.Key)] || h.Enabled
	}
	for _, h := range inherited {
		if !own[strings.ToLower(h.Key)] {
			req.Header = append(req.Header, kv{Key: h.Key, Value: h.Value, Type: "text"})
		}
	}
	for _, h := range e.Headers {
		if h.Ignore {
			continue
		}
		req.Header = append(req.Header, kv{Key: h.Key, Value: h.Value, Disabled: !h.Enabled, Type: "text"})
	}
	switch e.BodyType {
	case store.BodyJSON, store.BodyXML, store.BodyText:
		b := &body{Mode: "raw", Raw: e.Body, Options: &bodyOptions{}}
		b.Options.Raw.Language = map[string]string{store.BodyJSON: "json", store.BodyXML: "xml", store.BodyText: "text"}[e.BodyType]
		req.Body = b
	case store.BodyGraphQL:
		req.Body = &body{Mode: "graphql", GraphQL: &graphQL{Query: e.Body, Variables: e.GraphQLVariables}}
	case store.BodyForm:
		b := &body{Mode: "urlencoded", URLEncoded: []formField{}}
		for _, f := range e.BodyFields {
			b.URLEncoded = append(b.URLEncoded, formField{Key: f.Key, Value: f.Value, Disabled: !f.Enabled})
		}
		req.Body = b
	case store.BodyMultipart:
		b := &body{Mode: "formdata", FormData: []formField{}}
		for _, f := range e.BodyFields {
			ff := formField{Key: f.Key, Type: "text", Value: f.Value, ContentType: f.ContentType, Disabled: !f.Enabled}
			if f.File {
				ff.Type, ff.Value, ff.Src = "file", "", f.Value
			}
			b.FormData = append(b.FormData, ff)
		}
		req.Body = b
	case store.BodyBinaryFile:
		req.Body = &body{Mode: "file", File: &fileRef{Src: e.BodyFile}}
	}
	it := item{Name: r.Name, Request: req, Response: []any{}}
	for _, v := range e.Vars {
		it.Variable = append(it.Variable, kv{Key: v.Key, Value: v.Value, Disabled: !v.Enabled, Type: "string"})
	}
	if len(e.Vars) > 0 {
		w.Add(WarnVarsLost, "level", "request")
	}
	if strings.TrimSpace(e.PreScript) != "" {
		w.Add(WarnScriptNotRun, "kind", "prerequest")
	}
	if strings.TrimSpace(e.PostScript) != "" {
		w.Add(WarnScriptNotRun, "kind", "post")
	}
	for _, h := range e.Headers {
		if h.Ignore && h.Enabled && !inheritedHas(inherited, h.Key) {
			w.Add(WarnIgnoredHeaderLost) // ignores an automatic header: Postman always sends it
		}
	}
	if !e.FollowRedirects || e.MaxRedirects != 10 || !e.EncodeURL {
		bh := &behavior{}
		if !e.FollowRedirects {
			bh.FollowRedirects = ptr(false)
		}
		if e.MaxRedirects != 10 {
			bh.MaxRedirects = ptr(e.MaxRedirects)
		}
		if !e.EncodeURL {
			bh.DisableURLEncoding = ptr(true)
		}
		it.Behavior = bh
	}
	return it
}

func inheritedHas(headers []store.Header, key string) bool {
	for _, h := range headers {
		if strings.EqualFold(h.Key, key) {
			return true
		}
	}
	return false
}

func sortedKeys(m map[string]any) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	return keys
}

func ptr[T any](v T) *T { return &v }
