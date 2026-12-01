package main

import (
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/apperr"
	"github.com/acoradd/otter/src/internal/httpx"
)

func TestWorkspaceSettings(t *testing.T) {
	db := openDB(t)
	rec := &emitted{}
	s := NewWorkspaceService(db, rec.emit)
	ws := must(s.CreateWorkspace(ctx, "API"))
	if got := must(s.GetWorkspaceSettings(ctx, ws)); got != (WorkspaceSettings{CookieJar: true}) {
		t.Fatalf("defaults = %+v", got)
	}
	want := WorkspaceSettings{ProxyURL: "socks5://127.0.0.1:1080", CACertPath: "/ca.pem", ClientCertPath: "/c.pem", ClientKeyPath: "/k.pem"}
	if err := s.SaveWorkspaceSettings(ctx, ws, want); err != nil {
		t.Fatal(err)
	}
	if got := must(s.GetWorkspaceSettings(ctx, ws)); got != want {
		t.Errorf("got %+v", got)
	}
	tests := []struct {
		name string
		in   WorkspaceSettings
		code apperr.Code
	}{
		{"proxy without a host", WorkspaceSettings{ProxyURL: "proxy"}, CodeInvalidProxy},
		{"ftp proxy", WorkspaceSettings{ProxyURL: "ftp://p:21"}, CodeInvalidProxy},
		{"certificate without key", WorkspaceSettings{ClientCertPath: "/c.pem"}, CodeClientKeyRequired},
		{"key without certificate", WorkspaceSettings{ClientKeyPath: "/k.pem"}, CodeClientKeyRequired},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) { wantCode(t, s.SaveWorkspaceSettings(ctx, ws, tt.in), tt.code) })
	}
	wantCode(t, s.SaveWorkspaceSettings(ctx, 999, WorkspaceSettings{}), apperr.NotFound)
}

func TestCookieJarFollowsTheSetting(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		got = r.Header.Get("Cookie")
		http.SetCookie(w, &http.Cookie{Name: "sid", Value: "42", Path: "/"})
	}))
	defer srv.Close()
	f := newSendFixture(t, srv.URL)

	must(f.s.SendRequest(ctx, f.req, f.draft))
	if cookies := f.s.GetCookies(f.ws); !reflect.DeepEqual(cookies, []httpx.Cookie{{Domain: "127.0.0.1", Name: "sid", Value: "42"}}) {
		t.Fatalf("cookies = %+v", cookies)
	}

	ws := NewWorkspaceService(f.db, func(string, any) {})
	settings := must(ws.GetWorkspaceSettings(ctx, f.ws))
	settings.CookieJar = false
	if err := ws.SaveWorkspaceSettings(ctx, f.ws, settings); err != nil {
		t.Fatal(err)
	}
	must(f.s.SendRequest(ctx, f.req, f.draft))
	if got != "" {
		t.Errorf("cookie jar off, yet Cookie = %q", got)
	}
	f.s.ClearCookies(f.ws)
	if len(f.s.GetCookies(f.ws)) != 0 {
		t.Error("cleared")
	}
}

func TestSendUsesTheWorkspaceNetwork(t *testing.T) {
	f := newSendFixture(t, "http://127.0.0.1:1")
	f.s.transport = nil // the real transport, built from the settings
	ws := NewWorkspaceService(f.db, func(string, any) {})
	if err := ws.SaveWorkspaceSettings(ctx, f.ws, WorkspaceSettings{CACertPath: "/nowhere/ca.pem", CookieJar: true}); err != nil {
		t.Fatal(err)
	}
	_, err := f.s.SendRequest(ctx, f.req, f.draft)
	wantCode(t, err, httpx.CodeCertificate)
}

type fixedStatus bool

func (f fixedStatus) Available() bool { return bool(f) }

func TestSecretsStatus(t *testing.T) {
	if !NewSecretsService(fixedStatus(true)).GetSecretsStatus().Available || NewSecretsService(fixedStatus(false)).GetSecretsStatus().Available {
		t.Error("status follows the keyring")
	}
}
