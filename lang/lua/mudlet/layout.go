// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
)

// Clipboard is the system clipboard as the client reaches it (the GUI through Wails, wpmu through
// the OS's clipboard tools or OSC 52). ClipboardText reports false when the clipboard cannot be
// read here (headless, no tool), and the text is then "".
type Clipboard interface {
	ClipboardText() (string, bool)
	SetClipboardText(s string) error
}

// clipboardNotice logs once that the system clipboard is out of reach.
func (m *Layer) clipboardNotice() {
	if m.clipNoticed {
		return
	}
	m.clipNoticed = true
	m.r.Logf(lua.LogWarn, "mudlet", "the system clipboard cannot be used here, so getClipboardText answers \"\"")
}

// Window layout (saveWindowLayout, loadWindowLayout): Mudlet saves where the user windows and
// toolbars are, docked or floating, their sizes and whether they show, in the profile, so a UI
// comes back where the player left it. We keep it per world in Options.LayoutFile
// (<data>/mudlet/<world>/window-layout.json), save it on request and when the world's Mudlet
// state stops, and apply it when a user window of a saved name is opened again.
//
// With a window manager (19-window-management.md §6.3) the file stays Mudlet's own record (the
// model's sizes in pixels, whether a window shows, the toolbars), and where each head shows a
// window goes into that head's profile in panel-layouts/<world>.json: saveWindowLayout writes
// every open user window's place as the head shows it through the player's own layout
// operations (wm.UserPlace, so the client saves it with the player's moves), loadWindowLayout
// brings the model back in line with the profiles, openUserWindow(name, false) drops the
// window's profile entry, and the file's docked windows are merged into a profile that has no
// entry for them when the layer first meets the window manager.

// winPlace is one saved window.
type winPlace struct {
	Dock   string `json:"dock"` // left, right, top, bottom, or "" floating
	X      int    `json:"x"`
	Y      int    `json:"y"`
	W      int    `json:"w"`
	H      int    `json:"h"`
	Hidden bool   `json:"hidden,omitempty"`
}

type layoutFile struct {
	Schema   int                 `json:"schema"`
	Windows  map[string]winPlace `json:"windows"`
	Toolbars map[string]bool     `json:"toolbars,omitempty"`
}

// loadLayout reads the saved layout (missing or unreadable: none).
func (m *Layer) loadLayout() {
	m.layout = nil
	if m.opts.LayoutFile == "" {
		return
	}
	b, err := os.ReadFile(m.opts.LayoutFile)
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			m.r.Logf(lua.LogWarn, "mudlet", "window layout: %v", err)
		}
		return
	}
	var lf layoutFile
	if err := json.Unmarshal(b, &lf); err != nil {
		m.r.Logf(lua.LogWarn, "mudlet", "window layout %s is unreadable: %v", m.opts.LayoutFile, err)
		return
	}
	m.layout = lf.Windows
	for k, v := range lf.Toolbars {
		m.ws.toolbars[k] = v
	}
}

// placeOf is a user window's place now: what the window manager shows (the player may have
// dragged or docked it), else the model's.
func (m *Layer) placeOf(w *mwin) winPlace {
	p := winPlace{Dock: w.dock, X: w.x, Y: w.y, W: w.w, H: w.h, Hidden: w.hidden}
	if p.Dock == "floating" {
		p.Dock = ""
	}
	if m.us.wm == nil {
		return p
	}
	win, err := m.us.wm.Window(m.uiOwner(), userWinID(w.name))
	if err != nil {
		return p
	}
	s := win.Spec
	if s.Dock != "" {
		p.Dock = s.Dock
	} else if s.At != nil {
		p.Dock = ""
		p.X, p.Y = pxOf(s.At.X, p.X), pxOf(s.At.Y, p.Y)
	}
	p.W, p.H = pxOf(s.Size.W, p.W), pxOf(s.Size.H, p.H)
	return p
}

func pxOf(s string, def int) int {
	if v, ok := strings.CutSuffix(s, "px"); ok {
		if n, err := strconv.Atoi(v); err == nil {
			return n
		}
	}
	return def
}

// saveLayout writes every user window's place (windows saved earlier and not open now are kept).
func (m *Layer) saveLayout() error {
	if m.opts.LayoutFile == "" {
		return nil
	}
	places := map[string]winPlace{}
	for k, v := range m.layout {
		places[k] = v
	}
	var names []string
	for _, w := range m.ws.wins {
		if w.kind == kUser {
			names = append(names, w.name)
		}
	}
	sort.Strings(names)
	for _, n := range names {
		places[n] = m.placeOf(m.ws.wins[n])
	}
	if len(places) == 0 && len(m.ws.toolbars) == 0 {
		return nil
	}
	m.layout = places
	b, err := json.MarshalIndent(layoutFile{Schema: 1, Windows: places, Toolbars: m.ws.toolbars}, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(m.opts.LayoutFile), 0o755); err != nil {
		return err
	}
	tmp := m.opts.LayoutFile + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, m.opts.LayoutFile)
}

