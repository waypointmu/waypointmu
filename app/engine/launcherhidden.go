// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// launcherhidden.go: the launcher items the player chose to hide ("Hide this item"), kept with the
// client's settings in state.json's gui section (gui.launcher.hidden) so the launcher on every
// surface and the native menus agree. An id is "<package>/<section>/<item>", the key the launcher
// and the menu sections use (js.MenuSection.Package, .ID, js.MenuSectionItem.ID).

import (
	"errors"
	"sort"
	"strings"

	"github.com/waypointmu/waypointmu/ledger"
)

const (
	maxLauncherHidden   = 1024
	maxLauncherHiddenID = 512
)

// LauncherHidden lists the hidden launcher item ids (sorted; empty when none).
func (e *Engine) LauncherHidden() []string {
	out := []string{}
	if e.data == "" {
		return out
	}
	v, ok := ledger.Open(e.data).Get(ledger.GUI, "launcher", "hidden")
	if !ok {
		return out
	}
	switch l := v.(type) {
	case []any:
		for _, x := range l {
			if s, ok := x.(string); ok && s != "" {
				out = append(out, s)
			}
		}
	case []string:
		out = append(out, l...)
	}
	return normalizeHidden(out)
}

// SetLauncherHidden replaces the hidden list (ids trimmed, de-duplicated and sorted) and sends the
// "launcher-hidden" event so every window and the native menus redraw.
func (e *Engine) SetLauncherHidden(ids []string) error {
	ids = normalizeHidden(ids)
	if len(ids) > maxLauncherHidden {
		return errors.New("too many hidden launcher items")
	}
	for _, id := range ids {
		if len(id) > maxLauncherHiddenID {
			return errors.New("launcher item id too long")
		}
	}
	if e.data != "" {
		var v any
		if len(ids) > 0 {
			l := make([]any, len(ids))
			for i, id := range ids {
				l[i] = id
			}
			v = l
		}
		if err := ledger.Open(e.data).Set(ledger.GUI, []string{"launcher", "hidden"}, v); err != nil {
			return err
		}
	}
	if e.hub != nil {
		e.emitEvent("", "launcher-hidden", "launcher-hidden", ids)
	}
	return nil
}

func normalizeHidden(in []string) []string {
	seen := map[string]bool{}
	out := make([]string, 0, len(in))
	for _, s := range in {
		s = strings.TrimSpace(s)
		if s != "" && !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	sort.Strings(out)
	return out
}
