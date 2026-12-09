package main

import (
	"io"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
)

var uuidShape = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)

// echoServer keeps the body and Idempotency-Key of each request.
func echoServer(t *testing.T) (*httptest.Server, func() [][2]string) {
	t.Helper()
	var mu sync.Mutex
	var got [][2]string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, [2]string{string(b), r.Header.Get("Idempotency-Key")})
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	return srv, func() [][2]string { mu.Lock(); defer mu.Unlock(); return append([][2]string{}, got...) }
}

func dynamicDraft(f sendFixture) RequestDraft {
	d := f.draft
	d.Method, d.BodyType, d.Body = "POST", "json", `{{$uuid}}`
	d.Headers = append(d.Headers, HeaderRow{Key: "Idempotency-Key", Value: "{{$guid}}", Enabled: true})
	return d
}

func TestSendDrawsDynamicVariables(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	d := dynamicDraft(f)

	// The preview keeps them, marked computed.
	p := must(f.s.preview.GetRequestPreview(ctx, f.req, d))
	if p.Body != "{{$uuid}}" || !usesDynamic(p) {
		t.Fatalf("preview body %q, computed %v", p.Body, usesDynamic(p))
	}

	for range 2 {
		if _, err := f.s.SendRequest(ctx, f.req, d); err != nil {
			t.Fatal(err)
		}
	}
	sent := got()
	if len(sent) != 2 {
		t.Fatalf("sent %d", len(sent))
	}
	for _, s := range sent {
		if !uuidShape.MatchString(s[0]) || s[1] != s[0] {
			t.Errorf("sent body %q, key %q: one UUID per send, aliases share it", s[0], s[1])
		}
	}
	if sent[0][0] == sent[1][0] {
		t.Errorf("two sends drew the same UUID %q", sent[0][0])
	}

	// The history shows what was sent.
	h := must(f.s.GetHistory(ctx, f.req))
	view := must(f.s.GetHistoryResponse(ctx, h[0].ID))
	key := ""
	for _, x := range view.SentHeaders {
		if x.Key == "Idempotency-Key" {
			key = x.Value
		}
	}
	if !uuidShape.MatchString(key) {
		t.Errorf("history sent headers hold %q, not the drawn value", key)
	}
}

func TestBurstDrawsPerSend(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	f.s.now = safeClock()
	if _, err := f.s.SendBurst(ctx, f.ws, f.req, dynamicDraft(f), 20, 5); err != nil {
		t.Fatal(err)
	}
	seen := map[string]bool{}
	for _, s := range got() {
		if !uuidShape.MatchString(s[0]) {
			t.Errorf("sent %q", s[0])
		}
		seen[s[0]] = true
	}
	if len(seen) != 20 {
		t.Errorf("%d distinct UUIDs in 20 sends", len(seen))
	}
}

func TestCodeDrawsOnlyWhenReplacing(t *testing.T) {
	srv, _ := echoServer(t)
	f := newSendFixture(t, srv.URL)
	c := NewCodeService(f.s.preview, &fakeDialogs{})
	d := dynamicDraft(f)
	kept := must(c.GenerateCode(ctx, f.req, d, "curl", CodeOptions{}))
	if !strings.Contains(kept.Code, "{{$uuid}}") {
		t.Errorf("without replacing, {{$uuid}} stays:\n%s", kept.Code)
	}
	drawn := must(c.GenerateCode(ctx, f.req, d, "curl", CodeOptions{ReplaceVars: true}))
	if strings.Contains(drawn.Code, "{{$uuid}}") || strings.Contains(drawn.Code, "{{$guid}}") {
		t.Errorf("replacing draws a value:\n%s", drawn.Code)
	}
}
