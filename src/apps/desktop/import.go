package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/importexport/curl"
	"github.com/acoradd/otter/src/internal/importexport/native"
	"github.com/acoradd/otter/src/internal/importexport/openapi"
	"github.com/acoradd/otter/src/internal/importexport/postman"
	"github.com/acoradd/otter/src/internal/store"
)

// Import error codes.
const (
	// CodeImportExpired is an import or a resync whose analysis is gone
	// (another one replaced it): analyse again.
	CodeImportExpired apperr.Code = "IMPORT_EXPIRED"
	// CodeSeveralCollections is several collections chosen at once.
	CodeSeveralCollections apperr.Code = "IMPORT_SEVERAL_COLLECTIONS"
	// CodeImportEmpty is a source with nothing to import.
	CodeImportEmpty apperr.Code = "IMPORT_EMPTY"
	// CodeFileUnreadable is a chosen file that cannot be read (path).
	CodeFileUnreadable apperr.Code = "FILE_UNREADABLE"
)

// Import formats.
const (
	FormatOtter   = "otter"
	FormatOpenAPI = "openapi"
	FormatPostman = "postman"
	FormatCurl    = "curl"
	FormatBruno   = "bruno"
)

// EventFilesDropped is emitted when files are dropped on the window, with
// their paths: the frontend opens the import.
const EventFilesDropped = "import.filesDropped"

// CurlDraft is a request read from a curl command, for the editor.
type CurlDraft struct {
	Draft RequestDraft `json:"draft"`
	// Ignored are the options Otter has no equivalent for, as typed.
	Ignored []string `json:"ignored"`
}

// ImportInput is what to import: files, a URL or pasted text.
type ImportInput struct {
	Paths []string `json:"paths"`
	URL   string   `json:"url"`
	Text  string   `json:"text"`
	// WorkspaceID gives the network settings a URL is fetched with (0: the
	// system's).
	WorkspaceID int64 `json:"workspaceId"`
}

// ImportAnalysis is what an import would create, before anything is
// written.
type ImportAnalysis struct {
	// Token names this analysis for RunImport.
	Token        string   `json:"token"`
	Format       string   `json:"format"`
	Name         string   `json:"name"`
	Folders      int      `json:"folders"`
	Requests     int      `json:"requests"`
	Environments []string `json:"environments"`
	// Secrets counts secret values; NoKeyring says they will be left empty.
	Secrets   int                    `json:"secrets"`
	NoKeyring bool                   `json:"noKeyring"`
	Warnings  []importexport.Warning `json:"warnings"`
	// Resyncable: an OpenAPI document read from a URL, whose URL can be kept.
	Resyncable bool `json:"resyncable"`
}

// ImportDestination is where an analysed import goes.
type ImportDestination struct {
	// WorkspaceID 0 creates a workspace.
	WorkspaceID int64 `json:"workspaceId"`
	// ParentID is the folder it goes in, 0 for the workspace root.
	ParentID int64 `json:"parentId"`
	// Name replaces the collection's name when set.
	Name string `json:"name"`
	// KeepURL keeps an OpenAPI URL for a resync.
	KeepURL bool `json:"keepUrl"`
}

// ImportDone is what an import created.
type ImportDone struct {
	WorkspaceID int64 `json:"workspaceId"`
	// FolderID is the folder holding the import, 0 when its folders went to
	// the root of a new workspace.
	FolderID       int64 `json:"folderId"`
	SecretsDropped int   `json:"secretsDropped"`
}

// ResyncAdded is a request a resync adds.
type ResyncAdded struct {
	Name string   `json:"name"`
	Key  string   `json:"key"`
	Path []string `json:"path"`
}

// ResyncAnalysis is what a resync would change.
type ResyncAnalysis struct {
	Token string `json:"token"`
	URL   string `json:"url"`
	// LastSyncAt is the previous sync, epoch ms.
	LastSyncAt int64 `json:"lastSyncAt"`
	// Same: the document did not change since the last sync.
	Same      bool                      `json:"same"`
	Added     []ResyncAdded             `json:"added"`
	Updated   []importexport.ResyncItem `json:"updated"`
	Conflicts []importexport.ResyncItem `json:"conflicts"`
	Removed   []importexport.ResyncItem `json:"removed"`
	Unchanged int                       `json:"unchanged"`
	Warnings  []importexport.Warning    `json:"warnings"`
}

// pending is an analysed import waiting for "Import".
type pending struct {
	collection store.Collection
	format     string
	url        string
	hash       string
}

type pendingResync struct {
	source store.ImportSource
	plan   importexport.ResyncPlan
	hash   string
}

