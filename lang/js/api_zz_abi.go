// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_zz_abi.go is the JS binder of the language-neutral table (package abi): the ONLY JS-specific
// code for table entries. abi.BindAll calls Bind for each entry; Bind appends an APIEntry (so the
// prelude, the API-shape golden and the docs see it as before) and a sync or async function that
// converts the JSON arguments to plain values ({"$cb":n} becomes an abi.Func run in the realm's
// scope), runs abi.Invoke and returns the value (an error is a thrown error or a rejected
// promise). An entry with only scalar parameters also gets a fast-path function (no JSON text).
// The file name sorts after api.go, whose init creates syncFns, asyncFns and fastFns.

import (
	"errors"
	"math"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/store"
	"github.com/waypointmu/waypointmu/vfs"

	"encoding/json"
	"fmt"

	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/fetch"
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
func (c jsCtx) GamePackage() bool { k := c.r.owner.Kind; return k == perm.WorldPkg || k == perm.Game }
func (c jsCtx) Official() bool    { return c.r.owner.Official }
func (c jsCtx) UIOwner() ui.Owner { return c.r.uiOwner() }
func (c jsCtx) WMFor(world string) *wm.WM {
	o := c.r.rt.rs.o
	if o.WM == nil || (world != c.r.rt.world && o.WorldOpen != nil && !o.WorldOpen(world)) {
		return nil
	}
	return o.WM(world)
}
func (c jsCtx) ArrangementChanged(world string) { c.r.rt.rs.ArrangementChanged(world) }
func (c jsCtx) Now() time.Time                  { return c.r.rt.rs.o.Loop.Clock().Now() }
func (c jsCtx) Ask(capability string) error     { return c.Check(capability) }
func (c jsCtx) Owner() string                   { return c.r.owner.ID }
func (c jsCtx) KeyOwner() string                { return keyOwner(c.r) }
func (c jsCtx) Run(work func() (any, error), done func(any, error)) {
	o := c.r.rt.rs.o
	store.Run(store.Async{Loop: o.Loop, Src: o.Src}, work, done)
}
func (c jsCtx) State() map[string]any {
	if c.r.abiState == nil {
		c.r.abiState = map[string]any{}
	}
	return c.r.abiState
}
func (c jsCtx) OnClose(fn func()) { c.r.abiClosers = append(c.r.abiClosers, fn) }

// abiClose runs what table entries registered with OnClose and drops their state.
func (r *Realm) abiClose() {
	for _, f := range r.abiClosers {
		f()
	}
	r.abiClosers, r.abiState = nil, nil
}

func (c jsCtx) ItemOwner() string {
	if c.r.owner.Kind == perm.User {
		return itemtree.OwnerProfile
	}
	return "pkg:" + c.r.id
}
func (c jsCtx) SurfaceOwner() (string, string) { return gfxOwner(c.r) }
func (c jsCtx) HintsOwner() string             { return c.r.hintsOwner() }
func (c jsCtx) Session() string                { return c.r.session() }
func (c jsCtx) OwnerKey() string               { return "js:" + c.r.id }
func (c jsCtx) ReplayMark() uint64             { return c.r.gmcpMark }
func (c jsCtx) Hold(cancel func()) int {
	c.r.nextSub++
	c.r.subs[c.r.nextSub] = cancel
	return c.r.nextSub
}
func (c jsCtx) Release(h int) bool {
	_, ok := c.r.subs[h]
	c.r.unsubscribe(h)
	return ok
}
func (c jsCtx) Every(d time.Duration, fn func()) func() {
	loop := c.r.rt.rs.o.Loop
	id := loop.Every(d, fn)
	return func() { loop.Stop(id) }
}
func (c jsCtx) Scope() any                             { return c.r }
func (c jsCtx) Post(fn func())                         { o := c.r.rt.rs.o; o.Loop.Post(o.Src, fn) }
func (c jsCtx) Active() bool                           { return !c.r.closed && !c.r.off }
func (c jsCtx) Live() bool                             { return true }
func (c jsCtx) Language() string                       { return "js" }
func (c jsCtx) Log(level, text string)                 { c.r.rt.logf(level, c.r.id, "%s", text) }
func (c jsCtx) PlayerScript() bool                     { return c.r.owner.Kind == perm.User }
func (c jsCtx) Sleep(d time.Duration, fn func()) error { return c.r.sleep(d, fn) }
func (c jsCtx) ExecAllowed(path string) bool {
	l, err := c.r.execGate()
	return err == nil && l.Allowed(path)
}
func (c jsCtx) Hosts() abi.Hosts {
	h := abi.Hosts{Widgets: c.r.rt.rs.o.Widgets, Display: c.r.rt.rs.o.Display}
	if wh := c.r.rt.rs.o.Worlds; wh != nil {
		h.Worlds = wh.Worlds
	}
	h.GPlus, h.Control = c.r.rt.rs.o.GPlus, c.r.rt.rs.o.Control
	h.GPlusFor = c.r.rt.rs.o.GPlusFor
	o := c.r.rt.rs.o
	h.Send = o.Send
	h.Focus, h.ClipboardSet, h.ClipboardGet, h.ArrangementPath = o.Focus, o.Clipboard, o.ClipboardRead, o.ArrangementPath
	h.ArrangementDefault = o.ArrangementDefault
	h.KV = func() (store.KV, error) {
		s, err := c.r.storage()
		return s.KV, err
	}
	h.DB = func() (store.DB, error) {
		s, err := c.r.storage()
		return s.DB, err
	}
	h.Files = func(path string, write bool) (vfs.FS, string, error) { return c.r.fsFor(path, write) }
	h.GMCP = o.GMCP
	h.State = o.State
	h.Surfaces = c.r.rt.rs.surfaces
	h.Items = o.Items
	h.Keys, h.KeyCommand = o.Keys, o.KeyCommand
	h.Hints = abi.HintsFunc(o.Hints)
	if o.Sessions != nil {
		h.Session = o.Sessions
	}
	h.Input, h.Settings = c.r.rt.rs.o.Input, c.r.rt.rs.o.Settings
	r := c.r
	h.HTTP = func(req fetch.Request, done func(fetch.Response, error)) {
		p := r.owner
		if p.World == "" {
			p.World = r.rt.world
		}
		r.rt.rs.gate().Do(p, req, "", nil, done)
	}
	if o.Fetch != nil {
		h.Fetch = func(url string, fo fetch.Options, done func(fetch.Result, error)) {
			o.Fetch(r.owner).Async(o.Loop, o.Src, url, fo, done)
		}
	}
	if o.Media != nil {
		h.Media = o.Media
	}
	r.scriptHosts(&h)
	h.OwnFS = func() (vfs.FS, error) {
		s, err := r.storage()
		if err == nil && s.FS == nil {
			err = errors.New("files are not available")
		}
		return s.FS, err
	}
	h.Prompt = o.Prompt
	h.Trees = o.UI
	h.Slots = r.rt.rs.slots
	h.ScreenItems = o.ScreenItems
	h.MenuTarget = r.menuTarget
	h.Panels = r.panels
	if o.LocalStorageQuota != nil {
		h.LocalStorageQuota = func() int { return o.LocalStorageQuota(r.rt.world) }
	}
	h.Capture = r.captureCheck()
	if o.PkgSettings != nil {
		h.PkgSettings = func() (abi.PkgSettings, error) { return r.pkgSettings() }
	}
	if p := r.owner; p.Kind != perm.User && p.ID != "" {
		id := p.ID
		h.PkgID = func() string { return id }
		h.Channel = func() (*abi.Channel, error) {
			if r.std != nil && r.std.Channel != nil {
				return r.std.Channel, nil
			}
			return abi.NewChannel(r.session() + "\x00pkg:" + id), nil
		}
	}
	h.OpenPkgManager = o.OpenPackageManager
	h.Form = o.Form
	h.Theme = o.Theme
	if o.PkgSettings != nil {
		h.PkgSettingsOf = func(id string) (abi.PkgSettings, error) {
			ps, ok := o.PkgSettings(r.rt.world, perm.Principal{Kind: perm.WorldPkg, ID: id, World: r.rt.world})
			if !ok || ps == nil {
				return nil, errors.New(id + " is not in the package library")
			}
			return ps, nil
		}
	}
	h.TF = o.TF
	h.PermRequest = func(capability, why string, answer func(bool)) {
		if path, ok := strings.CutPrefix(capability, "exec:"); ok {
			// exec:<absolute path> is the player's list of programs (api_exec.go)
			pj, _ := json.Marshal(path)
			wj, _ := json.Marshal(why)
			r.execAllow(args{pj, wj}, func(v any, err error) {
				ok, _ := v.(bool)
				answer(ok && err == nil) // a refusal is an answer, as for every other capability
			})
			return
		}
		pm := o.Perm
		if pm == nil {
			answer(true)
			return
		}
		p := r.owner
		if p.World == "" {
			p.World = r.rt.world
		}
		pm.Request(p, perm.Capability(capability), why, answer)
	}
	return h
}

type jsFunc struct {
	r    *Realm
	name string
	cb   int
}

func (f jsFunc) Call(args ...any) (any, error) {
	if f.r.closed || f.r.off {
		return nil, nil // the script is gone: its functions do nothing
	}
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
	return abi.Invoke(jsCtx{r}, e, r.plainArgs(e, a))
}

func (r *Realm) plainArgs(e *abi.Entry, a args) abi.Args {
	pa := make(abi.Args, len(a))
	for i, raw := range a {
		if i > 0 && (e.Path == "events.raise" || e.Path == "pkg.raise") {
			// event data is data: nothing in it stands for a function
			var v any
			if json.Unmarshal(raw, &v) == nil {
				pa[i] = v
			}
			continue
		}
		if i < len(e.Params) && e.Params[i].Type == "json" {
			// the script's own JSON text, kept as written (key order); null or empty is absent
			if t := strings.TrimSpace(string(raw)); t != "" && t != "null" {
				pa[i] = json.RawMessage(t)
			}
			continue
		}
		pa[i] = r.plainArg(e.Path, raw)
	}
	return pa
}

// jsAdapters are the hand-written adapters of abi.Adapter entries, by path (none yet).
var jsAdapters = map[string]func(e *abi.Entry) error{}

type jsBinder struct{}

func (jsBinder) Name() string { return "js" }

func (jsBinder) Bind(e *abi.Entry) error {
	if e.TierOf() == abi.Adapter {
		if ad, ok := jsAdapters[e.Path]; ok {
			return ad(e)
		}
		if e.Handler != nil {
			// a shared handler with an idiom of its own only in Lua (a surface handle's methods): JS calls it as a function
			e2 := *e
			e2.Tier = abi.Auto
			return jsBinder{}.Bind(&e2)
		}
		if strings.HasPrefix(e.Path, "ui._raw.") || strings.HasPrefix(e.Path, "ui.el.") {
			// a shared primitive (ui/wm/raw.go): the loop in api_ui.go binds the call; the table gives its shape
			API = append(API, APIEntry{e.Path, Sync, e.ParamNames()})
			return nil
		}
		return abi.ErrNoAdapter
	}
	kind := Sync
	switch e.Kind {
	case abi.Async:
		kind = Async
	case abi.Stub:
		API = append(API, APIEntry{e.Path, Stub, e.ParamNames()})
		return nil
	}
	API = append(API, APIEntry{e.Path, kind, e.ParamNames()})
	if kind == Async {
		if e.AsyncHandler != nil {
			asyncFns[e.Path] = func(r *Realm, a args, done func(any, error)) {
				abi.InvokeAsync(jsCtx{r}, e, r.plainArgs(e, a), done)
			}
			return nil
		}
		asyncFns[e.Path] = func(r *Realm, a args, done func(any, error)) { done(runEntry(r, e, a)) }
		return nil
	}
	syncFns[e.Path] = func(r *Realm, a args) (any, error) { return runEntry(r, e, a) }
	scalar := e.Result == "" || e.Result == "string" || e.Result == "number" || e.Result == "boolean" // a map or list result must cross as JSON (key order)
	for _, p := range e.Params {
		if p.Type != "string" && p.Type != "number" && p.Type != "boolean" && p.Type != "any" { // the prelude sends a scalar down this path only
			scalar = false
		}
	}
	if scalar {
		fastFns[e.Path] = func(r *Realm, a []any) (any, error) {
			pa := make(abi.Args, len(a))
			for i, v := range a {
				switch x := v.(type) {
				case int:
					v = float64(x)
				case int64:
					v = float64(x)
				case float64:
					if math.IsNaN(x) || math.IsInf(x, 0) {
						v = nil // JSON has no NaN: null, as JSON.stringify gives
					} else if x == 0 {
						v = 0.0 // JSON.stringify(-0) is "0"
					}
				case string:
					v = validJSString(x)
				}
				pa[i] = v
			}
			return abi.Invoke(jsCtx{r}, e, pa)
		}
	}
	return nil
}

func init() {
	if un := abi.BindAll(jsBinder{}); len(un) > 0 {
		panic(fmt.Sprintf("js: table entries without an adapter: %v", un))
	}
}
