// Package script runs scripts in goja with the req, res and bru API of
// Bruno. A post-request script (docs/specs/scope-v1.md, section 8) reads
// the response and sets runtime variables. A pre-request script
// (docs/specs/scope-v1.1.md, section 3) reads the request as resolved and
// sets variables for this send only, which the request then uses: it never
// changes the request itself. A script stops after a timeout; its errors go
// to the console.
package script

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"regexp"
	"strings"
	"time"

	"github.com/dop251/goja"

	"github.com/acoradd/otter/src/internal/apperr"
)

// Codes of a script that did not finish.
const (
	CodeTimeout apperr.Code = "SCRIPT_TIMEOUT"
	CodeError   apperr.Code = "SCRIPT_ERROR"
)

// DefaultTimeout is how long a script may run.
const DefaultTimeout = 2 * time.Second

// Header is a response header, in order.
type Header struct {
	Key   string
	Value string
}

// Response is what the script sees as res.
type Response struct {
	Status      int
	Headers     []Header
	Body        []byte
	ContentType string
	TimeMS      int64
}

// Request is what a pre-request script sees as req: the request as
// resolved, read only.
type Request struct {
	Method  string
	URL     string
	Headers []Header
	Body    string
}

// Input is what a script can read.
type Input struct {
	// Request is set for a pre-request script: req is there, res is not.
	Request *Request
	// Response is what a post-request script reads.
	Response Response
	// Var returns a variable as resolved for the request (all sources).
	Var func(name string) (string, bool)
	// EnvVar returns a variable of the active environment.
	EnvVar func(name string) (string, bool)
	// NoRuntime refuses bru.setRuntimeVar in a pre-request script (a burst:
	// copies run in no set order).
	NoRuntime bool
	// Random feeds uuid(); crypto/rand when nil.
	Random func([]byte) (int, error)
}

// Log is a line of the console.
type Log struct {
	// Level is log, info, warn, error, or set (a runtime variable written).
	Level   string `json:"level"`
	Message string `json:"message"`
	// Phase is "pre" for a line of the pre-request script, "" after the response.
	Phase string `json:"phase,omitempty"`
}

// Var is a runtime variable the script set.
type Var struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Result is what a script did.
type Result struct {
	Logs []Log
	// Vars are the variables bru.setVar set, in order, each name once (the
	// last value): runtime variables after the response, variables of this
	// send before it.
	Vars []Var
	// RuntimeVars are the runtime variables a pre-request script set with
	// bru.setRuntimeVar (a post-request script's are in Vars).
	RuntimeVars []Var
	// Error is the code of a script that did not finish, "" otherwise.
	Error apperr.Code
}

var varKey = regexp.MustCompile(`^[\w.\-]+$`)

// setVarCall is bru.setVar("name", …) with a literal name.
var setVarCall = regexp.MustCompile("(?:^|[^\\w.$])bru\\.setVar\\(\\s*([\"'`])([\\w.\\-]+)([\"'`])")

// SetNames are the variables a script sets with a literal name
// (bru.setVar("orderId", …)), in order, without repeats: the preview shows
// them as set by the pre-request script before it runs.
func SetNames(source string) []string {
	var names []string
	seen := map[string]bool{}
	for _, m := range setVarCall.FindAllStringSubmatch(source, -1) {
		if m[1] == m[3] && !seen[m[2]] {
			seen[m[2]] = true
			names = append(names, m[2])
		}
	}
	return names
}

// prelude builds console, res and bru on top of the Go functions.
const prelude = `
(function (g) {
  function show(v) {
    if (typeof v === 'string') return v;
    if (v === undefined) return 'undefined';
    if (v instanceof Error) return v.name + ': ' + v.message;
    try { var s = JSON.stringify(v); return s === undefined ? String(v) : s; } catch (e) { return String(v); }
  }
  function line(level) {
    return function () { __log(level, Array.prototype.map.call(arguments, show).join(' ')); };
  }
  g.console = { log: line('log'), info: line('info'), debug: line('log'), warn: line('warn'), error: line('error') };

  function headerMap(list) {
    var out = {};
    list.forEach(function (h) {
      var k = h[0].toLowerCase();
      out[k] = out[k] === undefined ? h[1] : out[k] + ', ' + h[1];
    });
    return out;
  }
  function parsed(text, json) {
    if (json) { try { return JSON.parse(text); } catch (e) {} }
    return text;
  }
  g.uuid = __uuid;
  g.bru = {
    setVar: function (k, v) { __setVar(String(k), v); },
    getVar: function (k) { return __getVar(String(k)); },
    setEnvVar: function (k, v) { __setVar(String(k), v); },
    getEnvVar: function (k) { return __getEnvVar(String(k)); },
    setRuntimeVar: function (k, v) { __setRuntimeVar(String(k), v); },
  };
  if (__pre) {
    var rh = headerMap(__reqHeaders);
    var rb = parsed(__reqBody, __reqJson);
    g.req = Object.freeze({
      method: __method, url: __url, headers: Object.freeze(rh), body: rb,
      getMethod: function () { return __method; },
      getUrl: function () { return __url; },
      getHeader: function (name) { return rh[String(name).toLowerCase()]; },
      getHeaders: function () { return rh; },
      getBody: function () { return rb; },
    });
    return;
  }
  var headers = headerMap(__headers);
  var body = parsed(__body, __json);
  g.res = {
    status: __status, statusCode: __status, headers: headers, body: body, time: __time, responseTime: __time,
    getStatus: function () { return __status; },
    getHeader: function (name) { return headers[String(name).toLowerCase()]; },
    getHeaders: function () { return headers; },
    getBody: function () { return body; },
    getResponseTime: function () { return __time; },
  };
})(this);
`

