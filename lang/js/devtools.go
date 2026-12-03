// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"fmt"

	"github.com/itsnotyoutoday/waypointmu/devtools"
)

// inspectPrelude defines the global the Developer Tools Console calls: it evaluates source as
// global code (indirect eval, so the value of the last expression comes back) and returns the
// value as an object tree in JSON, or the error with its stack.
const inspectPrelude = `(function(){
  if (typeof globalThis.__wpmuInspect === "function") return;
  const MAXD = %d, MAXC = %d, MAXT = 2000;
  const q = (s) => JSON.stringify(s.length > MAXT ? s.slice(0, MAXT) + "…" : s);
  function node(v, d, seen) {
    const t = typeof v;
    if (v === null) return {type: "nil", text: "null"};
    if (t === "undefined") return {type: "nil", text: "undefined"};
    if (t === "boolean") return {type: "boolean", text: String(v)};
    if (t === "number" || t === "bigint") return {type: "number", text: String(v)};
    if (t === "string") return {type: "string", text: q(v)};
    if (t === "symbol") return {type: "symbol", text: v.toString()};
    if (t === "function") return {type: "function", text: "function " + (v.name || "(anonymous)") + "(" + v.length + ")"};
    if (seen.indexOf(v) >= 0) return {type: "object", text: "[circular]"};
    if (v instanceof Error) {
      const n = {type: "error", text: String(v), children: []};
      if (v.stack) n.children.push({key: "stack", value: {type: "string", text: q(String(v.stack))}});
      return n;
    }
    if (typeof Promise !== "undefined" && v instanceof Promise) return {type: "promise", text: "Promise"};
    const isArr = Array.isArray(v);
    let keys;
    try { keys = isArr ? Object.keys(v) : Object.getOwnPropertyNames(v); } catch (e) { keys = []; }
    let name = "Object";
    try { const c = Object.getPrototypeOf(v); if (c === null) name = "Object (null prototype)"; else if (c.constructor && c.constructor.name) name = c.constructor.name; } catch (e) {}
    const n = {type: isArr ? "array" : "object", text: isArr ? "Array(" + v.length + ")" : name + " {" + keys.length + "}"};
    if (v instanceof Map) { n.text = "Map(" + v.size + ")"; keys = []; const ch = []; let i = 0;
      for (const [k, x] of v) { if (i++ >= MAXC) { n.more = v.size - MAXC; break; } if (d < MAXD) ch.push({key: typeof k === "string" ? k : String(k), value: node(x, d + 1, seen.concat([v]))}); }
      if (d >= MAXD) n.more = v.size; else n.children = ch; return n; }
    if (v instanceof Set) { n.text = "Set(" + v.size + ")"; keys = []; const ch = []; let i = 0;
      for (const x of v) { if (i >= MAXC) { n.more = v.size - MAXC; break; } if (d < MAXD) ch.push({key: String(i), value: node(x, d + 1, seen.concat([v]))}); i++; }
      if (d >= MAXD) n.more = v.size; else n.children = ch; return n; }
    if (d >= MAXD) { if (keys.length) n.more = keys.length; return n; }
    n.children = [];
    for (let i = 0; i < keys.length; i++) {
      if (i >= MAXC) { n.more = keys.length - i; break; }
      let x;
      try { x = v[keys[i]]; } catch (e) { x = e; }
      n.children.push({key: keys[i], value: node(x, d + 1, seen.concat([v]))});
    }
    return n;
  }
  globalThis.__wpmuInspect = function(src) {
    try {
      const v = (0, eval)(src);
      return JSON.stringify({value: node(v, 0, [])});
    } catch (e) {
      const msg = (e && e.name && e.message !== undefined) ? e.name + ": " + e.message : String(e);
      return JSON.stringify({error: {message: msg, stack: e && e.stack ? String(e.stack) : ""}});
    }
  };
  Object.defineProperty(globalThis, "__wpmuInspect", {enumerable: false});
})();`

// Inspect evaluates src in the realm as the Developer Tools Console does: global code, the value of
// the last expression returned as an object tree, errors with their stack. Runs on the engine loop
// under the alias (typed input) call limits.
func (r *Realm) Inspect(src string) devtools.Result {
	var out any
	err := r.call(callAlias, "devtools", func() error {
		if err := r.vm.Eval(fmt.Sprintf(inspectPrelude, devtools.MaxDepth, devtools.MaxChildren)); err != nil {
			return err
		}
		v, err := r.vm.Call("__wpmuInspect", src)
		out = v
		return err
	})
	res := devtools.Result{}
	if err != nil {
		res.Error = &devtools.ScriptError{Message: err.Error()}
		return res
	}
	s, _ := out.(string)
	var reply struct {
		Value *devtools.Value `json:"value"`
		Error *struct {
			Message string `json:"message"`
			Stack   string `json:"stack"`
		} `json:"error"`
	}
	if jerr := json.Unmarshal([]byte(s), &reply); jerr != nil {
		res.Error = &devtools.ScriptError{Message: "devtools: unreadable result: " + jerr.Error()}
		return res
	}
	if reply.Error != nil {
		var stack []devtools.StackFrame
		for _, f := range devtools.ParseJSStack(reply.Error.Stack) {
			if f.File != "<eval>" { // the Console helper itself
				stack = append(stack, f)
			}
		}
		res.Error = &devtools.ScriptError{Message: reply.Error.Message, Stack: stack}
		return res
	}
	if reply.Value != nil {
		res.Values = []devtools.Value{*reply.Value}
	}
	return res
}
