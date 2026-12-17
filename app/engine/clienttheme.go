package engine

import "github.com/waypointmu/waypointmu/ui/wm"

// clientThemes is the theme the window shows each world in: the All worlds theme, and the worlds
// (by window manager key) that have one of their own. Loop only.
type clientThemes struct {
	def     wm.ClientTheme
	byWorld map[string]wm.ClientTheme
}

// SetClientThemes publishes the player's theme to the worlds' packages (theme.get().client, the
// plain theme's roles): def is the All worlds theme, bySession the effective theme of each tab
// whose world has its own.
func (e *Engine) SetClientThemes(def wm.ClientTheme, bySession map[string]wm.ClientTheme) error {
	if err := def.Validate(); err != nil {
		return err
	}
	by := make(map[string]wm.ClientTheme, len(bySession))
	for id, t := range bySession {
		if err := t.Validate(); err != nil {
			return err
		}
		if id == "console" {
			id = ""
		}
		by[e.attKey(id)] = t
	}
	return e.Do(func() {
		e.clientTheme = clientThemes{def: def, byWorld: by}
		if e.sc == nil {
			return
		}
		for world, m := range e.sc.wms {
			e.applyClientTheme(world, m)
		}
	})
}

// applyClientTheme gives world's window manager the theme it is shown in, once the window has said.
func (e *Engine) applyClientTheme(world string, m *wm.WM) {
	if e.clientTheme.def.ID == "" {
		return
	}
	t, ok := e.clientTheme.byWorld[world]
	if !ok {
		t = e.clientTheme.def
	}
	_ = m.SetClientTheme(t)
}
