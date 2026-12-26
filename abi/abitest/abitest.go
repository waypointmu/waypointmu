// SPDX-License-Identifier: GPL-3.0-or-later

// Package abitest runs the language-neutral contract scenarios of package abi (testdata/contracts)
// against an engine: it renders each step into JS or Lua, runs it through an Engine the test
// package supplies (a JS realm or a Lua runtime with whatever fake hosts the case's rig tags
// ask for) and checks what came back against the step's expectation.
package abitest

import (
	"encoding/json"
	"fmt"
	"math"
	"reflect"
	"slices"
	"sort"
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/abi"
)

// Engine is one scripting engine with its fake hosts, fresh per case.
type Engine interface {
	// Exec runs a chunk of script in the case's realm (global code) and lets the loop settle; an error is the chunk failing to run.
	Exec(chunk string) error
	// Output is every line the scripts logged with wpmu.log.info so far.
	Output() []string
	// Host runs a host operation ("advance": data ms; "settle"; "line": text; others are rig-specific).
	Host(op string, ms int, text string, data map[string]any) error
	// Var is a value the rig supplies to scenarios as {"$var":"name"} (the URL of its test server, a folder).
	Var(name string) string
}

// Factory makes the engine of a case.
type Factory func(t *testing.T, c abi.Case) Engine

// Run runs every case of contract that the engine named name takes.
func Run(t *testing.T, contract, name string, mk Factory) { run(t, contract, name, mk, nil) }

func run(t *testing.T, contract, name string, mk Factory, accept func(abi.Case) bool) {
	t.Helper()
	cases := abi.Scenarios(contract)
	if len(cases) == 0 {
		t.Fatalf("contract %s has no scenarios", contract)
	}
	for _, c := range cases {
		c := c
		if !c.Runs(name) || (accept != nil && !accept(c)) {
			continue
		}
		t.Run(c.Name, func(t *testing.T) { runCase(t, name, c, mk(t, c)) })
	}
}

// RunAll runs the scenario files of every contract (a subtest each).
// accept chooses which cases this runner takes (nil: all that name the engine).
func RunAll(t *testing.T, name string, mk Factory, accept func(abi.Case) bool) {
	for _, ct := range abi.ScenarioContracts() {
		ct := ct
		any := false
		for _, c := range abi.Scenarios(ct) {
			if c.Runs(name) && (accept == nil || accept(c)) {
				any = true
			}
		}
		if any {
			t.Run(ct, func(t *testing.T) { run(t, ct, name, mk, accept) })
		}
	}
}

