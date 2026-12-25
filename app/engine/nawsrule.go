// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "sync"

// nawsRule is the width rule this client's interpreter gives the games of attached (relay-held)
// worlds, kept where any goroutine can read it: the link reports sizes from its own goroutine.
type nawsRule struct {
	mu    sync.Mutex
	fixed int      // NAWSWidth(0): the width %wrapsize fixes while %wrap is on, 0 when the window's columns rule
	subs  []func() // told when fixed changes
}

// refreshNAWS re-reads the interpreter's rule; notify tells the subscribers when it moved. On the loop.
func (e *Engine) refreshNAWS(notify bool) {
	v := e.in.NAWSWidth(0)
	e.naws.mu.Lock()
	moved := v != e.naws.fixed
	e.naws.fixed = v
	subs := append([]func(){}, e.naws.subs...)
	e.naws.mu.Unlock()
	if moved && notify {
		for _, f := range subs {
			f()
		}
	}
}

// attachedNAWS is the width told for a window cols wide under the rule as of the last change.
func (e *Engine) attachedNAWS(cols int) int {
	e.naws.mu.Lock()
	defer e.naws.mu.Unlock()
	if e.naws.fixed > 0 {
		return e.naws.fixed
	}
	return cols
}
