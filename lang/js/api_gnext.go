// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_gnext.go: the gnext global, the core API of the script contract (GMCP+ 3.3.12). It is
// installed beside wpmu, not inside it: gnext is the same object in JavaScript and Lua. Its calls
// go to the GNext core (gmcp/gnext) on the realm's session, and its timers use the loop's clock.
//
// The rules of 3.3.12 that this file enforces: a package subscribes only to the packages its
// <subscribe> list declares (Package.Subscribe; refused with every call when the list is not
// known) and listens only for the messages its <listen> list covers (Package.Listen); a timer below 50 ms is refused; a listener whose callback fails three times within ten
// seconds is disabled. The one-thread and time-budget rules are the realm's own call limits.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

const (
	gnextMinTimer  = 50 * time.Millisecond // gnext.timer refuses less (3.3.12)
	gnextErrMax    = 3                     // errors in the window that disable a callback (3.3.12 rule 4)
	gnextErrWindow = 10 * time.Second
)

// gnState is one realm's gnext listeners and timers. Handles are unique across both.
type gnState struct {
	n      int
	subs   map[int]func()       // data and message listeners: their cancel
	timers map[int]core.TimerID // gnext.timer timers not yet fired
	errs   map[int][]time.Time  // callback errors within the window, by handle
}

// gnextPrelude defines the gnext global inside the prelude's closure, beside wpmu.
const gnextPrelude = `const gnextHost = globalThis.__gnext_host;
const gnextCall = (name, ...a) => dec(gnextHost(name, JSON.stringify(enc(a))));
const gnext = {
  data: (pkg) => { const v = gnextCall("data", pkg); return v === undefined ? null : v; },
  on: (kind, ...rest) => gnextCall("on", kind, ...rest),
  off: (handle) => { gnextCall("off", handle); },
  subscribe: (pkg, opts) => { gnextCall("subscribe", pkg, opts); },
  unsubscribe: (pkg) => { gnextCall("unsubscribe", pkg); },
  send: (verb, args, fn) => gnextCall("send", verb, args, fn),
  publish: (pkg, doc) => { gnextCall("publish", pkg, doc === undefined ? null : doc); },
  textport: (action) => gnextCall("textport", action || "") === true,
  shown: () => gnextCall("shown") === true,
  visible: () => { const v = gnextCall("visible"); return v === undefined ? null : v; },
  present: (places) => gnextCall("present", places || []) === true,
  timer: (ms, fn) => gnextCall("timer", ms, fn),
  log: (level, text) => { gnextCall("log", level, text); },
};
Object.defineProperty(globalThis, "gnext", { value: gnext, writable: false, enumerable: false });
`

// gnextFns are the host functions behind the gnext global, by name.
var gnextFns = map[string]func(r *Realm, a args) (any, error){
	"data":        (*Realm).gnData,
	"on":          (*Realm).gnOn,
	"off":         (*Realm).gnOff,
	"subscribe":   (*Realm).gnSubscribe,
	"unsubscribe": (*Realm).gnUnsubscribe,
	"send":        (*Realm).gnSend,
	"publish":     (*Realm).gnPublish,
	"textport":    (*Realm).gnTextport,
	"shown":       (*Realm).gnShown,
	"present":     (*Realm).gnPresent,
	"visible":     (*Realm).gnVisible,
	"timer":       (*Realm).gnTimer,
	"log":         (*Realm).gnLog,
}

// installGNext registers the host function the gnext prelude calls. install runs it before the
// prelude is evaluated.
func (r *Realm) installGNext() error {
	return r.vm.Host("__gnext_host", func(in []any) (any, error) {
		name, a, err := r.decodeCall(in)
		if err != nil {
			return nil, err
		}
		fn := gnextFns[name]
		if fn == nil {
			return nil, fmt.Errorf("gnext.%s is not a function", name)
		}
		v, err := fn(r, a)
		if err != nil {
			return nil, fmt.Errorf("gnext.%s: %w", name, err)
		}
		if v == nil {
			return "", nil
		}
		b, err := json.Marshal(v)
		return string(b), err
	})
}

