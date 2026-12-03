package importexport

import (
	"strings"

	"github.com/acoradd/otter/src/internal/store"
)

// Param is a query parameter of a request, as the Params tab shows it: its
// key and value as written in the URL (not decoded).
type Param struct {
	Key     string
	Value   string
	Enabled bool
}

// QueryParams lists a request's query parameters in order: those of its URL,
// with the disabled ones at their place. The frontend splits the URL the
// same way (editors/params.ts).
func QueryParams(e store.RequestEdit) []Param {
	var on []Param
	if _, rest, ok := strings.Cut(e.URL, "?"); ok {
		// "x?" is one empty parameter: the row just added in the Params tab.
		query, _, _ := strings.Cut(rest, "#")
		for _, pair := range strings.Split(query, "&") {
			k, v, _ := strings.Cut(pair, "=")
			on = append(on, Param{Key: k, Value: v, Enabled: true})
		}
	}
	out := make([]Param, 0, len(on)+len(e.DisabledParams))
	next := 0
	for _, d := range e.DisabledParams {
		for next < len(on) && len(out) < d.At {
			out = append(out, on[next])
			next++
		}
		out = append(out, Param{Key: d.Key, Value: d.Value})
	}
	return append(out, on[next:]...)
}
