package openapi

import (
	"reflect"
	"sort"
	"strings"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

func keys(f store.CollectionFolder, into map[string]string) {
	for _, r := range f.Requests {
		into[r.Key] = r.Name
	}
	for _, c := range f.Folders {
		keys(c, into)
	}
}

func TestExportThenParse(t *testing.T) {
	c, _, err := Parse(read(t, "petstore.yaml"), "")
	if err != nil {
		t.Fatal(err)
	}
	for _, yamlOut := range []bool{true, false} {
		out, warnings := Export(c, ExportOptions{YAML: yamlOut, Examples: true, Servers: true})
		if yamlOut != strings.HasPrefix(string(out), "openapi: 3.1.0") {
			t.Errorf("format:\n%s", out[:40])
		}
		back, _, err := Parse(out, "")
		if err != nil {
			t.Fatal(err)
		}
		want, got := map[string]string{}, map[string]string{}
		keys(c.Root, want)
		keys(back.Root, got)
		if !reflect.DeepEqual(got, want) {
			t.Errorf("operations:\n got %v\nwant %v", got, want)
		}
		var envs []string
		for _, e := range back.Environments {
			envs = append(envs, e.Name+"="+e.Vars[0].Value)
		}
		sort.Strings(envs)
		if !reflect.DeepEqual(envs, []string{"Production=https://eu.petstore.test/v1", "localhost:8080=http://localhost:8080/v1"}) {
			t.Errorf("servers = %v", envs)
		}
		get := find(t, back.Root.Folders[1], "GET /pets/{petId}")
		if get.Vars[0].Value != "42" {
			t.Errorf("path parameter example = %+v", get.Vars)
		}
		create := find(t, back.Root.Folders[1], "POST /pets")
		orig := find(t, c.Root.Folders[1], "POST /pets")
		if create.Body != orig.Body {
			t.Errorf("body example:\n%s\nwant\n%s", create.Body, orig.Body)
		}
		if !reflect.DeepEqual(back.Root.Headers, c.Root.Headers) {
			t.Errorf("security = %+v", back.Root.Headers)
		}
		if len(warnings) != 1 || warnings[0].Code != WarnIgnoredHeaderLost || warnings[0].Count != 2 {
			t.Errorf("warnings = %+v", warnings)
		}
	}
}

func TestExportMergesAndReports(t *testing.T) {
	r := func(name, method, url string) store.CollectionRequest {
		return store.CollectionRequest{Name: name, RequestEdit: store.RequestEdit{Method: method, URL: url, BodyType: store.BodyNone}}
	}
	a := r("A", "GET", "https://api.test/items?page=1")
	b := r("B", "GET", "https://api.test/items?sort=name")
	b.PostScript = "bru.setVar('x', 1)"
	c := store.Collection{Name: "T", Root: store.CollectionFolder{Name: "T", Vars: []store.Var{{Key: "v", Value: "1", Enabled: true}},
		Folders: []store.CollectionFolder{{Name: "Items", Folders: []store.CollectionFolder{{Name: "Sub", Requests: []store.CollectionRequest{a, b, r("Empty", "GET", "")}}}}}}}
	out, warnings := Export(c, ExportOptions{YAML: true, Servers: true})
	s := string(out)
	for _, want := range []string{"- url: https://api.test", "tags:\n  - name: Items / Sub", "/items:", "name: page", "name: sort", "summary: A"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in:\n%s", want, s)
		}
	}
	codes := []string{}
	for _, w := range warnings {
		codes = append(codes, w.Code)
	}
	if !reflect.DeepEqual(codes, []string{WarnVariablesLost, WarnScriptLost, WarnRequestWithoutPath, WarnMergedOperations}) {
		t.Errorf("warnings = %+v", warnings)
	}
}
