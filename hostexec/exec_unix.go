//go:build unix

// SPDX-License-Identifier: GPL-3.0-or-later

package hostexec

import (
	"os/exec"
	"syscall"
)

// isolate puts the program in its own process group and kills the whole group when the time is up,
// so what it started does not outlive it.
func isolate(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	cmd.Cancel = func() error { return syscall.Kill(-cmd.Process.Pid, syscall.SIGKILL) }
}
