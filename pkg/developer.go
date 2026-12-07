// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

// In a normal run the clients use only installed releases (.mudcpk). Loading a library from a
// folder instead (a source tree, or a copy beside the program, neither of which is checked) is
// for developers: the overrides below count only in developer mode, and a client says which
// are in force.

import (
	"encoding/json"
	"os"
	"path/filepath"
	"sort"
)

// DeveloperEnv turns developer mode on for one run, for scripts and tests.
const DeveloperEnv = "WPMU_DEVELOPER"

// overrides are the environment variables that name a folder to load a library from.
var overrides = []string{"TFLIBDIR", "WPMU_HELP", "WPMU_LIBDIR", "WPMU_MUDLET_LUA", "WPMU_SCRIPTLIBS"}

// Developer reports whether developer mode is on for the data folder: /package developer on,
// or $WPMU_DEVELOPER=1.
func Developer(home string) bool {
	if os.Getenv(DeveloperEnv) == "1" {
		return true
	}
	if home == "" {
		return false
	}
	b, err := os.ReadFile(filepath.Join(StdDir(home), "state.json"))
	if err != nil {
		return false
	}
	var s struct {
		Developer bool `json:"developer"`
	}
	return json.Unmarshal(b, &s) == nil && s.Developer
}

// Override is the value of an override variable, or "" outside developer mode.
func Override(home, name string) string {
	if !Developer(home) {
		return ""
	}
	return os.Getenv(name)
}

// OverrideNotes says what the environment would override: for each variable that is set,
// whether it is in force or ignored. Empty when none is set.
func OverrideNotes(home string) []string {
	var out []string
	dev := Developer(home)
	for _, name := range overrides {
		v := os.Getenv(name)
		switch {
		case v == "":
		case dev:
			out = append(out, "% DEVELOPER: $"+name+" is in force: libraries load unchecked from "+v)
		default:
			out = append(out, "% $"+name+" is ignored: loading from a folder needs developer mode (/package developer on)")
		}
	}
	sort.Strings(out)
	return out
}
