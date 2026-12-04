// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// Mudlet UI limits (core.ScriptLimits: mudlet_max_windows, mudlet_max_nodes, mudlet_ui_rate),
// higher than a game package's, so a Mudlet UI fits comfortably and a broken script cannot blow
// up the client. A call over a limit fails with a Lua error naming the limit and the setting;
// script_breach_max hits within script_breach_window turn the world's Mudlet scripts off.

// UILimits are the limits the layer applies (zero fields: core's defaults).
type UILimits struct {
	MaxWindows   int
	MaxNodes     int
	Rate         int // changes per second
	BreachMax    int
	BreachWindow time.Duration
	// DebugReflection allows debug's reflection functions (lua_debug_reflection; reflect.go).
	DebugReflection bool
	// DebugReflectionAsk makes them a per-package grant (lua_debug_reflection=ask;
	// Options.ReflectPermission).
	DebugReflectionAsk bool
}

// UILimitsFrom takes the Mudlet UI limits out of a world's script limits.
func UILimitsFrom(l core.ScriptLimits) UILimits {
	l = l.WithDefaults()
	return UILimits{MaxWindows: l.MudletMaxWindows, MaxNodes: l.MudletMaxNodes, Rate: l.MudletUIRate,
		BreachMax: l.BreachMax, BreachWindow: time.Duration(l.BreachWindow), DebugReflection: l.LuaDebugReflection.On(),
		DebugReflectionAsk: l.LuaDebugReflection.Ask()}
}

type limiter struct {
	second   float64 // the start of the current one-second window
	changes  int
	breaches []float64
	off      bool
	exempt   int // > 0: a package is loading or running its sysLoadEvent; mudlet_ui_rate is not counted
}

// uiRateExempt stops counting mudlet_ui_rate until the returned function is called: while a
// package installs, loads (its scripts run) or runs its sysLoadEvent, it builds its whole UI at
// once, which is not the runaway the rate is there to stop (owner ruling). Windows and elements
// still count against mudlet_max_windows and mudlet_max_nodes. Counting resumes with a fresh
// one-second window.
func (m *Layer) uiRateExempt() func() {
	m.lim.exempt++
	done := false
	return func() {
		if done {
			return
		}
		done = true
		m.lim.exempt--
		if m.lim.exempt == 0 {
			m.lim.second, m.lim.changes = m.r.Now(), 0
		}
	}
}

func (m *Layer) limits() UILimits {
	var l UILimits
	if m.opts.Limits != nil {
		l = m.opts.Limits()
	}
	d := UILimitsFrom(core.ScriptLimits{})
	if l.MaxWindows <= 0 {
		l.MaxWindows = d.MaxWindows
	}
	if l.MaxNodes <= 0 {
		l.MaxNodes = d.MaxNodes
	}
	if l.Rate <= 0 {
		l.Rate = d.Rate
	}
	if l.BreachMax <= 0 {
		l.BreachMax = d.BreachMax
	}
	if l.BreachWindow <= 0 {
		l.BreachWindow = d.BreachWindow
	}
	return l
}

// UIOff reports whether the world's Mudlet scripts were turned off after repeated breaches.
func (m *Layer) UIOff() bool { return m.lim.off }

// limitHit raises the limit's Lua error after counting the breach.
func (m *Layer) limitHit(fname, msg string) {
	lim := m.limits()
	now := m.r.Now()
	keep := m.lim.breaches[:0]
	for _, t := range m.lim.breaches {
		if now-t < lim.BreachWindow.Seconds() {
			keep = append(keep, t)
		}
	}
	m.lim.breaches = append(keep, now)
	if m.opts.Breach != nil {
		m.opts.Breach(msg)
	}
	if len(m.lim.breaches) >= lim.BreachMax && !m.lim.off {
		m.lim.off = true
		m.r.Logf(lua.LogError, "mudlet", "Mudlet scripts in %s are off after %d limit breaches within %v (last: %s); /lua_reload starts them again",
			m.opts.World, len(m.lim.breaches), lim.BreachWindow, msg)
		gen := m.gen
		m.r.Host().Schedule(0, func() {
			if m.gen == gen {
				m.stopItems()
				for _, t := range m.timers {
					if t.cancel != nil {
						t.cancel()
					}
				}
			}
		})
	}
	m.r.State().RaiseError("%s: %s", fname, msg)
}

func (m *Layer) limitWhere() string {
	if m.opts.World == "" {
		return "<world>"
	}
	return m.opts.World
}