func runCase(t *testing.T, lang string, c abi.Case, e Engine) {
	t.Helper()
	if err := e.Exec(prelude(lang)); err != nil {
		t.Fatalf("prelude: %v", err)
	}
	seen := 0
	results := map[int]string{}
	cbs := map[string][]any{}
	pull := func() {
		out := e.Output()
		for ; seen < len(out); seen++ {
			l := out[seen]
			i := strings.Index(l, "@")
			if i < 0 {
				continue
			}
			l = l[i+1:]
			if rest, ok := strings.CutPrefix(l, "cb "); ok {
				name, payload, _ := strings.Cut(rest, " ")
				var v any
				_ = json.Unmarshal([]byte(payload), &v)
				cbs[name] = append(cbs[name], v)
				continue
			}
			n, rest, _ := strings.Cut(l, " ")
			if idx, err := strconv.Atoi(n); err == nil {
				results[idx] = rest
			}
		}
	}
	var later []int
	for i, raw := range c.Steps {
		s := raw.For(lang)
		if len(s.Only) > 0 && !slices.Contains(s.Only, lang) {
			continue
		}
		where := fmt.Sprintf("step %d (%s%s)", i, s.Call+s.Host+s.Calls, noteOf(raw))
		switch {
		case s.Host != "":
			if err := e.Host(s.Host, s.Ms, s.Text, resolve(s.Data, e.Var).(map[string]any)); err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			pull()
		case s.Calls != "":
			pull()
			if s.Count != nil {
				if len(cbs[s.Calls]) != *s.Count {
					t.Fatalf("%s: function %q was called %d times (%s), want %d", where, s.Calls, len(cbs[s.Calls]), enc(cbs[s.Calls]), *s.Count)
				}
				continue
			}
			if s.CallsHave != nil {
				if !has(norm(cbs[s.Calls]), norm(s.CallsHave)) {
					t.Fatalf("%s: function %q was called with %s, want it to contain %s", where, s.Calls, enc(cbs[s.Calls]), enc(s.CallsHave))
				}
				continue
			}
			if !equalJSON(norm(cbs[s.Calls]), norm(anySlice(s.Equals))) {
				t.Fatalf("%s: function %q was called with %s, want %s", where, s.Calls, enc(cbs[s.Calls]), enc(s.Equals))
			}
		case s.Call != "":
			src, err := render(lang, i, s, e.Var)
			if err != nil {
				t.Fatalf("%s: %v", where, err)
			}
			if err := e.Exec(src); err != nil {
				t.Fatalf("%s: script failed to run: %v\n%s", where, err, src)
			}
			pull()
			if s.Later {
				later = append(later, i)
				continue
			}
			res, ok := results[i]
			if !ok {
				t.Fatalf("%s: the call produced no result line\n%s\noutput: %v", where, src, e.Output())
			}
			t.Logf("[%s] %s(%s) -> %s", lang, s.Call, strings.Join(argStrings(s.Args), ", "), res)
			if err := check(s.Expect, res); err != nil {
				t.Errorf("%s [%s]: %v\n  script: %s", where, lang, err, strings.ReplaceAll(src, "\n", " "))
			}
		default:
			t.Fatalf("%s: a step needs call, host or calls", where)
		}
	}
	pull()
	finishLater(t, e, lang, c, later, results)
}

func finishLater(t *testing.T, e Engine, lang string, c abi.Case, later []int, results map[int]string) {
	t.Helper()
	for _, i := range later {
		s := c.Steps[i].For(lang)
		res, ok := results[i]
		if !ok {
			t.Errorf("step %d (%s) [%s]: the call never finished; output: %v", i, s.Call, lang, e.Output())
			continue
		}
		if err := check(s.Expect, res); err != nil {
			t.Errorf("step %d (%s) [%s]: %v", i, s.Call, lang, err)
		}
	}
}

func noteOf(s abi.Step) string {
	if s.Note != "" {
		return ": " + s.Note
	}
	return ""
}

func anySlice(v []any) []any {
	if v == nil {
		return []any{}
	}
	return v
}

func enc(v any) string { b, _ := json.Marshal(v); return string(b) }

// check compares one result line ("ok <json>", "undef", "err <message>") with the expectation.
func check(x *abi.Expect, line string) error {
	kind, payload, _ := strings.Cut(line, " ")
	if x == nil {
		if kind == "err" {
			return fmt.Errorf("failed: %s", payload)
		}
		return nil
	}
	if x.Err != nil {
		if kind != "err" {
			return fmt.Errorf("expected a failure, got %s", line)
		}
		if s, ok := x.Err.(string); ok && !strings.Contains(strings.ToLower(payload), strings.ToLower(s)) {
			return fmt.Errorf("error %q does not contain %q", payload, s)
		}
		return nil
	}
	if kind == "err" {
		return fmt.Errorf("failed: %s", payload)
	}
	var got any
	if kind == "ok" {
		if err := json.Unmarshal([]byte(payload), &got); err != nil {
			return fmt.Errorf("unreadable result %q", payload)
		}
	}
	switch {
	case x.Done:
		if kind == "undef" || got == nil || got == true {
			return nil
		}
		return fmt.Errorf("expected no result, got %s", enc(got))
	case x.Null:
		if got == nil {
			return nil
		}
		return fmt.Errorf("expected null, got %s", enc(got))
	case x.Type != "":
		if t := typeOf(got); t != x.Type {
			return fmt.Errorf("expected a %s, got %s (%s)", x.Type, t, enc(got))
		}
	case x.Len != nil:
		n := -1
		switch v := got.(type) {
		case []any:
			n = len(v)
		case map[string]any:
			n = len(v)
		case string:
			n = len(v)
		}
		if n != *x.Len {
			return fmt.Errorf("expected length %d, got %s", *x.Len, enc(got))
		}
	case x.Has != nil:
		if !has(norm(got), norm(x.Has)) {
			return fmt.Errorf("result %s does not contain %s", enc(got), enc(x.Has))
		}
	case x.Ok != nil:
		if !equalJSON(norm(got), norm(x.Ok)) {
			return fmt.Errorf("result %s, want %s", enc(norm(got)), enc(norm(x.Ok)))
		}
	}
	return nil
}

