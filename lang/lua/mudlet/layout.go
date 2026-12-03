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
}
