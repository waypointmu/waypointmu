// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// A package declares launcher items (the brand launcher's "from packages" section) in its manifest,
// mudpackage.json or extension.json, as a "launcher" list. They need no script and no permission:
//
//	"launcher": [{"id": "layouts", "label": "Layout manager...", "icon": "layout",
//	              "command": "/favlayouts", "group": "Layouts", "order": 20}]
//
// command is a slash command sent to the world in front, or (no leading slash) the id of an app
// action ("settings", "packages"...). Scripts that want live content (checkmarks, recent lists) use
// wpmu.ui.menu.section.set instead; both end up in the same section, ordered by order.

// LauncherDecl is one declared item.
type LauncherDecl struct {
	ID      string `json:"id"`
	Label   string `json:"label"`
	Icon    string `json:"icon,omitempty"`
	Command string `json:"command"`
	Group   string `json:"group,omitempty"`
	Order   *int   `json:"order,omitempty"`
}

const maxLauncherDecls = 12

var (
	launcherIDRe   = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._-]{0,63}$`)
	launcherIconRe = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)
)

func printable(s string, max int) bool {
	return len(s) <= max && !strings.ContainsFunc(s, unicode.IsControl)
}

// Valid reports whether the declaration may be drawn.
func (d LauncherDecl) Valid() bool {
	cmd := strings.TrimSpace(d.Command)
	return launcherIDRe.MatchString(d.ID) && strings.TrimSpace(d.Label) != "" && printable(d.Label, 120) &&
		cmd != "" && printable(cmd, 200) && printable(d.Group, 40) &&
		(d.Icon == "" || launcherIconRe.MatchString(d.Icon)) && (d.Order == nil || (*d.Order >= -1000 && *d.Order <= 1000))
}

// ReadLauncher reads the valid launcher items of the manifest in dir (or its parent, as
// ReadExtManifest does); invalid or repeated ids are dropped, and at most 12 are kept.
func ReadLauncher(dir string) []LauncherDecl {
	if dir == "" {
		return nil
	}
	for _, d := range []string{dir, filepath.Dir(dir)} {
		for _, name := range []string{"mudpackage.json", "extension.json"} {
			b, err := os.ReadFile(filepath.Join(d, name))
			if err != nil {
				continue
			}
			var m struct {
				Launcher []LauncherDecl `json:"launcher"`
			}
			if json.Unmarshal(b, &m) != nil || len(m.Launcher) == 0 {
				continue
			}
			seen := map[string]bool{}
			var out []LauncherDecl
			for _, it := range m.Launcher {
				if !it.Valid() || seen[it.ID] || len(out) >= maxLauncherDecls {
					continue
				}
				seen[it.ID] = true
				out = append(out, it)
			}
			return out
		}
	}
	return nil
}
