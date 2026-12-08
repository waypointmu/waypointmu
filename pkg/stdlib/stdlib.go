// SPDX-License-Identifier: GPL-3.0-or-later

// Package stdlib is the standard library the clients carry: cairn, for Lua and JavaScript, a
// vendored copy of the sources (update.sh refreshes it; cairn/source.json says from which
// commits). A package asks for it as for any library, in its entry's "libraries"; a range this
// copy does not meet is resolved from the library sources instead (gmcpkg Config.BuiltIn).
//
// Only the sources are shared. Each package environment (Lua) and realm (JavaScript) runs its
// own instance.
package stdlib

import (
	"embed"
	"encoding/json"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// Name is the library's name, as require and import use it.
const Name = "cairn"

//go:embed cairn
var files embed.FS

// Source says what a vendored copy was taken from.
type Source struct {
	Repository string `json:"repository"`
	Commit     string `json:"commit"`
	Version    string `json:"version"`
}

// Sources is the origin of the Lua and the JavaScript copy, by language.
var Sources = func() map[string]Source {
	var s map[string]Source
	b, err := files.ReadFile("cairn/source.json")
	if err == nil {
		err = json.Unmarshal(b, &s)
	}
	if err != nil {
		panic("stdlib: cairn/source.json: " + err.Error())
	}
	return s
}()

// Provides is what the clients tell gmcpkg they carry.
func Provides() []gmcpkg.Provide {
	var out []gmcpkg.Provide
	for _, lang := range []string{"lua", "js"} {
		out = append(out, gmcpkg.Provide{ID: Name, Lang: lang, Version: Sources[lang].Version})
	}
	return out
}

// Is reports whether a module name belongs to the standard library: cairn or cairn.<module>.
// Such a name is never a file of a package.
func Is(name string) bool { return name == Name || strings.HasPrefix(name, Name+".") }

// Lua is the source of a Lua module: "cairn", "cairn.<module>" or "cairn.host.wpmu".
func Lua(name string) ([]byte, bool) {
	rel, ok := "init", name == Name
	if !ok {
		rel, ok = strings.CutPrefix(name, Name+".")
		rel = strings.ReplaceAll(rel, ".", "/")
	}
	if !ok {
		return nil, false
	}
	b, err := files.ReadFile("cairn/lua/" + rel + ".lua")
	return b, err == nil
}

// JS is the module `import ... from "cairn"` gets: the bundle for WaypointMU.
func JS() string {
	b, err := files.ReadFile("cairn/js/cairn.js")
	if err != nil {
		panic("stdlib: " + err.Error())
	}
	return string(b)
}
