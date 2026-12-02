package main

import (
	"context"
	"errors"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/store"
)

var ctx = context.Background()

// emitted records the events a service emits.
type emitted struct{ events []event }

type event struct {
	Name string
	Data any
}

func (e *emitted) emit(name string, data any) { e.events = append(e.events, event{name, data}) }

func (e *emitted) names() []string {
	names := make([]string, len(e.events))
	for i, ev := range e.events {
		names[i] = ev.Name
	}
	return names
}

func openDB(t *testing.T) *store.DB {
	t.Helper()
	db, err := store.Open(ctx, filepath.Join(t.TempDir(), store.FileName))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	return db
}

func wantCode(t *testing.T, err error, code apperr.Code) {
	t.Helper()
	var e *apperr.Error
	if !errors.As(err, &e) || e.Code != code {
		t.Fatalf("error = %v, want %s", err, code)
	}
}

// must returns v, and fails the test (panics) on err.
func must[T any](v T, err error) T {
	if err != nil {
		panic(err)
	}
	return v
}

func TestSettingsDefaultsAndChanges(t *testing.T) {
	db := openDB(t)
	rec := &emitted{}
	s := NewSettingsService(db, rec.emit)

	defaults := Settings{Theme: "system", CodeLanguage: "curl", TreeLabel: "name", PreviewPageCSP: "origin", SidebarWidth: 300, CodePanelWidth: 560, ResponseSplit: 55}
	if got := must(s.GetSettings(ctx)); got != defaults {
		t.Fatalf("defaults = %+v", got)
	}
	if err := s.SetLanguage(ctx, "fr"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTheme(ctx, "dark"); err != nil {
		t.Fatal(err)
	}
	want := defaults
	want.Language, want.Theme = "fr", "dark"
	if got := must(s.GetSettings(ctx)); got != want {
		t.Fatalf("settings = %+v, want %+v", got, want)
	}
	last := rec.events[len(rec.events)-1]
	if last.Name != EventSettingsChanged || last.Data != want {
		t.Fatalf("last event = %+v, want settings.changed with %+v", last, want)
	}

	wantCode(t, s.SetLanguage(ctx, "de"), apperr.InvalidInput)
	wantCode(t, s.SetTheme(ctx, "blue"), apperr.InvalidInput)
	if len(rec.events) != 2 {
		t.Fatalf("refused changes emitted events: %v", rec.names())
	}
	// Back to following the system language.
	if err := s.SetLanguage(ctx, ""); err != nil {
		t.Fatal(err)
	}

	// Panel sizes stay within their limits; the tree shows names or URLs.
	if err := s.SetPanelSize(ctx, "sidebar", 420); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPanelSize(ctx, "codePanel", 5000); err != nil {
		t.Fatal(err)
	}
	if err := s.SetTreeLabel(ctx, "url"); err != nil {
		t.Fatal(err)
	}
	if err := s.SetPreviewPageCSP(ctx, "keep"); err != nil {
		t.Fatal(err)
	}
	got := must(s.GetSettings(ctx))
	if got.SidebarWidth != 420 || got.CodePanelWidth != 1200 || got.ResponseSplit != 55 || got.TreeLabel != "url" || got.PreviewPageCSP != "keep" {
		t.Errorf("settings = %+v", got)
	}
	wantCode(t, s.SetPanelSize(ctx, "terminal", 10), apperr.InvalidInput)
	wantCode(t, s.SetTreeLabel(ctx, "method"), apperr.InvalidInput)
	wantCode(t, s.SetPreviewPageCSP(ctx, "relax"), apperr.InvalidInput)
}

func TestWorkspaceCommandsEmitAndOpen(t *testing.T) {
	db := openDB(t)
	rec := &emitted{}
	s := NewWorkspaceService(db, rec.emit)
	settings := NewSettingsService(db, rec.emit)

	id := must(s.CreateWorkspace(ctx, "Payments API"))
	if got := rec.names(); !reflect.DeepEqual(got, []string{EventWorkspacesChanged, EventSettingsChanged}) {
		t.Fatalf("events = %v", got)
	}
	if got := must(settings.GetSettings(ctx)).LastWorkspaceID; got != id {
		t.Fatalf("a new workspace should be opened: last = %d, want %d", got, id)
	}

	other := must(s.CreateWorkspace(ctx, "Auth"))
	if err := s.OpenWorkspace(ctx, id); err != nil {
		t.Fatal(err)
	}
	wantCode(t, s.OpenWorkspace(ctx, 999), apperr.NotFound)

	if err := s.RenameWorkspace(ctx, other, "Identity"); err != nil {
		t.Fatal(err)
	}
	list := must(s.ListWorkspaces(ctx))
	want := []WorkspaceItem{{other, "Identity"}, {id, "Payments API"}}
	if !reflect.DeepEqual(list, want) {
		t.Fatalf("list = %+v, want %+v", list, want)
	}

	rec.events = nil
	if err := s.DeleteWorkspace(ctx, other); err != nil {
		t.Fatal(err)
	}
	if len(rec.events) != 1 || rec.events[0] != (event{EventWorkspacesChanged, other}) {
		t.Fatalf("events = %+v", rec.events)
	}
	wantCode(t, s.RenameWorkspace(ctx, other, "x"), apperr.NotFound)
	_, err := s.CreateWorkspace(ctx, " ")
	wantCode(t, err, store.CodeNameRequired)
}

func TestEnvironmentCommands(t *testing.T) {
	db := openDB(t)
	rec := &emitted{}
	s := NewWorkspaceService(db, rec.emit)
	ws := must(s.CreateWorkspace(ctx, "API"))
	rec.events = nil

	dev := must(s.CreateEnvironment(ctx, ws, "dev"))
	prod := must(s.CreateEnvironment(ctx, ws, "prod"))
	if err := s.SetActiveEnvironment(ctx, ws, prod); err != nil {
		t.Fatal(err)
	}
	if err := s.RenameEnvironment(ctx, prod, "production"); err != nil {
		t.Fatal(err)
	}
	vars := []EnvVarRow{
		{Key: "baseUrl", Value: "https://dev.api.test", Enabled: true},
		{Key: "token", Value: "s3cr3t", Secret: true, Enabled: true},
	}
	if err := s.SaveEnvironmentVars(ctx, dev, vars); err != nil {
		t.Fatal(err)
	}
	for _, ev := range rec.events {
		if ev != (event{EventEnvironmentChanged, ws}) {
			t.Fatalf("event %+v: want environment.changed for workspace %d", ev, ws)
		}
	}
	if len(rec.events) != 5 { // two creates, activate, rename, save
		t.Fatalf("events = %v", rec.names())
	}

	view := must(s.GetWorkspaceView(ctx, ws))
	wantView := WorkspaceView{ID: ws, Name: "API", ActiveEnvironmentID: prod, Environments: []EnvironmentItem{{dev, "dev", "gray", true}, {prod, "production", "red", true}}}
	if !reflect.DeepEqual(view, wantView) {
		t.Fatalf("workspace view = %+v, want %+v", view, wantView)
	}
	env := must(s.GetEnvironmentView(ctx, dev))
	wantEnv := EnvironmentView{ID: dev, WorkspaceID: ws, Name: "dev", Vars: vars}
	if !reflect.DeepEqual(env, wantEnv) {
		t.Fatalf("environment view = %+v, want %+v", env, wantEnv)
	}

	rec.events = nil
	wantCode(t, s.SaveEnvironmentVars(ctx, dev, []EnvVarRow{{Key: "bad key"}}), store.CodeInvalidVarKey)
	wantCode(t, s.DeleteEnvironment(ctx, 999), apperr.NotFound)
	_, err := s.GetEnvironmentView(ctx, 999)
	wantCode(t, err, apperr.NotFound)
	if len(rec.events) != 0 {
		t.Fatalf("failed commands emitted: %v", rec.names())
	}

	if err := s.DeleteEnvironment(ctx, prod); err != nil {
		t.Fatal(err)
	}
	if view := must(s.GetWorkspaceView(ctx, ws)); view.ActiveEnvironmentID != 0 || len(view.Environments) != 1 {
		t.Fatalf("after deleting the active environment: %+v", view)
	}
}

func TestDeleteRuntimeVar(t *testing.T) {
	db := openDB(t)
	rec := &emitted{}
	s := NewWorkspaceService(db, rec.emit)
	ws := must(s.CreateWorkspace(ctx, "API"))
	wantCode(t, s.DeleteRuntimeVar(ctx, ws, 0, "token"), apperr.NotFound)
	wantCode(t, s.DeleteRuntimeVar(ctx, 999, 0, "token"), apperr.NotFound)
	rec.events = nil
	// Scripts write runtime variables (step 7); here, through the preview's loader.
	seedRuntime(t, db, ws, "token")
	if err := s.DeleteRuntimeVar(ctx, ws, 0, "token"); err != nil {
		t.Fatal(err)
	}
	if len(rec.events) != 1 || rec.events[0] != (event{EventRuntimeVarsChanged, ws}) {
		t.Fatalf("events = %+v", rec.events)
	}
}

func seedRuntime(t *testing.T, db *store.DB, ws int64, key string) {
	t.Helper()
	if err := db.SetRuntimeVar(ctx, ws, 0, key, "value", 0, time.Time{}); err != nil {
		t.Fatal(err)
	}
}

func TestSession(t *testing.T) {
	db := openDB(t)
	s := NewWorkspaceService(db, func(string, any) {})
	ws := must(s.CreateWorkspace(ctx, "API"))
	if got := must(s.GetSession(ctx, ws)); len(got.Tabs) != 0 || len(got.Expanded) != 0 || got.Active != "" {
		t.Fatalf("first session = %+v", got)
	}
	draft := RequestDraft{Method: "POST", URL: "https://api.test/x"}
	want := Session{
		Tabs: []SessionTab{
			{Kind: "request", ID: 4, Preview: true},
			{Kind: "request", ID: -1, Name: "New request", Request: &draft},
			{Kind: "folder", ID: 2, Folder: &FolderDraft{}},
		},
		Active:   "request:-1",
		Expanded: []int64{2, 3},
	}
	if err := s.SaveSession(ctx, ws, want); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GetSession(ctx, ws)); !reflect.DeepEqual(got, want) {
		t.Errorf("session = %+v\nwant %+v", got, want)
	}
	// Unreadable data: start afresh.
	if err := db.SetSession(ctx, ws, "[1,2"); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GetSession(ctx, ws)); len(got.Tabs) != 0 {
		t.Errorf("broken session = %+v", got)
	}
	wantCode(t, s.SaveSession(ctx, 999, Session{}), apperr.NotFound)
}
