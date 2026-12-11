package script

import (
	"context"
	"reflect"
	"strings"
	"testing"
	"time"
)

func response() Response {
	return Response{
		Status: 201, TimeMS: 42, ContentType: "application/json; charset=utf-8",
		Headers: []Header{{"Content-Type", "application/json; charset=utf-8"}, {"Set-Cookie", "a=1"}, {"Set-Cookie", "b=2"}},
		Body:    []byte(`{"id":"cus_42","items":[{"n":1},{"n":2}],"ok":true}`),
	}
}

func input() Input {
	return Input{
		Response: response(),
		Var: func(name string) (string, bool) {
			v, ok := map[string]string{"baseUrl": "https://api.test", "token": "abc"}[name]
			return v, ok
		},
		EnvVar: func(name string) (string, bool) {
			v, ok := map[string]string{"baseUrl": "https://env.test"}[name]
			return v, ok
		},
	}
}

func run(source string) Result {
	return Run(context.Background(), source, input(), DefaultTimeout)
}

func TestResponseAPI(t *testing.T) {
	r := run(`
		console.log(res.status, res.time, typeof res.body, res.body.items.length, res.body.ok);
		console.log(res.getHeader('content-type'), res.headers['set-cookie']);
		console.log(res.getStatus(), res.getBody().id, res.getResponseTime());
	`)
	want := []Log{
		{Level: "log", Message: "201 42 object 2 true"},
		{Level: "log", Message: "application/json; charset=utf-8 a=1, b=2"},
		{Level: "log", Message: "201 cus_42 42"},
	}
	if r.Error != "" || !reflect.DeepEqual(r.Logs, want) {
		t.Fatalf("logs = %+v, error %s", r.Logs, r.Error)
	}
}

func TestTextBody(t *testing.T) {
	in := input()
	in.Response.ContentType = "text/plain"
	in.Response.Body = []byte("plain {not json")
	r := Run(context.Background(), `console.log(typeof res.body, res.body)`, in, DefaultTimeout)
	if len(r.Logs) != 1 || r.Logs[0].Message != "string plain {not json" {
		t.Fatalf("logs = %+v", r.Logs)
	}
	in.Response.ContentType = ""
	in.Response.Body = []byte(`[1,2]`)
	r = Run(context.Background(), `console.log(Array.isArray(res.body))`, in, DefaultTimeout)
	if r.Logs[0].Message != "true" {
		t.Errorf("JSON without a Content-Type is still parsed: %+v", r.Logs)
	}
}

func TestVariables(t *testing.T) {
	r := run(`
		bru.setVar('customerId', res.body.id);
		bru.setEnvVar('count', res.body.items.length);
		bru.setVar('flags', { ok: true });
		bru.setVar('customerId', 'cus_43');
		console.log(bru.getVar('customerId'), bru.getVar('token'), bru.getVar('nowhere'));
		console.log(bru.getEnvVar('baseUrl'), bru.getVar('baseUrl'));
		bru.setVar('bad name', 1);
	`)
	wantVars := []Var{{"customerId", "cus_43"}, {"count", "2"}, {"flags", `{"ok":true}`}}
	if !reflect.DeepEqual(r.Vars, wantVars) {
		t.Errorf("vars = %+v", r.Vars)
	}
	var messages []string
	for _, l := range r.Logs {
		messages = append(messages, l.Level+": "+l.Message)
	}
	want := []string{
		"set: customerId = cus_42",
		"set: count = 2",
		`set: flags = {"ok":true}`,
		"set: customerId = cus_43",
		"log: cus_43 abc undefined",
		"log: https://env.test https://api.test",
		`error: bru.setVar: invalid variable name "bad name"`,
	}
	if !reflect.DeepEqual(messages, want) {
		t.Errorf("logs:\n%s", strings.Join(messages, "\n"))
	}
	if r.Error != "" {
		t.Errorf("an invalid name is logged, the script goes on: %s", r.Error)
	}
}

func TestConsoleFormatsValues(t *testing.T) {
	r := run(`console.log({a: [1, 'x']}, null, undefined, 1.5, new Error('boom')); console.warn('w'); console.error('e'); console.info('i')`)
	want := []Log{{Level: "log", Message: `{"a":[1,"x"]} null undefined 1.5 Error: boom`}, {Level: "warn", Message: "w"}, {Level: "error", Message: "e"}, {Level: "info", Message: "i"}}
	if !reflect.DeepEqual(r.Logs, want) {
		t.Errorf("logs = %+v", r.Logs)
	}
}

func TestErrors(t *testing.T) {
	tests := []struct {
		name, source, contains string
	}{
		{"thrown", `bru.setVar('a', 1); throw new Error('nope')`, "Error: nope"},
		{"type error", `res.body.missing.deeper`, "TypeError"},
		{"syntax", `if (`, "SyntaxError"},
		{"recursion", `function f() { f() } f()`, "maximum call stack"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			r := run(tt.source)
			if r.Error != CodeError {
				t.Fatalf("error = %q", r.Error)
			}
			last := r.Logs[len(r.Logs)-1]
			if last.Level != "error" || !strings.Contains(last.Message, tt.contains) {
				t.Errorf("last log = %+v, want it to contain %q", last, tt.contains)
			}
		})
	}
	// What happened before the error stays.
	if r := run(`bru.setVar('a', 1); throw 'x'`); len(r.Vars) != 1 {
		t.Errorf("vars before the error are kept: %+v", r.Vars)
	}
}

func TestTimeoutAndCancel(t *testing.T) {
	start := time.Now()
	r := Run(context.Background(), `bru.setVar('started', 'yes'); while (true) {}`, input(), 50*time.Millisecond)
	if r.Error != CodeTimeout || time.Since(start) > 2*time.Second {
		t.Fatalf("error = %q after %s", r.Error, time.Since(start))
	}
	if len(r.Vars) != 1 {
		t.Errorf("vars before the timeout are kept: %+v", r.Vars)
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() { time.Sleep(20 * time.Millisecond); cancel() }()
	r = Run(ctx, `while (true) {}`, input(), time.Minute)
	if r.Error == "" {
		t.Fatal("a cancelled script stops")
	}
}

func TestNoAccessToTheMachine(t *testing.T) {
	r := run(`console.log(typeof require, typeof process, typeof fetch, typeof setTimeout)`)
	if r.Logs[0].Message != "undefined undefined undefined undefined" {
		t.Errorf("the sandbox exposes %s", r.Logs[0].Message)
	}
}
