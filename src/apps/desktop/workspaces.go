package main

import (
	"context"
	"encoding/json"
	"net/url"
	"strconv"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/store"
)

// Events of this service. Their payload is the workspace ID.
const (
	// EventWorkspacesChanged: a workspace was created, renamed or deleted.
	EventWorkspacesChanged = "workspaces.changed"
	// EventRuntimeVarsChanged: a runtime variable of the workspace was set
	// (by a script) or deleted.
	EventRuntimeVarsChanged = "runtimeVars.changed"
	// EventEnvironmentChanged: an environment of the workspace was created,
	// renamed, deleted, edited, or the active one changed.
	EventEnvironmentChanged = "environment.changed"
)

// WorkspaceItem is a workspace in the workspace selector.
type WorkspaceItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// EnvironmentItem is an environment in the environment selector.
type EnvironmentItem struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// Color is the colour of its dot (one of EnvColors); Auto when it is
	// the one its name suggests.
	Color string `json:"color"`
	Auto  bool   `json:"auto"`
}

// WorkspaceView is what the sidebar shows of the open workspace.
type WorkspaceView struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// ActiveEnvironmentID is 0 when no environment is active.
	ActiveEnvironmentID int64             `json:"activeEnvironmentId"`
	Environments        []EnvironmentItem `json:"environments"`
	// Requests is the number of requests in the workspace.
	Requests int `json:"requests"`
	// RuntimeVars is the number of runtime variables of the active environment.
	RuntimeVars int `json:"runtimeVars"`
}

// EnvVarRow is a row of the environment editor.
type EnvVarRow struct {
	Key     string `json:"key"`
	Value   string `json:"value"`
	Secret  bool   `json:"secret"`
	Enabled bool   `json:"enabled"`
	// Locked: a secret that cannot be decrypted here (another machine, a
	// keyring reset); its value is empty and must be entered again.
	Locked bool `json:"locked"`
}

// EnvironmentView is the environment editor.
type EnvironmentView struct {
	ID          int64       `json:"id"`
	WorkspaceID int64       `json:"workspaceId"`
	Name        string      `json:"name"`
	Vars        []EnvVarRow `json:"vars"`
}

// WorkspaceService manages workspaces and their environments.
type WorkspaceService struct {
	db   *store.DB
	emit func(name string, data any)
}

func NewWorkspaceService(db *store.DB, emit func(string, any)) *WorkspaceService {
	return &WorkspaceService{db: db, emit: emit}
}

// ListWorkspaces lists the workspaces by name.
func (s *WorkspaceService) ListWorkspaces(ctx context.Context) ([]WorkspaceItem, error) {
	list, err := s.db.Workspaces(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]WorkspaceItem, len(list))
	for i, w := range list {
		items[i] = WorkspaceItem{ID: w.ID, Name: w.Name}
	}
	return items, nil
}

// GetWorkspaceView returns a workspace with its environments.
func (s *WorkspaceService) GetWorkspaceView(ctx context.Context, id int64) (WorkspaceView, error) {
	w, err := s.db.Workspace(ctx, id)
	if err != nil {
		return WorkspaceView{}, err
	}
	envs, err := s.db.Environments(ctx, id)
	if err != nil {
		return WorkspaceView{}, err
	}
	view := WorkspaceView{ID: w.ID, Name: w.Name, ActiveEnvironmentID: w.ActiveEnvironmentID, Environments: make([]EnvironmentItem, len(envs))}
	for i, e := range envs {
		view.Environments[i] = EnvironmentItem{ID: e.ID, Name: e.Name, Color: e.ShownColor(), Auto: e.Color == ""}
	}
	if view.Requests, err = s.db.CountRequests(ctx, id); err != nil {
		return WorkspaceView{}, err
	}
	runtime, err := s.db.RuntimeVars(ctx, id, w.ActiveEnvironmentID)
	if err != nil {
		return WorkspaceView{}, err
	}
	view.RuntimeVars = len(runtime)
	return view, nil
}

// CreateWorkspace creates a workspace, opens it, and returns its ID.
func (s *WorkspaceService) CreateWorkspace(ctx context.Context, name string) (int64, error) {
	id, err := s.db.CreateWorkspace(ctx, name)
	if err != nil {
		return 0, err
	}
	s.emit(EventWorkspacesChanged, id)
	return id, s.OpenWorkspace(ctx, id)
}

// RenameWorkspace renames a workspace.
func (s *WorkspaceService) RenameWorkspace(ctx context.Context, id int64, name string) error {
	if err := s.db.RenameWorkspace(ctx, id, name); err != nil {
		return err
	}
	s.emit(EventWorkspacesChanged, id)
	return nil
}

// DeleteWorkspace deletes a workspace with everything in it.
func (s *WorkspaceService) DeleteWorkspace(ctx context.Context, id int64) error {
	if err := s.db.DeleteWorkspace(ctx, id); err != nil {
		return err
	}
	s.emit(EventWorkspacesChanged, id)
	return nil
}

