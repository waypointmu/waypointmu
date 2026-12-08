// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"testing"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// A layout's functions are what the entry module exports (GMCP+ 3.3.12), whichever file declares
// them; the entry is still evaluated once, from source and from the bytecode cache.
func TestCallExportFindsReExports(t *testing.T) {
	c := NewCache(t.TempDir(), nil)
	g := newRig(t, func(o *Options) { o.Cache = c })
	files := map[string]string{
		"main.js": `globalThis.runs = (globalThis.runs || 0) + 1;
export * from "./widgets/index.js";
export { start } from "./boot.js";
export { inner as renamed } from "./widgets/index.js";
function local() { return "local " + globalThis.runs; }`,
		"boot.js":          `export function start() { globalThis.started = true; }`,
		"widgets/index.js": `export * from "./deep.js"; export function inner() { return "inner"; } export const num = 1;`,
		"widgets/deep.js":  `export function deep(x) { return "deep " + x + " " + globalThis.started; }`,
	}
	for _, pass := range []string{"compiled", "cached"} {
		if _, err := g.load("w", "p", files); err != nil {
			t.Fatal(pass, err)
		}
		tg := Target{rt: g.rs.World("w")}
		for name, want := range map[string]string{"deep": "deep 7 true", "inner": "inner", "renamed": "inner", "local": "local 1"} {
			if v, err := tg.CallExport("w", "p", name, []any{7}); err != nil || v != want {
				t.Errorf("%s: %s: %v %v", pass, name, v, err)
			}
		}
		for _, name := range []string{"num", "absent", "toString"} {
			if _, err := tg.CallExport("w", "p", name, nil); !errors.Is(err, mpkg.ErrNoExport) {
				t.Errorf("%s: %s: %v", pass, name, err)
			}
		}
	}
}