// Fetcher downloads a document with a workspace's network settings.
type Fetcher func(ctx context.Context, rawURL string, n httpx.Network) ([]byte, error)

// ImportService reads collections from other tools and writes them.
type ImportService struct {
	db      *store.DB
	emit    func(string, any)
	now     func() time.Time
	dialogs Dialogs
	fetch   Fetcher
	// keyring tells whether secrets can be encrypted.
	keyring func() bool

	mu      sync.Mutex
	imports map[string]pending
	resyncs map[string]pendingResync
}

func NewImportService(db *store.DB, emit func(string, any), now func() time.Time, dialogs Dialogs, fetch Fetcher, keyring func() bool) *ImportService {
	return &ImportService{
		db: db, emit: emit, now: now, dialogs: dialogs, fetch: fetch, keyring: keyring,
		imports: map[string]pending{}, resyncs: map[string]pendingResync{},
	}
}

// fetchHTTP is the real Fetcher.
func fetchHTTP(ctx context.Context, rawURL string, n httpx.Network) ([]byte, error) {
	return httpx.Fetch(ctx, rawURL, n, 60*time.Second)
}

// ParseCurl reads a curl command (bash, cmd or PowerShell) into a draft. It
// writes nothing: the editor shows the draft, the user saves it.
func (s *ImportService) ParseCurl(command string) (CurlDraft, error) {
	r, err := curl.Parse(command)
	if err != nil {
		return CurlDraft{}, err
	}
	return CurlDraft{Draft: toDraft(curlEdit(r)), Ignored: r.Ignored}, nil
}

// curlEdit turns a parsed curl command into a request.
func curlEdit(r curl.Request) store.RequestEdit {
	e := store.RequestEdit{
		Method: r.Method, URL: r.URL, BodyType: r.BodyType, Body: r.Body, BodyFile: r.BodyFile,
		EncodeURL: true, FollowRedirects: r.FollowRedirects, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []store.Var{}, Headers: make([]store.Header, len(r.Headers)), BodyFields: make([]store.BodyField, len(r.Fields)),
	}
	if r.TimeoutMS > 0 {
		e.TimeoutMS = r.TimeoutMS
	}
	for i, h := range r.Headers {
		e.Headers[i] = store.Header{Key: h.Key, Value: h.Value, Enabled: true}
	}
	for i, f := range r.Fields {
		e.BodyFields[i] = store.BodyField{Key: f.Key, Value: f.Value, File: f.File, ContentType: f.ContentType, Enabled: true}
	}
	return e
}

// ChooseImportFiles asks for the files to import; empty when cancelled.
func (s *ImportService) ChooseImportFiles() ([]string, error) {
	paths, err := s.dialogs.OpenFiles("")
	if paths == nil {
		paths = []string{}
	}
	return paths, err
}

// AnalyzeImport reads a source and says what importing it would create.
// Nothing is written.
func (s *ImportService) AnalyzeImport(ctx context.Context, in ImportInput) (ImportAnalysis, error) {
	var p pending
	var warnings []importexport.Warning
	var err error
	switch {
	case strings.TrimSpace(in.URL) != "":
		p, warnings, err = s.readURL(ctx, strings.TrimSpace(in.URL), in.WorkspaceID)
	case len(in.Paths) > 0:
		p, warnings, err = readFiles(in.Paths)
	case strings.TrimSpace(in.Text) != "":
		p, warnings, err = readSource([]byte(in.Text), "", "")
	default:
		return ImportAnalysis{}, apperr.New(CodeImportEmpty)
	}
	if err != nil {
		return ImportAnalysis{}, err
	}
	folders, requests := p.collection.Root.Count()
	a := ImportAnalysis{
		Format: p.format, Name: p.collection.Name, Folders: folders, Requests: requests,
		Environments: []string{}, Warnings: warnings, Resyncable: p.format == FormatOpenAPI && p.url != "",
	}
	if a.Warnings == nil {
		a.Warnings = []importexport.Warning{}
	}
	for _, e := range p.collection.Environments {
		a.Environments = append(a.Environments, e.Name)
		for _, v := range e.Vars {
			if v.Secret && v.Value != "" {
				a.Secrets++
			}
		}
	}
	if requests == 0 && folders == 0 && len(a.Environments) == 0 {
		return ImportAnalysis{}, apperr.New(CodeImportEmpty)
	}
	a.NoKeyring = a.Secrets > 0 && !s.keyring()
	a.Token = newToken()
	s.mu.Lock()
	// One import is analysed at a time: an older analysis is dropped.
	s.imports = map[string]pending{a.Token: p}
	s.mu.Unlock()
	return a, nil
}

