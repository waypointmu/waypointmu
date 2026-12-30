// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// savedpassword.go: passwords the application keeps (the OS keychain). The TF world table holds one
// once it has been used, for the login hooks and world_info(); /saveworld must not write it.

import (
	"strings"

	"github.com/waypointmu/waypointmu/tfe"
)

// keptPassword is a password of the application's, and what the world file holds for the world
// instead ("" none; a password only when wpmu wrote one there).
type keptPassword struct{ password, inFile string }

// SetSavedPasswords gives the engine the way to look up the password the application keeps for a
// world, by its TF name.
func (e *Engine) SetSavedPasswords(f func(world string) (password, inFile string, ok bool)) {
	_ = e.Do(func() { e.savedPassword = f })
}

// KeepPassword says that world is about to be connected with a password the application keeps.
func (e *Engine) KeepPassword(world, password, inFile string) {
	_ = e.Do(func() { e.rememberPassword(world, keptPassword{password, inFile}) })
}

// renameKept moves what is remembered about a world's password to its new name.
func (e *Engine) renameKept(old, name string) {
	k, ok := e.kept[strings.ToLower(old)]
	if !ok && e.savedPassword != nil { // known by its name only until now (carried over /restart)
		k.password, k.inFile, ok = e.savedPassword(old)
	}
	if ok {
		delete(e.kept, strings.ToLower(old))
		e.rememberPassword(name, k)
	}
}

func (e *Engine) rememberPassword(world string, k keptPassword) {
	if e.kept == nil {
		e.kept = map[string]keptPassword{}
	}
	e.kept[strings.ToLower(world)] = k
}

// saveWorldPassword is what /saveworld writes for w instead of a password the application keeps.
// The lookup also covers a world carried over /restart, which nothing here remembers.
func (e *Engine) saveWorldPassword(w tfe.World) (string, bool) {
	if k, ok := e.kept[strings.ToLower(w.Name)]; ok && k.password == w.Password {
		return k.inFile, true
	}
	if e.savedPassword != nil {
		if pw, inFile, ok := e.savedPassword(w.Name); ok && pw == w.Password {
			return inFile, true
		}
	}
	return "", false
}