var errGNextUnavailable = errors.New("GNext is not available")

func (r *Realm) gnClient() (*gnext.Client, error) {
	if c := r.rt.rs.o.GNext; c != nil {
		return c, nil
	}
	return nil, errGNextUnavailable
}

// gnDeclared refuses a package the realm's <subscribe> list does not name (3.3.12 rule 3). A
// realm whose list is not known refuses every package.
func (r *Realm) gnDeclared(pkg string) error {
	if !r.declaredKnown {
		return fmt.Errorf("%s: refused: this package's <subscribe> list is not available to the realm (not_subscribable)", pkg)
	}
	for _, p := range r.declared {
		if p == pkg {
			return nil
		}
	}
	return fmt.Errorf("%s is not in this package's <subscribe> list (not_subscribable)", pkg)
}

func (r *Realm) gnHandle() int {
	r.gn.n++
	if r.gn.subs == nil {
		r.gn.subs = map[int]func(){}
		r.gn.timers = map[int]core.TimerID{}
		r.gn.errs = map[int][]time.Time{}
	}
	return r.gn.n
}

// gnTeardown stops the realm's gnext listeners and timers (teardown calls it).
func (r *Realm) gnTeardown() {
	for _, cancel := range r.gn.subs {
		cancel()
	}
	for _, id := range r.gn.timers {
		r.rt.rs.o.Loop.Stop(id)
	}
	r.gn = gnState{}
}

// gnAbsent: a package of the standard in a client without GNext reads no data and hears nothing,
// rather than failing (a portable widget runs without the profile), as in Lua.
func (r *Realm) gnAbsent() bool { return r.std != nil && r.rt.rs.o.GNext == nil }