func (s *ImportService) readURL(ctx context.Context, rawURL string, workspaceID int64) (pending, []importexport.Warning, error) {
	var n httpx.Network
	if workspaceID != 0 {
		nw, err := s.db.WorkspaceNetwork(ctx, workspaceID)
		if err != nil {
			return pending{}, nil, err
		}
		n = httpx.Network{ProxyURL: nw.ProxyURL, TLSInsecure: nw.TLSInsecure, CACertPath: nw.CACertPath, ClientCertPath: nw.ClientCertPath, ClientKeyPath: nw.ClientKeyPath}
	}
	data, err := s.fetch(ctx, rawURL, n)
	if err != nil {
		return pending{}, nil, err
	}
	name := ""
	if u, err := url.Parse(rawURL); err == nil {
		name = path.Base(u.Path)
	}
	return readSource(data, name, rawURL)
}

// readFiles reads one collection (any format) and any number of Postman
// environments.
func readFiles(paths []string) (pending, []importexport.Warning, error) {
	var main *pending
	var warnings []importexport.Warning
	var envs []store.CollectionEnv
	for _, p := range paths {
		if bundle, ok, err := readBruno(p); err != nil {
			return pending{}, nil, err
		} else if ok {
			if main != nil {
				return pending{}, nil, apperr.New(CodeSeveralCollections)
			}
			got, w, err := parseBruno(bundle)
			if err != nil {
				return pending{}, nil, err
			}
			main, warnings = &got, w
			continue
		}
		data, err := os.ReadFile(p)
		if err != nil {
			return pending{}, nil, apperr.Wrap(CodeFileUnreadable, err).With("path", p)
		}
		if postman.IsEnvironment(data) && !postman.IsCollection(data) {
			env, err := postman.ParseEnvironment(data)
			if err != nil {
				return pending{}, nil, err
			}
			envs = append(envs, env)
			continue
		}
		if main != nil {
			return pending{}, nil, apperr.New(CodeSeveralCollections)
		}
		got, w, err := readSource(data, filepath.Base(p), "")
		if err != nil {
			return pending{}, nil, err
		}
		main, warnings = &got, w
	}
	if main == nil {
		main = &pending{format: FormatPostman, collection: store.Collection{Name: envs[0].Name}}
	}
	main.collection.Environments = append(main.collection.Environments, envs...)
	return *main, warnings, nil
}

// readSource reads a document in any format Otter imports. name is its
// file name, rawURL where it was fetched from.
func readSource(data []byte, name, rawURL string) (pending, []importexport.Warning, error) {
	p := pending{url: rawURL, hash: openapi.Hash(data)}
	var warnings []importexport.Warning
	var err error
	switch {
	case native.Is(data):
		p.format = FormatOtter
		p.collection, err = native.Unmarshal(data)
	case postman.IsCollection(data):
		p.format = FormatPostman
		p.collection, warnings, err = postman.Parse(data)
	case postman.IsEnvironment(data):
		p.format = FormatPostman
		var env store.CollectionEnv
		env, err = postman.ParseEnvironment(data)
		p.collection = store.Collection{Name: env.Name, Environments: []store.CollectionEnv{env}}
	case openapi.Is(data):
		p.format = FormatOpenAPI
		p.collection, warnings, err = openapi.Parse(data, rawURL)
	case curl.IsCurl(string(data)):
		p.format = FormatCurl
		p.collection, err = curlCollection(string(data), name)
	default:
		return pending{}, nil, apperr.New(importexport.CodeUnknownFormat)
	}
	return p, warnings, err
}

// curlCollection makes a folder of one or several curl commands.
func curlCollection(text, name string) (store.Collection, error) {
	name = strings.TrimSuffix(name, filepath.Ext(name))
	if strings.TrimSpace(name) == "" {
		name = "cURL"
	}
	root := store.CollectionFolder{Name: name}
	for _, command := range curl.Split(text) {
		r, err := curl.Parse(command)
		if err != nil {
			return store.Collection{}, err
		}
		e := curlEdit(r)
		root.Requests = append(root.Requests, store.CollectionRequest{Name: requestName(e.Method, e.URL), RequestEdit: e})
	}
	return store.Collection{Name: name, Root: root}, nil
}

// requestName names an imported request after its method and path.
func requestName(method, rawURL string) string {
	p := rawURL
	if u, err := url.Parse(rawURL); err == nil && u.Host != "" {
		p = u.Path
	}
	if p == "" {
		p = "/"
	}
	return method + " " + p
}

