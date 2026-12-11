// Package syncdir writes a workspace's collection to a folder as text files
// and reads it back (docs/adr/0008-synced-folder.md): the format, the file
// names, the scan of a folder and the three-way plan between the base, the
// disk and the database. Git itself is left to the user.
package syncdir

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"strconv"
	"strings"

	"go.yaml.in/yaml/v3"

	"github.com/acoradd/otter/src/internal/store"
)

// Version is the version of the folder format, written in otter.yml.
const Version = 1

// File names with a meaning.
const (
	RootFile   = "otter.yml"
	FolderFile = "folder.yml"
	EnvDir     = "environments"
	Ext        = ".yml"
)

// Defaults left out of a request file.
const (
	defaultMaxRedirects = 10
	defaultTimeoutMS    = 30000
)

// ErrConflict: a file still holds Git conflict markers.
var ErrConflict = errors.New("conflict markers")

// Hash is the SHA-256 of a content, in hex.
func Hash(b []byte) string {
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:])
}

// --- Building YAML with a fixed key order ------------------------------

type mapping struct{ n *yaml.Node }

func newMapping() mapping { return mapping{&yaml.Node{Kind: yaml.MappingNode}} }

func str(s string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: s}
	if strings.Contains(s, "\n") && !hasTrailingSpace(s) {
		n.Style = yaml.LiteralStyle
	}
	return n
}

// hasTrailingSpace: a literal block cannot keep spaces at the end of a line.
func hasTrailingSpace(s string) bool {
	for _, l := range strings.Split(s, "\n") {
		if strings.HasSuffix(l, " ") || strings.HasSuffix(l, "\t") {
			return true
		}
	}
	return strings.ContainsAny(s, "\r")
}

func (m mapping) add(key string, v *yaml.Node) {
	m.n.Content = append(m.n.Content, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!str", Value: key}, v)
}
func (m mapping) str(key, v string) { m.add(key, str(v)) }
func (m mapping) strIf(key, v string) {
	if v != "" {
		m.str(key, v)
	}
}
func (m mapping) boolean(key string, v bool) {
	m.add(key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!bool", Value: strconv.FormatBool(v)})
}
func (m mapping) integer(key string, v int) {
	m.add(key, &yaml.Node{Kind: yaml.ScalarNode, Tag: "!!int", Value: strconv.Itoa(v)})
}

// row is one line: {key: …, value: …}.
func row() mapping {
	m := newMapping()
	m.n.Style = yaml.FlowStyle
	return m
}

func list(rows []mapping) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode}
	for _, r := range rows {
		n.Content = append(n.Content, r.n)
	}
	return n
}

func names(list []string) *yaml.Node {
	n := &yaml.Node{Kind: yaml.SequenceNode}
	for _, s := range list {
		n.Content = append(n.Content, str(s))
	}
	return n
}

func encode(m mapping) []byte {
	var b bytes.Buffer
	enc := yaml.NewEncoder(&b)
	enc.SetIndent(2)
	if err := enc.Encode(&yaml.Node{Kind: yaml.DocumentNode, Content: []*yaml.Node{m.n}}); err != nil {
		panic(err) // nodes are ours
	}
	_ = enc.Close()
	return b.Bytes()
}

func varRows(vars []store.Var) []mapping {
	out := make([]mapping, 0, len(vars))
	for _, v := range vars {
		r := row()
		r.str("key", v.Key)
		r.str("value", v.Value)
		if !v.Enabled {
			r.boolean("enabled", false)
		}
		out = append(out, r)
	}
	return out
}

func headerRows(headers []store.Header) []mapping {
	out := make([]mapping, 0, len(headers))
	for _, h := range headers {
		r := row()
		r.str("key", h.Key)
		if h.Ignore {
			r.boolean("ignore", true)
		} else {
			r.str("value", h.Value)
		}
		if !h.Enabled {
			r.boolean("enabled", false)
		}
		out = append(out, r)
	}
	return out
}

// --- Files ---------------------------------------------------------------

// RootDoc is otter.yml: the workspace's name and the order of its folders.
type RootDoc struct {
	Name  string
	Order []string // directory names
}

// FolderDoc is a folder.yml.
type FolderDoc struct {
	UID     string
	Name    string
	Order   []string // directory names and request file names, without .yml
	Vars    []store.Var
	Headers []store.Header
}

// EncodeRoot writes otter.yml.
func EncodeRoot(d RootDoc) []byte {
	m := newMapping()
	m.integer("otter", Version)
	m.str("name", d.Name)
	if len(d.Order) > 0 {
		m.add("order", names(d.Order))
	}
	return encode(m)
}

// EncodeFolder writes a folder.yml.
func EncodeFolder(d FolderDoc) []byte {
	m := newMapping()
	m.str("uid", d.UID)
	m.str("name", d.Name)
	if len(d.Order) > 0 {
		m.add("order", names(d.Order))
	}
	if len(d.Vars) > 0 {
		m.add("vars", list(varRows(d.Vars)))
	}
	if len(d.Headers) > 0 {
		m.add("headers", list(headerRows(d.Headers)))
	}
	return encode(m)
}

