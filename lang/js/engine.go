// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"runtime/debug"
)

// ErrUnavailable is returned by every entry point of a wpmu_nojs build.
var ErrUnavailable = errors.New("js: JavaScript is not available in this build (wpmu_nojs)")

// vm is the small engine interface lang/js needs from a JavaScript engine. The default build
// implements it over go-quickjs (engine_goqjs.go); the wpmu_qjs_modernc tag selects modernc.org/quickjs
// (engine_quickjs.go); keeping it this small lets
// a cgo engine (buke/quickjs-go) replace it later without touching the binding.
//
// A vm is owned by the engine loop: every method except Interrupt runs on the loop.
type vm interface {
	// SetMemoryLimit sets the exact ceiling of the engine's allocator, in bytes (0 = none).
	SetMemoryLimit(n int64)
	// Interrupt stops the running evaluation; safe from any goroutine (the watchdog calls it).
	Interrupt()
	// Host installs one global function taking and returning JSON text (or "" for undefined).
	Host(name string, fn func(args []any) (any, error)) error
	// Compile compiles an ES module from source to bytecode. name is used in stack traces.
	Compile(src, name string) ([]byte, error)
	// RunModule evaluates compiled module bytecode (only bytecode this process compiled).
	RunModule(bc []byte) error
	// Eval evaluates global (non-module) code, for the prelude.
	Eval(src string) error
	// Call calls a global function with plain Go arguments (strings, numbers, bools).
	Call(fn string, args ...any) (any, error)
	// Jobs runs pending promise jobs (microtasks).
	Jobs() error
	// Loader sets how module specifiers resolve and load (imports inside a package).
	Loader(normalize func(base, name string) (string, error), load func(name string) (string, error))
	Close() error
}

// engine creates vms and names the exact engine build for the bytecode cache.
type engine interface {
	newVM() (vm, error)
	fingerprint() Fingerprint
	// bytecode reports whether Compile's output is real bytecode that outlives the vm and can be
	// cached on disk. When false the Cache is skipped, with no warning.
	bytecode() bool
}

// moduleVersion reports a dependency's module version from the build info ("unknown" if absent).
func moduleVersion(path string) string {
	if bi, ok := debug.ReadBuildInfo(); ok {
		for _, d := range bi.Deps {
			if d.Path == path {
				if d.Replace != nil {
					return d.Replace.Version
				}
				return d.Version
			}
		}
	}
	return "unknown"
}
