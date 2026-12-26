// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// pkglayout.go: a package's starting widget layout for a world (wpmu.ui.arrangement.set with
// {default: true}). It is only a default: a player who has arranged the widgets keeps their
// arrangement, the one before it comes back when the package is removed or disabled, and the
// player can take the package's layout later from the Layout menu. What a package sent is checked
// and rebuilt here: the game text stays, with room, and the input bar is never floated over it.

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ui/wm"
)

// layoutTree is the window channel of the Layout menu (engine.activate), as theme.go's is.
const layoutTree = "wpmu-layout"

// minTextShare is the least part of the window's width and height a package's layout leaves the text.
const minTextShare = 0.3

type packageLayoutRecord struct {
	Owner    string          `json:"owner"`
	Layout   json.RawMessage `json:"layout"`             // what the package asks for
	Previous json.RawMessage `json:"previous,omitempty"` // what the world had before it
	Written  json.RawMessage `json:"written,omitempty"`  // what was last applied
	Player   bool            `json:"player,omitempty"`   // the player's own arrangement is kept
	Told     bool            `json:"told,omitempty"`     // the player was told theirs was kept
	Hid      []string        `json:"hid,omitempty"`      // the client's windows its screen closed (takeover.go)
}

func (e *Engine) packageLayoutPath(world string) string {
	return strings.TrimSuffix(e.layoutsPath(world), ".json") + ".pkg"
}

func (e *Engine) loadPackageLayout(world string) *packageLayoutRecord {
	if e.data == "" {
		return nil
	}
	b, err := os.ReadFile(e.packageLayoutPath(world))
	if err != nil {
		return nil
	}
	var r packageLayoutRecord
	if json.Unmarshal(b, &r) != nil || r.Owner == "" {
		return nil
	}
	return &r
}

