package main

import (
	"context"
	"strconv"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/codegen"
	"github.com/acoradd/otter/src/internal/store"
)

// EventSettingsChanged is emitted after a setting changes, with the new Settings.
const EventSettingsChanged = "settings.changed"

// Setting keys in the setting table.
const (
	settingLanguage      = "language"
	settingTheme         = "theme"
	settingLastWorkspace = "lastWorkspace"
	settingCodeLanguage  = "codeLanguage"
	settingTreeLabel     = "treeLabel"
	settingPreviewCSP    = "previewPageCsp"
)

// What an HTML preview does with the page's own Content-Security-Policy:
// "origin" reads its 'self' as the response's origin (the preview has none),
// "keep" applies it as written, "ignore" leaves it out. Otter's own policy
// applies in every case.
var previewCSPModes = map[string]bool{"origin": true, "keep": true, "ignore": true}

// Panels whose size is remembered, with their default and limits.
var panels = map[string]struct{ def, min, max int }{
	"sidebar":       {300, 200, 640},  // px
	"codePanel":     {560, 320, 1200}, // px
	"responseSplit": {55, 20, 85},     // % of the editor's height given to the request
}

// Tree labels: what the tree shows of a request.
var treeLabels = map[string]bool{"name": true, "url": true}

// Themes the app knows. "system" follows the OS.
var themes = map[string]bool{"system": true, "light": true, "dark": true}

// Languages the UI speaks. "" follows the system language.
var languages = map[string]bool{"": true, "en": true, "fr": true}

// Settings are the app's preferences, stored in otter.db.
type Settings struct {
	// Language is "en" or "fr", or "" to follow the system.
	Language string `json:"language"`
	// Theme is "system", "light" or "dark".
	Theme string `json:"theme"`
	// LastWorkspaceID is the workspace shown at start, 0 when none was chosen.
	LastWorkspaceID int64 `json:"lastWorkspaceId"`
	// CodeLanguage is the last language of the Generate code panel.
	CodeLanguage string `json:"codeLanguage"`
	// TreeLabel is what the tree shows of a request: "name" or "url".
	TreeLabel string `json:"treeLabel"`
	// PreviewPageCSP is what an HTML preview does with the page's own
	// Content-Security-Policy: "origin", "keep" or "ignore".
	PreviewPageCSP string `json:"previewPageCsp"`
	// Panel sizes: the sidebar and the Generate code panel in px, the
	// request's share of the editor in %.
	SidebarWidth   int `json:"sidebarWidth"`
	CodePanelWidth int `json:"codePanelWidth"`
	ResponseSplit  int `json:"responseSplit"`
}

// loadSettings reads the settings, with their defaults.
func loadSettings(ctx context.Context, db *store.DB) (Settings, error) {
	s := Settings{
		Theme: "system", CodeLanguage: "curl", TreeLabel: "name", PreviewPageCSP: "origin",
		SidebarWidth: panels["sidebar"].def, CodePanelWidth: panels["codePanel"].def, ResponseSplit: panels["responseSplit"].def,
	}
	if v, ok, err := db.Setting(ctx, settingPreviewCSP); err != nil {
		return s, err
	} else if ok && previewCSPModes[v] {
		s.PreviewPageCSP = v
	}
	if v, ok, err := db.Setting(ctx, settingTreeLabel); err != nil {
		return s, err
	} else if ok && treeLabels[v] {
		s.TreeLabel = v
	}
	for name, size := range map[string]*int{"sidebar": &s.SidebarWidth, "codePanel": &s.CodePanelWidth, "responseSplit": &s.ResponseSplit} {
		if v, ok, err := db.Setting(ctx, "panel."+name); err != nil {
			return s, err
		} else if n, err := strconv.Atoi(v); ok && err == nil {
			*size = clampPanel(name, n)
		}
	}
	if v, ok, err := db.Setting(ctx, settingLanguage); err != nil {
		return s, err
	} else if ok && languages[v] {
		s.Language = v
	}
	if v, ok, err := db.Setting(ctx, settingTheme); err != nil {
		return s, err
	} else if ok && themes[v] {
		s.Theme = v
	}
	if v, ok, err := db.Setting(ctx, settingCodeLanguage); err != nil {
		return s, err
	} else if ok && knownLanguage(v) {
		s.CodeLanguage = v
	}
	if v, ok, err := db.Setting(ctx, settingLastWorkspace); err != nil {
		return s, err
	} else if ok {
		s.LastWorkspaceID, _ = strconv.ParseInt(v, 10, 64)
	}
	return s, nil
}

// SettingsService reads and changes the app's preferences.
type SettingsService struct {
	db   *store.DB
	emit func(name string, data any)
}

func NewSettingsService(db *store.DB, emit func(string, any)) *SettingsService {
	return &SettingsService{db: db, emit: emit}
}

// GetSettings returns the settings.
func (s *SettingsService) GetSettings(ctx context.Context) (Settings, error) {
	return loadSettings(ctx, s.db)
}

// SetLanguage sets the UI language: "en", "fr", or "" to follow the system.
func (s *SettingsService) SetLanguage(ctx context.Context, language string) error {
	if !languages[language] {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingLanguage, language)
}

// SetTheme sets the theme: "system", "light" or "dark".
func (s *SettingsService) SetTheme(ctx context.Context, theme string) error {
	if !themes[theme] {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingTheme, theme)
}

// setAndBroadcast stores a setting and emits the new settings.
func setAndBroadcast(ctx context.Context, db *store.DB, emit func(string, any), key, value string) error {
	if err := db.SetSetting(ctx, key, value); err != nil {
		return err
	}
	settings, err := loadSettings(ctx, db)
	if err != nil {
		return err
	}
	emit(EventSettingsChanged, settings)
	return nil
}

// SetCodeLanguage remembers the language of the Generate code panel.
func (s *SettingsService) SetCodeLanguage(ctx context.Context, language string) error {
	if !knownLanguage(language) {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingCodeLanguage, language)
}

func knownLanguage(id string) bool {
	for _, l := range codegen.Languages {
		if l.ID == id {
			return true
		}
	}
	return false
}

func clampPanel(name string, size int) int {
	p := panels[name]
	return min(max(size, p.min), p.max)
}

// SetPanelSize remembers the size of a panel ("sidebar", "codePanel" in
// px, "responseSplit" in %), kept within its limits.
func (s *SettingsService) SetPanelSize(ctx context.Context, panel string, size int) error {
	if _, ok := panels[panel]; !ok {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, "panel."+panel, strconv.Itoa(clampPanel(panel, size)))
}

// SetTreeLabel sets what the tree shows of a request: "name" or "url".
func (s *SettingsService) SetTreeLabel(ctx context.Context, label string) error {
	if !treeLabels[label] {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingTreeLabel, label)
}

// SetPreviewPageCSP sets what an HTML preview does with the page's own
// Content-Security-Policy: "origin", "keep" or "ignore".
func (s *SettingsService) SetPreviewPageCSP(ctx context.Context, mode string) error {
	if !previewCSPModes[mode] {
		return apperr.New(apperr.InvalidInput)
	}
	return setAndBroadcast(ctx, s.db, s.emit, settingPreviewCSP, mode)
}
