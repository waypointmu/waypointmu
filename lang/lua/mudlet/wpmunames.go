// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// Mudlet's window registry naming into wpmu.ui (docs/design/16-standard-library.md 2.3, 4.4): the
// layer keeps its windows' state here, but their names are claimed in the world's one element
// namespace, so a createLabel and a cairn.ui element can never share a name (either way round is
// refused), and wpmu.ui's queries see Mudlet's windows with their kind, owner, parent, props and
// geometry. The layer answers for them as a wm.Provider.

// providerID is the layer's provider id in the world's element registry.
const providerID = "mudlet"

// elementKinds are Mudlet's window kinds as the window model's.
var elementKinds = map[string]string{kLabel: "label", kMini: "console", kUser: "window", kBuffer: "console",
	kCmdLine: "input", kScroll: "scroll", kTextEdit: "editor"}

// elements is the world's element registry when the layer has a window manager (nil otherwise:
// headless, the spec harness). The first time it meets a window manager it registers as the
// provider of its windows and claims the names it already has.
func (m *Layer) elements() *wm.Elements {
	if m.opts.UI == nil || !m.ok() {
		return nil
	}
	w := m.opts.UI()
	if w == nil {
		return nil
	}
	els := w.Elements()
	if m.claimedOn != w {
		m.claimedOn = w
		els.SetProvider(providerID, m)
		// parents before children
		var pending []*mwin
		for _, n := range sortedWinNames(m.ws.wins) {
			pending = append(pending, m.ws.wins[n])
		}
		for len(pending) > 0 {
			var later []*mwin
			for _, win := range pending {
				if win.parent != "" && els.Provided(win.parent) != providerID {
					later = append(later, win)
					continue
				}
				m.claimName(els, win)
			}
			if len(later) == len(pending) { // parents missing: claim them as roots
				for _, win := range later {
					m.claimName(els, win)
				}
				break
			}
			pending = later
		}
	}
	return els
}

// uiOwnerOf is a script owner as the window model names owners.
func uiOwnerOf(owner string) ui.Owner {
	if strings.HasPrefix(owner, "pkg:") || strings.HasPrefix(owner, "ext:") {
		return ui.Owner(owner)
	}
	return wm.UserScripts
}

func (m *Layer) claimName(els *wm.Elements, w *mwin) {
	_ = els.Claim(providerID, w.name, elementKinds[w.kind], w.parent, uiOwnerOf(w.owner))
}

// nativeRefusal is Mudlet's "already exists" refusal when the window model holds the name (a
// cairn.ui or wpmu.ui element); "" when the name is free.
func (m *Layer) nativeRefusal(name string) string {
	els := m.elements()
	if els == nil {
		return ""
	}
	kind, ok := els.Exists(name)
	if !ok || els.Provided(name) == providerID {
		return ""
	}
	return "a WaypointMU " + kind + " with the name '" + name + "' already exists"
}

// claimed records a new window's name (newWin); released forgets it (deleteWin).
func (m *Layer) claimed(w *mwin) {
	if els := m.elements(); els != nil {
		m.claimName(els, w)
	}
}

func (m *Layer) released(name string) {
	if m.claimedOn == nil {
		return
	}
	if els := m.elements(); els != nil {
		els.Release(providerID, name)
	}
}

// releaseAll forgets every name (the layer closes or reloads).
func (m *Layer) releaseAll() {
	if m.claimedOn != nil {
		els := m.claimedOn.Elements()
		els.ReleaseAll(providerID)
		els.SetProvider(providerID, nil)
		m.claimedOn = nil
	}
}

// ProvidedProps is a Mudlet window's state in the window model's prop names (wm.Provider).
func (m *Layer) ProvidedProps(name string) map[string]ui.Value {
	w := m.ws.wins[name]
	if w == nil {
		return nil
	}
	pxs := func(v int) string { return strconv.Itoa(v) + "px" }
	p := map[string]ui.Value{"x": pxs(w.x), "y": pxs(w.y), "width": pxs(w.w), "height": pxs(w.h), "hidden": w.hidden}
	switch w.kind {
	case kLabel:
		if t := w.rich.Text(); t != "" {
			p["text"] = t
		}
		if w.tip != "" {
			p["tip"] = w.tip
		}
		if w.accName != "" {
			p["label"] = w.accName
		}
		if w.accRole != "" {
			p["role"] = w.accRole
		}
		if w.live != "" {
			p["live"] = w.live
		}
		p["clickthrough"] = w.clickthrough
	case kUser:
		p["title"] = w.title
		switch w.dock {
		case "left", "right", "top", "bottom":
			p["surface"], p["dock"] = "dock", w.dock
		default:
			p["surface"] = "float"
		}
	case kCmdLine, kTextEdit:
		p["value"] = w.text
		if w.placeholder != "" {
			p["placeholder"] = w.placeholder
		}
	}
	return p
}

// ProvidedNode is the WM window and node a Mudlet window is drawn as (wm.Provider).
func (m *Layer) ProvidedNode(name string) (string, ui.NodeID) {
	w := m.ws.wins[name]
	if w == nil || w.kind == kBuffer {
		return "", ""
	}
	if w.kind == kUser {
		return userWinID(name), ""
	}
	top := w
	for top.parent != "" && m.ws.wins[top.parent] != nil {
		top = m.ws.wins[top.parent]
	}
	if top.kind == kUser {
		return userWinID(top.name), nodeID(name)
	}
	return mainWinID, nodeID(name)
}

func sortedWinNames(m map[string]*mwin) []string {
	out := make([]string, 0, len(m))
	for n := range m {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}