func typeOf(v any) string {
	switch v.(type) {
	case nil:
		return "null"
	case bool:
		return "boolean"
	case float64:
		return "number"
	case string:
		return "string"
	case []any:
		return "array"
	}
	return "object"
}

// norm drops null members (Lua cannot hold them) and turns empty arrays into empty objects so the languages compare equal.
func norm(v any) any {
	switch x := v.(type) {
	case map[string]any:
		out := map[string]any{}
		for k, e := range x {
			if e != nil {
				out[k] = norm(e)
			}
		}
		return out
	case []any:
		if len(x) == 0 {
			return map[string]any{}
		}
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = norm(e)
		}
		return out
	}
	return v
}

func equalJSON(a, b any) bool { return reflect.DeepEqual(a, b) }

func has(got, want any) bool {
	switch w := want.(type) {
	case map[string]any:
		g, ok := got.(map[string]any)
		if !ok {
			return false
		}
		for k, e := range w {
			if !has(g[k], e) {
				return false
			}
		}
		return true
	case []any:
		g, ok := got.([]any)
		if !ok || len(g) != len(w) {
			return false
		}
		for i := range w {
			if !has(g[i], w[i]) {
				return false
			}
		}
		return true
	}
	return reflect.DeepEqual(got, want)
}

// --- rendering ---

func prelude(lang string) string {
	if lang == "lua" {
		return `
S = {}
local function esc(s) return (s:gsub('[%c"\\]', function(c) return string.format("\\u%04x", c:byte()) end)) end
function __enc(v)
  local t = type(v)
  if v == nil then return "null" end
  if t == "boolean" then return tostring(v) end
  if t == "number" then if v ~= v or v == math.huge or v == -math.huge then return "null" end return string.format("%.14g", v) end
  if t == "string" then return '"' .. esc(v) .. '"' end
  if t ~= "table" then return '"<' .. t .. '>"' end
  local n, keys = 0, {}
  for k in pairs(v) do n = n + 1; keys[#keys + 1] = k end
  if n == 0 then return "[]" end
  if #v == n then
    local out = {}
    for i = 1, n do out[i] = __enc(v[i]) end
    return "[" .. table.concat(out, ",") .. "]"
  end
  table.sort(keys, function(a, b) return tostring(a) < tostring(b) end)
  local out = {}
  for _, k in ipairs(keys) do out[#out + 1] = '"' .. esc(tostring(k)) .. '":' .. __enc(v[k]) end
  return "{" .. table.concat(out, ",") .. "}"
end
function __fn(name) return function(...) wpmu.log.info("@cb " .. name .. " " .. __enc({...})) end end
function __rec(i, ok, a, b)
  if not ok then wpmu.log.info("@" .. i .. " err " .. tostring(a)); return end
  if a == nil and b ~= nil then wpmu.log.info("@" .. i .. " err " .. tostring(b)); return end
  if a == nil then wpmu.log.info("@" .. i .. " undef"); return end
  wpmu.log.info("@" .. i .. " ok " .. __enc(a))
end
`
	}
	return `
globalThis.S = {};
globalThis.__enc = function enc(v) {
  if (v === undefined || v === null) return "null";
  if (typeof v === "number") return Number.isFinite(v) ? JSON.stringify(v) : "null";
  if (typeof v === "function") return '"<function>"';
  if (typeof v !== "object") return JSON.stringify(v);
  if (Array.isArray(v) || ArrayBuffer.isView(v)) return "[" + Array.from(v).map(enc).join(",") + "]";
  return "{" + Object.keys(v).sort().map((k) => JSON.stringify(k) + ":" + enc(v[k])).join(",") + "}";
};
globalThis.__fn = (name) => (...a) => { wpmu.log.info("@cb " + name + " " + __enc(a)); };
globalThis.__rec = (i, kind, v) => {
  if (kind === "err") wpmu.log.info("@" + i + " err " + String((v && v.message) || v));
  else if (v === undefined) wpmu.log.info("@" + i + " undef");
  else wpmu.log.info("@" + i + " ok " + __enc(v));
};
`
}

