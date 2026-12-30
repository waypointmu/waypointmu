// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"strings"
	"testing"
)

// The window tells the engine what the input box holds on every keystroke. For a game held on a
// player's own relay that report once went to the game as a line each time.
func TestTheInputBoxIsNotSentToARelaysGame(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	b, err := Start(t.TempDir(), "1.2.3", &keychain{m: map[string]string{}}, &heard{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	const args = `{"session":"@nowhere/s1","text":"say hel"}`
	// a line for a relay that is not there is an error, so a report that sent would be one too
	if got := b.Call("input", args); !strings.Contains(got, `"error"`) {
		t.Fatalf("input: %s", got)
	}
	if got := b.Call("inputText", args); strings.Contains(got, `"error"`) {
		t.Fatalf("the input box was sent as a line: %s", got)
	}
}
