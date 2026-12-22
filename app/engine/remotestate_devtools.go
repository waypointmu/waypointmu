// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// remotestate_devtools.go: what the Developer Tools panels show, as paths of the app-state tree.
// The providers read the devtools Hub the panels read (one source), so the panel, the remote
// `state` tool and wpmu.state in the inspector realms agree. Streams carry seq numbers: read with
// ?since=<seq> (or ?after=<seq>) and keep the nextSince of the answer to continue.
//
//	devtools/console       logs: ?since=<seq>&limit=&level=error|warn&world=&package=&source=
//	devtools/network       frames, relay worlds' included (via): ?world=&since=<seq>&limit=&dir=in|out&kind=&match=
//	devtools/events        the engine event stream: ?since=<seq>&world=&name=&limit=
//	devtools/sessions      each session's negotiated options and byte counts
//	devtools/performance   process and engine counters, per-session traffic, package breaches
//	devtools/storage       the data folder's files and sizes (never contents)
//	devtools/sources       the script files each world has loaded

import (
	"os"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/diaglog"
	"github.com/waypointmu/waypointmu/pkg/itemtree"
	"github.com/waypointmu/waypointmu/statetree"
)

// clean removes the passwords this engine knows and whatever looks like a login from text.
func (e *Engine) clean(s string) string {
	for _, sess := range e.order {
		if p := sess.world.Password; len(p) >= 4 {
			s = strings.ReplaceAll(s, p, diaglog.Hidden)
		}
	}
	s, _ = diaglog.RedactText(s)
	return s
}

