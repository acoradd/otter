package importexport

import (
	"reflect"
	"testing"

	"github.com/acoradd/otter/src/internal/store"
)

func TestQueryParams(t *testing.T) {
	on := func(k, v string) Param { return Param{Key: k, Value: v, Enabled: true} }
	off := func(k, v string) Param { return Param{Key: k, Value: v} }
	for _, c := range []struct {
		name string
		url  string
		off  []store.QueryParam
		want []Param
	}{
		{"no query", "https://a.test/x", nil, nil},
		{"a row just added", "https://a.test/x?", nil, []Param{on("", "")}},
		{"as written, fragment left out", "{{base}}/x?q=a%20b&flag&e=#top", nil, []Param{on("q", "a%20b"), on("flag", ""), on("e", "")}},
		{"disabled at their place", "/x?a=1&c=3", []store.QueryParam{{Key: "b", Value: "2", At: 1}, {Key: "d", At: 3}},
			[]Param{on("a", "1"), off("b", "2"), on("c", "3"), off("d", "")}},
		{"disabled first", "/x?b=2", []store.QueryParam{{Key: "a", At: 0}}, []Param{off("a", ""), on("b", "2")}},
		{"a place past the end goes last", "/x", []store.QueryParam{{Key: "a", At: 5}}, []Param{off("a", "")}},
	} {
		t.Run(c.name, func(t *testing.T) {
			got := QueryParams(store.RequestEdit{URL: c.url, DisabledParams: c.off})
			if len(got) == 0 && len(c.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, c.want) {
				t.Errorf("got %+v, want %+v", got, c.want)
			}
		})
	}
}
