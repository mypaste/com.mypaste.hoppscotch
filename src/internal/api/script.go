package api

// Scripts are the user's own JavaScript: a pre-request program that may edit
// the request before it leaves, and a post-response program that reads the
// response, checks it and writes variables back. Both run in this process,
// never in the page, and never with authority of their own: the sandbox binds
// exactly the variables it was handed, exposes no filesystem, network or
// process call, and is interrupted after MaxScriptMs. The page keeps only the
// text and the answer, so a script that came in with an imported collection is
// as powerless as the sandbox it runs in.
//
// The API is the subset of Postman's that a request script actually uses:
// pm.environment / pm.variables (get, set, unset), pm.request (pre) or
// pm.response (post) with a headers helper, pm.test with pm.expect, and
// console.log. Hoppscotch's pw.env is an alias of pm.environment.

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/dop251/goja"
)

const (
	// MaxScriptBytes bounds one program; the page truncates to the same number
	// before saving, so a script that got in is always a script that runs.
	MaxScriptBytes = 16 << 10
	// MaxScriptMs is how long one program may run before the VM is interrupted.
	MaxScriptMs = 3000
	// MaxScriptLogs and MaxScriptLogLen bound what a chatty script can say.
	MaxScriptLogs   = 100
	MaxScriptLogLen = 400
	// MaxScriptTests bounds the checks one script may record.
	MaxScriptTests = 200
	// MaxScriptVars bounds the environment a script may hand back.
	MaxScriptVars     = 256
	MaxScriptVarKey   = 128
	MaxScriptVarValue = 8 << 10
	MaxScriptVarBytes = 64 << 10

	scriptPreFile  = "前置脚本"
	scriptPostFile = "后置脚本"
)

// ScriptSpec is what the page attaches to one send: the two programs and the
// variables they may read and write.
type ScriptSpec struct {
	Pre       string            `json:"pre,omitempty"`
	Post      string            `json:"post,omitempty"`
	Variables map[string]string `json:"variables,omitempty"`
}

// ScriptResult rides back on the response: what each program said, the checks
// it recorded and the environment it left behind.
type ScriptResult struct {
	Pre       *ScriptRun        `json:"pre,omitempty"`
	Post      *ScriptRun        `json:"post,omitempty"`
	Variables map[string]string `json:"variables,omitempty"`
}

// ScriptRun is one program's outcome. Error is empty when it ran to the end.
type ScriptRun struct {
	Logs    []string     `json:"logs,omitempty"`
	Tests   []ScriptTest `json:"tests,omitempty"`
	Error   string       `json:"error,omitempty"`
	Changed bool         `json:"changed,omitempty"`
}

// ScriptTest is one pm.test outcome.
type ScriptTest struct {
	Name    string `json:"name"`
	Passed  bool   `json:"passed"`
	Message string `json:"message,omitempty"`
}

// CheckScript compiles one program without running it, so the page can point
// at a syntax error while the user types. Position parsing is the same as at
// send time, so the message never changes between the two.
func CheckScript(source, phase string) error {
	file := scriptPreFile
	if phase == "post" {
		file = scriptPostFile
	}
	if len(source) > MaxScriptBytes {
		return failf("script", "%s超过 %d KiB", file, MaxScriptBytes>>10)
	}
	if _, err := goja.Compile(file, source, true); err != nil {
		return scriptFailure(file, err)
	}
	return nil
}

// scriptSession carries one send's scripts from the pre phase to the post
// phase: the environment both share, and the pre program's outcome.
type scriptSession struct {
	spec *ScriptSpec
	box  *scriptBox
	pre  *ScriptRun
}

func newScriptSession(spec *ScriptSpec) (*scriptSession, error) {
	if spec == nil {
		return nil, nil
	}
	box, err := newScriptBox(spec.Variables)
	if err != nil {
		return nil, failf("script", "脚本沙箱无法启动：%s", oneLine(err.Error()))
	}
	return &scriptSession{spec: spec, box: box}, nil
}