// LuaPathOf is how Lua spells a table path ("" when Lua has no twin).
func LuaPathOf(path string) string {
	e, ok := abi.Lookup(path)
	if !ok {
		return path
	}
	if f := e.Forms["lua"]; f != "" {
		f = strings.TrimPrefix(f, "wpmu.")
		if i := strings.Index(f, "("); i >= 0 {
			f = f[:i]
		}
		return f
	}
	if e.LuaPath != "" {
		return e.LuaPath
	}
	return path
}

func render(lang string, i int, s abi.Step, vars func(string) string) (string, error) {
	var args []string
	for _, a := range s.Args {
		v, err := lit(lang, a, vars)
		if err != nil {
			return "", err
		}
		args = append(args, v)
	}
	argList := strings.Join(args, ", ")
	save := ""
	if s.Save != "" {
		save = "S[" + strconv.Quote(s.Save) + "] = " + accessor(lang, "v", s.SavePath) + ";"
	}
	if e, ok := abi.Lookup(s.Call); ok && e.Global { // a global of its own (json.encode), not under wpmu
		if lang == "lua" {
			sv := ""
			if s.Save != "" {
				sv = "if ok and a ~= nil then local v = a; S[" + strconv.Quote(s.Save) + "] = " + accessor(lang, "v", s.SavePath) + " end "
			}
			return fmt.Sprintf("do local ok, a, b = pcall(function() return %s(%s) end) %s__rec(%d, ok, a, b) end", s.Call, argList, sv, i), nil
		}
		return fmt.Sprintf("(async () => { try { const v = await %s(%s); %s__rec(%d, \"ok\", v); } catch (e) { __rec(%d, \"err\", e); } })();", s.Call, argList, save, i, i), nil
	}
	if lang == "lua" {
		p := s.Call
		if strings.HasPrefix(p, "wpmu.") {
			p = strings.TrimPrefix(p, "wpmu.")
		} else {
			p = LuaPathOf(p)
		}
		if s.Bare {
			sv := ""
			if s.Save != "" {
				sv = "if a ~= nil then local v = a; S[" + strconv.Quote(s.Save) + "] = " + accessor(lang, "v", s.SavePath) + " end "
			}
			return fmt.Sprintf("do local a, b = wpmu.%s(%s) %s__rec(%d, true, a, b) end", p, argList, sv, i), nil
		}
		sv := ""
		if s.Save != "" {
			sv = "if ok and a ~= nil then local v = a; S[" + strconv.Quote(s.Save) + "] = " + accessor(lang, "v", s.SavePath) + " end "
		}
		return fmt.Sprintf("do local ok, a, b = pcall(function() return wpmu.%s(%s) end) %s__rec(%d, ok, a, b) end", p, argList, sv, i), nil
	}
	p := strings.TrimPrefix(s.Call, "wpmu.")
	call := "wpmu." + p + "(" + argList + ")"
	if strings.HasPrefix(s.Call, "wpmu.") {
		call = s.Call + "(" + argList + ")"
	}
	return fmt.Sprintf("(async () => { try { const v = await %s; %s__rec(%d, \"ok\", v); } catch (e) { __rec(%d, \"err\", e); } })();", call, save, i, i), nil
}

