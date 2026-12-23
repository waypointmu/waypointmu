// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// remotestate.go: the engine's providers of the app-state tree (statetree). One registry, read by
// the remote-control server (the `state` tool), by the inspector realms and by client-level
// scripts (wpmu.state), so a subsystem that registers a provider is inspectable in all three at
// once. Providers read the structures the windows are drawn from; none of them has rules of its
// own, and every answer is redacted by name pattern before it leaves the registry.
//
//	worlds                       every session: direct or held by a relay, its state and addresses
//	worlds/<w>/windows           the window manager's windows: owner, role, surface, dock, region, size, visibility, items
//	worlds/<w>/trees/<id>        a window's element tree (ids, roles, text, bindings)
//	worlds/<w>/slots             the shell slots' and bars' entries, and the items attached to windows
//	worlds/<w>/widgets           the Widget Manager's rows: source, label, rules, windows
//	worlds/<w>/packages          the Package Manager's rows for the world, with where each runs
//	worlds/<w>/textports         the world's text areas
//	worlds/<w>/textports/<id>/lines   paged lines (?before=<seq>&limit=n, ?after=<seq>, ?match=text)
//	worlds/<w>/settings          the world's settings (/worldset values)
//	vars/tf, vars/tf/<name>      TinyFugue global variables
//	client/engine, client/settings, client/packages, client/console, permissions

import (
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/statetree"
)

var (
	stateMu   sync.Mutex
	stateRegs = map[*Engine]*statetree.Registry{}
)

// State is the engine's app-state tree: register providers on it to make a subsystem inspectable.
func (e *Engine) State() *statetree.Registry {
	stateMu.Lock()
	r, ok := stateRegs[e]
	if !ok {
		r = statetree.New()
		stateRegs[e] = r
	}
	stateMu.Unlock()
	if !ok {
		e.registerState(r)
	}
	return r
}

// onLoop runs fn on the engine's loop and returns what it made.
func onLoop[T any](e *Engine, fn func() T) (T, error) {
	var out T
	err := e.Do(func() { out = fn() })
	return out, err
}

// worldNames are the worlds' labels ("Name" for a direct world, "Relay/Name" for a relay's). On the loop.
func (e *Engine) worldNames() []string {
	var out []string
	for _, v := range e.worlds() {
		out = append(out, v.Label)
	}
	return out
}

// worldEntry is a world's value in the state tree (worlds/<ref>): the same fields for both kinds,
// then the ones only one kind has.
func (e *Engine) worldEntry(v WorldView) map[string]any {
	m := map[string]any{"worldId": v.WorldID, "name": v.Name, "label": v.Label, "relay": v.Relay, "transport": v.Transport, "kind": v.Kind,
		"state": v.State, "connected": v.Connected, "host": v.Host, "port": v.Port, "tls": v.TLS, "game": v.Game, "saved": v.Saved,
		"gameType": v.GameType, "gameFamily": v.GameFamily, "gameKnown": v.GameKnown, "gameSource": v.GameSource, "control": v.Control,
		"key": v.Key}
	if s := v.direct; s != nil {
		in := s.info()
		m["charset"], m["unread"], m["firstSeq"], m["lastSeq"], m["endReason"] = in.Charset, in.Unread, in.FirstSeq, in.LastSeq, in.EndReason
		m["scriptsOff"], m["luaOff"], m["jsOff"] = e.scriptsDisabled(s.id()), e.luaDisabled(s.id()), e.jsDisabled(s.id())
		return m
	}
	aw := v.att
	m["worldKey"], m["gmcpResumed"] = aw.key, aw.gmcp
	m["scriptsOff"], m["localWindowManager"] = e.scriptsDisabled(aw.key), e.sc != nil && e.sc.wms[aw.key] != nil
	return m
}

