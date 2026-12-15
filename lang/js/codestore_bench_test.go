// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"fmt"
	"testing"

	quickjs "github.com/go-quickjs/go-quickjs"
)

// flushModuleCache pushes every module out of go-quickjs's bounded in-memory cache (256 entries,
// random eviction when full) by compiling thousands of small distinct modules with the store off,
// so that the next load is what a new process does. Not timed.
var flushSeq int

func flushModuleCache(b *testing.B, st CodeStore) {
	quickjs.SetCodeStore(nil)
	rt := quickjs.New()
	for i := 0; i < 4000; i++ {
		flushSeq++
		if _, err := rt.EvalModule(fmt.Sprintf("<flush%d>", i), fmt.Sprintf("export const f = %d;", flushSeq)); err != nil {
			b.Fatal(err)
		}
	}
	rt.Close()
	if st != nil {
		quickjs.SetCodeStore(st)
	}
}

// BenchmarkLoadLCARSStore is BenchmarkLoadLCARS in the states of a package load in a process:
//
//	cold-nostore   first load in the process, no store: parse and compile
//	store-miss     first load, store empty: compile, then encode and write (all functions are compiled)
//	store-hit      first load in a new process, store filled: decode lazily, no parse or compile
//	memory-hit     the package's modules are in the in-memory cache already
//
// The in-memory cache is flushed (not timed) before each iteration of the first three.
// Run: go test -run x -bench LoadLCARSStore -count 5 ./lang/js/
func BenchmarkLoadLCARSStore(b *testing.B) {
	b.Cleanup(func() { quickjs.SetCodeStore(nil) })
	run := func(b *testing.B, mk func(b *testing.B) CodeStore, flush, prefill bool) {
		st := mk(b)
		u := newUIRigWith(b, func(o *Options) { o.CodeStore = st })
		quickjs.SetCodeStore(st)
		if prefill {
			u.mustLoad("fs", "ops", lcarsOps)
		}
		b.ReportAllocs()
		for i := 0; i < b.N; i++ {
			if flush {
				b.StopTimer()
				flushModuleCache(b, st)
				if st != nil && !prefill {
					st = mk(b) // an empty store for each load
					quickjs.SetCodeStore(st)
				}
				b.StartTimer()
			}
			u.mustLoad("fs", "ops", lcarsOps)
		}
	}
	none := func(*testing.B) CodeStore { return nil }
	dir := func(b *testing.B) CodeStore { return newDirCodeStore(b.TempDir(), 0) }
	b.Run("cold-nostore", func(b *testing.B) { run(b, none, true, false) })
	b.Run("store-miss", func(b *testing.B) { run(b, dir, true, false) })
	b.Run("store-hit", func(b *testing.B) { run(b, dir, true, true) })
	b.Run("memory-hit", func(b *testing.B) { run(b, none, false, true) })
}
