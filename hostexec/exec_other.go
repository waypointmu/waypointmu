//go:build !unix

// SPDX-License-Identifier: GPL-3.0-or-later

package hostexec

import "os/exec"

// isolate: the program is killed at the deadline (exec.CommandContext); children it started are
// not tracked on this system.
func isolate(*exec.Cmd) {}
