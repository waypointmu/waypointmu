// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import (
	"strconv"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/perm"
)

// The engine has neutral names only. These give them the names that players' scripts and
// cairn-gtf use (gtfparser2 SEAM-APP-84). %wpmu_dialogs is not among them: it is the
// application's own list of window names, where %gtf_dialogs says only whether there are any.
var oldVars = []string{
	"front", "platform", "os", "terminal", "capabilities", "has_charset_menu",
	"clipboard", "reader", "keyboard", "own_editor",
}

// oldNames defines the earlier names. It runs before any library or script loads.
func (in *Interp) oldNames() {
	give := func(fn, old, name string) {
		expr := fn + "(" + strconv.Quote(old) + ", " + strconv.Quote(name) + ")"
		if _, err := in.e.Eval(expr, engine.Source{Channel: perm.Builtin, Path: "names"}); err != nil {
			in.Warnf("%s: %v", old, err)
		}
	}
	for _, n := range oldVars {
		give("var_alias", "wpmu_"+n, "gtf_"+n)
	}
	give("hook_alias", "WPMU_BOOT_DONE", "GTF_BOOT_DONE")
}
