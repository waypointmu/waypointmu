// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"os"
	"strings"
	"testing"
)

// TestEval runs the Lua file named by $MUDLET_EVAL in a fresh layer and prints what it echoed and
// logged (a debugging aid; skipped when unset).
func TestEval(t *testing.T) {
	file := os.Getenv("MUDLET_EVAL")
	if file == "" {
		t.Skip("set MUDLET_EVAL to a Lua file")
	}
	code, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	rt, m, h := newTestLayer(t)
	_ = rt.Run(m.env, "eval", "=eval", string(code))
	for _, e := range h.echoed() {
		t.Logf("echo %q", e)
	}
	t.Logf("logs:\n%s", strings.Join(h.logs, "\n"))
}

// TestSpecFile runs one spec file named by $MUDLET_SPEC and prints every result (a debugging aid).
func TestSpecFile(t *testing.T) {
	file := os.Getenv("MUDLET_SPEC")
	if file == "" {
		t.Skip("set MUDLET_SPEC to a spec file name")
	}
	for _, r := range runSpecFile(t, file) {
		t.Logf("%s %s\n%s", r.status, r.name, firstLines(r.err, 8))
	}
}
