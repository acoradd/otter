package main

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestFetchGraphQLSchema(t *testing.T) {
	var gotAuth, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var body struct{ Query string }
		_ = json.Unmarshal(b, &body)
		gotAuth, gotQuery = r.Header.Get("Authorization"), body.Query
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusBadRequest)
			return
		}
		io.WriteString(w, `{"data":{"__schema":{"queryType":{"name":"Query"},"types":[]}}}`)
	}))
	t.Cleanup(srv.Close)
	f := newSendFixture(t, srv.URL)
	d := f.draft
	d.URL = "{{baseUrl}}/graphql"
	d.BodyType, d.Body, d.GraphQLVariables = "graphql", "{ me { id } }", `{"a":1}`

	if v := must(f.s.GetGraphQLSchema(ctx, f.req)); v.Schema != "" || v.FetchedAt != 0 {
		t.Errorf("nothing cached yet: %+v", v)
	}
	v := must(f.s.FetchGraphQLSchema(ctx, 0, f.req, d))
	if !strings.Contains(v.Schema, `"__schema"`) || v.FetchedAt == 0 {
		t.Errorf("schema %+v", v)
	}
	if gotAuth != "Bearer s3cr3t" || !strings.HasPrefix(gotQuery, "query IntrospectionQuery") {
		t.Errorf("sent like the request: auth %q, query %.40q", gotAuth, gotQuery)
	}
	if c := must(f.s.GetGraphQLSchema(ctx, f.req)); c != v {
		t.Errorf("cached %+v", c)
	}
	if len(must(f.s.GetHistory(ctx, f.req))) != 0 {
		t.Errorf("an introspection is not in the history")
	}

	d.URL = "{{baseUrl}}/broken"
	if _, err := f.s.FetchGraphQLSchema(ctx, 0, f.req, d); err == nil || !strings.Contains(err.Error(), "GRAPHQL_INTROSPECTION_FAILED") {
		t.Errorf("err %v", err)
	}
}
