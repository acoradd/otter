package main

import (
	"strconv"
	"strings"
	"testing"
	"time"
)

func preDraft(f sendFixture, source string) RequestDraft {
	d := f.draft
	d.Method, d.BodyType = "POST", "json"
	d.Body = `{"order":"{{orderId}}"}`
	d.Headers = append(d.Headers, HeaderRow{Key: "Idempotency-Key", Value: "{{key}}", Enabled: true})
	d.PreScript = source
	return d
}

const orderScript = `
	bru.setVar('orderId', 'ORD-' + req.method + '-' + bru.getVar('baseUrl').length);
	bru.setVar('key', uuid());
	console.log('ready');
`

func TestPreScriptSetsVariablesOfTheSend(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	d := preDraft(f, orderScript+`bru.setRuntimeVar('lastOrder', bru.getVar('orderId'));`)

	// The preview knows what it sets, before it runs.
	p := must(f.s.preview.GetRequestPreview(ctx, f.req, d))
	if p.Body != `{"order":"{{orderId}}"}` || len(p.Warnings) != 0 {
		t.Errorf("preview body %s, warnings %+v", p.Body, p.Warnings)
	}

	view := must(f.s.SendRequest(ctx, f.req, d))
	want := `{"order":"ORD-POST-` + strconv.Itoa(len(srv.URL)) + `"}`
	sent := got()
	if len(sent) != 1 || sent[0][0] != want || !uuidShape.MatchString(sent[0][1]) {
		t.Fatalf("sent %v, want body %s and a UUID", sent, want)
	}
	if len(view.Console) < 3 || view.Console[0].Phase != "pre" || view.Console[2].Message != "ready" {
		t.Errorf("console = %+v", view.Console)
	}
	rt := must(f.db.RuntimeVars(ctx, f.ws, f.env))
	if len(rt) != 1 || rt[0].Key != "lastOrder" || rt[0].Value != "ORD-POST-"+strconv.Itoa(len(srv.URL)) {
		t.Errorf("runtime vars = %+v", rt)
	}
	if len(must(f.s.GetHistory(ctx, f.req))) != 1 {
		t.Errorf("the send is in the history")
	}
}

func TestPreScriptFailureSendsNothing(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	view := must(f.s.SendRequest(ctx, f.req, preDraft(f, `console.log('a'); throw new Error('no stock')`)))
	if len(got()) != 0 {
		t.Errorf("sent %v", got())
	}
	if view.Error != string(CodePreScriptError) || view.ScriptError != "SCRIPT_ERROR" || !strings.Contains(view.Console[len(view.Console)-1].Message, "no stock") {
		t.Errorf("view = %+v", view)
	}
	if len(must(f.s.GetHistory(ctx, f.req))) != 0 {
		t.Errorf("nothing sent, nothing in the history")
	}
}

func TestPreScriptInBurst(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	f.s.now = safeClock()
	b := must(f.s.SendBurst(ctx, f.ws, f.req, preDraft(f, orderScript+`bru.setRuntimeVar('x', 1)`), 10, 3))
	keys := map[string]bool{}
	for _, s := range got() {
		keys[s[1]] = true
	}
	if len(keys) != 10 || len(b.Runs) != 10 {
		t.Errorf("%d distinct keys in %d sends", len(keys), len(b.Runs))
	}
	if rt := must(f.db.RuntimeVars(ctx, f.ws, f.env)); len(rt) != 0 {
		t.Errorf("a burst keeps no runtime variable: %+v", rt)
	}

	b = must(f.s.SendBurst(ctx, f.ws, f.req, preDraft(f, `throw 1`), 3, 3))
	for _, r := range b.Runs {
		if r.Error != string(CodePreScriptError) {
			t.Errorf("run = %+v", r)
		}
	}
}

func TestRunPreScript(t *testing.T) {
	srv, got := echoServer(t)
	f := newSendFixture(t, srv.URL)
	v := must(f.s.RunPreScript(ctx, 0, f.req, preDraft(f, orderScript+`bru.setRuntimeVar('x', 1)`)))
	if v.Error != "" || v.Preview == nil || !strings.HasPrefix(v.Preview.Body, `{"order":"ORD-POST-`) {
		t.Fatalf("view = %+v", v)
	}
	if len(got()) != 0 {
		t.Errorf("running the script sends nothing")
	}
	if rt := must(f.db.RuntimeVars(ctx, f.ws, f.env)); len(rt) != 0 {
		t.Errorf("runtime variables are shown, not kept: %+v", rt)
	}
	f.s.scriptTimeout = 50 * time.Millisecond
	v = must(f.s.RunPreScript(ctx, 0, f.req, preDraft(f, `while (true) {}`)))
	if v.Error != "SCRIPT_TIMEOUT" || v.Preview != nil {
		t.Errorf("timeout view = %+v", v)
	}
}

func TestCodeRunsThePreScriptWhenReplacing(t *testing.T) {
	srv, _ := echoServer(t)
	f := newSendFixture(t, srv.URL)
	c := NewCodeService(f.s.preview, &fakeDialogs{})
	d := preDraft(f, orderScript)
	if code := must(c.GenerateCode(ctx, f.req, d, "curl", CodeOptions{})).Code; !strings.Contains(code, "{{orderId}}") {
		t.Errorf("kept:\n%s", code)
	}
	if code := must(c.GenerateCode(ctx, f.req, d, "curl", CodeOptions{ReplaceVars: true})).Code; !strings.Contains(code, "ORD-POST-") {
		t.Errorf("replaced:\n%s", code)
	}
}
