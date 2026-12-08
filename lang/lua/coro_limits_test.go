// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"reflect"
	"runtime"
	"strings"
	"testing"
	"time"

	glua "github.com/waypointmu/gopher-lua"
)

// Lua running in a coroutine a script made counts against the budget of the call that resumes
// it, instructions and heap growth alike, as Lua on the script's own thread does. This takes a
// gopher-lua whose coroutines run under the resumer's context.

// The work that must trip each limit. It ends on its own, so a limit that is not enforced fails
// the test instead of hanging it.
var coroLimits = []struct {
	name string
	opts Options
	work string
	want error
}{
	{"instructions", Options{MaxInstructions: 100_000},
		`for i = 1, 3000000 do end`, ErrBudget},
	{"heap", Options{MaxInstructions: -1},
		`local keep = {} for i = 1, 600000 do keep[i] = {i} end`, ErrMemory},
}

func coroRT(t *testing.T, o Options) (*Runtime, *fakeHost) {
	t.Helper()
	r, h := newRT(t, wall(t, 30*time.Second, o))
	r.SetPackageMemory("pkg:a", 16<<20)
	r.SetPackageMemory("pkg:b", 16<<20)
	return r, h
}

// coroEnv runs src as the load code of package id and returns its environment.
func coroEnv(t *testing.T, r *Runtime, id, src string) *glua.LTable {
	t.Helper()
	env := r.NewEnv("pkg:" + id)
	if err := r.Run(env, "pkg:"+id, "pkg:"+id+"/init.lua", src); err != nil {
		t.Fatalf("load %s: %v", id, err)
	}
	return env
}

// A call's heap growth is measured from the heap as it starts, garbage included, so these tests
// collect first: what an earlier case left behind would hide the growth.
func coroCall(r *Runtime, id string, env *glua.LTable, fn string) (glua.LValue, error) {
	runtime.GC()
	return r.Call(CallHandler, "pkg:"+id, "", env.RawGetString(fn).(*glua.LFunction))
}

func wantTrip(t *testing.T, err, want error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want.Error()) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestCoroutineLimits(t *testing.T) {
	shapes := []struct{ name, run string }{
		{"resume", `coroutine.resume(coroutine.create(work))`},
		{"wrap", `coroutine.wrap(work)()`},
		{"nested", `coroutine.wrap(function() coroutine.resume(coroutine.create(function() coroutine.wrap(work)() end)) end)()`},
		{"after a yield", `local co = coroutine.wrap(function() coroutine.yield() work() end) co() co()`},
		{"error swallowed", `for i = 1, 3 do pcall(coroutine.wrap(work)) coroutine.resume(coroutine.create(work)) end`},
		{"in pcall in a coroutine", `coroutine.wrap(function() pcall(work) work() end)()`},
	}
	for _, lim := range coroLimits {
		for _, s := range shapes {
			t.Run(lim.name+"/"+s.name, func(t *testing.T) {
				r, _ := coroRT(t, lim.opts)
				env := coroEnv(t, r, "a", "local function work() "+lim.work+" end\nfunction run() "+s.run+" end")
				_, err := coroCall(r, "a", env, "run")
				wantTrip(t, err, lim.want)
			})
		}
	}
}

// A coroutine made in one call (here, the load code) and resumed in later ones, by its own
// package or another's, runs under the budget of the call resuming it.
func TestCoroutineLimitsAcrossCalls(t *testing.T) {
	for _, lim := range coroLimits {
		src := `local function work() ` + lim.work + ` end
		co = coroutine.create(function() coroutine.yield() work() end)
		assert(coroutine.resume(co))
		function run() assert(coroutine.resume(co)) end`
		t.Run(lim.name+"/same package", func(t *testing.T) {
			r, _ := coroRT(t, lim.opts)
			_, err := coroCall(r, "a", coroEnv(t, r, "a", src), "run")
			wantTrip(t, err, lim.want)
		})
		t.Run(lim.name+"/another package", func(t *testing.T) {
			r, _ := coroRT(t, lim.opts)
			a := coroEnv(t, r, "a", src)
			b := coroEnv(t, r, "b", `function run() assert(coroutine.resume(co)) end`)
			b.RawSetString("co", a.RawGetString("co"))
			_, err := coroCall(r, "b", b, "run")
			wantTrip(t, err, lim.want)
		})
	}
}

// A script that waits resumes under a fresh budget, which also covers the coroutines it makes
// after the wait and the ones it made before.
func TestCoroutineLimitsAfterWait(t *testing.T) {
	shapes := []struct{ name, run string }{
		{"made after", `wpmu.sleep(10) coroutine.wrap(work)()`},
		{"made before", `local co = coroutine.wrap(function() coroutine.yield() work() end) co() wpmu.sleep(10) co()`},
		{"the script itself", `wpmu.sleep(10) work()`},
	}
	for _, lim := range coroLimits {
		for _, s := range shapes {
			t.Run(lim.name+"/"+s.name, func(t *testing.T) {
				o := lim.opts
				r, h := newRT(t, o) // no wall limit: the fake clock drives the wait
				mustLoad(t, r, "local function work() "+lim.work+` end
				  wpmu.trigger{match = "go", fn = function() `+s.run+` wpmu.send("not stopped") end}`)
				r.SetPackageMemory("t", 16<<20)
				r.OnLine("w", line("go"), true)
				runtime.GC()
				h.advance(time.Second)
				errs := h.errorsLogged()
				if len(h.sends) != 0 || len(errs) != 1 || !strings.Contains(errs[0], lim.want.Error()) {
					t.Fatalf("sent %v, errors %q, want %v", sentTexts(h), errs, lim.want)
				}
			})
		}
	}
}

// Within its limits a coroutine lives across calls and waits: each resume goes on where it
// yielded. The budget of the call that made it is over and does not stop it.
func TestCoroutineAcrossCallsWithinLimits(t *testing.T) {
	r, h := newRT(t, Options{MaxInstructions: 100_000})
	mustLoad(t, r, `local gen = coroutine.wrap(function() for i = 1, 100 do coroutine.yield(i) end end)
	  local first = gen()
	  wpmu.trigger{match = "go", fn = function()
	    wpmu.send(first .. " " .. gen())
	    wpmu.sleep(10)
	    wpmu.send(tostring(gen()))
	  end}`)
	r.OnLine("w", line("go"), true)
	h.advance(time.Second)
	r.OnLine("w", line("go"), true)
	h.advance(time.Second)
	want := []string{"1 2", "3", "1 4", "5"}
	if got := sentTexts(h); !reflect.DeepEqual(got, want) || len(h.errorsLogged()) != 0 {
		t.Fatalf("got %v, want %v, errors %q", got, want, h.errorsLogged())
	}
}