// OpenWorkspace makes a workspace the one shown, now and at the next start.
func (s *WorkspaceService) OpenWorkspace(ctx context.Context, id int64) error {
	if _, err := s.db.Workspace(ctx, id); err != nil {
		return err
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingLastWorkspace, strconv.FormatInt(id, 10))
}

// SetActiveEnvironment makes an environment of the workspace the active one,
// or none with envID 0.
func (s *WorkspaceService) SetActiveEnvironment(ctx context.Context, workspaceID, envID int64) error {
	if err := s.db.SetActiveEnvironment(ctx, workspaceID, envID); err != nil {
		return err
	}
	s.emit(EventEnvironmentChanged, workspaceID)
	return nil
}

// CreateEnvironment adds an empty environment to a workspace and returns its ID.
func (s *WorkspaceService) CreateEnvironment(ctx context.Context, workspaceID int64, name string) (int64, error) {
	id, err := s.db.CreateEnvironment(ctx, workspaceID, name)
	if err != nil {
		return 0, err
	}
	s.emit(EventEnvironmentChanged, workspaceID)
	return id, nil
}

// RenameEnvironment renames an environment.
func (s *WorkspaceService) RenameEnvironment(ctx context.Context, id int64, name string) error {
	return s.changeEnvironment(ctx, id, func() error { return s.db.RenameEnvironment(ctx, id, name) })
}

// DuplicateEnvironment copies an environment with its variables and returns
// the copy's ID.
func (s *WorkspaceService) DuplicateEnvironment(ctx context.Context, id int64) (int64, error) {
	var copyID int64
	err := s.changeEnvironment(ctx, id, func() (err error) {
		copyID, err = s.db.DuplicateEnvironment(ctx, id)
		return err
	})
	return copyID, err
}

// SetEnvironmentColor sets the colour of an environment's dot, or "" for
// the one its name suggests.
func (s *WorkspaceService) SetEnvironmentColor(ctx context.Context, id int64, color string) error {
	return s.changeEnvironment(ctx, id, func() error { return s.db.SetEnvironmentColor(ctx, id, color) })
}

// DeleteEnvironment deletes an environment and its variables.
func (s *WorkspaceService) DeleteEnvironment(ctx context.Context, id int64) error {
	return s.changeEnvironment(ctx, id, func() error { return s.db.DeleteEnvironment(ctx, id) })
}

// GetEnvironmentView returns an environment with its variables.
func (s *WorkspaceService) GetEnvironmentView(ctx context.Context, id int64) (EnvironmentView, error) {
	e, err := s.db.Environment(ctx, id)
	if err != nil {
		return EnvironmentView{}, err
	}
	vars, err := s.db.EnvVars(ctx, id)
	if err != nil {
		return EnvironmentView{}, err
	}
	view := EnvironmentView{ID: e.ID, WorkspaceID: e.WorkspaceID, Name: e.Name, Vars: make([]EnvVarRow, len(vars))}
	for i, v := range vars {
		view.Vars[i] = EnvVarRow(v)
	}
	return view, nil
}

// SaveEnvironmentVars replaces the variables of an environment.
func (s *WorkspaceService) SaveEnvironmentVars(ctx context.Context, id int64, vars []EnvVarRow) error {
	list := make([]store.EnvVar, len(vars))
	for i, v := range vars {
		list[i] = store.EnvVar(v)
	}
	return s.changeEnvironment(ctx, id, func() error { return s.db.SetEnvVars(ctx, id, list) })
}

// changeEnvironment runs a change to an environment, then tells its workspace.
func (s *WorkspaceService) changeEnvironment(ctx context.Context, id int64, change func() error) error {
	e, err := s.db.Environment(ctx, id)
	if err != nil {
		return err
	}
	if err := change(); err != nil {
		return err
	}
	s.emit(EventEnvironmentChanged, e.WorkspaceID)
	return nil
}

// DeleteRuntimeVar deletes a runtime variable of a workspace for an
// environment (0: none).
func (s *WorkspaceService) DeleteRuntimeVar(ctx context.Context, workspaceID, envID int64, key string) error {
	if _, err := s.db.Workspace(ctx, workspaceID); err != nil {
		return err
	}
	if err := s.db.DeleteRuntimeVar(ctx, workspaceID, envID, key); err != nil {
		return err
	}
	s.emit(EventRuntimeVarsChanged, workspaceID)
	return nil
}

// RuntimeVarRow is a runtime variable with the request whose script set it.
type RuntimeVarRow struct {
	Key   string `json:"key"`
	Value string `json:"value"`
	// SetBy is the name of the request whose script set it, "" when that
	// request was deleted since.
	SetBy string `json:"setBy"`
	// SetAt is when, in Unix milliseconds (0: unknown, set before Otter kept it).
	SetAt int64 `json:"setAt"`
}

