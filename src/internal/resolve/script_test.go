package resolve

import "testing"

func TestScriptLayer(t *testing.T) {
	setup := func() Input {
		in := base()
		in.Runtime = []Var{v("orderId", "runtime")}
		in.Request.Vars = []Var{v("orderId", "request"), v("ref", "R-{{orderId}}")}
		in.Request.BodyType = "json"
		in.Request.Body = `{"id":"{{orderId}}","ref":"{{ref}}"}`
		return in
	}

	t.Run("before it runs, what it sets is computed and wins", func(t *testing.T) {
		in := setup()
		in.ScriptNames = []string{"orderId", "unused"}
		p := Resolve(in)
		if p.Body != `{"id":"{{orderId}}","ref":"R-{{orderId}}"}` {
			t.Errorf("body = %s", p.Body)
		}
		x := varByKey(p, "orderId")
		if x == nil || !x.Computed || x.Source.Kind != SourceScript || len(x.Shadowed) != 2 || x.Example != "" {
			t.Fatalf("orderId = %+v", x)
		}
		if r := varByKey(p, "ref"); !r.Computed {
			t.Errorf("ref holds it: computed too: %+v", r)
		}
		if got := codes(p); len(got) != 0 {
			t.Errorf("warnings %v", got)
		}
		if cl := headerByKey(p.Headers, "Content-Length"); !cl.Computed {
			t.Errorf("Content-Length = %+v", cl)
		}
	})

	t.Run("once run, its values win over everything", func(t *testing.T) {
		in := setup()
		in.Script = []Var{v("orderId", "ORD-1")}
		p := Resolve(in)
		if p.Body != `{"id":"ORD-1","ref":"R-ORD-1"}` {
			t.Errorf("body = %s", p.Body)
		}
		if x := varByKey(p, "orderId"); x.Source.Kind != SourceScript || x.Computed || x.Shadowed[0].Source.Kind != SourceRuntime {
			t.Errorf("orderId = %+v", x)
		}
	})

	t.Run("a name it did not set falls back", func(t *testing.T) {
		in := setup()
		in.Script = []Var{v("other", "1")}
		if p := Resolve(in); p.Body != `{"id":"runtime","ref":"R-runtime"}` {
			t.Errorf("body = %s", p.Body)
		}
	})
}