// runPre runs the pre-request program and applies what it changed. A program
// that fails stops the send: half a request is worse than none.
func (s *scriptSession) runPre(req *Request) error {
	source := s.spec.Pre
	if strings.TrimSpace(source) == "" {
		return nil
	}
	if len(source) > MaxScriptBytes {
		return failf("script", "%s超过 %d KiB", scriptPreFile, MaxScriptBytes>>10)
	}
	before := scriptView{
		Method:  req.Method,
		URL:     req.URL,
		Body:    req.Body,
		Headers: scriptRows(req.Headers),
	}
	if err := s.box.setRequest(before); err != nil {
		return failf("script", "%s无法读取请求：%s", scriptPreFile, oneLine(err.Error()))
	}
	s.pre = s.box.run(source, scriptPreFile)
	if s.pre.Error != "" {
		return failf("script", "%s", s.pre.Error)
	}
	after, err := s.box.requestOut()
	if err != nil {
		return failf("script", "%s无法读回请求：%s", scriptPreFile, oneLine(err.Error()))
	}
	req.Method = strings.TrimSpace(after.Method)
	req.URL = strings.TrimSpace(after.URL)
	req.Body = after.Body
	headers := make([]Header, 0, len(after.Headers))
	for _, row := range after.Headers {
		headers = append(headers, Header{
			Name: strings.TrimSpace(row.Name), Value: row.Value, Enabled: true})
	}
	req.Headers = headers
	// A script that wrote a body owns it: the form assembled from rows would
	// otherwise replace it after this.
	if strings.TrimSpace(after.Body) != "" {
		req.Form = nil
	}
	s.pre.Changed = !before.same(after)
	return nil
}

// finish runs the post-response program and returns everything the page needs.
func (s *scriptSession) finish(resp *Response) *ScriptResult {
	result := &ScriptResult{Pre: s.pre, Variables: s.box.variables()}
	source := s.spec.Post
	if strings.TrimSpace(source) == "" {
		return result
	}
	if len(source) > MaxScriptBytes {
		result.Post = &ScriptRun{Error: fmt.Sprintf("%s超过 %d KiB",
			scriptPostFile, MaxScriptBytes>>10)}
		return result
	}
	if err := s.box.setResponse(*resp); err != nil {
		result.Post = &ScriptRun{Error: fmt.Sprintf("%s无法读取响应：%s",
			scriptPostFile, oneLine(err.Error()))}
		return result
	}
	result.Post = s.box.run(source, scriptPostFile)
	result.Variables = s.box.variables()
	return result
}

// --- the sandbox -------------------------------------------------------

type scriptRow struct {
	Name  string `json:"name"`
	Value string `json:"value"`
}

type scriptView struct {
	Method  string      `json:"method"`
	URL     string      `json:"url"`
	Body    string      `json:"body"`
	Headers []scriptRow `json:"headers"`
}

func (view scriptView) same(other scriptView) bool {
	if view.Method != other.Method || view.URL != other.URL || view.Body != other.Body {
		return false
	}
	if len(view.Headers) != len(other.Headers) {
		return false
	}
	for index := range view.Headers {
		if view.Headers[index] != other.Headers[index] {
			return false
		}
	}
	return true
}

func scriptRows(rows []Header) []scriptRow {
	out := make([]scriptRow, 0, len(rows))
	for _, row := range rows {
		out = append(out, scriptRow{Name: row.Name, Value: row.Value})
	}
	return out
}

type scriptBox struct {
	vm         *goja.Runtime
	env        map[string]string
	session    map[string]string
	logs       []string
	tests      []ScriptTest
	envTouched bool
}

func newScriptBox(vars map[string]string) (*scriptBox, error) {
	box := &scriptBox{
		vm:      goja.New(),
		env:     map[string]string{},
		session: map[string]string{},
	}
	for key, value := range vars {
		if len(box.env) >= MaxScriptVars {
			break
		}
		if key == "" || len(key) > MaxScriptVarKey || len(value) > MaxScriptVarValue {
			continue
		}
		box.env[key] = value
	}
	box.bind()
	if _, err := box.vm.RunString(scriptPrelude); err != nil {
		return nil, err
	}
	return box, nil
}

