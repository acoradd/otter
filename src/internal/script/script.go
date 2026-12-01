// Package script runs post-request scripts in goja with the res and bru API
// of Bruno (docs/specs/scope-v1.md, section 8): the response, the resolved
// variables, runtime variables to set, and a console. A script stops after
// a timeout; its errors go to the console, the response stays.
package script

import (
	"context"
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

// Input is what a script can read.
type Input struct {
	Response Response
	// Var returns a variable as resolved for the request (all sources).
	Var func(name string) (string, bool)
	// EnvVar returns a variable of the active environment.
	EnvVar func(name string) (string, bool)
}

// Log is a line of the console.
type Log struct {
	// Level is log, info, warn, error, or set (a runtime variable written).
	Level   string `json:"level"`
	Message string `json:"message"`
}

// Var is a runtime variable the script set.
type Var struct {
	Key   string `json:"key"`
	Value string `json:"value"`
}

// Result is what a script did.
type Result struct {
	Logs []Log
	// Vars are the runtime variables set, in order, each name once (the last value).
	Vars []Var
	// Error is the code of a script that did not finish, "" otherwise.
	Error apperr.Code
}

var varKey = regexp.MustCompile(`^[\w.\-]+$`)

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

  var headers = {};
  __headers.forEach(function (h) {
    var k = h[0].toLowerCase();
    headers[k] = headers[k] === undefined ? h[1] : headers[k] + ', ' + h[1];
  });
  var body = __body;
  if (__json) { try { body = JSON.parse(__body); } catch (e) {} }
  g.res = {
    status: __status, statusCode: __status, headers: headers, body: body, time: __time, responseTime: __time,
    getStatus: function () { return __status; },
    getHeader: function (name) { return headers[String(name).toLowerCase()]; },
    getHeaders: function () { return headers; },
    getBody: function () { return body; },
    getResponseTime: function () { return __time; },
  };
  g.bru = {
    setVar: function (k, v) { __setVar(String(k), v); },
    getVar: function (k) { return __getVar(String(k)); },
    setEnvVar: function (k, v) { __setVar(String(k), v); },
    getEnvVar: function (k) { return __getEnvVar(String(k)); },
  };
})(this);
`

// Run runs a script. A script that throws or takes too long ends with its
// error in the console; what it did before stays (logs, variables set).
func Run(ctx context.Context, source string, in Input, timeout time.Duration) Result {
	r := &Result{Logs: []Log{}, Vars: []Var{}}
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
	must("__setVar", func(key string, value goja.Value) {
		if !varKey.MatchString(key) {
			log("error", "bru.setVar: invalid variable name "+jsonString(key))
			return
		}
		v := stringValue(value)
		if i, ok := set[key]; ok {
			r.Vars[i].Value = v
		} else {
			set[key] = len(r.Vars)
			r.Vars = append(r.Vars, Var{Key: key, Value: v})
		}
		log("set", key+" = "+v)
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

	_, err := vm.RunScript("post-request.js", source)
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

func looksLikeJSON(body []byte) bool {
	s := strings.TrimSpace(string(body))
	return (strings.HasPrefix(s, "{") || strings.HasPrefix(s, "[")) && json.Valid([]byte(s))
}

func jsonString(s string) string {
	b, _ := json.Marshal(s)
	return string(b)
}
