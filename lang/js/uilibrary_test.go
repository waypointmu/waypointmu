// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"io/fs"
	"strings"
	"testing"
)

func raisedArgs(g *rig, name string) []any {
	for _, r := range g.bus.got {
		if r.name == name {
			return r.args
		}
	}
	return nil
}

// Without the wpmu-ui library a script that reaches for its classes, or imports it, is told to
// install it (25 4.5: it is never offered on a bare script).
func TestUILibraryMissing(t *testing.T) {
	u := newUIRigWith(t, func(o *Options) {
		o.Libraries = func(string) (fs.FS, bool) { return nil, false }
	})
	u.mustLoad("w", "a", `export function start() {
  try { new wpmu.ui.Window({ title: "x" }); wpmu.events.raise("made"); }
  catch (e) { wpmu.events.raise("err", String(e.message), typeof wpmu.ui._raw.mount); }
}`)
	args := raisedArgs(u.rig, "err")
	if len(args) != 2 || !strings.Contains(args[0].(string), "wpmu.ui.Window: the wpmu-ui library is not installed (/lib install wpmu-ui") || args[1] != "function" {
		t.Fatalf("missing class: %v", u.bus.got)
	}
	_, err := u.load("w", "b", map[string]string{"main.js": `import { Window } from "wpmu-ui"; export function start() {}`})
	if err == nil || !strings.Contains(err.Error(), "/lib install wpmu-ui") {
		t.Fatalf("import: %v", err)
	}
	// a script may still define its own on wpmu.ui
	u.mustLoad("w", "c", `wpmu.ui.Window = 5; export function start() { wpmu.events.raise("own", wpmu.ui.Window); }`)
	if a := raisedArgs(u.rig, "own"); len(a) != 1 || a[0] != float64(5) {
		t.Errorf("own: %v", a)
	}
}

// With it installed, import "wpmu-ui" gives wpmu.ui's classes.
func TestUILibraryImport(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("w", "a", `import ui, { Window } from "wpmu-ui";
export function start() { wpmu.events.raise("ok", typeof Window, ui === wpmu.ui); }`)
	if a := raisedArgs(u.rig, "ok"); len(a) != 2 || a[0] != "function" || a[1] != true {
		t.Fatalf("import: %v", u.bus.got)
	}
}