func (box *scriptBox) bind() {
	vm := box.vm
	lookup := func(table map[string]string) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			value, ok := table[call.Argument(0).String()]
			if !ok {
				return goja.Null()
			}
			return vm.ToValue(value)
		}
	}
	store := func(table map[string]string, touched *bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			key := call.Argument(0).String()
			value := call.Argument(1).String()
			if key == "" || len(key) > MaxScriptVarKey || len(value) > MaxScriptVarValue {
				return goja.Undefined()
			}
			if _, exists := table[key]; !exists && len(table) >= MaxScriptVars {
				return goja.Undefined()
			}
			table[key] = value
			if touched != nil {
				*touched = true
			}
			return goja.Undefined()
		}
	}
	drop := func(table map[string]string, touched *bool) func(goja.FunctionCall) goja.Value {
		return func(call goja.FunctionCall) goja.Value {
			key := call.Argument(0).String()
			if _, exists := table[key]; exists {
				delete(table, key)
				if touched != nil {
					*touched = true
				}
			}
			return goja.Undefined()
		}
	}
	vm.Set("__envGet", lookup(box.env))
	vm.Set("__envSet", store(box.env, &box.envTouched))
	vm.Set("__envUnset", drop(box.env, &box.envTouched))
	vm.Set("__varGet", lookup(box.session))
	vm.Set("__varSet", store(box.session, nil))
	vm.Set("__varUnset", drop(box.session, nil))
	vm.Set("__log", func(call goja.FunctionCall) goja.Value {
		if len(box.logs) >= MaxScriptLogs {
			return goja.Undefined()
		}
		line := oneLine(call.Argument(0).String())
		if len(line) > MaxScriptLogLen {
			line = line[:MaxScriptLogLen] + "…"
		}
		box.logs = append(box.logs, line)
		return goja.Undefined()
	})
	vm.Set("__test", func(call goja.FunctionCall) goja.Value {
		if len(box.tests) >= MaxScriptTests {
			return goja.Undefined()
		}
		box.tests = append(box.tests, ScriptTest{
			Name:    call.Argument(0).String(),
			Passed:  call.Argument(1).ToBoolean(),
			Message: oneLine(call.Argument(2).String()),
		})
		return goja.Undefined()
	})
}

// setRequest hands the pre program a copy of the request it may edit.
func (box *scriptBox) setRequest(view scriptView) error {
	payload, err := json.Marshal(view)
	if err != nil {
		return err
	}
	box.vm.Set("__requestJSON", string(payload))
	_, err = box.vm.RunString(`__pmRequest(__requestJSON);`)
	return err
}

// requestOut reads back what the pre program left in pm.request.
func (box *scriptBox) requestOut() (scriptView, error) {
	var view scriptView
	value, err := box.vm.RunString(`__pmRequestOut()`)
	if err != nil {
		return view, err
	}
	if value == nil || goja.IsUndefined(value) || goja.IsNull(value) {
		return view, nil
	}
	if err := json.Unmarshal([]byte(value.String()), &view); err != nil {
		return view, err
	}
	return view, nil
}

// setResponse hands the post program a read-only view of the response.
func (box *scriptBox) setResponse(resp Response) error {
	payload, err := json.Marshal(map[string]interface{}{
		"code":    resp.Status,
		"status":  resp.StatusText,
		"body":    resp.Body,
		"time":    resp.DurationMs,
		"size":    resp.SizeBytes,
		"headers": resp.Headers,
	})
	if err != nil {
		return err
	}
	box.vm.Set("__responseJSON", string(payload))
	_, err = box.vm.RunString(`__pmResponse(__responseJSON);`)
	return err
}

// run compiles and runs one program under the interrupt clock. The VM is dead
// after a timeout; nothing else runs in it afterwards, which is why each phase
// gets its own box.
func (box *scriptBox) run(source, file string) *ScriptRun {
	run := &ScriptRun{}
	program, err := goja.Compile(file, source, true)
	if err != nil {
		run.Error = scriptFailure(file, err).Error()
		return run
	}
	box.vm.ClearInterrupt()
	timer := time.AfterFunc(MaxScriptMs*time.Millisecond, func() {
		box.vm.Interrupt("timeout")
	})
	defer timer.Stop()
	if _, err := box.vm.RunProgram(program); err != nil {
		run.Error = scriptFailure(file, err).Error()
	}
	run.Logs = box.logs
	run.Tests = box.tests
	return run
}

// variables hands back the environment the scripts left, so the page can put
// it into the active environment and save it with the workspace. Nothing is
// handed back when no script touched the environment.
func (box *scriptBox) variables() map[string]string {
	if !box.envTouched {
		return nil
	}
	out := make(map[string]string, len(box.env))
	total := 0
	for key, value := range box.env {
		total += len(key) + len(value)
		if total > MaxScriptVarBytes {
			break
		}
		out[key] = value
	}
	return out
}