func newToken() string {
	b := make([]byte, 12)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// RunImport writes an analysed import in one transaction.
func (s *ImportService) RunImport(ctx context.Context, token string, dest ImportDestination) (ImportDone, error) {
	s.mu.Lock()
	p, ok := s.imports[token]
	s.mu.Unlock()
	if !ok {
		return ImportDone{}, apperr.New(CodeImportExpired)
	}
	c := p.collection
	if n := strings.TrimSpace(dest.Name); n != "" {
		c.Name = n
		c.Root.Name = n
	}
	var src *store.ImportSource
	if dest.KeepURL && p.format == FormatOpenAPI && p.url != "" {
		src = &store.ImportSource{Kind: "openapi", URL: p.url, LastHash: p.hash, LastSyncAt: s.now().UnixMilli()}
	}
	res, err := s.db.ImportCollection(ctx, store.ImportTarget{WorkspaceID: dest.WorkspaceID, ParentID: dest.ParentID}, c, src)
	if err != nil {
		return ImportDone{}, err
	}
	s.mu.Lock()
	delete(s.imports, token)
	s.mu.Unlock()
	if dest.WorkspaceID == 0 {
		s.emit(EventWorkspacesChanged, res.WorkspaceID)
	} else {
		s.emit(EventTreeChanged, TreeChange{WorkspaceID: res.WorkspaceID, FolderIDs: []int64{dest.ParentID}})
		if len(c.Environments) > 0 {
			s.emit(EventEnvironmentChanged, res.WorkspaceID)
		}
	}
	return ImportDone{WorkspaceID: res.WorkspaceID, FolderID: res.FolderID, SecretsDropped: res.SecretsDropped}, nil
}

// AnalyzeResync reads the URL an OpenAPI folder was imported from again
// and says what would change. Nothing is written.
func (s *ImportService) AnalyzeResync(ctx context.Context, folderID int64) (ResyncAnalysis, error) {
	src, err := s.db.ImportSourceOf(ctx, folderID)
	if err != nil {
		return ResyncAnalysis{}, err
	}
	p, warnings, err := s.readURL(ctx, src.URL, src.WorkspaceID)
	if err != nil {
		return ResyncAnalysis{}, err
	}
	if p.format != FormatOpenAPI {
		return ResyncAnalysis{}, apperr.New(importexport.CodeInvalidFile).With("reason", "openapi")
	}
	items, err := s.db.ImportItems(ctx, src.ID)
	if err != nil {
		return ResyncAnalysis{}, err
	}
	plan := importexport.PlanResync(items, p.collection)
	a := ResyncAnalysis{
		URL: src.URL, LastSyncAt: src.LastSyncAt, Same: p.hash == src.LastHash,
		Added: []ResyncAdded{}, Updated: []importexport.ResyncItem{}, Conflicts: nonNil(plan.Conflicts), Removed: nonNil(plan.Removed),
		Unchanged: plan.Unchanged, Warnings: warnings,
	}
	if a.Warnings == nil {
		a.Warnings = []importexport.Warning{}
	}
	for _, add := range plan.Add {
		a.Added = append(a.Added, ResyncAdded{Name: add.Request.Name, Key: add.Request.Key, Path: append([]string{}, add.Path...)})
	}
	names := map[int64]string{}
	for _, it := range items {
		names[it.RequestID] = it.Name
	}
	for _, u := range plan.Update {
		a.Updated = append(a.Updated, importexport.ResyncItem{RequestID: u.RequestID, Name: names[u.RequestID], Key: u.Request.Key})
	}
	a.Token = newToken()
	s.mu.Lock()
	s.resyncs = map[string]pendingResync{a.Token: {source: src, plan: plan, hash: p.hash}}
	s.mu.Unlock()
	return a, nil
}

func nonNil(items []importexport.ResyncItem) []importexport.ResyncItem {
	if items == nil {
		return []importexport.ResyncItem{}
	}
	return items
}

// ApplyResync applies an analysed resync: additions, and updates of the
// requests not edited locally. Removed requests stay.
func (s *ImportService) ApplyResync(ctx context.Context, token string) error {
	s.mu.Lock()
	r, ok := s.resyncs[token]
	s.mu.Unlock()
	if !ok {
		return apperr.New(CodeImportExpired)
	}
	if err := s.db.ApplyResync(ctx, r.source.ID, r.plan.Add, r.plan.Update, r.hash, s.now().UnixMilli()); err != nil {
		return err
	}
	s.mu.Lock()
	delete(s.resyncs, token)
	s.mu.Unlock()
	// Added requests may sit in new folders: the import's folders are
	// refetched.
	folders, err := s.db.Subfolders(ctx, r.source.FolderID)
	if err != nil {
		return err
	}
	s.emit(EventTreeChanged, TreeChange{WorkspaceID: r.source.WorkspaceID, FolderIDs: folders})
	for _, u := range r.plan.Update {
		s.emit(EventRequestChanged, u.RequestID)
	}
	return nil
}