func accessor(lang, v, path string) string {
	if path == "" || path == "." {
		return v
	}
	for _, p := range strings.Split(path, ".") {
		if lang == "lua" {
			v += "[" + strconv.Quote(p) + "]"
		} else {
			v += "?.[" + strconv.Quote(p) + "]"
		}
	}
	return v
}

func lit(lang string, v any, vars func(string) string) (string, error) {
	switch x := v.(type) {
	case nil:
		if lang == "lua" {
			return "nil", nil
		}
		return "null", nil
	case bool:
		return strconv.FormatBool(x), nil
	case float64:
		if x == math.Trunc(x) && math.Abs(x) < 1e15 {
			return strconv.FormatInt(int64(x), 10), nil
		}
		return strconv.FormatFloat(x, 'g', -1, 64), nil
	case string:
		return quote(lang, x), nil
	case []any:
		var out []string
		for _, e := range x {
			s, err := lit(lang, e, vars)
			if err != nil {
				return "", err
			}
			out = append(out, s)
		}
		if lang == "lua" {
			return "{" + strings.Join(out, ", ") + "}", nil
		}
		return "[" + strings.Join(out, ", ") + "]", nil
	case map[string]any:
		if f, ok := x["$fn"].(string); ok {
			return "__fn(" + strconv.Quote(f) + ")", nil
		}
		if f, ok := x["$var"].(string); ok {
			suffix, _ := x["suffix"].(string)
			return quote(lang, vars(f)+suffix), nil
		}
		if f, ok := x["$ref"].(string); ok {
			p, _ := x["path"].(string)
			return accessor(lang, "S["+strconv.Quote(f)+"]", p), nil
		}
		if f, ok := x["$lua"].(string); ok && lang == "lua" {
			return f, nil
		}
		if f, ok := x["$js"].(string); ok && lang == "js" {
			return f, nil
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		var out []string
		for _, k := range keys {
			s, err := lit(lang, x[k], vars)
			if err != nil {
				return "", err
			}
			if lang == "lua" {
				out = append(out, "["+quote(lang, k)+"] = "+s)
			} else {
				out = append(out, strconv.Quote(k)+": "+s)
			}
		}
		return "{" + strings.Join(out, ", ") + "}", nil
	}
	return "", fmt.Errorf("unsupported argument %T", v)
}

func quote(lang, s string) string {
	if lang != "lua" {
		b, _ := json.Marshal(s)
		return string(b)
	}
	var b strings.Builder
	b.WriteByte('"')
	for _, r := range []byte(s) {
		switch {
		case r == '"' || r == '\\':
			b.WriteByte('\\')
			b.WriteByte(r)
		case r == '\n':
			b.WriteString(`\n`)
		case r < 32 || r == 127:
			fmt.Fprintf(&b, `\%03d`, r)
		default:
			b.WriteByte(r)
		}
	}
	b.WriteByte('"')
	return b.String()
}

func argStrings(a []any) []string {
	out := make([]string, len(a))
	for i, v := range a {
		out[i] = enc(v)
	}
	return out
}

// resolve replaces {"$var": name} (with an optional "suffix") in host-operation data by the rig's value.
func resolve(v any, vars func(string) string) any {
	switch x := v.(type) {
	case map[string]any:
		if n, ok := x["$var"].(string); ok {
			suffix, _ := x["suffix"].(string)
			return vars(n) + suffix
		}
		out := map[string]any{}
		for k, e := range x {
			out[k] = resolve(e, vars)
		}
		return out
	case []any:
		out := make([]any, len(x))
		for i, e := range x {
			out[i] = resolve(e, vars)
		}
		return out
	case nil:
		return map[string]any(nil)
	}
	return v
}