// --- syntax and runtime failures ---------------------------------------

var scriptPosition = regexp.MustCompile(`^(.*?)\s+at\s+.*?:(\d+):(\d+)`)

// scriptFailure turns goja's error into one line the page can show: what
// happened and where. The engine's own words stay as they are; the prefix is
// the page's language.
func scriptFailure(file string, err error) error {
	message := strings.TrimSpace(err.Error())
	if match := scriptPosition.FindStringSubmatch(message); match != nil {
		line, _ := strconv.Atoi(match[2])
		column, _ := strconv.Atoi(match[3])
		return failf("script", "%s第 %d 行第 %d 列：%s", file, line, column,
			scriptDetail(match[1]))
	}
	return failf("script", "%s：%s", file, scriptDetail(message))
}

func scriptDetail(message string) string {
	message = strings.TrimSpace(message)
	message = strings.TrimPrefix(message, "SyntaxError: ")
	message = strings.TrimPrefix(message, "Error: ")
	if message == "" || !utf8.ValidString(message) {
		return "无法执行"
	}
	return message
}

// scriptPrelude is the sandbox's own library: the Postman-shaped API on top of
// the few bindings above. It is fixed text, run once per box, and reads
// nothing the host did not hand over.
const scriptPrelude = `"use strict";
var pm = {};
var expect = (function () {
  function show(value) {
    if (typeof value === "string") return "\"" + value + "\"";
    try { return JSON.stringify(value); } catch (error) { return String(value); }
  }
  function equal(left, right) {
    if (left === right) return true;
    if (typeof left !== "object" || typeof right !== "object" ||
        left === null || right === null) return false;
    var leftKeys = Object.keys(left), rightKeys = Object.keys(right);
    if (leftKeys.length !== rightKeys.length) return false;
    for (var index = 0; index < leftKeys.length; index++) {
      if (!equal(left[leftKeys[index]], right[leftKeys[index]])) return false;
    }
    return true;
  }
  function fail(message) { throw new Error(message); }
  return function (actual) {
    var api = { to: {} };
    api.to.equal = function (value) {
      if (actual !== value) fail("期望 " + show(actual) + " 等于 " + show(value));
      return api;
    };
    api.to.eql = function (value) {
      if (!equal(actual, value)) fail("期望 " + show(actual) + " 等于 " + show(value));
      return api;
    };
    api.to.include = function (value) {
      var ok = typeof actual === "string"
        ? actual.indexOf(String(value)) >= 0
        : Array.isArray(actual) ? actual.indexOf(value) >= 0 : false;
      if (!ok) fail("期望 " + show(actual) + " 包含 " + show(value));
      return api;
    };
    api.to.have = {
      property: function (name, value) {
        var present = actual !== null && actual !== undefined &&
          Object.prototype.hasOwnProperty.call(Object(actual), name);
        if (arguments.length > 1) {
          if (!present || !equal(actual[name], value)) {
            fail("期望有属性 " + show(name) + " 等于 " + show(value));
          }
        } else if (!present) {
          fail("期望有属性 " + show(name));
        }
        return api;
      },
      length: function (value) {
        if (!actual || actual.length !== value) fail("期望长度是 " + show(value));
        return api;
      }
    };
    api.to.be = {};
    api.to.be.a = function (kind) {
      var type = Array.isArray(actual) ? "array" :
        actual === null ? "null" : typeof actual;
      if (type !== kind) fail("期望类型是 " + kind + "，实际是 " + type);
      return api;
    };
    api.to.be.an = api.to.be.a;
    api.to.be.above = function (value) {
      if (!(actual > value)) fail("期望大于 " + show(value) + "，实际 " + show(actual));
      return api;
    };
    api.to.be.below = function (value) {
      if (!(actual < value)) fail("期望小于 " + show(value) + "，实际 " + show(actual));
      return api;
    };
    function flag(name, wanted, phrase) {
      Object.defineProperty(api.to.be, name, {
        get: function () {
          if (actual !== wanted) fail("期望" + phrase + "，实际 " + show(actual));
          return api;
        }
      });
    }
    flag("true", true, "是 true");
    flag("false", false, "是 false");
    flag("null", null, "是 null");
    flag("undefined", undefined, "是 undefined");
    return api;
  };
})();
pm.expect = expect;

function scope(get, set, unset) {
  return {
    get: function (name) {
      var value = get(String(name));
      return value === null ? undefined : value;
    },
    set: function (name, value) { set(String(name), String(value)); },
    unset: function (name) { unset(String(name)); },
    has: function (name) { return get(String(name)) !== null; }
  };
}
pm.environment = scope(__envGet, __envSet, __envUnset);
pm.variables = scope(__varGet, __varSet, __varUnset);
pm.globals = pm.variables;
pm.test = function (name, body) {
  var title = String(name === undefined ? "" : name) || "未命名的检查";
  try {
    if (typeof body === "function") body();
    __test(title, true, "");
  } catch (error) {
    __test(title, false, String(error && error.message ? error.message : error));
  }
};

function headerName(arg) {
  if (arg && typeof arg === "object") {
    return String(arg.key !== undefined ? arg.key : arg.name);
  }
  return String(arg);
}
function headerValue(arg, second) {
  if (arg && typeof arg === "object") return String(arg.value);
  return String(second);
}
function headersApi(rows) {
  function find(name) {
    var wanted = String(name).toLowerCase();
    for (var index = 0; index < rows.length; index++) {
      if (String(rows[index].name).toLowerCase() === wanted) return index;
    }
    return -1;
  }
  var api = {
    __rows: rows,
    get: function (name) {
      var index = find(name);
      return index < 0 ? undefined : rows[index].value;
    },
    has: function (name) { return find(name) >= 0; },
    add: function (arg, value) {
      var name = headerName(arg);
      if (!name) return;
      rows.push({ name: name, value: headerValue(arg, value) });
    },
    upsert: function (arg, value) {
      var index = find(headerName(arg));
      if (index < 0) { api.add(arg, value); return; }
      rows[index].value = headerValue(arg, value);
    },
    remove: function (name) {
      var index = find(name);
      if (index >= 0) rows.splice(index, 1);
    },
    toObject: function () {
      var out = {};
      for (var index = 0; index < rows.length; index++) {
        out[rows[index].name] = rows[index].value;
      }
      return out;
    },
    all: function () {
      return rows.map(function (row) {
        return { key: row.name, value: row.value };
      });
    }
  };
  api.set = api.upsert;
  return api;
}
pm.headers = headersApi;
pm.request = null;
pm.response = null;

function __pmRequest(json) {
  var raw = JSON.parse(json);
  var rows = (raw.headers || []).map(function (row) {
    return { name: String(row.name), value: String(row.value) };
  });
  pm.request = {
    method: raw.method,
    url: raw.url,
    body: raw.body,
    headers: headersApi(rows)
  };
}
function __pmRequestOut() {
  if (!pm.request) return null;
  return JSON.stringify({
    method: String(pm.request.method === undefined || pm.request.method === null
      ? "" : pm.request.method),
    url: String(pm.request.url === undefined || pm.request.url === null
      ? "" : pm.request.url),
    body: String(pm.request.body === undefined || pm.request.body === null
      ? "" : pm.request.body),
    headers: (pm.request.headers && pm.request.headers.__rows
      ? pm.request.headers.__rows : []).map(function (row) {
        return { name: String(row.name), value: String(row.value) };
      })
  });
}
function __pmResponse(json) {
  var raw = JSON.parse(json);
  var rows = (raw.headers || []).map(function (row) {
    return { name: String(row.name), value: String(row.value) };
  });
  pm.response = {
    code: raw.code,
    status: raw.status,
    body: raw.body,
    responseTime: raw.time,
    size: raw.size,
    headers: headersApi(rows),
    text: function () { return raw.body; },
    json: function () { return JSON.parse(raw.body); }
  };
}

var console = {
  log: function () {
    __log(Array.prototype.map.call(arguments, function (value) {
      if (typeof value === "string") return value;
      try { return JSON.stringify(value); } catch (error) { return String(value); }
    }).join(" "));
  }
};
console.info = console.log;
console.warn = console.log;
console.error = console.log;
pm.pw = { env: pm.environment, expect: pm.expect };
var pw = pm.pw;
`
