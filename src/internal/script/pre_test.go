package script

import (
	"context"
	"reflect"
	"regexp"
	"testing"
)

func preInput() Input {
	in := input()
	in.Response = Response{}
	in.Request = &Request{
		Method: "POST", URL: "https://api.test/orders",
		Headers: []Header{{"Content-Type", "application/json"}, {"X-A", "1"}, {"x-a", "2"}},
		Body:    `{"items":[1,2,3]}`,
	}
	return in
}

func TestPreRequestScript(t *testing.T) {
	src := `
		console.log(req.method, req.getUrl(), req.getHeader('x-a'), req.body.items.length, typeof res);
		bru.setVar('orderId', 'ORD-' + bru.getVar('token'));
		bru.setVar('count', req.body.items.length);
		bru.setRuntimeVar('lastOrder', 'x');
		req.method = 'GET';
		console.log(req.method);
	`
	r := Run(context.Background(), src, preInput(), DefaultTimeout)
	if r.Error != "" {
		t.Fatalf("error %s: %+v", r.Error, r.Logs)
	}
	if want := "POST https://api.test/orders 1, 2 3 undefined"; r.Logs[0].Message != want {
		t.Errorf("log = %q, want %q", r.Logs[0].Message, want)
	}
	if got := r.Logs[len(r.Logs)-1].Message; got != "POST" {
		t.Errorf("req is read only: method became %q", got)
	}
	if want := []Var{{"orderId", "ORD-abc"}, {"count", "3"}}; !reflect.DeepEqual(r.Vars, want) {
		t.Errorf("vars = %+v", r.Vars)
	}
	if want := []Var{{"lastOrder", "x"}}; !reflect.DeepEqual(r.RuntimeVars, want) {
		t.Errorf("runtime vars = %+v", r.RuntimeVars)
	}

	in := preInput()
	in.NoRuntime = true
	r = Run(context.Background(), `bru.setRuntimeVar('a', 1)`, in, DefaultTimeout)
	if len(r.RuntimeVars) != 0 || r.Logs[0].Level != "error" {
		t.Errorf("a burst refuses runtime variables: %+v", r)
	}
}

func TestPostScriptSetRuntimeVar(t *testing.T) {
	r := run(`bru.setRuntimeVar('a', 1)`)
	if want := []Var{{"a", "1"}}; !reflect.DeepEqual(r.Vars, want) || len(r.RuntimeVars) != 0 {
		t.Errorf("after the response, setRuntimeVar is setVar: %+v", r)
	}
}

func TestUUID(t *testing.T) {
	shape := regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`)
	r := Run(context.Background(), `bru.setVar('a', uuid()); bru.setVar('b', uuid())`, preInput(), DefaultTimeout)
	if !shape.MatchString(r.Vars[0].Value) || r.Vars[0].Value == r.Vars[1].Value {
		t.Errorf("uuids = %+v", r.Vars)
	}
}

func TestSetNames(t *testing.T) {
	src := "bru.setVar('a', 1); bru.setVar(\"b.c\", 2);\nbru.setVar(`a`, 3); bru.setVar(name, 4); bru.setVar('bad\", 5); foo.bru.setVar('x',1)"
	if got, want := SetNames(src), []string{"a", "b.c"}; !reflect.DeepEqual(got, want) {
		t.Errorf("SetNames = %v, want %v", got, want)
	}
}
