// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// pkglayout.go: a package's starting widget layout for a world (wpmu.ui.arrangement.set with
// {default: true}). It is only a default: a player who has arranged the widgets keeps their
// arrangement, the one before it comes back when the package is removed or disabled, and the
// player can take the package's layout later from the Layout menu. What a package sent is checked
// and rebuilt here: the game text stays, with room, and the input bar is never floated over it.

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ui/pkglayout"
	"github.com/waypointmu/waypointmu/ui/wm"
)

// layoutTree is the window channel of the Layout menu (engine.activate), as theme.go's is.
const layoutTree = "wpmu-layout"

type packageLayoutRecord = pkglayout.Record

// pkgLayouts is the engine's side of the package layouts (ui/pkglayout). Loop only.
func (e *Engine) pkgLayouts() pkglayout.Host {
	return pkglayout.Host{
		RecordPath: e.packageLayoutPath, Widgets: e.widgetsOf, Write: e.writeWidgets,
		Owns: e.ownsScreen, Enabled: e.layoutOwnerEnabled, TabsFree: true,
		Takeover: func(world, owner string, layout json.RawMessage) (json.RawMessage, []string) {
			if panels := e.takeover(world, owner); len(panels) > 0 {
				return applyTakeover(layout, panels)
			}
			return layout, nil
		},
		Kept: func(world, id string) {
			win := e.attWin(world)
			e.worldNote(world, fmt.Sprintf("%% %s has its own window layout; yours was kept (Layout menu, \"Use the layout of package %s\", to take the package's).", id, id))
			e.emitOnce("", "package-layout", map[string]any{"session": win, "package": id, "differs": true, "notice": true})
		},
	}
}

func (e *Engine) packageLayoutPath(world string) string {
	return strings.TrimSuffix(e.layoutsPath(world), ".json") + ".pkg"
}

func (e *Engine) loadPackageLayout(world string) *packageLayoutRecord {
	if e.data == "" {
		return nil
	}
	return e.pkgLayouts().Load(world)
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

func sameLayout(a, b []byte) bool { return pkglayout.Same(a, b) }

// packageLayout is abi.Hosts.ArrangementDefault. Loop only.
func (e *Engine) packageLayout(world, owner string, arrangement []byte) (bool, error) {
	if e.data == "" {
		return false, errors.New("arrangement: layouts are not kept in this client")
	}
	return e.pkgLayouts().Default(e.attKey(world), owner, arrangement)
}

// checkPackageLayout undoes the layout of a package that was removed or disabled. Loop only.
func (e *Engine) checkPackageLayout(world string) {
	if e.data != "" {
		e.pkgLayouts().Check(world)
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
		if err := e.pkgLayouts().Use(world); err != nil {
			return
		}
		r = e.loadPackageLayout(world)
	}
	pkg, differs := "", false
	if r != nil {
		pkg = strings.TrimPrefix(r.Owner, "pkg:")
		differs = !sameLayout([]byte(e.widgetsOf(world)), r.Layout)
	}
	e.emitOnce("", "package-layout", map[string]any{"session": session, "package": pkg, "differs": differs})
}
