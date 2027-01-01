// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import (
	"runtime"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

// SetKeyboard fills the platform variables of a phone or tablet. Scripts hear a change (KEYBOARD),
// and the script library then binds its keys once.
func (in *Interp) SetKeyboard(attached bool) {
	in.e.SetPlatform(engine.Platform{Kind: "mobile", OS: runtime.GOOS, NoKeyboard: !attached})
}
