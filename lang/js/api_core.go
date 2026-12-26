// SPDX-License-Identifier: GPL-3.0-or-later

package js

// Packages of the packaging standard (gmcpkg), the JavaScript side of lang/lua's stdpkg.go: the
// core API that start(api) gets (standard part IV), lifecycle events, and the permissions that
// hold for every way such a package has to reach the game, wpmu's own calls included. api is the
// gnext object with the core calls laid over it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// PackageStorage is a package's own key-value store (gmcpkg.Storage).
type PackageStorage interface {
	Get(key string) (json.RawMessage, error)
	Set(key string, value json.RawMessage) error
}

// PackageInfo describes an installed package of the standard to a realm (lua.PackageInfo).
type PackageInfo struct {
	// Screens says it may offer a screen (wpmu.screen): one of ours, signed, or a developer's folder
	// (mpkg.StdHost.Screens).
	Screens bool
	// Official says it is the client's own (mpkg.Manager.Official): it may name other worlds
	// (wpmu.sessions) and run programs the player allowed (wpmu.exec), if it declared those.
	Official bool
	// Memory raises the realm's memory limit to this many bytes where script_memory is lower
	// (mpkg.StdHost.Memory: an official package that asked for more).
	Memory int64

	ID, Version string
	World       string // the world it runs for ("" client-wide)
	ClientWide  bool
	Dir         string // its files: all api.read can name
	// Allowed reports whether the player allows a permission ("send", "lines", "input",
	// "ui:commands"); nil allows none. A world package cannot declare "ui:commands" (gmcpkg's
	// rules.json makes it global_only): its commands (api.on("command")) run on "input", which
	// is what it must declare; "ui:commands" is accepted for client-wide packages.
	Allowed func(permission string) bool
	// Ask puts a permission to the player at first use (mpkg.StdHost.Ask); nil asks nothing.
	Ask func(permission string) bool
	// Breached tells the manager the runtime switched the package off after hard breaches
	// (mpkg.StdHost.Breached); nil: nothing is recorded.
	Breached func()
	Storage  PackageStorage // nil: api.storage says it is not available
	Linked   Linked         // what an import of "@..." reaches (linked.go); nil: nothing
	// Channel names the running package's private events (wpmu.pkg.raise): the same for every script of it,
	// different for each start. nil: one made from the world and the package.
	Channel *abi.Channel
	// LastRun is the version that ran last ("" never), for the install and upgrade events.
	LastRun    func() string
	SetLastRun func(version string)
}

type stdState struct {
	PackageInfo
	cmds   []string          // the command names it registered (api.on("command", name))
	life   []lifeListener    // lifecycle, connect and disconnect listeners
	panels map[string]string // window id -> tree
	panelN int
	ended  bool
}

type lifeListener struct {
	h     int
	event string
	cb    int
}

