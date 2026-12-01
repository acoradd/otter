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
	// Path is where to write: the file, or for Bruno the folder the
	// collection folder goes in. "" asks with the save dialog.
	Path string `json:"path"`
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
	ext, err := exportExt(r)
	if err != nil {
		return ExportDone{}, err
	}
	c, err := s.db.ExportCollection(ctx, r.WorkspaceID, r.FolderID, r.IncludeSecrets)
	if err != nil {
		return ExportDone{}, err
	}
	var data []byte
	warnings := []importexport.Warning{}
	switch r.Format {
	case FormatOtter:
		data = native.Marshal(c)
	case FormatPostman:
		data, warnings = postman.Marshal(c)
	case FormatBruno:
		return s.exportBruno(ctx, c, r.Path)
	case FormatOpenAPI:
		data, warnings = openapi.Export(c, openapi.ExportOptions{YAML: r.YAML, Examples: r.Examples, Servers: r.Servers})
	}
	dest := r.Path
	if dest == "" {
		dir, _, err := s.db.Setting(ctx, settingExportDir)
		if err != nil {
			return ExportDone{}, err
		}
		if dest, err = s.dialogs.SaveFile(dir, fileName(c.Name)+ext); err != nil || dest == "" {
			return ExportDone{Warnings: warnings}, err
		}
	}
	if err := os.WriteFile(dest, data, 0o644); err != nil {
		return ExportDone{}, apperr.Wrap(CodeWriteFailed, err).With("path", dest)
	}
	if err := s.db.SetSetting(ctx, settingExportDir, dirOf(dest)); err != nil {
		return ExportDone{}, err
	}
	return ExportDone{Path: dest, Warnings: warnings}, nil
}

// exportExt is the file extension of a format; "" for Bruno, a folder.
func exportExt(r ExportRequest) (string, error) {
	switch r.Format {
	case FormatOtter:
		return ".otter.json", nil
	case FormatPostman:
		return ".postman_collection.json", nil
	case FormatBruno:
		return "", nil
	case FormatOpenAPI:
		if r.YAML {
			return ".openapi.yaml", nil
		}
		return ".openapi.json", nil
	}
	return "", apperr.New(CodeExportFormat)
}

// exportName is the name of what is exported: the folder's, or the workspace's.
func (s *ExportService) exportName(ctx context.Context, r ExportRequest) (string, error) {
	if r.FolderID != 0 {
		f, err := s.db.Folder(ctx, r.FolderID)
		return f.Name, err
	}
	w, err := s.db.Workspace(ctx, r.WorkspaceID)
	return w.Name, err
}

// exportDir is the folder exports start in: the last one used, else the
// home folder.
func (s *ExportService) exportDir(ctx context.Context) (string, error) {
	dir, _, err := s.db.Setting(ctx, settingExportDir)
	if err != nil || dir != "" {
		return dir, err
	}
	home, _ := os.UserHomeDir()
	return home, nil
}

// SuggestExportPath returns where an export would go by default: the file
// in the last export folder, or for Bruno that folder.
func (s *ExportService) SuggestExportPath(ctx context.Context, r ExportRequest) (string, error) {
	ext, err := exportExt(r)
	if err != nil {
		return "", err
	}
	name, err := s.exportName(ctx, r)
	if err != nil {
		return "", err
	}
	dir, err := s.exportDir(ctx)
	if err != nil || r.Format == FormatBruno {
		return dir, err
	}
	return filepath.Join(dir, fileName(name)+ext), nil
}

// ChooseExportPath asks where to export, starting from path: a file, or
// for Bruno a folder. "" when cancelled.
func (s *ExportService) ChooseExportPath(ctx context.Context, r ExportRequest) (string, error) {
	if r.Path == "" {
		var err error
		if r.Path, err = s.SuggestExportPath(ctx, r); err != nil {
			return "", err
		}
	}
	if r.Format == FormatBruno {
		return s.dialogs.ChooseDirectory(r.Path)
	}
	return s.dialogs.SaveFile(filepath.Dir(r.Path), filepath.Base(r.Path))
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

// exportBruno writes the collection folder in parent (asked for when ""),
// named after the collection ("name (2)" when taken).
func (s *ExportService) exportBruno(ctx context.Context, c store.Collection, parent string) (ExportDone, error) {
	files, warnings := bruno.Export(c)
	if parent == "" {
		dir, _, err := s.db.Setting(ctx, settingExportDir)
		if err != nil {
			return ExportDone{}, err
		}
		if parent, err = s.dialogs.ChooseDirectory(dir); err != nil || parent == "" {
			return ExportDone{Warnings: warnings}, err
		}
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
