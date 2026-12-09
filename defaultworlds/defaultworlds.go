// SPDX-License-Identifier: GPL-3.0-or-later

// Package defaultworlds puts the worlds every new WaypointMU user starts with into the shared world
// list (worlds.tf in the data folder, which both clients read). It does so once: a data folder with a
// world list already, or one that has been seeded before, is left alone, so a user who deletes a
// default world does not get it back.
package defaultworlds

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gtfparser"
)

// World is a default world. Name is the display name; TFName is what TinyFugue's world file
// calls it (no spaces), the name wpmu uses.
type World struct {
	Name, TFName, Host, Port string
	// GameType is the kind of game (a CobraMUSH, say), so the clients know it before they connect.
	GameType string
}

// Worlds are the defaults. Typhon Accords is a CobraMUSH game on startrekkin.net.
var Worlds = []World{
	{Name: "Typhon Accords", TFName: "Typhon_Accords", Host: "startrekkin.net", Port: "1701", GameType: "cobramush"},
}

// Marked reports whether the defaults were already put into (or given up on for) a data folder.
func Marked(dir string) bool {
	_, err := os.Stat(filepath.Join(dir, marker))
	return err == nil
}

// Mark records that the defaults need not be put into the folder again.
func Mark(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return touch(filepath.Join(dir, marker))
}

// marker records that the defaults were put in (or that the user already had worlds).
const marker = ".default-worlds"

type quietHost struct{}

func (quietHost) Echo(string)              {}
func (quietHost) Send(string, string) bool { return false }

// Seed writes the default worlds to <dir>/worlds.tf when the folder has no world list, the user has no
// ~/tiny.world (home), and the folder has not been seeded before. It reports whether it wrote them. Errors are not fatal to a client: it just starts
// with no default world.
func Seed(dir, home string) (bool, error) {
	list := filepath.Join(dir, "worlds.tf")
	mark := filepath.Join(dir, marker)
	if _, err := os.Stat(mark); err == nil {
		return false, nil
	}
	if _, err := os.Stat(list); err == nil {
		return false, touch(mark) // a user's own list: never touch it, and never come back
	}
	if home != "" {
		if _, err := os.Stat(filepath.Join(home, "tiny.world")); err == nil {
			return false, touch(mark) // TinyFugue's own list is in use: a worlds.tf would take its place
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return false, err
	}
	in := gtfparser.New(quietHost{}, gtfparser.WithoutEnvironment())
	for _, w := range Worlds {
		if _, err := in.PutWorld(gtfparser.WorldInfo{Name: w.TFName, Host: w.Host, Port: w.Port}); err != nil {
			return false, err
		}
	}
	var b strings.Builder
	b.WriteString(";;; The worlds of wpmu and the WaypointMU Client (TinyFugue's /saveworld format).\n")
	for _, l := range in.WorldDefinitions() {
		b.WriteString(l + "\n")
	}
	if err := os.WriteFile(list, []byte(b.String()), 0o600); err != nil {
		return false, err
	}
	return true, touch(mark)
}

func touch(path string) error {
	return os.WriteFile(path, []byte("The default worlds were put in this folder once.\n"), 0o600)
}
