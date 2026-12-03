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
// A1): any charset LookupCharset knows ("cp437", "big5", "ISO 8859-7"); another non-UTF-8 name is
// taken as Latin-1, as it always was. TELNET CHARSET negotiation, when the game uses it, still
// decides afterwards.
func ApplyCharset(env *telnet.Env, name string) {
	if env == nil || CharsetIsUTF8(name) {
		return
	}
	cs, err := LookupCharset(name)
	if err != nil {
		cs = charsets["ISO-8859-1"]
	}
	setEnvCharset(env, cs, false)
}

// setEnvCharset records cs as env's charset. strict turns off the Latin-1 reading of bytes that
// are not valid UTF-8 (someone chose the charset; it is not a guess).
func setEnvCharset(env *telnet.Env, cs *Charset, strict bool) {
	env.Do(func(e *telnet.EnvInfo) {
		e.Charset, e.UTF8 = cs.name, cs.IsUTF8()
		if strict {
			e.StrictCharset = true
		}
	})
}

// UTF8 reports whether the connection's text is UTF-8 now (the effective charset: negotiated, else
// the world's setting, else UTF-8).
func (c *Conn) UTF8() bool { return c.env.Snapshot().UTF8 }

// Charset is the connection's effective charset name (canonical: one of Charsets()).
func (c *Conn) Charset() string { return c.charset().name }

// charset is the effective charset.
func (c *Conn) charset() *Charset { return EnvCharset(c.env) }

// EnvCharset is env's charset (UTF-8, or Latin-1 when not UTF-8, if env names none we know).
func EnvCharset(env *telnet.Env) *Charset {
	e := env.Snapshot()
	if cs, err := LookupCharset(e.Charset); err == nil {
		return cs
	}
	if e.UTF8 {
		return charsets["UTF-8"]
	}
	return charsets["ISO-8859-1"]
}

// SetEnvCharset is Conn.SetCharset for an Env a connection is not open on yet (an offline
// session's, kept for when it connects).
func SetEnvCharset(env *telnet.Env, name string) error {
	cs, err := LookupCharset(name)
	if err != nil {
		return err
	}
	setEnvCharset(env, cs, true)
	return nil
}

// SetCharset changes the connection's charset now (Mudlet's setServerEncoding, wpmu.session's
// setCharset): text received from here on is decoded in it, a character the old charset left
// incomplete becomes U+FFFD, and what is sent is encoded in it. A charset chosen this way is
// strict: bytes that are not valid UTF-8 are U+FFFD, not Latin-1. The game's TELNET CHARSET
// request may still change it later. Safe from any goroutine; text the reader has already decoded
// is not decoded again.
func (c *Conn) SetCharset(name string) error { return SetEnvCharset(c.env, name) }
