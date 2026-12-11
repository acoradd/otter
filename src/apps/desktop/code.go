package main

import (
	"context"
	"os"
	"strings"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/codegen"
	"github.com/acoradd/otter/src/internal/resolve"
	"github.com/acoradd/otter/src/internal/script"
)

// CodeOptions are the switches of the Generate code panel.
type CodeOptions struct {
	// ReplaceVars: values in the code; off, {{variables}} stay.
	ReplaceVars bool `json:"replaceVars"`
	// ShowSecrets: secret values in the code; off, they stay {{name}}.
	ShowSecrets bool `json:"showSecrets"`
}

// CodeView is the generated code and what the user should know about it.
type CodeView struct {
	Language string `json:"language"`
	Code     string `json:"code"`
	// Warnings of the preview the code comes from (undefined variables…).
	Warnings []resolve.Warning `json:"warnings"`
}

// CodeService writes the final request as code.
type CodeService struct {
	preview *PreviewService
	dialogs Dialogs
}

func NewCodeService(preview *PreviewService, dialogs Dialogs) *CodeService {
	return &CodeService{preview: preview, dialogs: dialogs}
}

// GetLanguages lists the languages code can be generated in.
func (s *CodeService) GetLanguages() []codegen.Language {
	return codegen.Languages
}

// GenerateCode writes a request, as the editor holds it, in a language. It
// resolves the draft like the preview and the send do.
func (s *CodeService) GenerateCode(ctx context.Context, requestID int64, d RequestDraft, language string, o CodeOptions) (CodeView, error) {
	in, err := s.preview.requestInput(ctx, requestID, d)
	if err != nil {
		return CodeView{}, err
	}
	return s.generate(ctx, in, d, language, o)
}

// GenerateDraftCode writes a request not saved yet (in no folder) of a
// workspace in a language.
func (s *CodeService) GenerateDraftCode(ctx context.Context, workspaceID int64, d RequestDraft, language string, o CodeOptions) (CodeView, error) {
	in, err := s.preview.draftInput(ctx, workspaceID, 0, d)
	if err != nil {
		return CodeView{}, err
	}
	return s.generate(ctx, in, d, language, o)
}

func (s *CodeService) generate(ctx context.Context, in resolve.Input, d RequestDraft, language string, o CodeOptions) (CodeView, error) {
	in.KeepVariables = !o.ReplaceVars
	in.KeepSecrets = !o.ShowSecrets
	if o.ReplaceVars {
		in.Dynamic = s.preview.draw()
		// The pre-request script runs too, so what it sets is replaced;
		// its runtime variables are not kept. If it fails, they stay {{name}}.
		if strings.TrimSpace(d.PreScript) != "" {
			names := in.ScriptNames
			if run := runPreScript(ctx, d.PreScript, &in, true, script.DefaultTimeout); run.failed != "" {
				in.ScriptNames = names
			}
		}
	}
	p := resolve.Resolve(in)
	checkFiles(&p)
	code, err := codegen.Generate(language, codegen.FromPreview(p, codegen.Settings{
		FollowRedirects: d.FollowRedirects, MaxRedirects: d.MaxRedirects, TimeoutMS: d.TimeoutMS,
	}))
	if err != nil {
		return CodeView{}, err
	}
	return CodeView{Language: language, Code: code, Warnings: p.Warnings}, nil
}

// SaveCode asks where to save generated code and writes it. It returns the
// path, "" when the user cancelled.
func (s *CodeService) SaveCode(language, code string) (string, error) {
	ext := ".txt"
	for _, l := range codegen.Languages {
		if l.ID == language {
			ext = l.Extension
		}
	}
	dest, err := s.dialogs.SaveFile("", "request"+ext)
	if err != nil || dest == "" {
		return "", err
	}
	if err := os.WriteFile(dest, []byte(code), 0o644); err != nil {
		return "", apperr.Wrap(CodeWriteFailed, err).With("path", dest)
	}
	return dest, nil
}
