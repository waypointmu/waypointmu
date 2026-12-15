// SPDX-License-Identifier: GPL-3.0-or-later

package js

import "errors"

// VM is the engine interface a host may implement: the same methods lang/js asks of its own engine
// (see the vm interface in engine.go for their contract).
type VM = vm

// ExternalEngine lets a host supply the JavaScript engine in place of the one this build was
// compiled with. The browser client uses it to run packages on the browser's own engine, one
// worker per package. Pass it as Options.Engine; desktop and terminal leave that nil.
type ExternalEngine struct {
	// NewVM makes the vm of one realm (one package).
	NewVM func() (VM, error)
	// Fingerprint names the engine build for the bytecode cache.
	Fingerprint Fingerprint
	// NoBytecode says the engine's Compile output is not bytecode a cache may keep (it is source or
	// a handle); the bytecode cache is then skipped.
	NoBytecode bool
}

func (e ExternalEngine) newVM() (vm, error) {
	if e.NewVM == nil {
		return nil, errors.New("js: ExternalEngine.NewVM is nil")
	}
	return e.NewVM()
}

func (e ExternalEngine) fingerprint() Fingerprint { return e.Fingerprint }

func (e ExternalEngine) bytecode() bool { return !e.NoBytecode }