// Run runs a script. A script that throws or takes too long ends with its
// error in the console; what it did before stays (logs, variables set).
func Run(ctx context.Context, source string, in Input, timeout time.Duration) Result {
	r := &Result{Logs: []Log{}, Vars: []Var{}, RuntimeVars: []Var{}}
	vm := goja.New()
	vm.SetMaxCallStackSize(1024)

	set := map[string]int{} // name → index in r.Vars
	log := func(level, message string) { r.Logs = append(r.Logs, Log{Level: level, Message: message}) }
	headers := make([][2]string, len(in.Response.Headers))
	for i, h := range in.Response.Headers {
		headers[i] = [2]string{h.Key, h.Value}
	}
	must := func(name string, v any) {
		if err := vm.Set(name, v); err != nil {
			panic(err)
		}
	}
	must("__log", log)
	must("__headers", headers)
	must("__body", string(in.Response.Body))
	must("__json", strings.Contains(strings.ToLower(in.Response.ContentType), "json") || looksLikeJSON(in.Response.Body))
	must("__status", in.Response.Status)
	must("__time", in.Response.TimeMS)
	pre := in.Request != nil
	must("__pre", pre)
	if pre {
		reqHeaders := make([][2]string, len(in.Request.Headers))
		for i, h := range in.Request.Headers {
			reqHeaders[i] = [2]string{h.Key, h.Value}
		}
		must("__method", in.Request.Method)
		must("__url", in.Request.URL)
		must("__reqHeaders", reqHeaders)
		must("__reqBody", in.Request.Body)
		must("__reqJson", looksLikeJSON([]byte(in.Request.Body)))
	}
	random := in.Random
	if random == nil {
		random = rand.Read
	}
	must("__uuid", func() string { return newUUID(random) })
	runtimeSet := map[string]int{}
	setIn := func(fn string, list *[]Var, index map[string]int, key string, value goja.Value) {
		if !varKey.MatchString(key) {
			log("error", fn+": invalid variable name "+jsonString(key))
			return
		}
		v := stringValue(value)
		if i, ok := index[key]; ok {
			(*list)[i].Value = v
		} else {
			index[key] = len(*list)
			*list = append(*list, Var{Key: key, Value: v})
		}
		log("set", key+" = "+v)
	}
	must("__setVar", func(key string, value goja.Value) { setIn("bru.setVar", &r.Vars, set, key, value) })
	must("__setRuntimeVar", func(key string, value goja.Value) {
		switch {
		case !pre: // after the response, every variable set is a runtime one
			setIn("bru.setRuntimeVar", &r.Vars, set, key, value)
		case in.NoRuntime:
			log("error", "bru.setRuntimeVar: not available when sending many times at once")
		default:
			setIn("bru.setRuntimeVar", &r.RuntimeVars, runtimeSet, key, value)
		}
	})
	must("__getVar", func(key string) goja.Value {
		if i, ok := set[key]; ok {
			return vm.ToValue(r.Vars[i].Value) // what the script set wins
		}
		if in.Var != nil {
			if v, ok := in.Var(key); ok {
				return vm.ToValue(v)
			}
		}
		return goja.Undefined()
	})
	must("__getEnvVar", func(key string) goja.Value {
		if in.EnvVar != nil {
			if v, ok := in.EnvVar(key); ok {
				return vm.ToValue(v)
			}
		}
		return goja.Undefined()
	})
	if _, err := vm.RunString(prelude); err != nil {
		panic(err) // the prelude is ours
	}

	stop := time.AfterFunc(timeout, func() { vm.Interrupt(CodeTimeout) })
	defer stop.Stop()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-ctx.Done():
			vm.Interrupt(context.Canceled)
		case <-done:
		}
	}()

	name := "post-request.js"
	if pre {
		name = "pre-request.js"
	}
	_, err := vm.RunScript(name, source)
	var interrupted *goja.InterruptedError
	var overflow *goja.StackOverflowError
	var exception *goja.Exception
	var syntax *goja.CompilerSyntaxError
	switch {
	case err == nil:
	case errors.As(err, &interrupted):
		r.Error = CodeTimeout
		log("error", "stopped after "+timeout.String())
	case errors.As(err, &overflow):
		r.Error = CodeError
		log("error", "RangeError: maximum call stack size exceeded")
	case errors.As(err, &exception):
		r.Error = CodeError
		log("error", exception.Error())
	case errors.As(err, &syntax):
		r.Error = CodeError
		log("error", syntax.Error())
	default:
		r.Error = CodeError
		log("error", err.Error())
	}
	return *r
}

// stringValue is how a variable value is stored: strings as they are,
// anything else as JSON (objects, numbers, booleans).
func stringValue(v goja.Value) string {
	if v == nil || goja.IsUndefined(v) || goja.IsNull(v) {
		return ""
	}
	if s, ok := v.Export().(string); ok {
		return s
	}
	b, err := json.Marshal(v.Export())
	if err != nil {
		return v.String()
	}
	return string(b)
}

// newUUID is a UUID v4.
func newUUID(random func([]byte) (int, error)) string {
	b := make([]byte, 16)
	_, _ = random(b)
	b[6] = b[6]&0x0f | 0x40
	b[8] = b[8]&0x3f | 0x80
	const hex = "0123456789abcdef"
	out := make([]byte, 0, 36)
	for i, c := range b {
		if i == 4 || i == 6 || i == 8 || i == 10 {
			out = append(out, '-')
		}
		out = append(out, hex[c>>4], hex[c&15])
	}
	return string(out)
}

func looksLikeJSON(body []byte) bool {
	s := strings.TrimSpace(string(body))
	return (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && json.Valid([]byte(s))
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
