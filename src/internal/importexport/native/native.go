// Package native is Otter's own export format: JSON, read back without loss.
package native

import (
	"bytes"
	"encoding/json"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/store"
)

// Version is the format version written in "otter".
const Version = 1

// CodeTooNew is a file written by a newer Otter.
const CodeTooNew apperr.Code = "IMPORT_TOO_NEW"

type file struct {
	Otter        int           `json:"otter"`
	Name         string        `json:"name"`
	Root         folder        `json:"root"`
	Environments []environment `json:"environments"`
}

type folder struct {
	Name     string    `json:"name"`
	Vars     []kv      `json:"vars,omitempty"`
	Headers  []header  `json:"headers,omitempty"`
	Folders  []folder  `json:"folders,omitempty"`
	Requests []request `json:"requests,omitempty"`
}

type kv struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Disabled bool   `json:"disabled,omitempty"`
}

type header struct {
	Key      string `json:"key"`
	Value    string `json:"value,omitempty"`
	Ignore   bool   `json:"ignore,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

type field struct {
	Key         string `json:"key"`
	Value       string `json:"value"`
	File        bool   `json:"file,omitempty"`
	ContentType string `json:"contentType,omitempty"`
	Disabled    bool   `json:"disabled,omitempty"`
}

// param is a query parameter turned off: out of the URL, at its place
// among the URL's parameters.
type param struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	At    int    `json:"at"`
}

type request struct {
	Name             string   `json:"name"`
	Method           string   `json:"method"`
	URL              string   `json:"url"`
	DisabledParams   []param  `json:"disabledParams,omitempty"`
	BodyType         string   `json:"bodyType"`
	Body             string   `json:"body,omitempty"`
	BodyFile         string   `json:"bodyFile,omitempty"`
	BodyFields       []field  `json:"bodyFields,omitempty"`
	Vars             []kv     `json:"vars,omitempty"`
	Headers          []header `json:"headers,omitempty"`
	GraphQLVariables string   `json:"graphqlVariables,omitempty"`
	PreScript        string   `json:"preScript,omitempty"`
	PostScript       string   `json:"postScript,omitempty"`
	EncodeURL        *bool    `json:"encodeUrl,omitempty"`
	FollowRedirects  *bool    `json:"followRedirects,omitempty"`
	MaxRedirects     *int     `json:"maxRedirects,omitempty"`
	TimeoutMS        *int     `json:"timeoutMs,omitempty"`
}

type environment struct {
	Name  string   `json:"name"`
	Color string   `json:"color,omitempty"`
	Vars  []envVar `json:"vars"`
}

type envVar struct {
	Key      string `json:"key"`
	Value    string `json:"value"`
	Secret   bool   `json:"secret,omitempty"`
	Disabled bool   `json:"disabled,omitempty"`
}

// Is tells an Otter file: a JSON object with a numeric "otter".
func Is(data []byte) bool {
	var probe struct {
		Otter *int `json:"otter"`
	}
	return json.Unmarshal(data, &probe) == nil && probe.Otter != nil
}

// Marshal writes a collection.
func Marshal(c store.Collection) []byte {
	f := file{Otter: Version, Name: c.Name, Root: fromFolder(c.Root), Environments: []environment{}}
	for _, e := range c.Environments {
		env := environment{Name: e.Name, Color: e.Color, Vars: []envVar{}}
		for _, v := range e.Vars {
			env.Vars = append(env.Vars, envVar{Key: v.Key, Value: v.Value, Secret: v.Secret, Disabled: !v.Enabled})
		}
		f.Environments = append(f.Environments, env)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	_ = enc.Encode(f)
	return b.Bytes()
}

// Unmarshal reads a collection.
func Unmarshal(data []byte) (store.Collection, error) {
	var f file
	if err := json.Unmarshal(data, &f); err != nil {
		return store.Collection{}, apperr.Wrap(importexport.CodeInvalidFile, err).With("reason", "json")
	}
	if f.Otter > Version {
		return store.Collection{}, apperr.New(CodeTooNew)
	}
	c := store.Collection{Name: f.Name, Root: toFolder(f.Root), Environments: []store.CollectionEnv{}}
	if c.Name == "" {
		c.Name = c.Root.Name
	}
	for _, e := range f.Environments {
		env := store.CollectionEnv{Name: e.Name, Color: e.Color, Vars: []store.EnvVar{}}
		for _, v := range e.Vars {
			env.Vars = append(env.Vars, store.EnvVar{Key: v.Key, Value: v.Value, Secret: v.Secret, Enabled: !v.Disabled})
		}
		c.Environments = append(c.Environments, env)
	}
	return c, nil
}

func fromFolder(f store.CollectionFolder) folder {
	out := folder{Name: f.Name, Vars: fromVars(f.Vars), Headers: fromHeaders(f.Headers)}
	for _, c := range f.Folders {
		out.Folders = append(out.Folders, fromFolder(c))
	}
	for _, r := range f.Requests {
		e := r.RequestEdit
		q := request{
			Name: r.Name, Method: e.Method, URL: e.URL, BodyType: e.BodyType, Body: e.Body, BodyFile: e.BodyFile,
			Vars: fromVars(e.Vars), Headers: fromHeaders(e.Headers), PostScript: e.PostScript,
			PreScript: e.PreScript, GraphQLVariables: e.GraphQLVariables,
		}
		// Defaults are left out to keep the file short.
		if !e.EncodeURL {
			q.EncodeURL = ptr(false)
		}
		if !e.FollowRedirects {
			q.FollowRedirects = ptr(false)
		}
		if e.MaxRedirects != 10 {
			q.MaxRedirects = ptr(e.MaxRedirects)
		}
		if e.TimeoutMS != 30000 {
			q.TimeoutMS = ptr(e.TimeoutMS)
		}
		for _, fl := range e.BodyFields {
			q.BodyFields = append(q.BodyFields, field{Key: fl.Key, Value: fl.Value, File: fl.File, ContentType: fl.ContentType, Disabled: !fl.Enabled})
		}
		for _, p := range e.DisabledParams {
			q.DisabledParams = append(q.DisabledParams, param(p))
		}
		out.Requests = append(out.Requests, q)
	}
	return out
}

func toFolder(f folder) store.CollectionFolder {
	out := store.CollectionFolder{Name: f.Name, Vars: toVars(f.Vars), Headers: toHeaders(f.Headers),
		Folders: []store.CollectionFolder{}, Requests: []store.CollectionRequest{}}
	for _, c := range f.Folders {
		out.Folders = append(out.Folders, toFolder(c))
	}
	for _, q := range f.Requests {
		e := store.RequestEdit{
			Method: q.Method, URL: q.URL, BodyType: q.BodyType, Body: q.Body, BodyFile: q.BodyFile,
			PreScript: q.PreScript, PostScript: q.PostScript, GraphQLVariables: q.GraphQLVariables, EncodeURL: true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
			Vars: toVars(q.Vars), Headers: toHeaders(q.Headers), BodyFields: []store.BodyField{},
		}
		if e.Method == "" {
			e.Method = "GET"
		}
		if e.BodyType == "" {
			e.BodyType = store.BodyNone
		}
		if q.EncodeURL != nil {
			e.EncodeURL = *q.EncodeURL
		}
		if q.FollowRedirects != nil {
			e.FollowRedirects = *q.FollowRedirects
		}
		if q.MaxRedirects != nil {
			e.MaxRedirects = *q.MaxRedirects
		}
		if q.TimeoutMS != nil {
			e.TimeoutMS = *q.TimeoutMS
		}
		for _, fl := range q.BodyFields {
			e.BodyFields = append(e.BodyFields, store.BodyField{Key: fl.Key, Value: fl.Value, File: fl.File, ContentType: fl.ContentType, Enabled: !fl.Disabled})
		}
		for _, p := range q.DisabledParams {
			e.DisabledParams = append(e.DisabledParams, store.QueryParam(p))
		}
		out.Requests = append(out.Requests, store.CollectionRequest{Name: q.Name, RequestEdit: e})
	}
	return out
}

func fromVars(vars []store.Var) []kv {
	var out []kv
	for _, v := range vars {
		out = append(out, kv{Key: v.Key, Value: v.Value, Disabled: !v.Enabled})
	}
	return out
}

func toVars(vars []kv) []store.Var {
	out := []store.Var{}
	for _, v := range vars {
		out = append(out, store.Var{Key: v.Key, Value: v.Value, Enabled: !v.Disabled})
	}
	return out
}

func fromHeaders(headers []store.Header) []header {
	var out []header
	for _, h := range headers {
		out = append(out, header{Key: h.Key, Value: h.Value, Ignore: h.Ignore, Disabled: !h.Enabled})
	}
	return out
}

func toHeaders(headers []header) []store.Header {
	out := []store.Header{}
	for _, h := range headers {
		out = append(out, store.Header{Key: h.Key, Value: h.Value, Ignore: h.Ignore, Enabled: !h.Disabled})
	}
	return out
}

func ptr[T any](v T) *T { return &v }
