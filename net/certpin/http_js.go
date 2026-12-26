// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

//go:build js

package certpin

import "context"

// Probe: a browser checks certificates itself and lets no program see them.
func (s *Store) Probe(context.Context, string, string) *Error { return nil }
