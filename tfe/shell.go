// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import "strings"

// shellCmdLine is the Windows command line that runs cmd with the interpreter comspec: the program
// (quoted when its path has a space), then /d (no AutoRun commands), /s and /c with the command in
// quotes, which /s strips again, so the command reaches cmd.exe exactly as typed.
func shellCmdLine(comspec, cmd string) string {
	prog := comspec
	if strings.ContainsAny(prog, " \t") {
		prog = `"` + prog + `"`
	}
	return prog + ` /d /s /c "` + cmd + `"`
}
