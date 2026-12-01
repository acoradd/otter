package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/importexport"
	"github.com/acoradd/otter/src/internal/importexport/bruno"
	"github.com/acoradd/otter/src/internal/importexport/native"
	"github.com/acoradd/otter/src/internal/importexport/openapi"
	"github.com/acoradd/otter/src/internal/importexport/postman"
	"github.com/acoradd/otter/src/internal/store"
)

// settingExportDir is the folder the last export went to.
const settingExportDir = "exportDir"

// CodeExportFormat is an export format Otter does not write.
const CodeExportFormat apperr.Code = "EXPORT_FORMAT"

// ExportRequest says what to export and how.
type ExportRequest struct {
	WorkspaceID int64 `json:"workspaceId"`
	// FolderID is the folder to export, 0 for the whole workspace.
	FolderID int64 `json:"folderId"`
	// Format is otter, openapi or postman.
	Format string `json:"format"`
	// IncludeSecrets writes secret values in clear.
	IncludeSecrets bool `json:"includeSecrets"`
	// OpenAPI options.
	YAML     bool `json:"yaml"`
	Examples bool `json:"examples"`
	Servers  bool `json:"servers"`
}

// ExportDone is where the export went and what it lost; Path is "" when
// the save dialog was cancelled.
type ExportDone struct {
	Path     string                 `json:"path"`
	Warnings []importexport.Warning `json:"warnings"`
}

// ExportService writes collections to files.
type ExportService struct {
	db      *store.DB
	dialogs Dialogs
}

func NewExportService(db *store.DB, dialogs Dialogs) *ExportService {
	return &ExportService{db: db, dialogs: dialogs}
}

// Export asks where to save, then writes the workspace or folder in the
// chosen format. Secret values are left out unless asked for.
func (s *ExportService) Export(ctx context.Context, r ExportRequest) (ExportDone, error) {
	c, err := s.db.ExportCollection(ctx, r.WorkspaceID, r.FolderID, r.IncludeSecrets)
	if err != nil {
		return ExportDone{}, err
	}
	var data []byte
	warnings := []importexport.Warning{}
	var ext string
	switch r.Format {
	case FormatOtter:
		data, ext = native.Marshal(c), ".otter.json"
	case FormatPostman:
		data, warnings = postman.Marshal(c)
		ext = ".postman_collection.json"
	case FormatBruno:
		return s.exportBruno(ctx, c)
	case FormatOpenAPI:
		data, warnings = openapi.Export(c, openapi.ExportOptions{YAML: r.YAML, Examples: r.Examples, Servers: r.Servers})
		ext = ".openapi.json"
		if r.YAML {
			ext = ".openapi.yaml"
		}
	default:
		return ExportDone{}, apperr.New(CodeExportFormat)
	}
	dir, _, err := s.db.Setting(ctx, settingExportDir)
	if err != nil {
		return ExportDone{}, err
	}
	dest, err := s.dialogs.SaveFile(dir, fileName(c.Name)+ext)
	if err != nil || dest == "" {
		return ExportDone{Warnings: warnings}, err
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return ExportDone{}, apperr.Wrap(CodeWriteFailed, err).With("path", dest)
	}
	if err := s.db.SetSetting(ctx, settingExportDir, dirOf(dest)); err != nil {
		return ExportDone{}, err
	}
	return ExportDone{Path: dest, Warnings: warnings}, nil
}

var unsafeFileChars = regexp.MustCompile(`[<>:"/\\|?*\x00-\x1f]+`)

// fileName makes a name safe as a file name on every OS.
func fileName(name string) string {
	n := strings.Trim(unsafeFileChars.ReplaceAllString(name, "-"), " .-")
	if n == "" {
		return "otter"
	}
	return n
}

// exportBruno asks for a folder and writes the collection folder in it,
// named after the collection ("name (2)" when taken).
func (s *ExportService) exportBruno(ctx context.Context, c store.Collection) (ExportDone, error) {
	files, warnings := bruno.Export(c)
	dir, _, err := s.db.Setting(ctx, settingExportDir)
	if err != nil {
		return ExportDone{}, err
	}
	parent, err := s.dialogs.ChooseDirectory(dir)
	if err != nil || parent == "" {
		return ExportDone{Warnings: warnings}, err
	}
	dest := filepath.Join(parent, fileName(c.Name))
	for i := 2; ; i++ {
		if _, err := os.Stat(dest); errors.Is(err, os.ErrNotExist) {
			break
		}
		dest = filepath.Join(parent, fileName(c.Name)+" ("+strconv.Itoa(i)+")")
	}
	for name, data := range files {
		p := filepath.Join(dest, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return ExportDone{}, apperr.Wrap(CodeWriteFailed, err).With("path", p)
		}
		if err := os.WriteFile(p, data, 0o644); err != nil {
			return ExportDone{}, apperr.Wrap(CodeWriteFailed, err).With("path", p)
		}
	}
	if err := s.db.SetSetting(ctx, settingExportDir, parent); err != nil {
		return ExportDone{}, err
	}
	return ExportDone{Path: dest, Warnings: warnings}, nil
}