// checkWindowLimit runs before a window is created.
func (m *Layer) checkWindowLimit(fname string) {
	if !m.r.Running() {
		return
	}
	if m.lim.off {
		m.r.State().RaiseError("%s: Mudlet scripts in %s are off after repeated limit breaches", fname, m.opts.World)
	}
	lim := m.limits()
	if n := len(m.ws.wins); n >= lim.MaxWindows {
		m.limitHit(fname, fmt.Sprintf("this world has %d Mudlet windows (mudlet_max_windows); /worldset %s mudlet_max_windows=%d to raise it",
			n, m.limitWhere(), lim.MaxWindows*2))
	}
	if n := m.nodeCount(); n >= lim.MaxNodes {
		m.limitHit(fname, fmt.Sprintf("this world has %d Mudlet UI elements (mudlet_max_nodes); /worldset %s mudlet_max_nodes=%d to raise it",
			n, m.limitWhere(), lim.MaxNodes*2))
	}
}

// uiChange counts one change to the windows against mudlet_ui_rate.
func (m *Layer) uiChange() {
	if !m.r.Running() || m.lim.exempt > 0 {
		return
	}
	now := m.r.Now()
	if now-m.lim.second >= 1 || now < m.lim.second {
		m.lim.second, m.lim.changes = now, 0
	}
	m.lim.changes++
	lim := m.limits()
	if m.lim.changes == lim.Rate+1 {
		m.limitHit("Mudlet UI", fmt.Sprintf("more than %d changes to Mudlet windows in a second (mudlet_ui_rate); /worldset %s mudlet_ui_rate=%d to raise it",
			lim.Rate, m.limitWhere(), lim.Rate*2))
	} else if m.lim.changes > lim.Rate+1 {
		m.r.State().RaiseError("Mudlet UI: over mudlet_ui_rate (%d changes a second)", lim.Rate)
	}
}

// nodeCount is the world's UI elements: Mudlet's windows, Geyser's objects that are not windows
// (containers, boxes) and toolbar buttons.
func (m *Layer) nodeCount() int {
	n := len(m.ws.wins)
	walkAll(m.items.buttons, func(p *pitem) {
		if !p.removed {
			n++
		}
	})
	return n + m.geyserContainers()
}

// geyserContainers counts the Geyser objects reachable from Geyser.windowList that are not
// Mudlet windows themselves.
func (m *Layer) geyserContainers() int {
	g, ok := m.env.RawGetString("Geyser").(*glua.LTable)
	if !ok {
		return 0
	}
	seen := map[*glua.LTable]bool{}
	n := 0
	var walk func(t *glua.LTable)
	walk = func(t *glua.LTable) {
		wl, ok := t.RawGetString("windowList").(*glua.LTable)
		if !ok {
			return
		}
		wl.ForEach(func(k, v glua.LValue) {
			o, ok := v.(*glua.LTable)
			if !ok || seen[o] {
				return
			}
			seen[o] = true
			if name, ok := o.RawGetString("name").(glua.LString); !ok || m.ws.wins[string(name)] == nil {
				n++
			}
			if len(seen) < 100000 {
				walk(o)
			}
		})
	}
	walk(g)
	return n
}

// installLimits wraps Geyser.Container:new (our overlay, run after Mudlet's library) so a new
// Geyser object counts against mudlet_max_nodes.
func (m *Layer) installLimits() {
	m.fn("__wpmu_ui_node", func(L *glua.LState) int {
		if !m.r.Running() {
			return 0
		}
		lim := m.limits()
		if m.lim.off {
			L.RaiseError("Geyser: Mudlet scripts in %s are off after repeated limit breaches", m.opts.World)
		}
		if n := m.nodeCount(); n >= lim.MaxNodes {
			m.limitHit("Geyser", fmt.Sprintf("this world has %d Mudlet UI elements (mudlet_max_nodes); /worldset %s mudlet_max_nodes=%d to raise it",
				n, m.limitWhere(), lim.MaxNodes*2))
		}
		return 0
	})
}

// limitsOverlay is run after Mudlet's library: every Geyser constructor goes through
// Geyser.Container.new (Geyser's classes call it as their base), so it is the one place to count.
const limitsOverlay = `
if Geyser and Geyser.Container and Geyser.Container.new then
  local new = Geyser.Container.new
  Geyser.Container.new = function(...)
    __wpmu_ui_node()
    return new(...)
  end
end
`
