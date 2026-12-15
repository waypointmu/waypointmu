// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_nojs

package js

// Available reports whether this build runs JavaScript.
const Available = false

type noEngine struct{}

func defaultEngine() engine { return noEngine{} }

func (noEngine) newVM() (vm, error)       { return nil, ErrUnavailable }
func (noEngine) fingerprint() Fingerprint { return Fingerprint{Engine: "none", Build: "wpmu_nojs"} }
func (noEngine) bytecode() bool           { return false }
