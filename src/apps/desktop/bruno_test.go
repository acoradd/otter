package main

import (
	"archive/zip"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/importexport"
)

const brunoDir = "../../internal/importexport/bruno/testdata/shop"

// zipOf zips a folder under a top folder, as Bruno or an OS would.
func zipOf(t *testing.T, dir string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "export.zip")
	f := must(os.Create(path))
	z := zip.NewWriter(f)
	err := filepath.Walk(dir, func(p string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		rel, _ := filepath.Rel(filepath.Dir(dir), p)
		w := must(z.Create(filepath.ToSlash(rel)))
		_, err = w.Write(must(os.ReadFile(p)))
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	z.Close()
	f.Close()
	return path
}

func TestImportBruno(t *testing.T) {
	db := openDB(t)
	s := importService(db, nil, nil, true)
	for _, path := range []string{brunoDir, filepath.Join(brunoDir, "opencollection.yml"), zipOf(t, brunoDir)} {
		a := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{path}}))
		if a.Format != FormatBruno || a.Name != "Shop" || a.Folders != 3 || a.Requests != 7 || !reflect.DeepEqual(a.Environments, []string{"Dev"}) {
			t.Errorf("%s: analysis = %+v", path, a)
		}
	}
	a := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{brunoDir}}))
	done := must(s.RunImport(ctx, a.Token, ImportDestination{}))
	if done.FolderID == 0 {
		t.Error("a root with headers is one folder")
	}

	// An older collection, in .bru files.
	old := t.TempDir()
	os.WriteFile(filepath.Join(old, "bruno.json"), []byte(`{"name":"x"}`), 0o644)
	os.WriteFile(filepath.Join(old, "get.bru"), []byte("meta {}"), 0o644)
	_, err := s.AnalyzeImport(ctx, ImportInput{Paths: []string{old}})
	wantCode(t, err, importexport.CodeInvalidFile)
	_, err = s.AnalyzeImport(ctx, ImportInput{Paths: []string{t.TempDir()}})
	wantCode(t, err, importexport.CodeUnknownFormat)

	// Exported as a Bruno folder, then read back.
	out := t.TempDir()
	x := NewExportService(db, &fakeDialogs{folder: out})
	res := must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatBruno}))
	if res.Path != filepath.Join(out, "Shop") {
		t.Errorf("export = %+v", res)
	}
	if _, err := os.Stat(filepath.Join(res.Path, "opencollection.yml")); err != nil {
		t.Error(err)
	}
	again := must(x.Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatBruno}))
	if again.Path != filepath.Join(out, "Shop (2)") {
		t.Errorf("an existing folder is not overwritten: %s", again.Path)
	}
	b := must(s.AnalyzeImport(ctx, ImportInput{Paths: []string{res.Path}}))
	back := must(s.RunImport(ctx, b.Token, ImportDestination{}))
	first := must(db.ExportCollection(ctx, done.WorkspaceID, 0, true))
	second := must(db.ExportCollection(ctx, back.WorkspaceID, 0, true))
	if !reflect.DeepEqual(first.Root.WithoutUIDs(), second.Root.WithoutUIDs()) {
		t.Errorf("round trip:\n%+v\n%+v", first.Root, second.Root)
	}
	cancelled := must(NewExportService(db, &fakeDialogs{}).Export(ctx, ExportRequest{WorkspaceID: done.WorkspaceID, Format: FormatBruno}))
	if cancelled.Path != "" {
		t.Errorf("cancelled = %+v", cancelled)
	}
}
