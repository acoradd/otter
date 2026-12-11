package resolve

import "testing"

func TestGraphQLBody(t *testing.T) {
	in := base()
	in.Request.Method, in.Request.BodyType = "POST", "graphql"
	in.Request.Body = "query User($id: ID!) {\n  user(id: $id) { name tags(first: {{max}}) }\n}"
	in.Request.GraphQLVariables = `{"id": {{userId}}, "big": 12345678901234567890}`
	in.Env.Vars = []Var{v("max", "5"), v("userId", "42")}
	p := Resolve(in)
	want := `{"query":"query User($id: ID!) {\n  user(id: $id) { name tags(first: 5) }\n}","variables":{"id": 42, "big": 12345678901234567890}}`
	if p.Body != want {
		t.Errorf("body\n got %s\nwant %s", p.Body, want)
	}
	if ct := headerByKey(p.Headers, "Content-Type"); ct == nil || ct.Value != "application/json" {
		t.Errorf("content-type %+v", ct)
	}
	if cl := headerByKey(p.Headers, "Content-Length"); cl.Value != itoa(len(want)) {
		t.Errorf("content-length %+v", cl)
	}
	if x := varByKey(p, "userId"); x == nil || len(x.UsedIn) == 0 {
		t.Errorf("userId used in %+v", x)
	}

	t.Run("no variables, characters kept", func(t *testing.T) {
		in := base()
		in.Request.BodyType, in.Request.Body = "graphql", `{ search(q: "<a & b>") { id } }`
		if p := Resolve(in); p.Body != `{"query":"{ search(q: \"<a & b>\") { id } }"}` {
			t.Errorf("body %s", p.Body)
		}
	})

	t.Run("variables that are not JSON are sent, with a warning", func(t *testing.T) {
		in := base()
		in.Request.BodyType, in.Request.Body, in.Request.GraphQLVariables = "graphql", "{ a }", "{id: 1}"
		p := Resolve(in)
		if p.Body != `{"query":"{ a }","variables":{id: 1}}` || len(codes(p)) != 1 || codes(p)[0] != WarnGraphQLVariables {
			t.Errorf("body %s, warnings %v", p.Body, codes(p))
		}
	})

	t.Run("a value drawn when sending is not judged", func(t *testing.T) {
		in := base()
		in.Request.BodyType, in.Request.Body, in.Request.GraphQLVariables = "graphql", "{ a }", `{"id": "{{$uuid}}"}`
		if p := Resolve(in); len(codes(p)) != 0 {
			t.Errorf("warnings %v", codes(p))
		}
	})
}
