// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"strings"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

// CharsetIsUTF8 reports whether a world's encoding setting means UTF-8: "", "utf-8" and "utf8"
// (any case) do; every other name (latin1, iso-8859-1, ascii, cp437...) does not.
func CharsetIsUTF8(name string) bool {
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", "utf-8", "utf8":
		return true
	}
	return false
}

// ApplyCharset sets env from a world's encoding setting before the connection opens (docs/design/18,
// A1): a non-UTF-8 name makes the connection Latin-1, which is the only single-byte charset the
// connection encodes. TELNET CHARSET negotiation, when the game uses it, still decides afterwards.
func ApplyCharset(env *telnet.Env, name string) {
	if env == nil || CharsetIsUTF8(name) {
		return
	}
	env.Do(func(e *telnet.EnvInfo) { e.UTF8, e.Charset = false, "ISO-8859-1" })
}

// UTF8 reports whether the connection's text is UTF-8 now (the effective charset: negotiated, else
// the world's setting, else UTF-8).
func (c *Conn) UTF8() bool { return c.env.Snapshot().UTF8 }

// Charset is the connection's effective charset name ("UTF-8" or "ISO-8859-1").
func (c *Conn) Charset() string { return c.env.Snapshot().Charset }
