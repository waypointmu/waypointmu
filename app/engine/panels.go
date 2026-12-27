// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// panels.go: the player's layout of a world's window-manager panels in the WaypointMU Client
// (waypointmu docs/design/19-window-management.md): the GUI head's profile, loaded from
// panel-layouts/<world>.json (its "gui" lists; wpmu writes the "tui" ones) when the world's window
// manager is made, changed by the player's moves (dock, float, tab, hide, size) and saved at once.

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/hints"
	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// layoutsPath is a world's panel-layouts file in the shared data folder.
func (e *Engine) layoutsPath(world string) string { return wm.LayoutPath(e.data, world) }

// loadPanelProfile gives a new window manager the player's GUI layout for its world.
func (e *Engine) loadPanelProfile(world string, m *wm.WM) {
	m.SetProfile(guiHead, wm.LoadProfile(e.layoutsPath(world), wm.DefaultProfile, "gui"))
}

// savePanelProfile writes the GUI head's layout of a world.
func (e *Engine) savePanelProfile(world string, m *wm.WM) error {
	return wm.SaveProfile(e.layoutsPath(world), world, wm.DefaultProfile, "gui", m.Profile(guiHead), nil, time.Now())
}

// layoutStore keeps a world's owners' saved element layouts (wpmu.ui.el save_layout / saveLayout,
// an adjustable's autoSave; waypointmu 16 4.9) on disk:
// <data>/ui-layouts/<world>/<owner>/<name>.json, so they outlive the session.
func (e *Engine) layoutStore(world string) wm.LayoutStore {
	return fileLayouts{dir: filepath.Join(e.data, "ui-layouts", mpkg.SafeWorld(nzs(world, "console")))}
}

type fileLayouts struct{ dir string }

func (f fileLayouts) path(owner ui.Owner, name string) string {
	return filepath.Join(f.dir, mpkg.SafeWorld(nzs(string(owner), "user")), mpkg.SafeWorld(name)+".json")
}

func (f fileLayouts) LoadLayout(owner ui.Owner, name string) ([]byte, bool, error) {
	b, err := os.ReadFile(f.path(owner, name))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, false, nil
	}
	return b, err == nil, err
}

func (f fileLayouts) SaveLayout(owner ui.Owner, name string, data []byte) error {
	p := f.path(owner, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o700); err != nil {
		return err
	}
	return atomicWriteFile(p, data)
}

// PanelDrag is a mouse drag of one of a world's panels, done by the window manager's own gesture
// model (wm.BeginDrag; waypointmu 16 4.9, 19 4.2): zone is where the window grabbed it (title: move
// a float; n, s, e, w, ne, nw, se, sw: resize a float from that edge or corner; divider: a dock's
// depth) and dx, dy how far the pointer went, in cells. The drag starts at that part of the
// window's box, so the manager's rules hold (minimum size, kept on screen, the world's column floor,
// what a locked or chromeless window allows); a drag it refuses returns an error and changes
// nothing. The result is kept in the player's layout.
func (e *Engine) PanelDrag(world, window, zone string, dx, dy float64) error {
	var err error
	derr := e.Do(func() {
		world := e.attKey(world)
		m := e.scr().wms[world]
		if m == nil {
			err = fmt.Errorf("no window manager for %s", world)
			return
		}
		a, aerr := m.Arrange(guiHead)
		if aerr != nil {
			err = aerr
			return
		}
		var p *wm.Placement
		for i := range a.Windows {
			if a.Windows[i].Window == window {
				p = &a.Windows[i]
			}
		}
		if p == nil || p.Hidden {
			err = fmt.Errorf("no panel %s on screen", window)
			return
		}
		x, y, want, ok := dragPoint(*p, zone)
		if !ok {
			err = fmt.Errorf("no drag zone %q", zone)
			return
		}
		d, berr := m.BeginDrag(guiHead, x, y)
		if berr != nil {
			err = berr
			return
		}
		if d.Hit.Window != window || d.Action != want {
			d.Cancel()
			err = fmt.Errorf("%s does not %s there", window, want)
			return
		}
		if _, err = d.Move(x+dx, y+dy); err != nil {
			d.Cancel()
			return
		}
		if err = d.End(); err != nil {
			return
		}
		err = e.savePanelProfile(world, m)
		e.postLayout(world)
	})
	if derr != nil {
		return derr
	}
	return err
}

