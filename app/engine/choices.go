// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"

	"github.com/waypointmu/waypointmu/lang/tf"
)

// choices.go: the TF variables that say what a game or package may do are only as loose as the
// player chose (waypointmu lang/tf choices.go): in the startup files, the window's settings, or a
// /set the player typed. A script may make them stricter.

// armChoices ends the start-up: the values in force are the player's own.
func (e *Engine) armChoices() {
	if e.choices.Armed() {
		return
	}
	for _, n := range tf.ChoiceNames() {
		e.choices.Set("", n, e.in.Var(n))
	}
	e.choices.Arm()
}

// guardedVar is such a variable's value as it is in force.
func (e *Engine) guardedVar(name string) string {
	cur := e.in.Var(name)
	v, held := e.choices.Effective("", name, cur)
	if held {
		if k := name + "=" + cur; !e.heldSaid[k] {
			if e.heldSaid == nil {
				e.heldSaid = map[string]bool{}
			}
			e.heldSaid[k] = true
			e.echo(tf.HeldNotice(name, strings.TrimSpace(cur), v))
		}
	}
	return v
}
