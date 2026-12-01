package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/codegen"
)

func TestGenerateCode(t *testing.T) {
	f := newSendFixture(t, "https://api.test")
	s := NewCodeService(NewPreviewService(f.db, "linux"), f.dialogs)

	shown := must(s.GenerateCode(ctx, f.req, f.draft, "curl", CodeOptions{ReplaceVars: true, ShowSecrets: true}))
	if !strings.Contains(shown.Code, "'https://api.test/users'") || !strings.Contains(shown.Code, "Bearer s3cr3t") {
		t.Errorf("values replaced, secret shown:\n%s", shown.Code)
	}
	hidden := must(s.GenerateCode(ctx, f.req, f.draft, "curl", CodeOptions{ReplaceVars: true}))
	if strings.Contains(hidden.Code, "s3cr3t") || !strings.Contains(hidden.Code, "Bearer {{token}}") {
		t.Errorf("by default the secret stays a placeholder:\n%s", hidden.Code)
	}
	kept := must(s.GenerateCode(ctx, f.req, f.draft, "python", CodeOptions{}))
	if !strings.Contains(kept.Code, `"{{baseUrl}}/users"`) {
		t.Errorf("variables kept:\n%s", kept.Code)
	}
	if len(s.GetLanguages()) != len(codegen.Languages) {
		t.Error("every language is offered")
	}
	_, err := s.GenerateCode(ctx, f.req, f.draft, "cobol", CodeOptions{})
	wantCode(t, err, codegen.CodeUnknownLanguage)
	_, err = s.GenerateCode(ctx, 999, f.draft, "curl", CodeOptions{})
	wantCode(t, err, apperr.NotFound)

	dest := filepath.Join(t.TempDir(), "req.py")
	f.dialogs.save = dest
	if got := must(s.SaveCode("python", "print(1)\n")); got != dest {
		t.Fatalf("saved to %q", got)
	}
	if data, _ := os.ReadFile(dest); string(data) != "print(1)\n" || f.dialogs.names[len(f.dialogs.names)-1] != "request.py" {
		t.Errorf("saved %q as %v", data, f.dialogs.names)
	}
}

func TestCodeLanguageSetting(t *testing.T) {
	db := openDB(t)
	s := NewSettingsService(db, func(string, any) {})
	if must(s.GetSettings(ctx)).CodeLanguage != "curl" {
		t.Error("cURL by default")
	}
	if err := s.SetCodeLanguage(ctx, "go"); err != nil {
		t.Fatal(err)
	}
	if must(s.GetSettings(ctx)).CodeLanguage != "go" {
		t.Error("remembered")
	}
	wantCode(t, s.SetCodeLanguage(ctx, "cobol"), apperr.InvalidInput)
}