// dragPoint is a point in zone of a placement's box (cells) and the drag it should start.
func dragPoint(p wm.Placement, zone string) (x, y float64, action string, ok bool) {
	b := p.Box
	mx, my := b.X+b.W/2, b.Y+b.H/2
	left, right, top, bottom := b.X+0.5, b.X+b.W-0.5, b.Y+0.5, b.Y+b.H-0.5
	switch zone {
	case "title":
		return mx, top, "move", true
	case "divider":
		switch p.Edge {
		case "right":
			return left, my, "depth", true
		case "left":
			return right, my, "depth", true
		case "bottom":
			return mx, top, "depth", true
		case "top":
			return mx, bottom, "depth", true
		}
		return 0, 0, "", false
	case "n":
		return mx, top, "resize", true
	case "s":
		return mx, bottom, "resize", true
	case "w":
		return left, my, "resize", true
	case "e":
		return right, my, "resize", true
	case "nw":
		return left, top, "resize", true
	case "ne":
		return right, top, "resize", true
	case "sw":
		return left, bottom, "resize", true
	case "se":
		return right, bottom, "resize", true
	}
	return 0, 0, "", false
}

// PanelPlace applies one of the player's layout moves to a window of a world: dock (arg left,
// right, top or bottom), float (arg "x,y,w,h" as fractions of the window, or "" for the centre),
// tab (arg the other window), untab, hide, show, reset, depth (arg cells), cycle (arg on or off).
// It pins the window and saves the layout.
func (e *Engine) PanelPlace(world, window, op, arg string) error {
	var err error
	derr := e.Do(func() {
		world := e.attKey(world) // an attached tab's own panels (attached.go)
		m := e.scr().wms[world]
		if m == nil {
			err = fmt.Errorf("no window manager for %s", world)
			return
		}
		var a any = arg
		switch op {
		case "depth":
			n, perr := strconv.ParseFloat(arg, 64)
			if perr != nil {
				err = fmt.Errorf("depth %q", arg)
				return
			}
			a = n
		case "cycle":
			a = arg == "on" || arg == "true"
		case "float":
			a = nil
			if r, ok := parseFrac(arg); ok {
				a = r
			}
		}
		if err = m.UserPlace(guiHead, window, op, a); err != nil {
			return
		}
		err = e.savePanelProfile(world, m)
		e.postLayout(world)
	})
	if derr != nil {
		return derr
	}
	return err
}

// parseFrac reads "x,y,w,h" (fractions of the window) into a float's box; the box is kept inside
// the window and at least 5% each way.
func parseFrac(s string) (wm.Rect, bool) {
	f := strings.Split(s, ",")
	if len(f) != 4 {
		return wm.Rect{}, false
	}
	var v [4]float64
	for i, x := range f {
		n, err := strconv.ParseFloat(strings.TrimSpace(x), 64)
		if err != nil {
			return wm.Rect{}, false
		}
		v[i] = n
	}
	w, h := min(max(v[2], 0.05), 1), min(max(v[3], 0.05), 1)
	x, y := min(max(v[0], 0), 1-w), min(max(v[1], 0), 1-h)
	return wm.Rect{X: x, Y: y, W: w, H: h}, true
}

// placePolicy is a world's ui_place for a game owner (waypointmu docs/design/19 §5.3): allow for
// a package the player chose "Always for this package" for, else the saved world's own setting,
// else the global one, else allow.
func (e *Engine) placePolicy(world, owner string) wm.Policy {
	v := e.mud.uiPlace
	if m, ok := e.mud.worldModes[world]; ok {
		if slices.Contains(m.UIPlaceAllow, owner) {
			return wm.PolicyAllow
		}
		if strings.TrimSpace(m.UIPlace) != "" {
			v = m.UIPlace
		}
	}
	return wm.ParsePolicy(strings.ToLower(strings.TrimSpace(v)))
}

// PanelView is one of a world's panels as the window lists it besides its layout: its state
// (shown, hidden, pending, minimised) and its attention flag, which the layout does not carry.
type PanelView struct {
	Window string `json:"window"`
	Key    string `json:"key"`
	Owner  string `json:"owner"`
	Title  string `json:"title"`
	// ShowPackage: the title carries the package's name (namedPanels).
	ShowPackage   bool   `json:"showPackage"`
	State         string `json:"state"`
	HiddenByUser  bool   `json:"hiddenByUser,omitempty"`
	Pinned        bool   `json:"pinned,omitempty"`
	Attention     string `json:"attention,omitempty"` // activity | request | urgent
	AttentionText string `json:"attentionText,omitempty"`
	Count         int    `json:"count,omitempty"`
	Since         int64  `json:"since,omitempty"` // when it was flagged, Unix ms (^X a goes to the oldest)
	// Icon is the picture beside the title (wm.WindowSpec.Icon).
	Icon string `json:"icon,omitempty"`
	// Chrome is what the window draws around it (wm.WindowSpec.Chrome: "" title and edges,
	// "border" edges only, "title" the title only, "none" nothing; an adjustable's lock style).
	Chrome string `json:"chrome,omitempty"`
	// Fixed: not movable (WindowSpec.Movable false, a locked adjustable); NoResize: not resizable.
	Fixed    bool `json:"fixed,omitempty"`
	NoResize bool `json:"noResize,omitempty"`
	// FloatOnly: it floats and is never docked (WindowSpec.Dockable false).
	FloatOnly bool `json:"floatOnly,omitempty"`
	// Width and Height are the size asked for where it is in pixels (WindowSpec.Size "600px"), else 0.
	Width  int `json:"width,omitempty"`
	Height int `json:"height,omitempty"`
}

