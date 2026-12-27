// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"testing"

	"github.com/waypointmu/gmcpkg"
)

// Who may show a screen (docs/adr/0006).
func TestStdScreens(t *testing.T) {
	load := func(id string, path gmcpkg.Path, linked string, libs ...string) gmcpkg.Loaded {
		l := gmcpkg.Loaded{RunsCode: true, Record: gmcpkg.Installed{ID: id, Path: path, Linked: linked}}
		for _, x := range libs {
			l.Libraries = append(l.Libraries, gmcpkg.Library{ID: x})
		}
		return l
	}
	for name, c := range map[string]struct {
		l    gmcpkg.Loaded
		want bool
	}{
		"ours, sole signed":              {load("c/waypointmu/object-editor", gmcpkg.Sole, ""), true},
		"ours, the offline editor":       {load("c/waypointmu/offline-editor-client", gmcpkg.Sole, ""), true},
		"ours with our library":          {load("c/waypointmu/object-editor", gmcpkg.Sole, "", "c/waypointmu/cairn-js"), true},
		"ours with another's library":    {load("c/waypointmu/object-editor", gmcpkg.Sole, "", "someone/lib"), false},
		"a developer folder":             {load("someone/x", gmcpkg.Developer, "/src/x"), true},
		"a developer file, not a folder": {load("someone/x", gmcpkg.Developer, ""), false},
		"another signer":                 {load("someone/x", gmcpkg.Sole, ""), false},
		"a trusted repository":           {load("someone/x", gmcpkg.Trusted, ""), false},
		"our name, not sole signed":      {load("c/waypointmu/x", gmcpkg.Trusted, ""), false},
		"a trusted file author":          {load("c/waypointmu/x", gmcpkg.FileAuthor, ""), false},
		"a game's":                       {load("c/waypointmu/x", gmcpkg.Game, ""), false},
		"look-alike name":                {load("waypointmu-x/x", gmcpkg.Sole, ""), false},
	} {
		if got := stdScreens(c.l); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	l := load("c/waypointmu/object-editor", gmcpkg.Sole, "")
	l.RunsCode = false
	if stdScreens(l) {
		t.Error("code that may not run has no screen")
	}
}
