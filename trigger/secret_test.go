// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

import "testing"

func TestSecretLine(t *testing.T) {
	for _, line := range []string{"connect Bob hunter2", "CONNECT \"Long Name\" pw", "co bob pw", "cd bob pw", "ch bob pw", "create bob pw",
		"charcreate bob pw", "@password old=new", "@newpassword bob=pw", "password x", "look;;connect bob pw", "auth token123",
		"@pcreate Bob=hunter3"} {
		if !SecretLine(line, []string{"auth"}) {
			t.Error("not secret:", line)
		}
	}
	for _, line := range []string{"", "look", "connect guest", "say connect bob pw", "create sword", "@create a sword", "auth"} {
		if SecretLine(line, []string{"auth"}) {
			t.Error("secret:", line)
		}
	}
}
