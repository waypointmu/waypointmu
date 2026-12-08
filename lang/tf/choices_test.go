// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import "testing"

func TestChoices(t *testing.T) {
	var c Choices
	if v, held := c.Effective("w", "mudlet_push", "automatic"); v != "automatic" || held {
		t.Fatal("the start-up's own files are the player's", v, held)
	}
	c.Set("", "speech_packages", "deny")
	c.Arm()
	for _, k := range []struct {
		name, current, want string
		held                bool
	}{
		{"mudlet_push", "automatic", "never", true},
		{"mudlet_push", "", "never", false},
		{"gmcpplus_packages", "automatic", "ask", true},
		{"gmcpplus_packages", "never", "never", false}, // tightening is a script's too
		{"speech_packages", "", "deny", true},          // unsetting does not loosen
		{"speech_packages", "allow", "deny", true},
	} {
		if v, held := c.Effective("w", k.name, k.current); v != k.want || held != k.held {
			t.Errorf("%s=%q: %q %v", k.name, k.current, v, held)
		}
	}
	c.Typed("/set mudlet_push=auto")
	c.Typed("/set  gmcpplus_packages automatic")
	c.Typed("/worldset w mudlet_push=ask")
	c.Typed("/set speech_packages=allow%;/echo x") // not a literal value
	c.Typed("/eval /set speech_packages=allow")
	for _, k := range [][3]string{{"v", "mudlet_push", "automatic"}, {"w", "mudlet_push", "ask"},
		{"w", "gmcpplus_packages", "automatic"}, {"w", "speech_packages", "deny"}} {
		if v, _ := c.Effective(k[0], k[1], "automatic"); k[1] != "speech_packages" && v != k[2] {
			t.Errorf("%v: %q", k, v)
		}
		if v := c.Allowed(k[0], k[1]); k[1] == "speech_packages" && v != k[2] {
			t.Errorf("%v: %q", k, v)
		}
	}
	c.Typed("/worldset -r w mudlet_push")
	c.Typed("/unset speech_packages")
	if c.Allowed("w", "mudlet_push") != "automatic" || c.Allowed("w", "speech_packages") != "allow" {
		t.Error(c.Allowed("w", "mudlet_push"), c.Allowed("w", "speech_packages"))
	}
}
