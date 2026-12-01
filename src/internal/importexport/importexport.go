// Package importexport reads and writes collections: the native Otter
// format, OpenAPI (file, URL, resync, export), Postman, Bruno, and cURL
// commands (docs/specs/scope-v1.md, section 12). Every format converts
// to and from store.Collection; nothing here touches the database.
package importexport

import "github.com/acoradd/otter/src/internal/apperr"

// Warning is something an import or an export converted with a loss, as a
// code with parameters: the frontend shows the text.
type Warning struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
	// Count is how many times it happened.
	Count int `json:"count"`
}

// Warnings collects warnings, one per code and parameters, counted.
type Warnings struct {
	list  []Warning
	index map[string]int
}

// Add counts a warning.
func (w *Warnings) Add(code string, params ...string) { w.AddN(code, 1, params...) }

// AddN counts a warning n times.
func (w *Warnings) AddN(code string, n int, params ...string) {
	if w.index == nil {
		w.index = map[string]int{}
	}
	key := code
	var p map[string]string
	for i := 0; i+1 < len(params); i += 2 {
		if p == nil {
			p = map[string]string{}
		}
		p[params[i]] = params[i+1]
		key += "\x00" + params[i] + "=" + params[i+1]
	}
	if i, ok := w.index[key]; ok {
		w.list[i].Count += n
		return
	}
	w.index[key] = len(w.list)
	w.list = append(w.list, Warning{Code: code, Params: p, Count: n})
}

// List returns the warnings in the order they first came.
func (w *Warnings) List() []Warning {
	if w.list == nil {
		return []Warning{}
	}
	return w.list
}

// Codes of a file Otter cannot read.
const (
	// CodeUnknownFormat is a file in no format Otter reads.
	CodeUnknownFormat apperr.Code = "IMPORT_UNKNOWN_FORMAT"
	// CodeInvalidFile is a file in a known format that does not parse
	// (reason: a short hint).
	CodeInvalidFile apperr.Code = "IMPORT_INVALID_FILE"
)