// EncodeRequest writes a request file.
func EncodeRequest(q store.CollectionRequest) []byte {
	e := q.RequestEdit
	m := newMapping()
	m.str("uid", q.UID)
	m.str("name", q.Name)
	m.str("method", e.Method)
	m.str("url", e.URL)
	if len(e.DisabledParams) > 0 {
		rows := make([]mapping, 0, len(e.DisabledParams))
		for _, p := range e.DisabledParams {
			r := row()
			r.str("key", p.Key)
			r.str("value", p.Value)
			r.integer("at", p.At)
			rows = append(rows, r)
		}
		m.add("disabledParams", list(rows))
	}
	if len(e.Vars) > 0 {
		m.add("vars", list(varRows(e.Vars)))
	}
	if len(e.Headers) > 0 {
		m.add("headers", list(headerRows(e.Headers)))
	}
	if e.BodyType != "" && e.BodyType != store.BodyNone {
		b := newMapping()
		b.str("type", e.BodyType)
		switch e.BodyType {
		case store.BodyForm, store.BodyMultipart:
			rows := make([]mapping, 0, len(e.BodyFields))
			for _, f := range e.BodyFields {
				r := row()
				r.str("key", f.Key)
				r.str("value", f.Value)
				if f.File {
					r.boolean("file", true)
				}
				if f.ContentType != "" {
					r.str("contentType", f.ContentType)
				}
				if !f.Enabled {
					r.boolean("enabled", false)
				}
				rows = append(rows, r)
			}
			b.add("fields", list(rows))
		case store.BodyBinaryFile:
			b.str("file", e.BodyFile)
		case store.BodyGraphQL:
			b.str("query", e.Body)
			b.strIf("variables", e.GraphQLVariables)
		default:
			b.str("text", e.Body)
		}
		m.add("body", b.n)
	}
	if e.PreScript != "" || e.PostScript != "" {
		s := newMapping()
		s.strIf("pre", e.PreScript)
		s.strIf("post", e.PostScript)
		m.add("scripts", s.n)
	}
	set := newMapping()
	if !e.EncodeURL {
		set.boolean("encodeUrl", false)
	}
	if !e.FollowRedirects {
		set.boolean("followRedirects", false)
	}
	if e.MaxRedirects != defaultMaxRedirects {
		set.integer("maxRedirects", e.MaxRedirects)
	}
	if e.TimeoutMS != defaultTimeoutMS {
		set.integer("timeoutMs", e.TimeoutMS)
	}
	if len(set.n.Content) > 0 {
		m.add("settings", set.n)
	}
	return encode(m)
}

// EncodeEnv writes an environment file. Secret values are never written.
func EncodeEnv(e store.CollectionEnv) []byte {
	m := newMapping()
	m.str("name", e.Name)
	m.strIf("color", e.Color)
	if len(e.Vars) > 0 {
		rows := make([]mapping, 0, len(e.Vars))
		for _, v := range e.Vars {
			r := row()
			r.str("key", v.Key)
			if v.Secret {
				r.boolean("secret", true)
			} else {
				r.str("value", v.Value)
			}
			if !v.Enabled {
				r.boolean("enabled", false)
			}
			rows = append(rows, r)
		}
		m.add("vars", list(rows))
	}
	return encode(m)
}

// --- Reading -------------------------------------------------------------

type kvDoc struct {
	Key         string `yaml:"key"`
	Value       string `yaml:"value"`
	Enabled     *bool  `yaml:"enabled"`
	Ignore      bool   `yaml:"ignore"`
	File        bool   `yaml:"file"`
	ContentType string `yaml:"contentType"`
	Secret      bool   `yaml:"secret"`
	At          int    `yaml:"at"`
}

func (k kvDoc) on() bool { return k.Enabled == nil || *k.Enabled }

func toVars(rows []kvDoc) []store.Var {
	out := []store.Var{}
	for _, r := range rows {
		out = append(out, store.Var{Key: r.Key, Value: r.Value, Enabled: r.on()})
	}
	return out
}

func toHeaders(rows []kvDoc) []store.Header {
	out := []store.Header{}
	for _, r := range rows {
		h := store.Header{Key: r.Key, Ignore: r.Ignore, Enabled: r.on()}
		if !r.Ignore {
			h.Value = r.Value
		}
		out = append(out, h)
	}
	return out
}

func decode(b []byte, v any) error {
	if hasConflictMarkers(b) {
		return ErrConflict
	}
	if err := yaml.Unmarshal(b, v); err != nil {
		return fmt.Errorf("yaml: %w", err)
	}
	return nil
}

func hasConflictMarkers(b []byte) bool {
	for _, l := range bytes.Split(b, []byte("\n")) {
		if bytes.HasPrefix(l, []byte("<<<<<<< ")) || bytes.HasPrefix(l, []byte(">>>>>>> ")) || bytes.Equal(bytes.TrimRight(l, "\r"), []byte("=======")) {
			return true
		}
	}
	return false
}