func (r *Realm) gnData(a args) (any, error) {
	if r.gnAbsent() {
		return nil, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	v, ok := c.Doc(r.session(), a.str(0))
	if l := c.Local(); !ok && l != nil {
		v, ok = l.Local(r.session(), r.id, a.str(0))
	}
	if !ok {
		return nil, nil
	}
	return v, nil
}

// gnTextport is gnext.textport: raise or lower the player's text pane (3.2.13 rule 4).
func (r *Realm) gnTextport(a args) (any, error) {
	if r.gnAbsent() {
		return false, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	t, ok := c.Local().(gnext.TextportControl)
	if !ok {
		return false, nil
	}
	return t.Textport(r.session(), r.id, a.str(0))
}

// gnShown is gnext.shown: whether the player sees the screen or widgets now.
func (r *Realm) gnShown(args) (any, error) {
	if r.gnAbsent() {
		return false, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	v, ok := c.Local().(gnext.ScreenVisibility)
	return ok && v.ScreenShown(r.session()), nil
}

// gnVisible is gnext.visible: what is in view, or null when nothing can tell.
func (r *Realm) gnVisible(args) (any, error) {
	if r.gnAbsent() {
		return nil, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	if v, ok := c.Local().(gnext.VisibilitySource); ok {
		if now, ok := v.Visible(r.session()); ok {
			return now.Doc(), nil
		}
	}
	return nil, nil
}

// gnPresent is gnext.present: this package's own screens while no game drives them.
func (r *Realm) gnPresent(a args) (any, error) {
	if r.gnAbsent() {
		return false, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	s, ok := c.Local().(gnext.LocalScreens)
	if !ok {
		return false, nil
	}
	var places []gnext.Place
	if len(a) > 0 {
		if err := json.Unmarshal(a[0], &places); err != nil {
			return nil, err
		}
	}
	return s.Present(r.session(), r.id, places)
}

// gnPublish is gnext.publish: a local data package of this package (3.3.12).
func (r *Realm) gnPublish(a args) (any, error) {
	if r.gnAbsent() {
		return nil, nil
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	l := c.Local()
	if l == nil {
		return nil, errors.New("this client keeps no local data")
	}
	var doc any
	if len(a) > 1 {
		if err := json.Unmarshal(a[1], &doc); err != nil {
			return nil, err
		}
	}
	return nil, l.Publish(r.session(), r.id, a.str(0), doc)
}

func (r *Realm) gnOn(a args) (any, error) {
	if r.gnAbsent() {
		return r.gnHandle(), nil // nothing will arrive
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	kind := a.str(0)
	at := 2 // where the callback is: after the package or message name
	if kind == "visible" {
		at = 1
	}
	cb, err := a.cb(at)
	if err != nil {
		return nil, err
	}
	switch kind {
	case "visible":
		h := r.gnHandle()
		if v, ok := c.Local().(gnext.VisibilitySource); ok {
			r.gn.subs[h] = v.OnVisible(r.session(), func(now gnext.Visibility) { r.gnFire(h, cb, now.Doc()) })
		}
		return h, nil
	case "data":
		pkg := a.str(1)
		h := r.gnHandle()
		fire := func(doc any) {
			r.gnFire(h, cb, doc, nil) // patch: the core passes none to OnData (see the report)
		}
		cancel := c.OnData(r.session(), pkg, fire)
		if l := c.Local(); l != nil { // client-local and published packages
			server, local := cancel, l.OnLocal(r.session(), r.id, pkg, fire)
			cancel = func() { server(); local() }
		}
		r.gn.subs[h] = cancel
		return h, nil
	case "gmcp":
		name := a.str(1)
		if !gmcp.Listened(r.listen, name) {
			return nil, fmt.Errorf("%s: refused: no <listen> of this package covers it", name)
		}
		h := r.gnHandle()
		cancel := c.OnGMCP(r.session(), name, func(msg string, body json.RawMessage) {
			var v any
			if body != nil && json.Unmarshal(body, &v) != nil {
				return
			}
			r.gnFire(h, cb, v, msg)
		})
		r.gn.subs[h] = cancel
		return h, nil
	}
	return nil, fmt.Errorf(`kind must be "data", "gmcp" or "visible", not %q`, kind)
}

// gnFire calls a listener's callback. An error is logged by the realm's call (r.call); three of
// them within the window disable the listener, and it is not called again (3.3.12 rule 4).
func (r *Realm) gnFire(h, cb int, args ...any) {
	if r.closed || r.off {
		return
	}
	if _, err := r.fire(callHandler, "gnext listener", cb, args...); err == nil {
		return
	}
	r.gnError(h)
}

// gnError counts a listener's error: three within the window disable it.
func (r *Realm) gnError(h int) {
	if r.closed || r.off {
		return
	}
	now := r.rt.rs.o.Loop.Clock().Now()
	keep := r.gn.errs[h][:0]
	for _, t := range r.gn.errs[h] {
		if now.Sub(t) < gnextErrWindow {
			keep = append(keep, t)
		}
	}
	r.gn.errs[h] = append(keep, now)
	if len(r.gn.errs[h]) < gnextErrMax {
		return
	}
	if cancel := r.gn.subs[h]; cancel != nil {
		cancel()
	}
	delete(r.gn.subs, h)
	delete(r.gn.errs, h)
	r.dropListener(h)
	r.rt.rs.logf("error", r.id, "gnext: listener %d disabled after %d errors within %v", h, gnextErrMax, gnextErrWindow)
}

func (r *Realm) gnOff(a args) (any, error) {
	h := int(a.num(0))
	r.dropListener(h)
	if cancel, ok := r.gn.subs[h]; ok {
		cancel()
		delete(r.gn.subs, h)
		delete(r.gn.errs, h)
	}
	if id, ok := r.gn.timers[h]; ok {
		r.rt.rs.o.Loop.Stop(id)
		delete(r.gn.timers, h)
	}
	return nil, nil
}

func (r *Realm) gnSubscribe(a args) (any, error) {
	pkg := a.str(0)
	if err := r.gnDeclared(pkg); err != nil {
		return nil, err
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	req := gnext.SubReq{Pkg: pkg}
	if opts, ok := a.any(1).(map[string]any); ok {
		if v, ok := opts["rate_ms"]; ok && v != nil {
			f, ok := v.(float64)
			if !ok || f != math.Trunc(f) {
				return nil, errors.New("rate_ms must be a whole number of milliseconds")
			}
			req.RateMS = int(f)
		}
	}
	return nil, c.Subscribe(r.session(), req)
}

func (r *Realm) gnUnsubscribe(a args) (any, error) {
	pkg := a.str(0)
	if err := r.gnDeclared(pkg); err != nil {
		return nil, err
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	return nil, c.Unsubscribe(r.session(), pkg)
}

// gnSend sends a player's verb; fn(reply) is called with the reply (or with the error that ended
// the command). It returns the command id.
func (r *Realm) gnSend(a args) (any, error) {
	if !r.may("send") {
		return nil, r.refusal("send")
	}
	if r.gnAbsent() {
		// without the profile a verb with no arguments is the command it names, so that a layout's
		// button sends in any client
		m, err := gnArgs(a.any(1))
		if _, cbErr := a.cb(2); err != nil || len(m) > 0 || cbErr == nil {
			return nil, errGNextUnavailable
		}
		return 0, r.stdSend(a.str(0))
	}
	c, err := r.gnClient()
	if err != nil {
		return nil, err
	}
	m, err := gnArgs(a.any(1))
	if err != nil {
		return nil, err
	}
	cb, cbErr := a.cb(2)
	id, err := c.Command(r.session(), a.str(0), m, gnext.CmdOpts{}, func(rep gnext.Reply, derr error) {
		if cbErr != nil || r.closed || r.off {
			return
		}
		_, _ = r.fire(callHandler, "gnext reply", cb, gnReplyValue(rep, derr))
	})
	if err != nil {
		return nil, err
	}
	return id, nil
}

// gnArgs reads a send's args: an object, or nothing.
func gnArgs(v any) (map[string]any, error) {
	switch x := v.(type) {
	case nil:
		return nil, nil
	case map[string]any:
		return x, nil
	}
	return nil, errors.New("args must be an object")
}

// gnReplyValue is the reply a send's callback gets: the GNext.Cmd.Reply, or the error that ended it.
func gnReplyValue(rep gnext.Reply, err error) map[string]any {
	if err != nil {
		return map[string]any{"id": rep.ID, "ok": false, "err": err.Error()}
	}
	m := map[string]any{"id": rep.ID, "ok": rep.OK}
	if rep.Err != "" {
		m["err"] = rep.Err
	}
	if rep.Hint != "" {
		m["hint"] = rep.Hint
	}
	if rep.HintCmd != "" {
		m["hint_cmd"] = rep.HintCmd
	}
	if len(rep.Result) > 0 {
		var v any
		if json.Unmarshal(rep.Result, &v) == nil {
			m["result"] = v
		}
	}
	return m
}

// gnTimer is gnext.timer(ms, fn): fn once after ms, which must be at least 50.
func (r *Realm) gnTimer(a args) (any, error) {
	ms := a.num(0)
	if !(ms >= float64(gnextMinTimer/time.Millisecond)) {
		return nil, fmt.Errorf("timer of %v ms is below the 50 ms minimum", ms)
	}
	cb, err := a.cb(1)
	if err != nil {
		return nil, err
	}
	if len(r.gn.timers) >= MaxTimers {
		return nil, fmt.Errorf("a package may hold %d timers", MaxTimers)
	}
	h := r.gnHandle()
	d := time.Duration(ms * float64(time.Millisecond))
	r.gn.timers[h] = r.rt.rs.o.Loop.After(d, func() {
		delete(r.gn.timers, h)
		_, _ = r.fire(callHandler, "gnext timer", cb)
	})
	return h, nil
}

func (r *Realm) gnLog(a args) (any, error) {
	level := a.str(0)
	switch level {
	case "info", "warn", "error":
	default:
		return nil, fmt.Errorf(`level must be "info", "warn" or "error", not %q`, level)
	}
	r.rt.rs.logf(level, r.id, "%s", a.str(1))
	return nil, nil
}
