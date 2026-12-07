// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"runtime"
	"strings"
	"testing"
	"time"

	glua "github.com/waypointmu/gopher-lua"
)

// callFresh runs a package call after a collection, so the call's heap baseline (taken when the
// budget starts) is not inflated by garbage from earlier tests. Production calls do not collect.
func callFresh(t *testing.T, r *Runtime, f *glua.LFunction, owner string) (glua.LValue, error) {
	t.Helper()
	runtime.GC()
	return r.Call(CallHandler, owner, "", f)
}

// pkgCall defines src in a package's own environment (owner "pkg:<id>") and returns the function
// named fn from it, ready for Call.
func pkgCall(t *testing.T, r *Runtime, id, src, fn string) (*glua.LFunction, string) {
	t.Helper()
	owner := "pkg:" + id
	env := r.NewEnv(owner)
	if err := r.Run(env, owner, owner+"/init.lua", src); err != nil {
		t.Fatalf("define %s: %v", id, err)
	}
	f, ok := env.RawGetString(fn).(*glua.LFunction)
	if !ok {
		t.Fatalf("%s: no function %q", id, fn)
	}
	return f, owner
}

// A package whose call allocates past its own cap is stopped with ErrMemory, and the engine keeps
// running: the next package's call and a fresh call of the same package still work.
func TestPackageOverCapIsStopped(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:hog", 16<<20)

	hog, ho := pkgCall(t, r, "hog", `function run() local t = {} for i = 1, 3000000 do t[i] = {i} end return #t end`, "run")
	_, err := r.Call(CallHandler, ho, "", hog)
	if err == nil || !strings.Contains(err.Error(), ErrMemory.Error()) {
		t.Fatalf("over-cap package: err = %v, want heap growth limit", err)
	}

	ok, oo := pkgCall(t, r, "ok", `function run() return 40 + 2 end`, "run")
	v, err := r.Call(CallHandler, oo, "", ok)
	if err != nil || v != glua.LNumber(42) {
		t.Fatalf("engine after a stopped package: v=%v err=%v", v, err)
	}
	if _, err := r.Call(CallHandler, ho, "", hog); err == nil {
		t.Fatal("the hog ran again without tripping its cap")
	}
}

// A package under its cap is unaffected, and a package with a larger cap than the world default
// keeps what the default would stop.
func TestPackageUnderCapUnaffected(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:small", 64<<20) // explicit cap, well above the work
	f, o := pkgCall(t, r, "small", `function run() local t = {} for i = 1, 20000 do t[i] = {i} end return #t end`, "run")
	v, err := r.Call(CallHandler, o, "", f)
	if err != nil || v != glua.LNumber(20000) {
		t.Fatalf("under-cap package: v=%v err=%v", v, err)
	}
	if got := r.PackageMemory("pkg:small"); got != 64<<20 {
		t.Fatalf("PackageMemory = %d", got)
	}
	if got := r.PackageMemory("pkg:none"); got != r.opts.MaxHeapGrowth {
		t.Fatalf("default PackageMemory = %d, want world default %d", got, r.opts.MaxHeapGrowth)
	}
}

// The cap is per package: the same allocation (about 12 MiB live) trips an 8 MiB package and passes
// under the 64 MiB world default.
func TestPackageCapIsPerPackage(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:tight", 8<<20)
	const big = `function run() local t = {} for i = 1, 1000000 do t[i] = {i, i} end return #t end`
	const small = `function run() local t = {} for i = 1, 300000 do t[i] = {i, i} end return #t end`
	tight, to := pkgCall(t, r, "tight", big, "run")
	loose, lo := pkgCall(t, r, "loose", small, "run")
	if _, err := callFresh(t, r, tight, to); err == nil {
		t.Fatal("tight package passed its 8 MiB cap")
	}
	if v, err := callFresh(t, r, loose, lo); err != nil || v != glua.LNumber(300000) {
		t.Fatalf("loose package: v=%v err=%v", v, err)
	}
}

// Clearing the override (zero) returns the package to the world default; a negative value
// disables the cap for it.
func TestPackageCapOverrideRemoved(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:p", 16<<20)
	r.SetPackageMemory("pkg:p", 0)
	if got := r.PackageMemory("pkg:p"); got != r.opts.MaxHeapGrowth {
		t.Fatalf("after clearing, PackageMemory = %d", got)
	}
	r.SetPackageMemory("pkg:p", -1)
	f, o := pkgCall(t, r, "p", `function run() local t = {} for i = 1, 300000 do t[i] = {i, i} end return #t end`, "run")
	if _, err := r.Call(CallHandler, o, "", f); err != nil {
		t.Fatalf("disabled cap still stopped the package: %v", err)
	}
}

// Live data built by string concatenation (each step a new, larger string kept alive) is caught too;
// table growth is covered above. A single concatenation that doubles a string in one instruction
// is not bounded by this cap (see the report notes): the check runs between instructions.
func TestPackageCapCatchesConcatGrowth(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:cat", 8<<20)
	f, o := pkgCall(t, r, "cat", `function run() local keep = {} local s = "" for i = 1, 8000 do s = s .. "x" keep[i] = s .. string.rep("y", 4000) end return #keep end`, "run")
	if _, err := callFresh(t, r, f, o); err == nil {
		t.Fatal("string concatenation growth passed the cap")
	}
}

// A few instructions that each double a string are stopped for memory at once, long before the
// wall clock and before the instruction count that samples the heap.
func TestStringDoublingIsStoppedForMemory(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1}))
	r.SetPackageMemory("pkg:double", 16<<20)
	f, o := pkgCall(t, r, "double", `function run() local s = "x" while true do s = s .. s end end`, "run")
	if _, err := r.Call(CallHandler, o, "", f); err == nil || !strings.Contains(err.Error(), ErrMemory.Error()) {
		t.Fatalf("got %v", err)
	}
}
