// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import "errors"

// SendSecret sends one line to a session's game as it is, for a password typed into a login box:
// it is not echoed, no script or hook sees it and no history keeps it. A phone app's login uses it.
func (e *Engine) SendSecret(id, text string) error {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil || !s.open() {
			err = errors.New("not connected")
			return
		}
		err = s.sendLine(text)
	})
	return err
}
