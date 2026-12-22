// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_zz_abi.go binds the language-neutral table (package abi) to the JS engine: ONE loop over the
// table, no per-call registration. Each entry becomes an APIEntry (so the prelude, the API-shape
// golden and the docs see it as before) and a sync or async function that converts the JSON
// arguments to plain values, checks the entry's capabilities, runs the single handler and returns
// its value (a returned error is a thrown error or a rejected promise). A function argument
// ({"$cb": n}) becomes an abi.Func that runs in this realm's scope.

import (
	"encoding/json"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/perm"
)

type jsCtx struct{ r *Realm }

func (c jsCtx) Check(capability string) error { return c.r.check(perm.Capability(capability)) }
func (c jsCtx) World() string                 { return c.r.rt.world }
func (c jsCtx) ClientLevel() bool             { return c.r.clientLevel() }
func (c jsCtx) ScriptsOff(world string) bool {
	pm := c.r.rt.rs.o.Perm
	return pm != nil && pm.ScriptsOff(world)
}
func (c jsCtx) Front() string { return c.r.rt.rs.o.Front }
func (c jsCtx) Version() string {
	if o := c.r.rt.rs.o; o.Cache != nil && o.Cache.Version != "" {
		return o.Cache.Version
	}
	if v := moduleVersion("github.com/waypointmu/waypointmu"); v != "unknown" && v != "" && v != "(devel)" {
		return v
	}
	return ""
}
func (c jsCtx) Live() bool { return true }
func (c jsCtx) Hosts() abi.Hosts {
	return abi.Hosts{Widgets: c.r.rt.rs.o.Widgets}
}

type jsFunc struct {
	r    *Realm
	name string
	cb   int
}

func (f jsFunc) Call(args ...any) (any, error) {
	out, err := f.r.fire(callHandler, f.name, f.cb, args...)
	if err != nil || out == "" {
		return nil, err
	}
	var v any
	if json.Unmarshal([]byte(out), &v) != nil {
		return out, nil
	}
	return v, nil
}

// plainArg turns a JSON argument into a plain value; {"$cb": n} becomes an abi.Func.
func (r *Realm) plainArg(name string, raw json.RawMessage) any {
	var v any
	if json.Unmarshal(raw, &v) != nil {
		return nil
	}
	var fix func(v any) any
	fix = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			if n, ok := x["$cb"].(float64); ok && len(x) == 1 && n >= 1 {
				return jsFunc{r: r, name: name, cb: int(n)}
			}
			for k, e := range x {
				x[k] = fix(e)
			}
		case []any:
			for i, e := range x {
				x[i] = fix(e)
			}
		}
		return v
	}
	return fix(v)
}

func runEntry(r *Realm, e *abi.Entry, a args) (any, error) {
	c := jsCtx{r}
	for _, cap := range e.Needs {
		if err := c.Check(cap); err != nil {
			return nil, err
		}
	}
	pa := make(abi.Args, len(a))
	for i, raw := range a {
		pa[i] = r.plainArg(e.Path, raw)
	}
	return e.Handler(c, pa)
}

func init() {
	for _, e := range abi.Table() {
		e := e
		kind := Sync
		if e.Kind == abi.Async {
			kind = Async
		}
		API = append(API, APIEntry{e.Path, kind, e.ParamNames()})
		if kind == Async {
			asyncFns[e.Path] = func(r *Realm, a args, done func(any, error)) {
				done(runEntry(r, e, a))
			}
			continue
		}
		syncFns[e.Path] = func(r *Realm, a args) (any, error) { return runEntry(r, e, a) }
	}
}