var commandName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]{0,63}$`)

// corePrelude builds api, inside the prelude's closure after gnext.
const corePrelude = `const coreHost = globalThis.__core_host;
const core = (name, ...a) => dec(coreHost(name, JSON.stringify(enc(a))));
const coreRead = (path) => {
  const r = core("read", String(path));
  if (!r) return null;
  return r.bytes === undefined ? r.text : Uint8Array.from(r.bytes, (c) => c.charCodeAt(0));
};
const coreApi = () => {
  const api = Object.create(gnext);
  const def = (k, v) => Object.defineProperty(api, k, { value: v, enumerable: true });
  def("on", (event, ...rest) => (event === "data" || event === "gmcp") ? gnext.on(event, ...rest) : core("on", event, ...rest));
  def("off", (handle) => { core("off", handle); });
  def("timer", (ms, fn) => gnext.timer(ms, fn));
  def("log", (level, text) => { gnext.log(level, String(text)); });
  def("send", (text, ...rest) => rest.length ? gnext.send(text, ...rest) : core("send", String(text)));
  def("read", coreRead);
  def("storage", Object.freeze({
    get: (key) => { const v = core("storage.get", String(key)); return v === undefined ? null : v; },
    set: (key, value) => { core("storage.set", String(key), value === undefined || value === null ? "" : JSON.stringify(value)); },
    delete: (key) => { core("storage.set", String(key), ""); },
  }));
  def("panel", (spec) => {
    const id = core("panel", spec);
    return Object.freeze({ text: (s) => { core("panel.text", id, String(s)); }, close: () => { core("panel.close", id); } });
  });
  return api;
};
// A library the package imports (cairn) looks for ui._raw.read as it loads, before start: it
// reads the package's files as api.read does.
if (globalThis.__wpmu_std) { put("ui._raw.read", coreRead); delete globalThis.__wpmu_std; }
`

var coreFns = map[string]func(r *Realm, a args) (any, error){
	"on":          (*Realm).coreOn,
	"off":         (*Realm).gnOff,
	"send":        (*Realm).coreSend,
	"read":        (*Realm).coreReadFile,
	"storage.get": (*Realm).coreGet,
	"storage.set": (*Realm).coreSet,
	"panel":       (*Realm).corePanel,
	"panel.text":  (*Realm).corePanelText,
	"panel.close": (*Realm).corePanelClose,
}

// installCore registers the host function behind api; only a package of the standard uses it.
func (r *Realm) installCore() error {
	return r.vm.Host("__core_host", func(in []any) (_ any, rerr error) {
		defer hostPanic(&rerr)
		name, a, err := r.decodeCall(in)
		if err != nil {
			return nil, err
		}
		fn := coreFns[name]
		if fn == nil || r.std == nil {
			return nil, fmt.Errorf("api.%s is not available", name)
		}
		v, err := fn(r, a)
		if err != nil {
			return nil, fmt.Errorf("api.%s: %w", name, err)
		}
		if v == nil {
			return "", nil
		}
		b, err := json.Marshal(v)
		return string(b), err
	})
}

// may reports whether the realm may use a permission: a package of the standard only what the
// player allows, everyone else as before.
func (r *Realm) may(permission string) bool {
	return r.std == nil || r.std.Allowed != nil && r.std.Allowed(permission)
}

// wants reports whether the realm may listen with a permission: it has it, or the player is
// being asked now. Nothing is delivered before the yes.
func (r *Realm) wants(permission string) bool {
	return r.may(permission) || r.std.Ask != nil && r.std.Ask(permission)
}

// warnDuplicateCommand logs a warning when another running package of the world already
// registered the command name. Who wins is unchanged (the first registered answers).
func (r *Realm) warnDuplicateCommand(name string) {
	for id, o := range r.rt.realms {
		if o == r || o.std == nil || o.closed || o.off || !slices.Contains(o.std.cmds, name) {
			continue
		}
		r.rt.rs.logf("warn", r.id, "command %q is already registered by package %s; %s registers it too (both are kept, only one answers)", name, id, r.id)
	}
}

// listenerOf remembers which listener a callback belongs to, so an async failure of it is counted.
func (r *Realm) listenerOf(cb, h int) {
	if r.cbH == nil {
		r.cbH = map[int]int{}
	}
	r.cbH[cb] = h
}

func (r *Realm) refusal(permissions ...string) error {
	return deniedNeeds(r.id, permissions...)
}

// deniedNeeds is the one text of a missing permission: the caller adds "wpmu.<fn>: " (or "api.<fn>: ").
func deniedNeeds(pkg string, permissions ...string) error {
	q := make([]string, len(permissions))
	for i, p := range permissions {
		q[i] = fmt.Sprintf("%q", p)
	}
	list, noun := strings.Join(q, ", "), "permission"
	if n := len(q); n > 1 {
		list, noun = strings.Join(q[:n-1], ", ")+" and "+q[n-1], "permissions"
	}
	return fmt.Errorf("%w: %s needs the %s %s, which it does not have", errPermission, pkg, list, noun)
}

// contain refuses a package of the standard the calls of wpmu that reach past its permissions
// (lua's contain, wpmu.trigger and wpmu.alias).
func (r *Realm) contain(name string, a args) error {
	if r.std == nil {
		return nil
	}
	need := func(permissions ...string) error {
		var missing []string
		for _, p := range permissions {
			if !r.may(p) {
				missing = append(missing, p)
			}
		}
		if len(missing) > 0 {
			return r.refusal(missing...) // all of them, not the first
		}
		return nil
	}
	switch {
	case name == "triggers.add":
		var spec struct {
			Kind string `json:"kind"`
		}
		if len(a) > 0 {
			_ = json.Unmarshal(a[0], &spec)
		}
		if spec.Kind == "alias" {
			if !r.wants("input") {
				return r.refusal("input")
			}
			return nil
		}
		return need("lines")
	case strings.HasPrefix(name, "input."):
		r.wants("input") // the first use puts the question; the call fails until a yes
		return need("input")
	case strings.HasPrefix(name, "items."):
		return need("send", "lines", "input") // an item can read every line and send
	case name == "session.capture":
		return need("send", "lines")
	case slices.Contains([]string{"session.disconnect", "session.feed", "session.setCharset", "session.setGameType"}, name):
		return fmt.Errorf("%w: %s may not call it, it is not for packages", errPermission, r.id)
	}
	return nil
}

// startLifecycle raises install or upgrade, then enable, after start(api).
func (r *Realm) startLifecycle() error {
	s := r.std
	if s == nil {
		return nil
	}
	last := ""
	if s.LastRun != nil {
		last = s.LastRun()
	}
	var err error
	switch {
	case last == "":
		err = r.lifecycle("install")
	case last != s.Version:
		err = r.lifecycle("upgrade", map[string]any{"from": last, "to": s.Version})
	}
	if err == nil {
		err = r.lifecycle("enable")
	}
	if err == nil && s.SetLastRun != nil {
		s.SetLastRun(s.Version)
	}
	return err
}

// lifecycle runs the listeners for a lifecycle event; the first error is returned.
func (r *Realm) lifecycle(event string, args ...any) error {
	for _, l := range slices.Clone(r.std.life) {
		if l.event != event {
			continue
		}
		if _, err := r.fire(callHandler, event, l.cb, args...); err != nil {
			return fmt.Errorf("%s: %w", event, err)
		}
	}
	return nil
}

// end raises disable, and with removed also remove, for a package of the standard about to go.
func (r *Realm) end(removed bool) {
	s := r.std
	if s == nil || r.closed || r.off {
		return
	}
	if !s.ended {
		s.ended = true
		_ = r.lifecycle("disable")
	}
	if removed {
		_ = r.lifecycle("remove")
		if s.SetLastRun != nil {
			s.SetLastRun("")
		}
	}
}

func (r *Realm) dropListener(h int) {
	if r.std != nil {
		r.std.life = slices.DeleteFunc(r.std.life, func(l lifeListener) bool { return l.h == h })
	}
}

func (r *Realm) coreOn(a args) (any, error) {
	event := a.str(0)
	at := 1
	if event == "command" {
		at = 2
	}
	switch event {
	case "install", "upgrade", "enable", "disable", "remove", "connect", "disconnect", "forget":
		cb, err := a.cb(at)
		if err != nil {
			return nil, err
		}
		h := r.gnHandle()
		r.std.life = append(r.std.life, lifeListener{h, event, cb})
		return h, nil
	case "line", "prompt":
		if !r.may("lines") {
			return nil, r.refusal("lines")
		}
		cb, err := a.cb(at)
		if err != nil {
			return nil, err
		}
		fire := func(h int, c *trigger.Context) {
			if c.Cursor == nil {
				return
			}
			r.listenerOf(cb, h)
			if _, err := r.fire(callHandler, event, cb, c.Cursor.Text()); err != nil {
				r.gnError(h)
			}
		}
		// a prompt is a line too, as in Lua
		if event == "prompt" {
			return r.coreRule(fire, trigger.Prompt)
		}
		return r.coreRule(fire, trigger.Line, trigger.Prompt)
	case "input":
		if !r.wants("input") {
			return nil, r.refusal("input")
		}
		cb, err := a.cb(at)
		if err != nil {
			return nil, err
		}
		return r.coreRule(func(h int, c *trigger.Context) {
			if c.Input == nil || r.rt.rs.consumed == c || !r.may("input") {
				return
			}
			r.listenerOf(cb, h)
			res, err := r.fire(callAlias, "input", cb, *c.Input)
			if err != nil {
				r.gnError(h)
				return
			}
			// a string replaces the line, false drops it, nothing leaves it
			var v any
			if res == "" || json.Unmarshal([]byte(res), &v) != nil {
				return
			}
			switch x := v.(type) {
			case string:
				*c.Input = x
			case bool:
				if x {
					return
				}
				*c.Input = ""
			default:
				return
			}
			r.rt.rs.consumed = c
		}, trigger.Alias)
	case "command":
		if word, ok := strings.CutPrefix(a.str(1), "/"); ok {
			return r.coreSlashCommand(word, a, at)
		}
		if !r.may("ui:commands") && !r.may("input") && !r.wants("ui:commands") && !r.wants("input") {
			return nil, r.refusal("input") // what a world package can declare; ui:commands is for client-wide ones
		}
		name := a.str(1)
		if !commandName.MatchString(name) {
			return nil, errors.New("a command is a short word")
		}
		cb, err := a.cb(at)
		if err != nil {
			return nil, err
		}
		r.warnDuplicateCommand(name)
		r.std.cmds = append(r.std.cmds, name)
		return r.corePattern("regex", "^"+regexp.QuoteMeta(name)+`(?:\s+(.*))?$`, func(h int, c *trigger.Context) {
			if c.Input == nil || r.rt.rs.consumed == c || !r.may("ui:commands") && !r.may("input") {
				return
			}
			rest := ""
			if len(c.Match.Groups) > 1 {
				rest = c.Match.Groups[1]
			}
			*c.Input = "" // the command is the package's, whatever its function does
			r.rt.rs.consumed = c
			r.listenerOf(cb, h)
			if _, err := r.fire(callAlias, "command "+name, cb, rest); err != nil {
				r.gnError(h)
			}
		}, trigger.Alias)
	}
	return nil, fmt.Errorf("no event %q in this client", event)
}

// coreSlashCommand is api.on("command", "/name", fn): a command of the package's own, which it
// declares as waypointmu-engine/command:<name>. It hears the lines that start with /name and nothing else.
func (r *Realm) coreSlashCommand(word string, a args, at int) (any, error) {
	if !commandName.MatchString(word) {
		return nil, errors.New("a command is / and a short word")
	}
	word = strings.ToLower(word)
	p := "waypointmu-engine/command:" + word
	if !r.may(p) {
		return nil, r.refusal(p)
	}
	cb, err := a.cb(at)
	if err != nil {
		return nil, err
	}
	name := "/" + word
	r.warnDuplicateCommand(name)
	r.std.cmds = append(r.std.cmds, name)
	return r.corePattern("regex", "(?is)^"+regexp.QuoteMeta(name)+`(?:\s+(.*))?$`, func(h int, c *trigger.Context) {
		if c.Input == nil || r.rt.rs.consumed == c || !r.may(p) {
			return
		}
		rest := ""
		if len(c.Match.Groups) > 1 {
			rest = c.Match.Groups[1]
		}
		*c.Input = ""
		r.rt.rs.consumed = c
		r.listenerOf(cb, h)
		if _, err := r.fire(callAlias, "command "+name, cb, rest); err != nil {
			r.gnError(h)
		}
	}, trigger.Alias)
}

// HasCommand reports whether a running package of the world answers the slash command /word.
func (rs *Runtimes) HasCommand(world, word string) bool {
	rt, ok := rs.Lookup(world)
	if !ok {
		return false
	}
	for _, r := range rt.realms {
		if r.std != nil && !r.closed && !r.off && slices.Contains(r.std.cmds, "/"+strings.ToLower(word)) {
			return true
		}
	}
	return false
}

// coreRule registers a listener for everything of the kinds, corePattern for what matches; off
// and unloading remove it.
func (r *Realm) coreRule(fn func(h int, c *trigger.Context), kinds ...trigger.Kind) (any, error) {
	return r.corePattern("substr", "", fn, kinds...)
}

func (r *Realm) corePattern(style, pattern string, fn func(h int, c *trigger.Context), kinds ...trigger.Kind) (any, error) {
	reg := r.rt.rs.o.Triggers
	if reg == nil {
		return nil, errors.New("this client delivers no lines or input")
	}
	h := r.gnHandle()
	var ids []trigger.ID
	cancel := func() {
		for _, id := range ids {
			reg.Remove(id)
		}
	}
	for _, kind := range kinds {
		id, err := reg.Add(trigger.Def{Owner: trigger.Principal("js:" + r.id), Kind: kind, World: r.rt.world, Enabled: true,
			Pattern: trigger.Pattern{Lang: trigger.LangJS, Style: style, Source: pattern},
			Handler: func(c *trigger.Context) { fn(h, c) }})
		if err != nil {
			cancel()
			return nil, err
		}
		ids = append(ids, id)
	}
	r.gn.subs[h] = cancel
	return h, nil
}

// ConnectionEvent delivers "connect" or "disconnect" to a world's packages of the standard. The
// client calls it where it raises the same events for Lua. A package still loading (a client
// starts them as the world connects) gets "connect" once it has started, as a Lua one, which
// loads at once, does.
func (rs *Runtimes) ConnectionEvent(world, event string) {
	rt := rs.worlds[world]
	if rt == nil || event != "connect" && event != "disconnect" {
		return
	}
	if event == "connect" {
		for name := range rt.loading {
			rt.owed[name] = true
		}
	} else {
		clear(rt.owed)
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		// one being replaced is about to be closed: its successor is owed the event
		if r := rt.realms[id]; r != nil && !rt.loading[id] {
			r.connectionEvent(event)
		}
	}
}

// ForgetEvent delivers "forget" to a world's running packages of the standard: the player closed
// the world (its tab), so what a package kept of its session's history must go, in memory and in
// its store. A package not running is not told; it holds nothing in memory, and its stored copy is
// the package's to drop at its next start only if it knows better (it does not).
func (rs *Runtimes) ForgetEvent(world string) {
	rt := rs.worlds[world]
	if rt == nil {
		return
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		if r := rt.realms[id]; r != nil && !rt.loading[id] {
			r.connectionEvent("forget")
		}
	}
}

func (r *Realm) connectionEvent(event string) {
	if r.std == nil {
		return
	}
	for _, l := range slices.Clone(r.std.life) {
		if l.event == event {
			r.gnFire(l.h, l.cb)
		}
	}
}

// Listening reports whether a package of the standard in world listens for lines or typed input, so
// that a client which dispatches only when scripts are loaded knows to.
func (rs *Runtimes) Listening(world string) bool {
	rt := rs.worlds[world]
	if rt == nil {
		return false
	}
	for _, r := range rt.realms {
		if r.std != nil && !r.off && (len(r.gn.subs) > 0 || len(r.defs) > 0) {
			return true
		}
	}
	return false
}

// stdSend sends a command to the package's world, if it may.
func (r *Realm) stdSend(text string) error {
	if !r.may("send") && !r.may("input") {
		return r.refusal("send")
	}
	if r.rt.world == "" {
		return errors.New("no current world")
	}
	if r.rt.rs.o.Send == nil {
		return errors.New("sending is not available in this client")
	}
	return r.rt.rs.o.Send(r.rt.world, text)
}

func (r *Realm) coreSend(a args) (any, error) {
	if !r.may("send") {
		return nil, r.refusal("send")
	}
	if err := r.stdSend(a.str(0)); err != nil {
		return nil, err
	}
	return true, nil
}

// coreReadFile is api.read: {text} for UTF-8, else {bytes} (one character per byte), nothing for
// a file the package does not have.
func (r *Realm) coreReadFile(a args) (any, error) {
	b, err := wm.ReadRequiredFile(r.std.Dir, r.linked(), a.str(0), wm.MaxPackageRead)
	if err != nil {
		return nil, nil
	}
	if utf8.Valid(b) {
		return map[string]any{"text": string(b)}, nil
	}
	var s strings.Builder
	for _, c := range b {
		s.WriteRune(rune(c))
	}
	return map[string]any{"bytes": s.String()}, nil
}

func (r *Realm) coreStorage() (PackageStorage, error) {
	if r.std.Storage == nil {
		return nil, errors.New("storage is not available in this client")
	}
	return r.std.Storage, nil
}

func (r *Realm) coreGet(a args) (any, error) {
	s, err := r.coreStorage()
	if err != nil {
		return nil, err
	}
	v, err := s.Get(a.str(0))
	if err != nil || len(v) == 0 {
		return nil, err
	}
	return v, nil
}

func (r *Realm) coreSet(a args) (any, error) {
	s, err := r.coreStorage()
	if err != nil {
		return nil, err
	}
	var raw json.RawMessage
	if v := a.str(1); v != "" {
		raw = json.RawMessage(v)
	}
	return nil, s.Set(a.str(0), raw)
}

func (r *Realm) corePanel(a args) (any, error) {
	m := r.wm()
	if m == nil {
		return nil, errors.New("not_implemented: this client has no panels here")
	}
	spec, ok := a.any(0).(map[string]any)
	if !ok {
		return nil, errors.New("panel({x, y, w, h, text, align})")
	}
	owner := r.uiOwner()
	for id := range r.std.panels {
		if _, err := m.Window(owner, id); err != nil {
			delete(r.std.panels, id) // closed by the player
		}
	}
	if len(r.std.panels) >= wm.MaxPanels {
		return nil, fmt.Errorf("at most %d panels", wm.MaxPanels)
	}
	r.std.panelN++
	id := fmt.Sprintf("panel:%s:%d", r.std.ID, r.std.panelN)
	w, err := m.OpenPanel(owner, id, r.std.ID, spec)
	if err != nil {
		return nil, err
	}
	r.std.panels[id] = w.Tree
	return id, nil
}

func (r *Realm) corePanelText(a args) (any, error) {
	id := a.str(0)
	if tree, ok := r.std.panels[id]; ok && r.wm() != nil {
		if err := r.wm().SetPanelText(r.uiOwner(), tree, a.str(1)); err != nil {
			delete(r.std.panels, id)
		}
	}
	return nil, nil
}

func (r *Realm) corePanelClose(a args) (any, error) {
	id := a.str(0)
	if _, ok := r.std.panels[id]; ok && r.wm() != nil {
		delete(r.std.panels, id)
		_ = r.wm().Op(r.uiOwner(), id, "close", nil)
	}
	return nil, nil
}

// Starting reports whether a package of world ("" the client-wide ones) is still being read, or
// has not finished its start(): a package registers its hooks there, often after it awaited a
// permission the player is being asked for. A client holds a connection until this is false, so
// the connection does not overtake the hooks. On the loop.
func (rs *Runtimes) Starting(world string) bool {
	rt := rs.worlds[world]
	if rt == nil {
		return false
	}
	if len(rt.loading) > 0 {
		return true
	}
	for _, r := range rt.realms {
		if r == nil || r.std == nil || r.closed || r.off {
			continue
		}
		var v any
		err := r.call(callHandler, "starting", func() (err error) {
			v, err = r.vm.Call("__wpmu_start", "")
			return err
		})
		if err == nil && v == "1" {
			return true
		}
	}
	return false
}