// GetRuntimeVars lists the runtime variables of a workspace for an
// environment (0: none), by name.
func (s *WorkspaceService) GetRuntimeVars(ctx context.Context, workspaceID, envID int64) ([]RuntimeVarRow, error) {
	if _, err := s.db.Workspace(ctx, workspaceID); err != nil {
		return nil, err
	}
	vars, err := s.db.RuntimeVarList(ctx, workspaceID, envID)
	if err != nil {
		return nil, err
	}
	out := make([]RuntimeVarRow, len(vars))
	for i, v := range vars {
		out[i] = RuntimeVarRow{Key: v.Key, Value: v.Value, SetBy: v.RequestName, SetAt: v.SetAt}
	}
	return out, nil
}

// ClearRuntimeVars deletes the runtime variables of a workspace for an
// environment (0: none).
func (s *WorkspaceService) ClearRuntimeVars(ctx context.Context, workspaceID, envID int64) error {
	if _, err := s.db.Workspace(ctx, workspaceID); err != nil {
		return err
	}
	if err := s.db.ClearRuntimeVars(ctx, workspaceID, envID); err != nil {
		return err
	}
	s.emit(EventRuntimeVarsChanged, workspaceID)
	return nil
}

// CodeInvalidProxy is a proxy URL Otter cannot use (param url).
const CodeInvalidProxy apperr.Code = "INVALID_PROXY"

// CodeClientKeyRequired is a client certificate without its key, or a key
// without its certificate.
const CodeClientKeyRequired apperr.Code = "CLIENT_KEY_REQUIRED"

// WorkspaceSettings are a workspace's network settings.
type WorkspaceSettings struct {
	// ProxyURL is "" for the system's proxy.
	ProxyURL       string `json:"proxyUrl"`
	TLSInsecure    bool   `json:"tlsInsecure"`
	CACertPath     string `json:"caCertPath"`
	ClientCertPath string `json:"clientCertPath"`
	ClientKeyPath  string `json:"clientKeyPath"`
	// CookieJar keeps the cookies servers set, until Otter closes.
	CookieJar bool `json:"cookieJar"`
}

// GetWorkspaceSettings returns the network settings of a workspace.
func (s *WorkspaceService) GetWorkspaceSettings(ctx context.Context, workspaceID int64) (WorkspaceSettings, error) {
	n, err := s.db.WorkspaceNetwork(ctx, workspaceID)
	return WorkspaceSettings(n), err
}

// SaveWorkspaceSettings checks and stores the network settings of a
// workspace. Files are read when sending: a missing one is reported then.
func (s *WorkspaceService) SaveWorkspaceSettings(ctx context.Context, workspaceID int64, w WorkspaceSettings) error {
	if p := strings.TrimSpace(w.ProxyURL); p != "" {
		u, err := url.Parse(p)
		if err != nil || u.Host == "" || (u.Scheme != "http" && u.Scheme != "https" && u.Scheme != "socks5" && u.Scheme != "socks5h") {
			return apperr.New(CodeInvalidProxy).With("url", p)
		}
	}
	if (strings.TrimSpace(w.ClientCertPath) == "") != (strings.TrimSpace(w.ClientKeyPath) == "") {
		return apperr.New(CodeClientKeyRequired)
	}
	if err := s.db.SetWorkspaceNetwork(ctx, workspaceID, store.Network(w)); err != nil {
		return err
	}
	s.emit(EventWorkspacesChanged, workspaceID)
	return nil
}

// SessionTab is a tab open in a workspace. Its draft is kept only when it
// holds changes not saved, or when the request is not saved yet (ID < 0).
type SessionTab struct {
	Kind    string        `json:"kind"`
	ID      int64         `json:"id"`
	Preview bool          `json:"preview"`
	Name    string        `json:"name,omitempty"`
	Request *RequestDraft `json:"request,omitempty"`
	Folder  *FolderDraft  `json:"folder,omitempty"`
}

// Session is what a workspace shows, given back at the next start: its
// tabs, the active one, and the expanded folders of the tree.
type Session struct {
	Tabs     []SessionTab `json:"tabs"`
	Active   string       `json:"active"`
	Expanded []int64      `json:"expanded"`
}

// GetSession returns what the workspace showed when last left; empty the
// first time, or when what was stored cannot be read.
func (s *WorkspaceService) GetSession(ctx context.Context, workspaceID int64) (Session, error) {
	out := Session{Tabs: []SessionTab{}, Expanded: []int64{}}
	data, err := s.db.Session(ctx, workspaceID)
	if err != nil || data == "" {
		return out, err
	}
	var stored Session
	if json.Unmarshal([]byte(data), &stored) != nil {
		return out, nil // an older shape: start afresh
	}
	for _, t := range stored.Tabs {
		if t.Kind == "request" || t.Kind == "folder" {
			out.Tabs = append(out.Tabs, t)
		}
	}
	out.Active = stored.Active
	if stored.Expanded != nil {
		out.Expanded = stored.Expanded
	}
	return out, nil
}

// SaveSession stores what the workspace shows. No event: only the app
// that shows it reads it back, at the next start.
func (s *WorkspaceService) SaveSession(ctx context.Context, workspaceID int64, session Session) error {
	data, err := json.Marshal(session)
	if err != nil {
		return err
	}
	return s.db.SetSession(ctx, workspaceID, string(data))
}
