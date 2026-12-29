// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"strings"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/ui"
)

// Names in the window. The window shows the local engine's sessions and the sessions of every
// engine it is attached to side by side, so a remote engine's session and tree ids are prefixed
// with the squatter they come from: "@<squatter id>/<the engine's id>". Local ids never start
// with "@" (they are TinyFugue world names, which cannot).

// IsRemote reports whether a session (or tree) id the window uses belongs to an attached engine.
func IsRemote(id string) bool { return strings.HasPrefix(id, "@") && strings.Contains(id, "/") }

// Join is the window's id for an attached engine's id.
func Join(squatter, id string) string { return "@" + squatter + "/" + id }

// Split returns the squatter and the engine's own id of a window id (ok false for a local id).
func Split(id string) (squatter, rid string, ok bool) {
	if !strings.HasPrefix(id, "@") {
		return "", "", false
	}
	q, r, ok := strings.Cut(id[1:], "/")
	if !ok || q == "" {
		return "", "", false
	}
	return q, r, true
}

// prefixer rewrites what one attached engine sends into the window's names.
type prefixer string

func (p prefixer) id(s string) string {
	if s == "" {
		return ""
	}
	return Join(string(p), s)
}

func (p prefixer) unid(s string) string {
	if q, r, ok := Split(s); ok && q == string(p) {
		return r
	}
	return s
}

func (p prefixer) snapshot(s ui.Snapshot) ui.Snapshot {
	out := ui.Snapshot{Trees: make([]ui.TreeSnapshot, 0, len(s.Trees))}
	for _, t := range s.Trees {
		t.ID, t.Session = p.id(t.ID), p.id(t.Session)
		out.Trees = append(out.Trees, t)
	}
	return out
}

func (p prefixer) update(u ui.Update) ui.Update {
	u.Tree = p.id(u.Tree)
	ps := make([]ui.Patch, len(u.Patches))
	for i, x := range u.Patches {
		x.Tree, x.Session = p.id(x.Tree), p.id(x.Session)
		ps[i] = x
	}
	u.Patches = ps
	return u
}

func (p prefixer) layout(l gui.Layout) gui.Layout {
	l.Session = p.id(l.Session)
	l.FrameTree = p.id(l.FrameTree)
	trees := make(map[string]string, len(l.Trees))
	for w, t := range l.Trees {
		trees[w] = p.id(t)
	}
	l.Trees = trees
	return l
}

// eventData renames the session an event's data names, when it is a JSON object with one.
func (p prefixer) eventData(d any) any {
	m, ok := d.(map[string]any)
	if !ok {
		return d
	}
	if s, ok := m["session"].(string); ok && s != "" {
		c := make(map[string]any, len(m))
		for k, v := range m {
			c[k] = v
		}
		c["session"] = p.id(s)
		return c
	}
	return d
}

// SourcedTree is a tree as the window receives it from an attached engine: Source is the
// squatter, so the window replaces only that engine's trees when its snapshot arrives.
type SourcedTree struct {
	ui.TreeSnapshot
	Source string `json:"source,omitempty"`
}

// SourcedSnapshot is the model.snapshot event of an attached engine.
type SourcedSnapshot struct {
	Trees  []SourcedTree `json:"trees"`
	Source string        `json:"source"`
}

func sourced(source string, s ui.Snapshot) SourcedSnapshot {
	out := SourcedSnapshot{Trees: make([]SourcedTree, 0, len(s.Trees)), Source: source}
	for _, t := range s.Trees {
		out.Trees = append(out.Trees, SourcedTree{TreeSnapshot: t, Source: source})
	}
	return out
}
