// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build !js

package vfs

import "errors"

// ErrUnavailable is returned by OpenOPFS outside a browser.
var ErrUnavailable = errors.New("vfs: OPFS is only available in a browser (js/wasm)")

// OpenOPFS opens the origin's OPFS root. It exists on every build so callers can pick a backend
// uniformly; outside a browser it is unavailable and the caller falls back to a Mem FS.
func OpenOPFS(Options) (FS, error) { return nil, ErrUnavailable }
