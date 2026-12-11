package main

import (
	"context"
	"slices"
	"strings"
	"time"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
	"github.com/acoradd/otter/src/internal/resolve"
	"github.com/acoradd/otter/src/internal/script"
)

// CodePreScriptError: the pre-request script did not finish (it threw or
// took too long): nothing was sent.
const CodePreScriptError apperr.Code = "PRE_SCRIPT_ERROR"

// preRun is what a pre-request script did before a send.
type preRun struct {
	logs []script.Log
	// failed is SCRIPT_ERROR or SCRIPT_TIMEOUT, "" when it finished.
	failed apperr.Code
	// runtime are the runtime variables it set.
	runtime []script.Var
	// base is the request it saw, resolved without its variables.
	base resolve.Preview
}

// runPreScript runs the pre-request script of one send on in, whose
// dynamic values are drawn already. The variables it sets become the
// script layer of in (in.Script), the runtime ones are added to in.Runtime;
// whether they are kept is the caller's call. noRuntime refuses
// bru.setRuntimeVar (a burst).
func runPreScript(ctx context.Context, source string, in *resolve.Input, noRuntime bool, timeout time.Duration) preRun {
	in.ScriptNames = nil
	p := resolve.Resolve(*in)
	run := preRun{base: p}

	req := &script.Request{Method: p.Method, URL: p.URL, Headers: []script.Header{}}
	for _, h := range p.Headers {
		if !h.Ignored {
			req.Headers = append(req.Headers, script.Header{Key: h.Key, Value: h.Value})
		}
	}
	switch p.BodyType {
	case "json", "xml", "text", "graphql":
		req.Body = p.Body
	case "form-urlencoded":
		req.Body = resolve.EncodeForm(p.BodyFields)
	}
	resolved := map[string]string{}
	for _, v := range p.Vars {
		if v.Source != nil && !v.Computed {
			resolved[v.Key] = v.Value
		}
	}
	env := map[string]string{}
	if in.Env != nil {
		for _, v := range in.Env.Vars {
			if v.Enabled {
				env[v.Key] = v.Value
			}
		}
	}
	result := script.Run(ctx, source, script.Input{
		Request:   req,
		Var:       func(name string) (string, bool) { v, ok := resolved[name]; return v, ok },
		EnvVar:    func(name string) (string, bool) { v, ok := env[name]; return v, ok },
		NoRuntime: noRuntime,
	}, timeout)
	for i := range result.Logs {
		result.Logs[i].Phase = "pre"
	}
	run.logs, run.failed, run.runtime = result.Logs, result.Error, result.RuntimeVars
	if run.failed != "" {
		return run
	}
	// Copies of a burst share the input's slices: never append in place.
	in.Script, in.Runtime = slices.Clip(in.Script), slices.Clip(in.Runtime)
	for _, v := range result.Vars {
		in.Script = append(in.Script, resolve.Var{Key: v.Key, Value: v.Value, Enabled: true})
	}
	for _, v := range result.RuntimeVars {
		in.Runtime = append(in.Runtime, resolve.Var{Key: v.Key, Value: v.Value, Enabled: true})
	}
	return run
}

// keepRuntime stores the runtime variables a pre-request script set, for
// the workspace and its active environment; a failure goes to the logs.
func (s *SendService) keepRuntime(ctx context.Context, run *preRun, in resolve.Input, workspaceID, requestID int64, at time.Time) {
	if len(run.runtime) == 0 {
		return
	}
	var envID int64
	if in.Env != nil {
		envID = in.Env.ID
	}
	for _, v := range run.runtime {
		if err := s.db.SetRuntimeVar(ctx, workspaceID, envID, v.Key, v.Value, requestID, at); err != nil {
			run.logs = append(run.logs, script.Log{Level: "error", Phase: "pre", Message: "bru.setRuntimeVar " + v.Key + ": " + string(apperr.CodeOf(err))})
		}
	}
	s.emit(EventRuntimeVarsChanged, workspaceID)
}

// failedView is the response of a send stopped by its pre-request script.
func failedView(run preRun, at time.Time) ResponseView {
	return ResponseView{
		Method: run.base.Method, URL: run.base.URL, SentAt: at.UnixMilli(), BodyKind: BodyEmpty,
		Error: string(CodePreScriptError), ScriptError: string(run.failed), Console: run.logs,
		Headers: []httpx.Header{}, SentHeaders: []httpx.Header{},
	}
}

// PreScriptView is what running the pre-request script alone shows: its
// console, and the request it would send.
type PreScriptView struct {
	Console []script.Log `json:"console"`
	// Error is SCRIPT_ERROR or SCRIPT_TIMEOUT when it did not finish.
	Error string `json:"error"`
	// Preview is the request with the values it set (and dynamic values
	// drawn for this run); nil when it failed.
	Preview *resolve.Preview `json:"preview"`
}

// RunPreScript runs the pre-request script of a request as the editor
// holds it, without sending; requestID 0 is a request not saved yet of
// workspaceID. Runtime variables it sets are shown, not kept.
func (s *SendService) RunPreScript(ctx context.Context, workspaceID, requestID int64, d RequestDraft) (PreScriptView, error) {
	folderID := int64(0)
	if requestID > 0 { // negative: a request not saved yet
		r, err := s.db.Request(ctx, requestID)
		if err != nil {
			return PreScriptView{}, err
		}
		workspaceID, folderID = r.WorkspaceID, r.FolderID
	}
	in, err := s.preview.draftInput(ctx, workspaceID, folderID, d)
	if err != nil {
		return PreScriptView{}, err
	}
	in.Dynamic = s.preview.draw()
	view := PreScriptView{Console: []script.Log{}}
	if strings.TrimSpace(d.PreScript) == "" {
		return view, nil
	}
	run := runPreScript(ctx, d.PreScript, &in, false, s.scriptTimeout)
	view.Console, view.Error = run.logs, string(run.failed)
	if run.failed == "" {
		p := resolve.Resolve(in)
		checkFiles(&p)
		view.Preview = &p
	}
	return view, nil
}
