// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

// SetGplusCompact says the window has no room for a whole screen (a phone, a narrow or upright
// window): widgets are shown instead, without changing what the player chose.
func (e *Engine) SetGplusCompact(compact bool) error {
	return e.Do(func() {
		if e.plus.compact == compact {
			return
		}
		e.plus.compact = compact
		if e.plus.c != nil {
			e.plus.c.SetCaps(e.gplusCaps())
		}
	})
}