func (e *Engine) registerState(r *statetree.Registry) {
	e.registerDevtoolsState(r)
	r.Register("worlds", "every world: direct, or held by a relay, keyed by its world id, with its state and addresses (name, label, transport and kind inside)", func(*statetree.Call) (any, error) {
		return onLoop(e, func() map[string]any {
			out := map[string]any{}
			for _, v := range e.worlds() {
				out[v.StateKey] = e.worldEntry(v)
			}
			return out
		})
	})
	r.Register("worlds/*", "one world by any name it goes by: world id, label (Relay/Name), name, key, tab or host:port", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			v, ok := e.world(c.Param(0))
			if !ok {
				return map[string]any{"error": "no such world " + c.Param(0)}
			}
			return e.worldEntry(v)
		})
	})
	r.Register("worlds/*/windows", "the world's windows: owner, role, surface, dock, region, size, visibility, items", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any { return e.stateWindows(e.activationKey(c.Param(0))) })
	})
	r.Register("worlds/*/trees/*", "a window's element tree: ids, roles, text and bindings", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			if e.sc == nil || e.sc.trees == nil {
				return nil
			}
			ts, ok := e.sc.trees.Tree(c.Param(1))
			if !ok {
				return map[string]any{"error": "no such tree"}
			}
			return ts
		})
	})
	r.Register("worlds/*/slots", "the entries of the shell slots and bars, and the items attached to windows", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			if e.sc == nil || e.sc.rs == nil {
				return []any{}
			}
			return e.sc.rs.Slots(e.activationKey(c.Param(0)))
		})
	})
	r.Register("worlds/*/widgets", "the Widget Manager's rows: source, label, rules, windows", func(c *statetree.Call) (any, error) {
		return e.RemoteWidgets(c.Param(0))
	})
	r.Register("worlds/*/packages", "the Package Manager's rows for the world, with where each runs", func(c *statetree.Call) (any, error) {
		return e.RemotePackageReport(c.Param(0))
	})
	r.Register("worlds/*/settings", "the world's settings (/worldset values)", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			if e.sc == nil && e.data == "" {
				return map[string]string{}
			}
			return scriptSettings{e}.book().WorldSettings(e.activationKey(c.Param(0)))
		})
	})
	r.Register("worlds/*/textports", "the world's text areas", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			v, ok := e.world(c.Param(0))
			switch {
			case !ok:
			case v.direct != nil:
				s := v.direct
				return []map[string]any{{"id": "main", "lines": s.out.visible(), "firstSeq": s.out.first(), "lastSeq": s.out.seq, "capacity": s.out.cap}}
			default: // a relay world keeps its lines in the relay link; the session's range is what is known here
				in := v.att.info
				n := 0
				if in.LastSeq >= in.FirstSeq && in.LastSeq > 0 {
					n = int(in.LastSeq - in.FirstSeq + 1)
				}
				return []map[string]any{{"id": "main", "lines": n, "firstSeq": in.FirstSeq, "lastSeq": in.LastSeq, "capacity": 0}}
			}
			return []map[string]any{}
		})
	})
	r.Register("worlds/*/textports/*/lines", "lines of a text area, newest last: ?before=<seq>, ?after=<seq>, ?limit=n (default 50, at most 300), ?match=text", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any { return e.stateLines(c.Param(0), c.Param(1), c) })
	})
	r.Register("client/console/lines", "the console's lines (the client's own output), same query as a text area", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any { return stateLinesOf(e.console, "console", c) })
	})
	r.Register("vars/tf", "TinyFugue global variables (the environment's are left out); secret-looking names are hidden", func(*statetree.Call) (any, error) {
		return onLoop(e, func() any {
			out := map[string]string{}
			if g, ok := any(e.in).(interface{ Globals() map[string]string }); ok {
				for k, v := range g.Globals() {
					if !e.in.IsEnvVar(k) {
						out[k] = v
					}
				}
				return out
			}
			for k, v := range e.tfvars { // an older gtfparser: the ones changed since start
				out[k] = v
			}
			return out
		})
	})
	r.Register("vars/tf/*", "one TinyFugue variable by name", func(c *statetree.Call) (any, error) {
		name := c.Param(0)
		if statetree.SecretName(name) {
			return statetree.Hidden, nil
		}
		return onLoop(e, func() string { return e.in.Var(name) })
	})
	r.Register("client/engine", "version, API version, front end and capabilities of this client", func(*statetree.Call) (any, error) {
		return onLoop(e, func() any {
			return map[string]any{"version": e.o.Version, "apiVersion": core.APIVersion, "front": "gui", "startedAt": e.started.UnixMilli(),
				"safeMode": e.safeMode(), "sessions": len(e.order), "attached": len(e.att.worlds)}
		})
	})
	r.Register("client/settings", "client-wide settings: developer mode, connection route", func(*statetree.Call) (any, error) {
		return onLoop(e, func() any {
			on, warn := e.DeveloperMode()
			return map[string]any{"developerMode": on, "developerWarning": warn, "connect": e.ConnectSettings()}
		})
	})
	r.Register("client/packages", "the whole package library as the Package Manager lists it", func(*statetree.Call) (any, error) {
		return e.Library(nil), nil
	})
	r.Register("permissions", "the permissions remembered for packages and extensions, by package", func(*statetree.Call) (any, error) {
		return onLoop(e, func() any {
			by := map[string][]map[string]any{}
			if e.sc == nil || e.sc.pm == nil {
				return by
			}
			for _, g := range e.sc.pm.Remembered() {
				by[g.Subject] = append(by[g.Subject], map[string]any{"capability": string(g.Cap), "world": g.World, "since": g.Since.UnixMilli(), "remembered": g.Remember})
			}
			return by
		})
	})
}

