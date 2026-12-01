package main

import (
	"database/sql"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/acoradd/otter/src/internal/store"
	"os"
	"path/filepath"
	"testing"
)

// TestWriteFrontendFixtures writes the views the frontend tests render
// (frontend/src/testing/fixtures) from the real Go services, on a demo
// workspace. It runs only when OTTER_FIXTURES names the folder to write to:
//
//	OTTER_FIXTURES=$PWD/frontend/src/testing/fixtures go test -run TestWriteFrontendFixtures .
func TestWriteFrontendFixtures(t *testing.T) {
	dir := os.Getenv("OTTER_FIXTURES")
	if dir == "" {
		t.Skip("set OTTER_FIXTURES to write the frontend fixtures")
	}
	path := filepath.Join(t.TempDir(), store.FileName)
	db, err := store.Open(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	rec := &emitted{}
	workspaces := NewWorkspaceService(db, rec.emit)
	settings := NewSettingsService(db, rec.emit)

	payments := must(workspaces.CreateWorkspace(ctx, "Payments API"))
	must(workspaces.CreateWorkspace(ctx, "Identity"))
	dev := must(workspaces.CreateEnvironment(ctx, payments, "dev"))
	must(workspaces.CreateEnvironment(ctx, payments, "staging"))
	must(workspaces.CreateEnvironment(ctx, payments, "production"))
	if err := workspaces.SaveEnvironmentVars(ctx, dev, []EnvVarRow{
		{Key: "baseUrl", Value: "https://dev.payments.test", Enabled: true},
		{Key: "apiKey", Value: "dev-4f9a2c", Secret: true, Enabled: true},
		{Key: "tenant", Value: "acme", Enabled: false},
	}); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.SetActiveEnvironment(ctx, payments, dev); err != nil {
		t.Fatal(err)
	}
	if err := workspaces.OpenWorkspace(ctx, payments); err != nil {
		t.Fatal(err)
	}

	tree := NewTreeService(db, rec.emit)
	customers := must(tree.CreateFolder(ctx, payments, 0, "customers"))
	paymentsFolder := must(tree.CreateFolder(ctx, payments, 0, "payments"))
	must(tree.CreateFolder(ctx, payments, 0, "webhooks"))
	cards := must(tree.CreateFolder(ctx, payments, customers, "cards"))
	must(tree.CreateRequest(ctx, customers, "List customers"))
	createCustomer := must(tree.CreateRequest(ctx, customers, "Create customer"))
	deleteCard := must(tree.CreateRequest(ctx, cards, "Delete card"))
	refund := must(tree.CreateRequest(ctx, paymentsFolder, "Refund payment"))
	// Until the request editor (step 3) has a command for it.
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for id, method := range map[int64]string{createCustomer: "POST", deleteCard: "DELETE", refund: "POST"} {
		if _, err := raw.Exec(`UPDATE request SET method = ? WHERE id = ?`, method, id); err != nil {
			t.Fatal(err)
		}
	}
	raw.Close()

	editor := NewEditorService(db, rec.emit, nativeDialogs{})
	draft := RequestDraft{
		Method: "POST", URL: "{{baseUrl}}/v1/customers?expand=cards", BodyType: "json",
		Body:       "{\n  \"name\": \"Ada Lovelace\",\n  \"email\": \"ada@example.test\"\n}",
		PostScript: "bru.setVar(\"customerId\", res.body.id);",
		EncodeURL:  true, FollowRedirects: true, MaxRedirects: 10, TimeoutMS: 30000,
		Vars: []VarRow{{Key: "locale", Value: "en-GB", Enabled: true}},
		Headers: []HeaderRow{
			{Key: "Idempotency-Key", Value: "{{requestId}}", Enabled: true},
			{Key: "X-Debug", Value: "1", Enabled: false},
			{Key: "Accept-Encoding", Ignore: true, Enabled: true},
		},
		BodyFields: []BodyFieldRow{
			{Key: "name", Value: "Ada Lovelace", Enabled: true},
		},
	}
	if err := editor.SaveRequest(ctx, createCustomer, draft); err != nil {
		t.Fatal(err)
	}
	if err := editor.SaveFolder(ctx, customers, FolderDraft{
		Vars:    []VarRow{{Key: "resource", Value: "customers", Enabled: true}},
		Headers: []HeaderRow{{Key: "Authorization", Value: "Bearer {{apiKey}}", Enabled: true}},
	}); err != nil {
		t.Fatal(err)
	}

	// Linux, so the User-Agent does not depend on who writes the fixtures.
	preview := NewPreviewService(db, "linux")

	// A send answered by a fixed response: the fixtures do not change between runs.
	send := NewSendService(db, preview, rec.emit, fixedClock(), nativeDialogs{})
	send.transport = roundTrip(func(r *http.Request) *http.Response {
		body := `{"id":"cus_42","name":"Ada Lovelace","email":"ada@example.test","cards":[]}`
		return &http.Response{
			StatusCode: 201, Status: "201 Created", Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
			Header: http.Header{
				"Content-Type": {"application/json; charset=utf-8"},
				"Location":     {"/v1/customers/cus_42"},
				"X-Request-Id": {"req_7f3a"},
			},
			Body: io.NopCloser(strings.NewReader(body)), ContentLength: int64(len(body)), Request: r,
		}
	})
	response := must(send.SendRequest(ctx, createCustomer, draft))
	// Import and resync of the samples, with fixed tokens.
	docs := fakeFetch{"https://pets.test/openapi.yaml": specV1}
	imports := importService(db, docs, nil, false)
	analysis := must(imports.AnalyzeImport(ctx, ImportInput{Paths: []string{postmanDir + "shop.postman_collection.json", postmanDir + "dev.postman_environment.json"}}))
	analysis.Token = "import-token"
	pets := must(imports.AnalyzeImport(ctx, ImportInput{URL: "https://pets.test/openapi.yaml"}))
	petsImport := must(imports.RunImport(ctx, pets.Token, ImportDestination{KeepURL: true}))
	petsFolder := petsImport.FolderID
	docs["https://pets.test/openapi.yaml"] = specV2
	resync := must(imports.AnalyzeResync(ctx, petsFolder))
	resync.Token = "resync-token"
	if err := db.DeleteWorkspace(ctx, petsImport.WorkspaceID); err != nil {
		t.Fatal(err)
	}

	fixtures := map[string]any{
		"import-analysis":    analysis,
		"resync-analysis":    resync,
		"app-info":           AppInfo{Version: "1.0.0"},
		"settings":           must(settings.GetSettings(ctx)),
		"workspaces":         must(workspaces.ListWorkspaces(ctx)),
		"workspace-view":     must(workspaces.GetWorkspaceView(ctx, payments)),
		"environment-view":   must(workspaces.GetEnvironmentView(ctx, dev)),
		"tree-root":          must(tree.GetChildren(ctx, payments, 0)),
		"tree-customers":     must(tree.GetChildren(ctx, payments, customers)),
		"tree-cards":         must(tree.GetChildren(ctx, payments, cards)),
		"folder-choices":     must(tree.GetFolderChoices(ctx, payments)),
		"request-view":       must(editor.GetRequestView(ctx, createCustomer)),
		"folder-view":        must(editor.GetFolderView(ctx, customers)),
		"request-preview":    must(preview.GetRequestPreview(ctx, createCustomer, draft)),
		"response-view":      response,
		"workspace-settings": must(workspaces.GetWorkspaceSettings(ctx, payments)),
		"search-cust":        must(NewSearchService(db).Search(ctx, payments, "cust", "all")),
		"history":            must(send.GetHistory(ctx, createCustomer)),
		"folder-preview":     must(preview.GetFolderPreview(ctx, customers, must(editor.GetFolderView(ctx, customers)).Draft)),
	}
	for name, view := range fixtures {
		b, err := json.MarshalIndent(view, "", "  ")
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, name+".json"), append(b, '\n'), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

// roundTrip answers every request with the given function.
type roundTrip func(*http.Request) *http.Response

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r), nil }