// restorePlace puts a user window where the saved layout has it.
func (m *Layer) restorePlace(w *mwin) {
	p, ok := m.layout[w.name]
	if !ok {
		return
	}
	w.dock = p.Dock
	if w.dock == "" {
		w.dock = "floating"
	}
	w.x, w.y = p.X, p.Y
	if p.W > 0 {
		w.w = p.W
	}
	if p.H > 0 {
		w.h = p.H
	}
	w.hidden = p.Hidden
	m.markDirty()
}

// applyLayout is loadWindowLayout: every open user window goes to its saved place.
func (m *Layer) applyLayout() {
	for _, w := range m.ws.wins {
		if w.kind == kUser {
			m.restorePlace(w)
		}
	}
	m.applyProfiles()
}

// userNames are the user windows' names, sorted.
func (m *Layer) userNames() []string {
	var names []string
	for _, w := range m.ws.wins {
		if w.kind == kUser {
			names = append(names, w.name)
		}
	}
	sort.Strings(names)
	return names
}

// saveToProfiles is saveWindowLayout's part for the window manager: every open user window's
// place as each head shows it goes into that head's profile, by the player's own operations
// (dock and depth, or float), so the host saves it as it saves the player's moves.
func (m *Layer) saveToProfiles() {
	if m.ws.dirty {
		m.SyncUI()
	}
	w := m.us.wm
	if w == nil {
		return
	}
	for _, h := range w.Heads() {
		a, err := w.Arrange(h.ID)
		if err != nil {
			continue
		}
		shown := map[string]wm.Placement{}
		for _, pl := range a.Windows {
			shown[pl.Window] = pl
		}
		prof := w.Profile(h.ID)
		for _, n := range m.userNames() {
			id := userWinID(n)
			win, err := w.Window(m.uiOwner(), id)
			pl, ok := shown[id]
			if err != nil || !ok || (pl.Hidden && pl.Reason != "tab") {
				continue // not open, or not shown on this head: its entry stays as it is
			}
			key := w.PanelKey(win)
			switch {
			case pl.Edge != "":
				if e, _, _, fl, in := prof.Where(key); !in || fl || e != pl.Edge {
					_ = w.UserPlace(h.ID, id, "dock", pl.Edge)
				}
				depth := pl.Box.W
				if pl.Edge == "top" || pl.Edge == "bottom" {
					depth = pl.Box.H
				}
				if depth > 0 {
					_ = w.UserPlace(h.ID, id, "depth", depth)
				}
			case pl.Surface == wm.Float && h.W > 0 && h.H > 0:
				_ = w.UserPlace(h.ID, id, "float", wm.Rect{X: pl.Box.X / h.W, Y: pl.Box.Y / h.H, W: pl.Box.W / h.W, H: pl.Box.H / h.H})
			}
		}
	}
}

// applyProfiles brings the model in line with the first head's profile (loadWindowLayout): a
// window the profile docks reports that edge, a floated one reports floating.
func (m *Layer) applyProfiles() {
	w := m.us.wm
	if w == nil {
		return
	}
	heads := w.Heads()
	if len(heads) == 0 {
		return
	}
	prof := w.Profile(heads[0].ID)
	for _, n := range m.userNames() {
		mw := m.ws.wins[n]
		e, _, _, fl, ok := prof.Where(wm.PanelKeyFor(m.uiOwner(), userWinID(n)))
		switch {
		case !ok:
		case fl:
			mw.dock = "floating"
		default:
			mw.dock = e
		}
	}
	m.markDirty()
}

// dropProfileEntry is openUserWindow(name, false): the window opens where its script puts it,
// not where a profile last had it.
func (m *Layer) dropProfileEntry(name string) {
	w := m.us.wm
	if w == nil {
		return
	}
	key := wm.PanelKeyFor(m.uiOwner(), userWinID(name))
	for _, h := range w.Heads() {
		prof := w.Profile(h.ID)
		prof.Remove(key)
		delete(prof.Panels, key)
	}
}

// mergeLayoutFile merges the file's docked windows into each head's profile that has no entry
// for them (once, when the layer first meets a window manager; the file is left as it is).
func (m *Layer) mergeLayoutFile(w *wm.WM) {
	for _, h := range w.Heads() {
		prof := w.Profile(h.ID)
		for name, p := range m.layout {
			key := wm.PanelKeyFor(m.uiOwner(), userWinID(name))
			if _, _, _, _, in := prof.Where(key); in || prof.Panels[key] != nil {
				continue
			}
			switch p.Dock {
			case "left", "right", "top", "bottom":
				prof.DockTo(key, p.Dock, wm.Depth{})
			}
		}
	}
}