const maxPanelIcon = 32 << 10

// pixels is a WindowSpec length written in pixels, else 0 (cells and shares are the arrangement's).
func pixels(s string) int {
	v, ok := strings.CutSuffix(s, "px")
	n, err := strconv.Atoi(v)
	if !ok || err != nil || n < 0 {
		return 0
	}
	return n
}

// PanelsMsg is the window's "model.panels" event: a world's panels after each layout.
type PanelsMsg struct {
	Session string      `json:"session"`
	Panels  []PanelView `json:"panels"`
}

// panelsView lists a world's panels for the GUI head (the console left out).
func panelsView(world string, m *wm.WM) PanelsMsg {
	out := PanelsMsg{Session: world, Panels: []PanelView{}}
	for _, p := range m.Panels("engine", guiHead) {
		if p.ID == wm.ConsoleID {
			continue
		}
		v := PanelView{Window: p.ID, Key: p.Key, Owner: p.Owner, Title: p.Title, State: string(p.State),
			HiddenByUser: p.HiddenByUser, Pinned: p.Pinned, Attention: p.Attention}
		if s, ok := m.Attention().Get(p.Key); ok {
			v.AttentionText, v.Count, v.Since = s.Text, s.Count, s.Since.UnixMilli()
		}
		if win, err := m.Window("engine", p.ID); err == nil {
			sp := win.Spec
			v.Chrome = sp.Chrome
			// only a picture carried in the value itself, and a small one: a package's icon never fetches
			if strings.HasPrefix(sp.Icon, "data:image/") && len(sp.Icon) <= maxPanelIcon {
				v.Icon = sp.Icon
			}
			v.Fixed = sp.Movable != nil && !*sp.Movable
			v.NoResize = sp.Resizable != nil && !*sp.Resizable
			v.FloatOnly = sp.Dockable != nil && !*sp.Dockable
			v.Width, v.Height = pixels(sp.Size.W), pixels(sp.Size.H)
		}
		out.Panels = append(out.Panels, v)
	}
	return out
}

// namedPanels says which panels carry their package's name.
func (e *Engine) namedPanels(msg PanelsMsg) PanelsMsg {
	for i := range msg.Panels {
		msg.Panels[i].ShowPackage = e.ShowPackageName(msg.Panels[i].Owner)
	}
	return msg
}

// ShowPackageName reports whether the title of a panel owned by owner carries its package's name:
// by default only for packages nothing vouches for (not official, not signed by WaypointMU or by
// the game that sent them); config PanelPackageName says otherwise. Call it on the engine's loop.
func (e *Engine) ShowPackageName(owner string) bool {
	id, ok := strings.CutPrefix(owner, "pkg:")
	if !ok || strings.HasPrefix(id, "loadjs:") || strings.HasPrefix(id, "user~lua:") {
		return false // the player's own and the client's
	}
	switch e.mud.packageNames {
	case "always":
		return true
	case "never":
		return false
	}
	return !e.packageVerified(id)
}

func (e *Engine) packageVerified(id string) bool {
	m := e.pkgManager()
	if m == nil {
		return false
	}
	ent, found := m.Library().Entry(id)
	if found && ent.Trust == mpkg.TrustOfficial {
		return true
	}
	if _, signed, _, ok := m.DeclaredPermissions(id); ok && signed {
		return true
	}
	if !found || ent.Trust != mpkg.TrustGame {
		return false
	}
	v := ent.Newest()
	return v != nil && v.Signer != ""
}

// AcceptPanels shows every pending panel of an owner in a world (the pending notice's "Always for
// this package"; the window saves the owner in the world's uiPlaceAllow).
func (e *Engine) AcceptPanels(world, owner string) error {
	var err error
	derr := e.Do(func() {
		world := e.attKey(world) // an attached tab's own panels (attached.go)
		m := e.scr().wms[world]
		if m == nil {
			err = fmt.Errorf("no window manager for %s", world)
			return
		}
		for _, p := range m.Panels("engine", guiHead) {
			if p.Owner == owner && p.State == wm.StatePending {
				if err = m.UserPlace(guiHead, p.ID, "show", nil); err != nil {
					return
				}
			}
		}
		err = e.savePanelProfile(world, m)
		e.postLayout(world)
	})
	if derr != nil {
		return derr
	}
	return err
}

