// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"strings"

	"github.com/waypointmu/waypointmu/net/telnet"
)

// CharsetAuto is the encoding setting that lets the connection find its charset itself.
const CharsetAuto = "auto"

// CharsetIsAuto reports whether a world's encoding setting leaves the charset to the connection:
// "" and "auto" (any case), and exactly "UTF-8", which is what TinyFugue's %default_charset puts in
// a world nobody set an encoding for. (A UTF-8 chosen on purpose is spelled "utf-8".)
func CharsetIsAuto(name string) bool {
	if name == "UTF-8" {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "", CharsetAuto:
		return true
	}
	return false
}

// CharsetIsUTF8 reports whether a world's encoding setting means UTF-8 to start with: automatic
// (which starts as UTF-8), "utf-8" and "utf8" (any case); every other name (latin1, iso-8859-1,
// ascii, cp437...) does not.
func CharsetIsUTF8(name string) bool {
	if CharsetIsAuto(name) {
		return true
	}
	switch strings.ToLower(strings.TrimSpace(name)) {
	case "utf-8", "utf8":
		return true
	}
	return false
}

// ApplyCharset sets env from a world's encoding setting before the connection opens (docs/design/18,
// A1). Automatic starts as UTF-8 and lets TELNET CHARSET negotiation, then the bytes the game
// sends, decide (Conn.decodeText). Any other name is the player's override: any charset
// LookupCharset knows ("cp437", "big5", "ISO 8859-7"), another name taken as Latin-1 as it always
// was. An override is used until the game negotiates a charset it offers the override in, and
// wins that negotiation when it is on offer; it also stops detection.
func ApplyCharset(env *telnet.Env, name string) {
	if env == nil {
		return
	}
	if CharsetIsAuto(name) {
		env.Do(func(e *telnet.EnvInfo) {
			e.Charset, e.UTF8, e.PrefCharset, e.CharsetSource, e.StrictCharset = "UTF-8", true, "", telnet.CharsetDefault, false
		})
		return
	}
	cs, err := LookupCharset(name)
	if err != nil {
		cs = charsets["ISO-8859-1"]
	}
	setEnvCharset(env, cs, false, telnet.CharsetOverride)
}

// setEnvCharset records cs as env's charset, chosen by the player (the override). strict turns off
// the Latin-1 reading of bytes that are not valid UTF-8 (someone chose the charset; it is not a
// guess).
func setEnvCharset(env *telnet.Env, cs *Charset, strict bool, source string) {
	env.Do(func(e *telnet.EnvInfo) {
		e.Charset, e.UTF8, e.PrefCharset, e.CharsetSource = cs.name, cs.IsUTF8(), cs.name, source
		if strict {
			e.StrictCharset = true
		}
	})
}

// UTF8 reports whether the connection's text is UTF-8 now (the effective charset: negotiated, else
// the world's setting, else UTF-8).
func (c *Conn) UTF8() bool { return c.env.Snapshot().UTF8 }

// CharsetSource is how Charset was found (telnet.CharsetNegotiated, CharsetDetected, CharsetOverride,
// CharsetChosen or CharsetDefault).
func (c *Conn) CharsetSource() string {
	if s := c.env.Snapshot().CharsetSource; s != "" {
		return s
	}
	return telnet.CharsetDefault
}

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
	if strings.EqualFold(strings.TrimSpace(name), CharsetAuto) { // back to finding it out
		ApplyCharset(env, CharsetAuto)
		return nil
	}
	cs, err := LookupCharset(name)
	if err != nil {
		return err
	}
	setEnvCharset(env, cs, true, telnet.CharsetChosen)
	return nil
}

// SetCharset changes the connection's charset now (Mudlet's setServerEncoding, wpmu.session's
// setCharset): text received from here on is decoded in it, a character the old charset left
// incomplete becomes U+FFFD, and what is sent is encoded in it. A charset chosen this way is
// strict: bytes that are not valid UTF-8 are U+FFFD, not Latin-1. It is also the charset a
// later TELNET CHARSET request is answered with when the game offers it; "auto" goes back to
// negotiating and detecting. Safe from any goroutine; text the reader has already decoded
// is not decoded again.
func (c *Conn) SetCharset(name string) error { return SetEnvCharset(c.env, name) }

// CharsetMenuMaySet reports whether answering a game's character set menu may switch a connection to
// name: setting is the world's encoding setting and chosen what was picked for this connection (""
// if nothing). A charset somebody chose is never replaced by another.
func CharsetMenuMaySet(setting, chosen string, cs *Charset) bool {
	if chosen != "" && !strings.EqualFold(chosen, CharsetAuto) {
		setting = chosen
	} else if strings.EqualFold(chosen, CharsetAuto) || CharsetIsAuto(setting) {
		return true
	}
	have, err := LookupCharset(setting)
	return err == nil && have == cs
}
