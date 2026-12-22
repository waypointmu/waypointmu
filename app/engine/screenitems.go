// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sync"

	"github.com/waypointmu/waypointmu/perm"
)

// The Package Manager's "On-screen items" switch (docs/design 38): per package, the player's
// say over everything the package puts on screen through wpmu.ui.target, wpmu.ui.slot and
// wpmu.ui.bar. On unless the player switched it off; off denies the calls and hides the entries.
// A click on the switch arrives as an Activation on the pseudo tree screenItemsTree.

// screenItemsTree is the Activation.Tree of the switch; Value is {package, on}.
const screenItemsTree = "wpmu-screen-items"

type screenItems struct {
	mu  sync.Mutex
	off map[string]bool // package id -> switched off
}

func (e *Engine) screenItemsFile() string { return filepath.Join(e.data, "screen-items.json") }

func (e *Engine) screenItemsLoad() *screenItems {
	if e.scrItems != nil {
		return e.scrItems
	}
	s := &screenItems{off: map[string]bool{}}
	if b, err := os.ReadFile(e.screenItemsFile()); err == nil {
		var l []string
		if json.Unmarshal(b, &l) == nil {
			for _, id := range l {
				s.off[id] = true
			}
		}
	}
	e.scrItems = s
	return s
}

// ScreenItemsOn is js.Options.ScreenItems.
func (e *Engine) ScreenItemsOn(world, pkg string) bool {
	s := e.screenItemsLoad()
	s.mu.Lock()
	defer s.mu.Unlock()
	return !s.off[pkg]
}

// SetScreenItems switches a package's on-screen items on or off and keeps the choice. On the loop.
func (e *Engine) SetScreenItems(pkg string, on bool) {
	s := e.screenItemsLoad()
	s.mu.Lock()
	if on {
		delete(s.off, pkg)
	} else {
		s.off[pkg] = true
	}
	l := []string{}
	for id := range s.off {
		l = append(l, id)
	}
	s.mu.Unlock()
	if b, err := json.Marshal(l); err == nil {
		_ = os.WriteFile(e.screenItemsFile(), b, 0o644)
	}
	if e.sc != nil && e.sc.rs != nil {
		for _, w := range e.knownWorlds(nil) {
			e.slotsChanged(w)
		}
	}
}

// screenLabel is what the Package Manager shows for a package that can draw on screen.
type screenLabel struct {
	Level int      `json:"level"` // 1 normal, 2 hard (a blank permission: any target)
	Label string   `json:"label"`
	Warn  string   `json:"warning"`
	Caps  []string `json:"caps"`
}

// screenLabelFor looks at what id holds in the worlds and returns the label for a package that is
// not the client's own and holds a screen permission that reaches beyond its own windows; nil
// when there is none (or it was revoked).
func (e *Engine) screenLabelFor(kind perm.Kind, id string, official bool, worlds []string) *screenLabel {
	if official || e.sc == nil || e.sc.pm == nil {
		return nil
	}
	var out *screenLabel
	seen := map[perm.Capability]bool{}
	for _, w := range append([]string{""}, worlds...) {
		for _, g := range e.sc.pm.Grants(perm.Principal{Kind: kind, ID: id, World: w}) {
			if seen[g.Cap] {
				continue
			}
			seen[g.Cap] = true
			lvl, warn := perm.Warning(perm.Principal{Kind: kind, ID: id}, g.Cap)
			if lvl == perm.WarnNone {
				continue
			}
			if out == nil {
				out = &screenLabel{Label: "third party: can draw on screen"}
			}
			out.Caps = append(out.Caps, string(g.Cap))
			if int(lvl) > out.Level {
				out.Level, out.Warn = int(lvl), warn
			}
		}
	}
	if out != nil && out.Level == int(perm.WarnHard) {
		out.Label = "third party: can draw ANYWHERE on screen"
	}
	return out
}
