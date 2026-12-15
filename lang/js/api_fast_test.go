// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"reflect"
	"strings"
	"testing"
)

// The fast host path and the JSON path give the same results, errors and event arguments.
func TestFastHostPathSameAsJSON(t *testing.T) {
	g := newRig(t, nil)
	g.mustLoad("w", "f", `export function start() {
  const seen = [];
  const t = (n, f) => { try { seen.push(n + ":" + JSON.stringify(f())); } catch (e) { seen.push(n + "!" + e.message); } };
  t("has", () => wpmu.perm.has("lines"));
  t("hasObj", () => wpmu.perm.has({ toString() { return "lines"; } }));
  t("sup", () => typeof wpmu.supports("gmcp"));
  t("gag", () => wpmu.line.gag());
  t("text", () => wpmu.line.text());
  t("replace", () => wpmu.line.replace("x"));
  t("log", () => wpmu.log.info("hello"));
  t("undef", () => wpmu.log.info());
  wpmu.events.raise("scalars", "s", 1, 2.5, true, null, undefined, NaN, Infinity);
  wpmu.events.raise("objects", { a: [1, "b"] }, [3], "s");
  wpmu.events.raise("done", seen);
}`)
	r, ok := g.bus.find("scalars")
	if !ok {
		t.Fatal("scalars event not raised")
	}
	if want := []any{"s", 1.0, 2.5, true, nil, nil, nil, nil}; !reflect.DeepEqual(r.args, want) {
		t.Errorf("scalars = %#v, want %#v", r.args, want)
	}
	r, ok = g.bus.find("objects")
	if !ok || len(r.args) != 3 || r.args[2] != "s" {
		t.Fatalf("objects = %#v", r.args)
	}
	r, _ = g.bus.find("done")
	seen := r.args[0].([]any)
	var got []string
	for _, s := range seen {
		got = append(got, s.(string))
	}
	j := strings.Join(got, "\n")
	for _, w := range []string{"has:true", "sup:\"string\"", "gag!wpmu.line.gag: no current line", "text!wpmu.line.text: no current line", "replace!wpmu.line.replace: no current line", "log:", "undef:"} {
		if !strings.Contains(j, w) {
			t.Errorf("missing %q in:\n%s", w, j)
		}
	}
}