// DecodeRoot reads otter.yml.
func DecodeRoot(b []byte) (RootDoc, error) {
	var d struct {
		Otter int      `yaml:"otter"`
		Name  string   `yaml:"name"`
		Order []string `yaml:"order"`
	}
	if err := decode(b, &d); err != nil {
		return RootDoc{}, err
	}
	return RootDoc{Name: d.Name, Order: d.Order}, nil
}

// DecodeFolder reads a folder.yml.
func DecodeFolder(b []byte) (FolderDoc, error) {
	var d struct {
		UID     string   `yaml:"uid"`
		Name    string   `yaml:"name"`
		Order   []string `yaml:"order"`
		Vars    []kvDoc  `yaml:"vars"`
		Headers []kvDoc  `yaml:"headers"`
	}
	if err := decode(b, &d); err != nil {
		return FolderDoc{}, err
	}
	return FolderDoc{UID: d.UID, Name: d.Name, Order: d.Order, Vars: toVars(d.Vars), Headers: toHeaders(d.Headers)}, nil
}

// DecodeRequest reads a request file.
func DecodeRequest(b []byte) (store.CollectionRequest, error) {
	var d struct {
		UID            string  `yaml:"uid"`
		Name           string  `yaml:"name"`
		Method         string  `yaml:"method"`
		URL            string  `yaml:"url"`
		DisabledParams []kvDoc `yaml:"disabledParams"`
		Vars           []kvDoc `yaml:"vars"`
		Headers        []kvDoc `yaml:"headers"`
		Body           *struct {
			Type      string  `yaml:"type"`
			Text      string  `yaml:"text"`
			Query     string  `yaml:"query"`
			Variables string  `yaml:"variables"`
			File      string  `yaml:"file"`
			Fields    []kvDoc `yaml:"fields"`
		} `yaml:"body"`
		Scripts struct {
			Pre  string `yaml:"pre"`
			Post string `yaml:"post"`
		} `yaml:"scripts"`
		Settings struct {
			EncodeURL       *bool `yaml:"encodeUrl"`
			FollowRedirects *bool `yaml:"followRedirects"`
			MaxRedirects    *int  `yaml:"maxRedirects"`
			TimeoutMS       *int  `yaml:"timeoutMs"`
		} `yaml:"settings"`
	}
	if err := decode(b, &d); err != nil {
		return store.CollectionRequest{}, err
	}
	e := store.RequestEdit{
		Method: d.Method, URL: d.URL, BodyType: store.BodyNone,
		PreScript: d.Scripts.Pre, PostScript: d.Scripts.Post,
		EncodeURL: true, FollowRedirects: true, MaxRedirects: defaultMaxRedirects, TimeoutMS: defaultTimeoutMS,
		Vars: toVars(d.Vars), Headers: toHeaders(d.Headers), BodyFields: []store.BodyField{},
	}
	if e.Method == "" {
		e.Method = "GET"
	}
	for _, p := range d.DisabledParams {
		e.DisabledParams = append(e.DisabledParams, store.QueryParam{Key: p.Key, Value: p.Value, At: p.At})
	}
	if d.Body != nil && d.Body.Type != "" {
		e.BodyType = d.Body.Type
		e.Body, e.BodyFile = d.Body.Text, d.Body.File
		if e.BodyType == store.BodyGraphQL {
			e.Body, e.GraphQLVariables = d.Body.Query, d.Body.Variables
		}
		for _, f := range d.Body.Fields {
			e.BodyFields = append(e.BodyFields, store.BodyField{Key: f.Key, Value: f.Value, File: f.File, ContentType: f.ContentType, Enabled: f.on()})
		}
	}
	if s := d.Settings; s.EncodeURL != nil {
		e.EncodeURL = *s.EncodeURL
	}
	if s := d.Settings; s.FollowRedirects != nil {
		e.FollowRedirects = *s.FollowRedirects
	}
	if s := d.Settings; s.MaxRedirects != nil {
		e.MaxRedirects = *s.MaxRedirects
	}
	if s := d.Settings; s.TimeoutMS != nil {
		e.TimeoutMS = *s.TimeoutMS
	}
	return store.CollectionRequest{UID: d.UID, Name: d.Name, RequestEdit: e}, nil
}

// DecodeEnv reads an environment file. Secret values are empty.
func DecodeEnv(b []byte) (store.CollectionEnv, error) {
	var d struct {
		Name  string  `yaml:"name"`
		Color string  `yaml:"color"`
		Vars  []kvDoc `yaml:"vars"`
	}
	if err := decode(b, &d); err != nil {
		return store.CollectionEnv{}, err
	}
	env := store.CollectionEnv{Name: d.Name, Color: d.Color, Vars: []store.EnvVar{}}
	for _, v := range d.Vars {
		ev := store.EnvVar{Key: v.Key, Secret: v.Secret, Enabled: v.on()}
		if !v.Secret {
			ev.Value = v.Value
		}
		env.Vars = append(env.Vars, ev)
	}
	return env, nil
}