func (e *Engine) registerDevtoolsState(r *statetree.Registry) {
	r.Register("worlds/*/scripts/tf", "the TinyFugue macros in force for the world (triggers, hooks, keys, aliases) with how often each ran and their shots left", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			w := e.activationKey(c.Param(0))
			rows := []map[string]any{}
			for _, m := range e.in.Macros() {
				if m.World != "" && !strings.EqualFold(m.World, w) && !strings.EqualFold(m.World, c.Param(0)) {
					continue
				}
				if m.Invisible && m.Trigger == "" && m.Hook == "" && m.Bind == "" {
					continue
				}
				rows = append(rows, map[string]any{"id": m.ID, "name": m.Name, "trigger": m.Trigger, "hook": m.Hook, "bind": m.Bind, "world": m.World,
					"priority": m.Priority, "shotsLeft": m.Shots, "chance": m.Prob, "gag": m.Gag, "quiet": m.Quiet, "body": clipStr(m.Body, 200), "ran": m.Used})
			}
			return rows
		})
	})
	r.Register("worlds/*/scripts/items", "the Lua and Mudlet items of the world: triggers, aliases, timers, scripts, keys and buttons, with owner and switch", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			rows := []map[string]any{}
			t := e.items[e.activationKey(c.Param(0))]
			if t == nil {
				return rows
			}
			for _, kind := range []string{"trigger", "alias", "timer", "script", "key", "action"} {
				t.Walk(kind, func(it *itemtree.Item) {
					if len(rows) >= 2000 {
						return
					}
					row := map[string]any{"kind": it.Kind, "id": it.ID, "name": it.Name, "owner": it.Owner, "active": it.Active, "folder": it.Folder, "temp": it.Temp}
					if len(it.Patterns) > 0 {
						var ps []string
						for _, p := range it.Patterns {
							ps = append(ps, p.Text)
						}
						row["patterns"] = ps
					}
					if it.Regex != "" {
						row["regex"] = it.Regex
					}
					if it.Interval > 0 {
						row["intervalMs"] = it.Interval.Milliseconds()
					}
					if len(it.Handlers) > 0 {
						row["handlers"] = it.Handlers
					}
					if it.Script != "" {
						row["script"] = clipStr(it.Script, 200)
					}
					rows = append(rows, row)
				})
			}
			return rows
		})
	})
	r.Register("worlds/*/scripts/limits", "the script limits in force for the world, and the packages switched off for breaching them", func(c *statetree.Call) (any, error) {
		return onLoop(e, func() any {
			w := e.activationKey(c.Param(0))
			breached := []string{}
			for _, rec := range e.pkgManager().List(w) {
				if rec.Breached {
					breached = append(breached, rec.Name)
				}
			}
			return map[string]any{"limits": e.limits(c.Param(0)), "breached": breached, "scriptsOff": e.scriptsDisabled(w), "luaOff": e.luaOff(w), "jsOff": e.jsOff(w)}
		})
	})
	r.Register("devtools/console", "script and package logs: ?since=<seq>&limit=&level=&world=&package=&source=", func(c *statetree.Call) (any, error) {
		if e.dt == nil {
			return []any{}, nil
		}
		since, limit := uint64(max(c.Int("since", 0), 0)), min(max(c.Int("limit", 100), 1), 500)
		lvl, pkg, src := c.Query.Get("level"), strings.ToLower(c.Query.Get("package")), strings.ToLower(c.Query.Get("source"))
		rows := []map[string]any{}
		var next uint64
		for _, l := range e.dt.Snapshot(c.Query.Get("world")).Logs {
			if l.Seq <= since {
				continue
			}
			if lvl == devtools.LevelError && l.Level != devtools.LevelError || lvl == devtools.LevelWarn && l.Level != devtools.LevelError && l.Level != devtools.LevelWarn ||
				src != "" && !strings.EqualFold(l.Source, src) || pkg != "" && !strings.Contains(strings.ToLower(l.Owner), pkg) {
				continue
			}
			row := map[string]any{"seq": l.Seq, "t": l.T, "world": l.Session, "level": l.Level, "source": l.Source, "owner": l.Owner, "text": e.clean(l.Text)}
			if len(l.Stack) > 0 {
				row["stack"] = l.Stack
			}
			rows = append(rows, row)
			next = l.Seq
		}
		if len(rows) > limit {
			rows = rows[len(rows)-limit:]
		}
		return map[string]any{"entries": rows, "nextSince": next}, nil
	})
	r.Register("devtools/network", "network frames (relay worlds' too, with via): ?world=&since=<seq>&limit=&dir=&kind=&match=", func(c *statetree.Call) (any, error) {
		if e.dt == nil {
			return []any{}, nil
		}
		since, limit := uint64(max(c.Int("since", 0), 0)), min(max(c.Int("limit", 100), 1), 500)
		dir, kind, match := c.Query.Get("dir"), strings.ToLower(c.Query.Get("kind")), strings.ToLower(c.Query.Get("match"))
		rows := []map[string]any{}
		var next uint64
		for _, f := range e.dt.Frames(c.Query.Get("world")) {
			if f.Seq <= since || dir != "" && f.Dir != dir || kind != "" && f.Kind != kind && f.Proto != kind && strings.ToLower(f.OptName) != kind {
				continue
			}
			sum := devtools.Summary(f)
			if strings.Contains(strings.ToLower(f.Name), ".login") {
				sum = "SB " + f.OptName + " " + f.Name + " " + diaglog.Hidden
				f.Value = nil
			}
			if match != "" && !strings.Contains(strings.ToLower(sum), match) {
				continue
			}
			row := map[string]any{"seq": f.Seq, "t": f.T, "world": f.Session, "dir": f.Dir, "kind": f.Kind, "summary": e.clean(sum)}
			if f.Via != "" {
				row["via"] = f.Via
			}
			if f.Proto != "" {
				row["proto"] = f.Proto
			}
			if f.Name != "" {
				row["name"] = f.Name
			}
			if f.Value != nil {
				row["value"] = f.Value
			}
			rows = append(rows, row)
			next = f.Seq
			if len(rows) >= limit {
				break
			}
		}
		return map[string]any{"frames": rows, "nextSince": next}, nil
	})
	r.Register("devtools/events", "the engine event stream: ?since=<seq>&world=&name=&limit=", func(c *statetree.Call) (any, error) {
		if e.dt == nil {
			return []any{}, nil
		}
		since, limit := uint64(max(c.Int("since", 0), 0)), min(max(c.Int("limit", 100), 1), 500)
		name := strings.ToLower(c.Query.Get("name"))
		rows := []map[string]any{}
		var next uint64
		for _, ev := range e.dt.Snapshot(c.Query.Get("world")).Events {
			if ev.Seq <= since || name != "" && !strings.Contains(strings.ToLower(ev.Name), name) {
				continue
			}
			rows = append(rows, map[string]any{"seq": ev.Seq, "t": ev.T, "world": ev.Session, "name": ev.Name, "source": ev.Source, "args": ev.Args})
			next = ev.Seq
			if len(rows) >= limit {
				break
			}
		}
		return map[string]any{"events": rows, "nextSince": next}, nil
	})
	r.Register("devtools/sessions", "each session's negotiated telnet options and byte counts", func(*statetree.Call) (any, error) {
		if e.dt == nil {
			return []any{}, nil
		}
		return e.dt.Snapshot("").Sessions, nil
	})
	r.Register("devtools/performance", "process and engine counters, per-session traffic, packages switched off for limits", func(*statetree.Call) (any, error) {
		var ms runtime.MemStats
		runtime.ReadMemStats(&ms)
		out := map[string]any{"goroutines": runtime.NumGoroutine(), "heapAllocBytes": ms.HeapAlloc, "heapSysBytes": ms.HeapSys, "gcCycles": ms.NumGC,
			"gcPauseTotalMs": float64(ms.PauseTotalNs) / 1e6, "uptimeSeconds": int64(time.Since(e.started).Seconds()), "cpus": runtime.NumCPU()}
		if e.dt != nil {
			snap := e.dt.Snapshot("")
			out["sessions"] = snap.Sessions
			out["networkFramesDropped"] = snap.Dropped
			out["recording"] = snap.Recording
		}
		breached := []string{}
		_ = e.Do(func() {
			for _, s := range e.order {
				for _, rec := range e.pkgManager().List(s.id()) {
					if rec.Breached {
						breached = append(breached, s.id()+": "+rec.Name)
					}
				}
			}
		})
		out["packagesSwitchedOffForLimits"] = breached
		return out, nil
	})
	r.Register("devtools/storage", "files and sizes in the data folder (no contents): ?path=<sub folder>", func(c *statetree.Call) (any, error) {
		if e.data == "" {
			return []any{}, nil
		}
		sub := filepath.Clean(strings.TrimPrefix(c.Query.Get("path"), "/"))
		if sub == "." || strings.HasPrefix(sub, "..") {
			sub = ""
		}
		dir := filepath.Join(e.data, sub)
		ents, err := os.ReadDir(dir)
		if err != nil {
			return nil, err
		}
		rows := []map[string]any{}
		for _, en := range ents {
			info, err := en.Info()
			if err != nil {
				continue
			}
			rows = append(rows, map[string]any{"name": en.Name(), "dir": en.IsDir(), "bytes": info.Size(), "modified": info.ModTime().UnixMilli()})
		}
		sort.Slice(rows, func(i, j int) bool { return rows[i]["name"].(string) < rows[j]["name"].(string) })
		return map[string]any{"folder": sub, "entries": rows}, nil
	})
	r.Register("devtools/sources", "the script files each world has loaded (JavaScript and the player's widget scripts)", func(*statetree.Call) (any, error) {
		return onLoop(e, func() any {
			out := map[string][]string{}
			if e.sc != nil {
				for w, files := range e.sc.files {
					for f := range files {
						out[w] = append(out[w], f)
					}
					sort.Strings(out[w])
				}
			}
			return out
		})
	})
}

func clipStr(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return strings.ToValidUTF8(s[:n], "") + "…"
}
