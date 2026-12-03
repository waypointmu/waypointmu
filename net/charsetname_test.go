// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func TestCharsetIsUTF8(t *testing.T) {
	for name, want := range map[string]bool{"": true, "UTF-8": true, "utf8": true, "latin1": false, "ISO-8859-1": false, "ascii": false} {
		if got := CharsetIsUTF8(name); got != want {
			t.Errorf("CharsetIsUTF8(%q) = %v", name, got)
		}
	}
}

func TestApplyCharset(t *testing.T) {
	env := telnet.NewEnv()
	ApplyCharset(env, "utf-8")
	if !env.Snapshot().UTF8 {
		t.Fatal("utf-8 world turned latin1")
	}
	ApplyCharset(env, "latin1")
	if s := env.Snapshot(); s.UTF8 || s.Charset != "ISO-8859-1" {
		t.Fatalf("latin1 world: %+v", s)
	}
	ApplyCharset(nil, "latin1") // no panic
}
