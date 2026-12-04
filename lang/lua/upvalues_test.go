// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// An error caught inside a function that keeps running must not cut its closures off from its
// locals, and a failed call must not leave its own upvalues open for later calls to share
// (gopher-lua before the fork's v1.1.4 did both; regression test through the engine's calls).
func TestErrorKeepsUpvaluesShared(t *testing.T) {
	r, _ := newRT(t, Options{})
	env := r.NewEnv("t")
	// run calls a function the way a trigger dispatch does: a nested engine call
	env.RawSetString("run", r.L.NewFunction(func(L *glua.LState) int {
		_, _ = r.Call(CallHandler, "t", "", L.CheckFunction(1))
		return 0
	}))
	src := `
local function body()
	local count = 0
	local inc = function() count = count + 1 end
	run(function() end)                 -- a nested call returns: the flag used to be cleared
	pcall(function() error("caught") end) -- an error caught while body keeps running
	run(inc)
	inc()
	pcall(error, {})                     -- a non-string error value
	run(inc)
	return count
end
seen = body()

-- a failed call's locals: closures made by the next call at the same depth are its own
local function failing()
	local x = 0
	local keep = function() x = x + 1 end
	error("boom")
end
pcall(failing)
local function fresh()
	local y = 0
	local inc = function() y = y + 1 end
	inc(); inc()
	return y
end
fresh_seen = fresh()
ok = xpcall(function() local z = 1; local f = function() return z end; error("x") end, function(e) return e end)

-- a closure a failed call stored (a busted finally) keeps the value its local had when the error
-- unwound the call, under xpcall too
local finals = {}
gm = "orig"
xpcall(function()
	local real = gm
	finals[#finals + 1] = function() gm = real end
	gm = "fake"
	error("assert failed")
end, function(e) return e end)
local a, b, c, d = {}, {}, {}, {}
for _, g in ipairs(finals) do g() end
restored = gm
`
	if err := r.Run(env, "t", "=t", src); err != nil {
		t.Fatal(err)
	}
	if n := env.RawGetString("seen"); n != glua.LNumber(3) {
		t.Errorf("the function's local saw %v of its closures' 3 increments", n)
	}
	if n := env.RawGetString("fresh_seen"); n != glua.LNumber(2) {
		t.Errorf("a fresh function's closures saw %v, want 2", n)
	}
	if env.RawGetString("ok") != glua.LFalse {
		t.Error("xpcall should report the error")
	}
	if v := env.RawGetString("restored"); v != glua.LString("orig") {
		t.Errorf("a stored closure of a failed call read %v, want the local's value \"orig\"", v)
	}
}
