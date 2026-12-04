// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"fmt"
	"strings"
)

// The wpmu-ui library (waypointmu-libs wpmu-ui) builds wpmu.ui's public classes on the internal
// ui._raw primitives. It is installed only as a dependency of a package that declares it
// (docs/design/25 4.5), never offered on a bare script: a script that reaches for it while it is
// missing gets an error naming the command that installs it.

const (
	uiLibraryID     = "wpmu-ui"
	uiLibraryModule = "<wpmu-ui>"
	// uiLibraryMissing ends the error a script gets for the missing library.
	uiLibraryMissing = "the wpmu-ui library is not installed (/lib install wpmu-ui installs it)"
)

// uiLibraryNames are what wpmu-ui adds to wpmu.ui (its index.ts export list).
var uiLibraryNames = []string{"Button", "Computed", "Console", "ConsoleElement", "Container", "Editor", "Elbow",
	"Element", "Frame", "Gauge", "Grid", "Image", "Input", "Label", "List", "Map_", "Menubar", "Radar", "Scene",
	"Screen", "Split", "Stack", "Statusbar", "Table", "Tabs", "Theme", "Tree", "Verb", "Window", "WindowManager",
	"Workspace", "computed", "data", "flush", "from", "themes", "verb", "wm", "workspace"}

// uiLibrary reports whether the realm has the wpmu-ui library.
func (r *Realm) uiLibrary() bool {
	get := r.rt.rs.o.Libraries
	if get == nil {
		return false
	}
	_, ok := get(uiLibraryID)
	return ok
}

// uiLibrarySource is the module `import ... from "wpmu-ui"` gets: wpmu.ui, which the library
// filled when the realm loaded.
func uiLibrarySource() string {
	var b strings.Builder
	b.WriteString("const ui = wpmu.ui;\nexport default ui;\nexport const { ")
	b.WriteString(strings.Join(uiLibraryNames, ", "))
	b.WriteString(" } = ui;\n")
	return b.String()
}

// uiLibraryShim stands in for the missing library: each of its names on wpmu.ui throws an error
// that says so, instead of "undefined is not a constructor". Assigning one replaces it.
func uiLibraryShim() string {
	var b strings.Builder
	b.WriteString("const ui = wpmu.ui;\nfor (const n of [")
	for i, n := range uiLibraryNames {
		if i > 0 {
			b.WriteString(",")
		}
		fmt.Fprintf(&b, "%q", n)
	}
	b.WriteString("]) {\n  if (n in ui) continue;\n  Object.defineProperty(ui, n, { configurable: true, enumerable: false,\n")
	fmt.Fprintf(&b, "    get() { throw new Error(\"wpmu.ui.\" + n + \": \" + %q); },\n", uiLibraryMissing)
	b.WriteString("    set(v) { Object.defineProperty(ui, n, { value: v, writable: true, configurable: true, enumerable: true }); } });\n}\n")
	return b.String()
}
