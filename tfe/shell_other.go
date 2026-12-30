// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !windows

package tfe

import "os/exec"

func shellCommand(cmd string) *exec.Cmd { return exec.Command("/bin/sh", "-c", cmd) }