// HintSettings are the hint strip's switches, kept in state.json's "gui" section (hints.mode,
// hints.categories) like wpmu's in "tui" (waypointmu docs/design/19 §8.5).
type HintSettings struct {
	Mode       string          `json:"mode"`
	Categories map[string]bool `json:"categories"` // false: the category is off
}

// HintSettings reads them (auto and every category on when nothing is saved).
func (e *Engine) HintSettings() HintSettings {
	hs := HintSettings{Mode: hints.ModeAuto, Categories: map[string]bool{}}
	if e.data == "" {
		return hs
	}
	led := ledger.Open(e.data)
	if v := led.String(ledger.GUI, "hints", "mode"); v == hints.ModeOn || v == hints.ModeOff || v == hints.ModeAuto {
		hs.Mode = v
	}
	if sec, ok := led.Get(ledger.GUI, "hints", "categories"); ok {
		if m, ok := sec.(map[string]any); ok {
			for k, v := range m {
				if b, ok := v.(bool); ok {
					hs.Categories[k] = b
				}
			}
		}
	}
	return hs
}

// SetHintSettings writes them, keeping the other hint state (dismissed one-time hints) as it is.
func (e *Engine) SetHintSettings(hs HintSettings) error {
	switch hs.Mode {
	case hints.ModeAuto, hints.ModeOn, hints.ModeOff:
	default:
		return fmt.Errorf("hints mode %q: auto, on or off", hs.Mode)
	}
	if e.data == "" {
		return nil // no data folder: nothing kept
	}
	led := ledger.Open(e.data)
	if err := led.Set(ledger.GUI, []string{"hints", "mode"}, hs.Mode); err != nil {
		return err
	}
	cats := map[string]any{}
	for k, v := range hs.Categories {
		cats[k] = v
	}
	return led.Set(ledger.GUI, []string{"hints", "categories"}, cats)
}

// maxWidgetLayout bounds what the window may keep as its widget arrangement.
const maxWidgetLayout = 256 << 10

// WidgetLayout is the player's arrangement of a world's widget container (snap regions, tabs,
// floats, closed widgets), "" when they never arranged it. It is part of the world's GUI profile,
// so wpmu.ui.arrangement reads and replaces it with the panels'.
func (e *Engine) WidgetLayout(world string) (string, error) {
	var out string
	err := e.Do(func() {
		e.widgetWindow = true
		world := e.attKey(world)
		e.checkPackageLayout(world) // its package may be gone: the player's own comes back first
		out = e.widgetsOf(world)
	})
	return out, err
}

// SetWidgetLayout keeps the arrangement. Only the window calls it, for the player's own moves: no
// game or package reaches it.
func (e *Engine) SetWidgetLayout(world, data string) error {
	if len(data) > maxWidgetLayout {
		return fmt.Errorf("widget layout is larger than %d bytes", maxWidgetLayout)
	}
	if data != "" && !json.Valid([]byte(data)) {
		return errors.New("widget layout is not JSON")
	}
	var err error
	derr := e.Do(func() {
		world := e.attKey(world)
		var raw json.RawMessage
		if data != "" {
			raw = json.RawMessage(data)
		}
		if e.sc != nil && e.sc.wms[world] != nil {
			m := e.sc.wms[world]
			m.Profile(guiHead).Widgets = raw
			if err = e.savePanelProfile(world, m); err == nil {
				e.arrangedByPlayer(world)
			}
			return
		}
		if e.data == "" {
			return
		}
		path := e.layoutsPath(world)
		p := wm.LoadProfile(path, wm.DefaultProfile, "gui")
		p.Widgets = raw
		if err = wm.SaveProfile(path, world, wm.DefaultProfile, "gui", p, nil, time.Now()); err == nil {
			e.arrangedByPlayer(world)
		}
	})
	if derr != nil {
		return derr
	}
	return err
}

// arrangementChanged tells the packages that world's arrangement is another now. On the loop.
func (e *Engine) arrangementChanged(world string) {
	if e.sc != nil && e.sc.rs != nil {
		e.sc.rs.ArrangementChanged(world)
	}
}

// arrangedByPlayer is arrangementChanged for a move the window made itself, which it is not told of.
func (e *Engine) arrangedByPlayer(world string) {
	e.playerArranging = true
	defer func() { e.playerArranging = false }()
	e.arrangementChanged(world)
}
