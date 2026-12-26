// SPDX-License-Identifier: GPL-3.0-or-later

package head

// Input modes: a package offers prefixes for the input line (SAY, OOC) as data. The player picks
// one and the client puts its prefix in front of what they send; the package never sees the line.

// InputMode is one mode. Prefix is literal text; "{name}" in it stands for one word the player gives.
type InputMode struct {
	ID     string `json:"id"`
	Label  string `json:"label"`
	Prefix string `json:"prefix"`
}

// InputModeSet is one package's modes in a world.
type InputModeSet struct {
	Package     string      `json:"package"`
	Modes       []InputMode `json:"modes"`
	Placeholder string      `json:"placeholder,omitempty"`
}

// InputModes is what an InputLine that can draw modes also does.
type InputModes interface {
	// SetModes replaces owner's modes in world (none: they are gone).
	SetModes(world, owner string, modes []InputMode)
	// SetPlaceholder sets the empty input line's hint that goes with owner's modes.
	SetPlaceholder(world, owner, text string)
	// SelectCommandMode puts world's input line back to plain commands. There is no call the other
	// way: only the player enters a mode.
	SelectCommandMode(world, owner string)
}