// stateWindows lists a world's windows with the items attached to them. On the loop.
func (e *Engine) stateWindows(key string) []map[string]any {
	out := []map[string]any{}
	if e.sc == nil {
		return out
	}
	m := e.sc.wms[key]
	if m == nil {
		return out
	}
	items := map[string][]any{}
	if e.sc.rs != nil {
		for _, en := range e.sc.rs.Slots(key) {
			if en.Window != "" {
				items[en.Window] = append(items[en.Window], en)
			}
		}
	}
	for _, w := range m.Windows("") {
		sp := w.Spec
		row := map[string]any{"id": sp.ID, "title": sp.Title, "owner": string(w.Owner), "ownerKind": ownerKind(string(w.Owner)),
			"role": sp.Role, "surface": string(sp.Surface), "dock": sp.Dock, "tabGroup": sp.TabGroup, "size": sp.Size, "min": sp.Min, "max": sp.Max,
			"at": sp.At, "regions": sp.Regions, "region": e.userWidgets().RegionFor(string(w.Owner)), "chrome": sp.Chrome,
			"tree": w.Tree, "screen": w.Screen, "z": w.Z, "minimised": w.Minimised, "maximised": w.Maximised, "hidden": w.Hidden,
			"hosted": w.Hosted(), "visible": !w.Hidden && !w.Minimised && !w.Hosted(), "label": sp.Label, "focus": string(sp.Focus)}
		if it := items[sp.ID]; len(it) > 0 {
			row["items"] = it
		}
		out = append(out, row)
	}
	return out
}

func ownerKind(o string) string {
	switch {
	case strings.HasPrefix(o, "ext:"):
		return "extension"
	case strings.HasPrefix(o, "pkg:"):
		return "package"
	case o == "":
		return "engine"
	}
	return "other"
}

// SetStateLines gives the client a say over the lines of a world the engine does not hold (a relay's
// world keeps its lines in the relay link): f returns the lines it has, or false.
func (e *Engine) SetStateLines(f func(world string, before uint64, limit int) ([]gui.Line, bool)) {
	stateMu.Lock()
	stateLineHooks[e] = f
	stateMu.Unlock()
}

var stateLineHooks = map[*Engine]func(world string, before uint64, limit int) ([]gui.Line, bool){}

func (e *Engine) stateLines(w, port string, c *statetree.Call) any {
	if v, ok := e.world(w); ok && v.Transport != "" { // any ref form; the line hook and the sessions are keyed by transport
		w = v.Transport
	}
	stateMu.Lock()
	hook := stateLineHooks[e]
	stateMu.Unlock()
	if hook != nil && port == "main" && e.sessions[w] == nil {
		before := uint64(max(c.Int("before", 0), 0))
		if ls, ok := hook(w, before, 20000); ok {
			r := &ring{cap: len(ls) + 1, lines: ls}
			if n := len(ls); n > 0 {
				r.seq = ls[n-1].Seq
			}
			return stateLinesOf(r, w, c)
		}
	}
	if port != "main" {
		return map[string]any{"error": "no text area " + port + " (main is the world's own)"}
	}
	s := e.sessions[w]
	if s == nil {
		return map[string]any{"error": "no direct session " + w + ": a relay's world keeps its lines in the relay link; use read_scrollback"}
	}
	return stateLinesOf(s.out, w, c)
}

// stateLinesOf pages a ring: before/after a seq, at most limit lines, optionally those containing match.
func stateLinesOf(r *ring, name string, c *statetree.Call) any {
	limit := min(max(c.Int("limit", 50), 1), 300)
	match := strings.ToLower(c.Query.Get("match"))
	var ls []gui.Line
	if after := c.Int("after", -1); after >= 0 {
		for _, l := range r.after(uint64(after)) {
			ls = append(ls, l)
		}
	} else {
		for _, l := range r.before(uint64(max(c.Int("before", 0), 0)), 20000) {
			ls = append(ls, l)
		}
	}
	rows := []map[string]any{}
	pick := func(l gui.Line) {
		if match != "" && !strings.Contains(strings.ToLower(l.Text()), match) {
			return
		}
		row := map[string]any{"seq": l.Seq, "t": l.Ts, "kind": l.Kind, "prompt": l.Prompt, "text": l.Text(), "style": styleRuns(l)}
		if !l.A11y.Empty() {
			row["a11y"] = l.A11y
		}
		rows = append(rows, row)
	}
	if c.Query.Get("after") != "" {
		for _, l := range ls {
			if len(rows) >= limit {
				break
			}
			pick(l)
		}
	} else {
		for i := len(ls) - 1; i >= 0 && len(rows) < limit; i-- {
			pick(ls[i])
		}
		for i, j := 0, len(rows)-1; i < j; i, j = i+1, j-1 {
			rows[i], rows[j] = rows[j], rows[i]
		}
	}
	next := uint64(0)
	if len(rows) > 0 {
		next = rows[len(rows)-1]["seq"].(uint64)
	}
	return map[string]any{"session": name, "firstSeq": r.first(), "lastSeq": r.seq, "lines": rows, "nextAfter": next,
		"note": "gagged, replaced and trigger provenance are not kept on a line; kind says game, echo (typed) or system (client and scripts)"}
}

// styleRuns are the spans of a line when any of them is styled (colour, attributes, link), else nil.
func styleRuns(l gui.Line) []gui.Span {
	for _, sp := range l.Spans {
		if sp.Fg != nil || sp.Bg != nil || sp.B || sp.Dim || sp.I || sp.U || sp.St || sp.Blink || sp.Rev || sp.Link != "" || sp.Img != "" || sp.Rule {
			return l.Spans
		}
	}
	return nil
}
