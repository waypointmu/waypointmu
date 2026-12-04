// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// TestNestedCallRunaway: a Go function that calls back into Lua which calls the Go function again
// (Mudlet's expandAlias of an alias that expands into itself, swallowing the error as Mudlet's
// alias processing does) used to run gopher-lua's call stack out inside a nested PCall, which left
// the state without a current frame: a later call panicked with a nil pointer. Nested calls past
// the limit are refused with a clean error and the state stays usable.
func TestNestedCallRunaway(t *testing.T) {
	r, _ := newRT(t, Options{})
	env := r.NewEnv("t")
	depth, deepest := 0, 0
	var firstErr string
	env.RawSetString("again", r.L.NewFunction(func(L *glua.LState) int {
		fn := env.RawGetString("f").(*glua.LFunction)
		depth++
		deepest = max(deepest, depth)
		_, err := r.Call(CallHandler, "t", "", fn)
		depth--
		if err != nil && firstErr == "" {
			firstErr = err.Error()
		}
		return 0
	}))
	src := `
fired = 0
function f() fired = fired + 1; again() end
ok, err = xpcall(function() again() end, function(e) return string.format("%s", tostring(e)) end)
after = select("#", pcall(function() return 1, 2 end))
`
	if err := r.Run(env, "t", "=t", src); err != nil {
		t.Fatalf("run: %v", err)
	}
	if env.RawGetString("ok") != glua.LTrue {
		t.Fatalf("the outer call should finish (errors are swallowed), got ok=%v err=%v", env.RawGetString("ok"), env.RawGetString("err"))
	}
	if !strings.Contains(firstErr, "nested") {
		t.Errorf("want a nested-call error, got %q", firstErr)
	}
	if n := env.RawGetString("after"); n != glua.LNumber(3) {
		t.Errorf("state broken after the runaway: pcall returned %v values", n)
	}
	if deepest > maxNested+1 {
		t.Errorf("nested %d deep, past the limit %d", deepest, maxNested)
	}
	if err := r.Run(env, "t", "=t2", `x = 1 + 1`); err != nil || env.RawGetString("x") != glua.LNumber(2) {
		t.Fatalf("runtime unusable after a runaway: %v", err)
	}
}