func (e *Engine) savePackageLayout(world string, r *packageLayoutRecord) error {
	if r == nil {
		err := os.Remove(e.packageLayoutPath(world))
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		return err
	}
	b, err := json.Marshal(r)
	if err != nil {
		return err
	}
	path := e.packageLayoutPath(world)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// widgetsOf is the world's widget arrangement as kept ("" never arranged). Loop only.
func (e *Engine) widgetsOf(world string) string {
	if e.sc != nil && e.sc.wms[world] != nil {
		return string(e.sc.wms[world].Profile(guiHead).Widgets)
	}
	if e.data == "" {
		return ""
	}
	return string(wm.LoadProfile(e.layoutsPath(world), wm.DefaultProfile, "gui").Widgets)
}

// writeWidgets keeps an arrangement and tells the window to read it again. Loop only.
func (e *Engine) writeWidgets(world string, raw json.RawMessage) error {
	if e.sc != nil && e.sc.wms[world] != nil {
		m := e.sc.wms[world]
		m.Profile(guiHead).Widgets = raw
		if err := e.savePanelProfile(world, m); err != nil {
			return err
		}
	} else {
		path := e.layoutsPath(world)
		p := wm.LoadProfile(path, wm.DefaultProfile, "gui")
		p.Widgets = raw
		if err := wm.SaveProfile(path, world, wm.DefaultProfile, "gui", p, nil, time.Now()); err != nil {
			return err
		}
	}
	win := e.attWin(world)
	e.emitOnce(win, "widget-layout", map[string]any{"session": win})
	return nil
}

// sameLayout compares two arrangements as data. "migrated" is the window's own bookkeeping.
func sameLayout(a, b []byte) bool {
	norm := func(x []byte) []byte {
		var m map[string]any
		if len(x) == 0 || json.Unmarshal(x, &m) != nil {
			return nil
		}
		delete(m, "migrated")
		out, _ := json.Marshal(m)
		return out
	}
	return bytes.Equal(norm(a), norm(b))
}

// packageLayout is abi.Hosts.ArrangementDefault. Loop only.
func (e *Engine) packageLayout(world, owner string, arrangement []byte) (bool, error) {
	if e.data == "" {
		return false, errors.New("arrangement: layouts are not kept in this client")
	}
	layout, err := cleanPackageLayout(arrangement)
	if err != nil {
		return false, err
	}
	if owner == "" {
		owner = "user"
	}
	world = e.attKey(world)
	if !e.ownsScreen(world, owner) {
		return false, nil // a package that is not the world's own only adds its panels
	}
	e.checkPackageLayout(world)
	current := json.RawMessage(e.widgetsOf(world))
	r := e.loadPackageLayout(world)
	if r != nil && r.Owner != owner {
		return false, nil // the world has another package's layout: the first keeps it
	}
	if r == nil {
		r = &packageLayoutRecord{Owner: owner, Previous: current, Player: len(current) > 0}
	} else if !r.Player && r.Written != nil && !sameLayout(current, r.Written) {
		r.Player = true
	}
	if panels := e.takeover(world, owner); len(panels) > 0 {
		layout, r.Hid = applyTakeover(layout, panels)
	}
	if !sameLayout(r.Layout, layout) {
		r.Told = false // another layout than the one the player was told about
	}
	r.Layout = layout
	if r.Player {
		// never silently: say that theirs was kept, with the way to take the package's
		tell := !r.Told && !sameLayout(current, layout)
		r.Told = r.Told || tell
		if err := e.savePackageLayout(world, r); err != nil {
			return false, err
		}
		if tell {
			win := e.attWin(world)
			e.worldNote(world, fmt.Sprintf("%% %s has its own window layout; yours was kept (Layout menu to use the package's).", strings.TrimPrefix(owner, "pkg:")))
			e.emitOnce("", "package-layout", map[string]any{"session": win, "package": strings.TrimPrefix(owner, "pkg:"), "differs": true, "notice": true})
		}
		return false, nil
	}
	r.Written = layout
	if err := e.savePackageLayout(world, r); err != nil {
		return false, err
	}
	if sameLayout(current, layout) {
		return true, nil
	}
	return true, e.writeWidgets(world, layout)
}

// checkPackageLayout undoes the layout of a package that was removed or disabled. Loop only.
func (e *Engine) checkPackageLayout(world string) {
	r := e.loadPackageLayout(world)
	// the player's own scripts ("pkg:user~...") are not packages: there is nothing to be removed
	if r == nil || !strings.HasPrefix(r.Owner, "pkg:") || strings.Contains(r.Owner, "~") {
		return
	}
	if e.layoutOwnerEnabled(world, strings.TrimPrefix(r.Owner, "pkg:")) {
		return
	}
	current := []byte(e.widgetsOf(world))
	mine := r.Player || !sameLayout(current, r.Written)
	// forgotten first: writing tells the window, which asks again
	if err := e.savePackageLayout(world, nil); err != nil {
		return
	}
	if !mine {
		_ = e.writeWidgets(world, r.Previous)
	} else if back, ok := reopen(current, r.Hid); ok {
		_ = e.writeWidgets(world, back)
	}
}

// layoutOwnerEnabled says whether the package that laid a world out is still installed and enabled.
func (e *Engine) layoutOwnerEnabled(world, id string) bool {
	if e.ownerEnabled != nil {
		return e.ownerEnabled(world, id)
	}
	rec, ok := e.pkgManager().Get(world, id)
	return ok && rec.Enabled
}

// ownsScreen says whether owner may lay a world out: the player's own scripts, and packages made
// for a world (manifest kind "world"). One not listed there (still being installed) is let through.
func (e *Engine) ownsScreen(world, owner string) bool {
	if !strings.HasPrefix(owner, "pkg:") || strings.Contains(owner, "~") {
		return true
	}
	kind := e.ownerKind
	if kind == nil {
		kind = e.pkgManager().PackageKind
	}
	k := kind(world, strings.TrimPrefix(owner, "pkg:"))
	return k == "" || k == "world"
}

// layoutMessage is the window asking about, or for, the package's layout of a world.
func (e *Engine) layoutMessage(value any) {
	m, _ := value.(map[string]any)
	session, _ := m["session"].(string)
	if session == "" {
		return
	}
	world := e.attKey(session)
	e.checkPackageLayout(world)
	r := e.loadPackageLayout(world)
	if m["event"] == "choose" { // the Widget Manager's pick of who owns a role
		role, _ := m["role"].(string)
		pkg, _ := m["package"].(string)
		if err := e.chooseRole(world, role, pkg); err != nil {
			e.worldNote(world, "% "+err.Error())
		}
		e.userWidgetsChanged()
		return
	}
	if m["event"] == "use" && r != nil {
		// what they have now is what comes back when the package goes
		if current := []byte(e.widgetsOf(world)); !sameLayout(current, r.Layout) {
			r.Previous = current
		}
		r.Player, r.Written = false, r.Layout
		if err := e.savePackageLayout(world, r); err != nil {
			return
		}
		_ = e.writeWidgets(world, r.Layout)
	}
	pkg, differs := "", false
	if r != nil {
		pkg = strings.TrimPrefix(r.Owner, "pkg:")
		differs = !sameLayout([]byte(e.widgetsOf(world)), r.Layout)
	}
	e.emitOnce("", "package-layout", map[string]any{"session": session, "package": pkg, "differs": differs})
}

// cleanPackageLayout checks what a package sent and rebuilds it with only what a layout may say.
func cleanPackageLayout(data []byte) (json.RawMessage, error) {
	bad := func(s string, a ...any) error { return fmt.Errorf("arrangement: "+s, a...) }
	if len(data) > maxWidgetLayout {
		return nil, bad("larger than %d bytes", maxWidgetLayout)
	}
	var in struct {
		Widgets map[string]any `json:"widgets"`
	}
	if err := json.Unmarshal(data, &in); err != nil || in.Widgets == nil {
		return nil, bad("{widgets: {root, input}} expected")
	}
	ids, texts, regions := map[string]bool{}, 0, 0
	wide, high := 0.0, 0.0
	var walk func(v any, depth int, w, h float64) (map[string]any, error)
	walk = func(v any, depth int, w, h float64) (map[string]any, error) {
		n, ok := v.(map[string]any)
		if !ok || depth > 8 {
			return nil, bad("bad tree")
		}
		switch n["kind"] {
		case "text":
			texts++
			wide, high = w, h
			return map[string]any{"kind": "text"}, nil
		case "region":
			id, _ := n["id"].(string)
			if id == "" || id == "text" || len(id) > 64 || ids[id] {
				return nil, bad("every region has its own id")
			}
			if regions++; regions > 24 {
				return nil, bad("more than 24 regions")
			}
			ids[id] = true
			name, _ := n["name"].(string)
			if name == "" || len(name) > 40 {
				name = id
			}
			tabs := []string{}
			list, isList := n["tabs"].([]any)
			// an empty Lua table arrives as an empty object
			if o, isObj := n["tabs"].(map[string]any); n["tabs"] != nil && !isList && (!isObj || len(o) > 0) {
				return nil, bad("region %s: tabs is a list of widget ids", id)
			}
			for _, t := range list {
				s, ok := t.(string)
				if !ok || s == "" || len(s) > 200 || len(tabs) >= 32 {
					return nil, bad("region %s: tabs is a list of widget ids", id)
				}
				tabs = append(tabs, s)
			}
			out := map[string]any{"kind": "region", "id": id, "name": name, "tabs": tabs}
			if a, _ := n["active"].(string); a != "" {
				out["active"] = a
			}
			return out, nil
		case "split":
			dir, _ := n["dir"].(string)
			kids, _ := n["kids"].([]any)
			sizes, _ := n["sizes"].([]any)
			if (dir != "row" && dir != "col") || len(kids) == 0 || len(kids) > 12 || len(kids) != len(sizes) {
				return nil, bad("a split has dir row or col, and one size for each kid")
			}
			share := make([]float64, len(sizes))
			total := 0.0
			for i, s := range sizes {
				f, ok := number(s)
				if !ok || f <= 0 || f > 1e6 || math.IsNaN(f) {
					return nil, bad("sizes are positive numbers")
				}
				share[i], total = f, total+f
			}
			out := make([]any, len(kids))
			for i, k := range kids {
				share[i] /= total
				cw, ch := w, h
				if dir == "row" {
					cw *= share[i]
				} else {
					ch *= share[i]
				}
				c, err := walk(k, depth+1, cw, ch)
				if err != nil {
					return nil, err
				}
				out[i] = c
			}
			return map[string]any{"kind": "split", "dir": dir, "kids": out, "sizes": share}, nil
		}
		return nil, bad("a node is a split, a region or the text")
	}
	root, err := walk(in.Widgets["root"], 0, 1, 1)
	if err != nil {
		return nil, err
	}
	if texts != 1 {
		return nil, bad("the tree has the game text exactly once")
	}
	if wide < minTextShare-1e-9 || high < minTextShare-1e-9 {
		return nil, bad("the game text keeps at least %d%% of the width and height", int(minTextShare*100))
	}
	input := "full"
	switch in.Widgets["input"] {
	case nil, "full":
	case "text":
		input = "text"
	default:
		return nil, bad(`input is "text" or "full" in a package's layout`)
	}
	return json.Marshal(map[string]any{"v": 1, "mode": "snap", "locked": false, "root": root,
		"floats": map[string]any{}, "closed": []string{}, "collapsed": []string{}, "input": input})
}

func number(v any) (float64, bool) {
	switch n := v.(type) {
	case float64:
		return n, true
	case int:
		return float64(n), true
	case int64:
		return float64(n), true
	}
	return 0, false
}
