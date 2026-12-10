package resolve

import (
	"regexp"
	"testing"
	"time"
)

var drawnAt = time.Date(2026, 12, 9, 10, 15, 30, 123_000_000, time.UTC)

// zeros is a random source of zero bytes: values are fixed.
func zeros(b []byte) (int, error) {
	clear(b)
	return len(b), nil
}

func TestDraw(t *testing.T) {
	v := Draw(drawnAt, zeros)
	want := map[string]string{
		"$uuid":               "00000000-0000-4000-8000-000000000000",
		"$guid":               "00000000-0000-4000-8000-000000000000",
		"$randomUUID":         "00000000-0000-4000-8000-000000000000",
		"$timestamp":          "1796811330",
		"$timestampMs":        "1796811330123",
		"$isoTimestamp":       "2026-12-09T10:15:30.123Z",
		"$randomInt":          "0",
		"$randomAlphanumeric": "AAAAAAAAAAAAAAAA",
		"$randomAlphaNumeric": "AAAAAAAAAAAAAAAA",
	}
	for name := range dynamicNames {
		if v[name] != want[name] {
			t.Errorf("%s = %q, want %q", name, v[name], want[name])
		}
	}

	// With real randomness, the shapes hold and two draws differ.
	ff := func(b []byte) (int, error) {
		for i := range b {
			b[i] = 0xff
		}
		return len(b), nil
	}
	w := Draw(drawnAt, ff)
	if !regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}$`).MatchString(w["$uuid"]) {
		t.Errorf("uuid %q is not a v4", w["$uuid"])
	}
	if w["$randomInt"] != "470" { // 65535 % 1001
		t.Errorf("randomInt = %q", w["$randomInt"])
	}
}

func TestDynamicVariables(t *testing.T) {
	body := `{"id":"{{$uuid}}","ref":"{{ref}}","at":{{$timestamp}}}`
	setup := func() Input {
		in := base()
		in.Request.BodyType = "json"
		in.Request.Body = body
		in.Request.Headers = []Header{h("Idempotency-Key", "{{$guid}}")}
		in.Request.Vars = []Var{v("ref", "ORD-{{$randomAlphanumeric}}")}
		return in
	}

	t.Run("preview keeps them, computed when sending", func(t *testing.T) {
		p := Resolve(setup())
		if want := `{"id":"{{$uuid}}","ref":"ORD-{{$randomAlphanumeric}}","at":{{$timestamp}}}`; p.Body != want {
			t.Errorf("body = %s", p.Body)
		}
		if got := codes(p); len(got) != 0 {
			t.Errorf("warnings %v: a dynamic variable is not missing", got)
		}
		for _, name := range []string{"$uuid", "$timestamp", "$guid", "$randomAlphanumeric"} {
			x := varByKey(p, name)
			if x == nil || !x.Computed || x.Source.Kind != SourceDynamic || x.Value != "{{"+name+"}}" {
				t.Errorf("%s = %+v", name, x)
			}
		}
		if x := varByKey(p, "$uuid"); len(x.UsedIn) != 1 || x.UsedIn[0] != "body" {
			t.Errorf("$uuid used in %v", x.UsedIn)
		}
		if x := varByKey(p, "ref"); !x.Computed || x.Value != "ORD-{{$randomAlphanumeric}}" || x.Example != "ORD-AAAAAAAAAAAAAAAA" {
			t.Errorf("ref = %+v", x)
		}
		if x := varByKey(p, "$timestamp"); x.Example != "0" {
			t.Errorf("$timestamp example = %q", x.Example)
		}
		if x := varByKey(p, "$randomInt"); x != nil {
			t.Errorf("unused dynamic variable listed: %+v", x)
		}
		if cl := headerByKey(p.Headers, "Content-Length"); !cl.Computed {
			t.Errorf("Content-Length of a body with drawn values is computed when sending: %+v", cl)
		}
	})

	t.Run("send uses the drawn values", func(t *testing.T) {
		in := setup()
		in.Dynamic = Draw(drawnAt, zeros)
		p := Resolve(in)
		want := `{"id":"00000000-0000-4000-8000-000000000000","ref":"ORD-AAAAAAAAAAAAAAAA","at":1796811330}`
		if p.Body != want {
			t.Errorf("body = %s", p.Body)
		}
		if k := headerByKey(p.Headers, "Idempotency-Key"); k.Value != "00000000-0000-4000-8000-000000000000" {
			t.Errorf("header = %q", k.Value)
		}
		if x := varByKey(p, "$uuid"); x.Computed || x.Example != "" || x.Value != "00000000-0000-4000-8000-000000000000" {
			t.Errorf("$uuid = %+v", x)
		}
		if x := varByKey(p, "ref"); x.Computed || x.Value != "ORD-AAAAAAAAAAAAAAAA" {
			t.Errorf("ref = %+v", x)
		}
		if cl := headerByKey(p.Headers, "Content-Length"); cl.Computed || cl.Value != itoa(len(want)) {
			t.Errorf("Content-Length = %+v", cl)
		}
	})

	t.Run("a user variable of the same name wins", func(t *testing.T) {
		in := setup()
		in.Env.Vars = []Var{v("$uuid", "fixed")}
		in.Dynamic = Draw(drawnAt, zeros)
		p := Resolve(in)
		if x := varByKey(p, "$uuid"); x.Value != "fixed" || x.Source.Kind != SourceEnv {
			t.Errorf("$uuid = %+v", x)
		}
	})

	t.Run("code without replacing variables keeps them", func(t *testing.T) {
		in := setup()
		in.KeepVariables = true
		in.Dynamic = Draw(drawnAt, zeros)
		if p := Resolve(in); p.Body != body {
			t.Errorf("body = %s", p.Body)
		}
	})

	t.Run("an unknown $name is missing", func(t *testing.T) {
		in := base()
		in.Request.URL = "https://api.test/{{$uuidd}}"
		if got := codes(Resolve(in)); len(got) != 1 || got[0] != "UNRESOLVED_VAR:$uuidd" {
			t.Errorf("warnings %v", got)
		}
	})
}
