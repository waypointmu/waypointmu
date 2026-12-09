// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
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

// wpmu.ui's classes come from cairn, the client's own JavaScript library, which runs in every realm:
// a script reaches them with no import and nothing to install.
func TestUIClassesComeFromCairn(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("w", "a", `export function start() {
  wpmu.events.raise("ok", typeof wpmu.ui.Window, typeof wpmu.ui.Label, typeof wpmu.ui.wm, typeof wpmu.ui.Bar);
}`)
	if a := raisedArgs(u.rig, "ok"); len(a) != 4 || a[0] != "function" || a[1] != "function" || a[2] != "object" || a[3] != "function" {
		t.Fatalf("classes: %v", u.bus.got)
	}
}

// The classes are cairn's: `import ... from "cairn"` gives the same ones.
func TestUIClassesAreCairns(t *testing.T) {
	u := newUIRig(t)
	u.mustLoad("w", "a", `import { Window, Label } from "cairn";
export function start() { wpmu.events.raise("same", Window === wpmu.ui.Window, Label === wpmu.ui.Label); }`)
	if a := raisedArgs(u.rig, "same"); len(a) != 2 || a[0] != true || a[1] != true {
		t.Fatalf("cairn: %v", u.bus.got)
	}
}

// There is no wpmu-ui library any more: cairn is the one.
func TestNoWpmuUIImport(t *testing.T) {
	u := newUIRig(t)
	_, err := u.load("w", "b", map[string]string{"main.js": `import { Window } from "wpmu-ui"; export function start() {}`})
	if err == nil || !strings.Contains(err.Error(), "only relative imports") {
		t.Fatalf("import: %v", err)
	}
}
