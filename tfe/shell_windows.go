// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import (
	"os"
	"os/exec"
	"syscall"
)

// shellCommand runs cmd with %COMSPEC% (cmd.exe when unset). The command line is passed as
// written: cmd.exe parses it itself, so Go's argument quoting must not touch it.
func shellCommand(cmd string) *exec.Cmd {
	comspec := os.Getenv("COMSPEC")
	if comspec == "" {
		comspec = "cmd.exe"
	}
	c := exec.Command(comspec)
	c.SysProcAttr = &syscall.SysProcAttr{CmdLine: shellCmdLine(comspec, cmd)}
	return c
}
