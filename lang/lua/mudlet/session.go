// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/net/telnet"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// The session functions are thin wrappers over the Client API's session capability
// (lua.SessionHost: net charsets, net.Loopback, session disconnect; docs/design/03, session).

// mudletEncoding spells a canonical charset name the way Mudlet lists it ("ISO-8859-1" is
// "ISO 8859-1").
func mudletEncoding(name string) string {
	if rest, ok := strings.CutPrefix(name, "ISO-8859-"); ok {
		return "ISO 8859-" + rest
	}
	return name
}

// mudletEncodings is getServerEncodingsList: ASCII, then every other charset, in Mudlet's names.
func mudletEncodings() []string {
	names := net.Charsets()
	out := make([]string, len(names))
	for i, n := range names {
		out[i] = mudletEncoding(n)
	}
	return out
}

// sessionHost is the client's session (nil: none).
func (m *Layer) sessionHost() lua.SessionHost { return m.r.SessionHostOf() }

// serverEncoding is the session's charset in Mudlet's name ("UTF-8" without a session).
func (m *Layer) serverEncoding() string {
	if sh := m.sessionHost(); sh != nil {
		return mudletEncoding(sh.Charset(m.world()))
	}
	return "UTF-8"
}

// charset is the session's charset (UTF-8 without a session).
func (m *Layer) charset() *net.Charset {
	name := "UTF-8"
	if sh := m.sessionHost(); sh != nil {
		name = sh.Charset(m.world())
	}
	cs, err := net.LookupCharset(name)
	if err != nil {
		cs, _ = net.LookupCharset("UTF-8")
	}
	return cs
}

func (m *Layer) installSession() {
	m.fn("getServerEncoding", func(L *glua.LState) int {
		L.Push(glua.LString(m.serverEncoding()))
		return 1
	})
	m.fn("getServerEncodingsList", func(L *glua.LState) int {
		t := L.NewTable()
		for _, n := range mudletEncodings() {
			t.Append(glua.LString(n))
		}
		L.Push(t)
		return 1
	})
	m.fn("setServerEncoding", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString && L.Get(1).Type() != glua.LTNumber {
			L.RaiseError("setServerEncoding: bad argument #1 type (newEncoding as string expected, got %s!)", L.Get(1).Type().String())
		}
		name := L.ToString(1)
		if name == "" {
			name = "ASCII"
		}
		// Mudlet takes only the names it lists, spelled as it lists them
		list := mudletEncodings()
		known := false
		for _, n := range list {
			if n == name {
				known = true
				break
			}
		}
		if !known {
			return warn(L, false, "Encoding \"%s\" does not exist;\nuse one of the following:\n\"%s\".", name, strings.Join(list, "\", \""))
		}
		sh := m.sessionHost()
		if sh == nil {
			return warn(L, false, "setServerEncoding: %s", lua.ErrNoSession)
		}
		if err := sh.SetCharset(m.world(), name); err != nil {
			return warn(L, false, "%s", err)
		}
		m.send.encWarned = false // cTelnet::setEncoding re-arms the warning
		return pushTrue(L)
	})
	m.fn("getCharacterName", func(L *glua.LState) int {
		if sh := m.sessionHost(); sh != nil {
			if n := sh.CharacterName(m.world()); n != "" {
				L.Push(glua.LString(n))
				return 1
			}
		}
		L.Push(glua.LNil)
		L.Push(glua.LString("no character name set"))
		return 2
	})
	m.fn("getNetworkLatency", func(L *glua.LState) int {
		var sec float64
		if sh := m.sessionHost(); sh != nil {
			sec = sh.Latency(m.world()).Seconds()
		}
		L.Push(glua.LNumber(sec))
		return 1
	})
	m.fn("disconnect", func(L *glua.LState) int {
		if sh := m.sessionHost(); sh != nil {
			_ = sh.Disconnect(m.world())
		}
		return 0
	})
	m.fn("feedTelnet", func(L *glua.LState) int {
		if L.Get(1).Type() != glua.LTString && L.Get(1).Type() != glua.LTNumber {
			L.RaiseError("feedTelnet: bad argument #1 type (imitation game server data as string expected, got %s!)", L.Get(1).Type().String())
		}
		raw := []byte(L.ToString(1))
		if len(raw) == 0 {
			// the special case that reports the code table's version
			L.Push(glua.LTrue)
			L.Push(glua.LString(fmt.Sprintf("feedTelnet: using table version %d", telnet.CodesVersion)))
			return 2
		}
		sh := m.sessionHost()
		if sh == nil {
			L.Push(glua.LNil)
			L.Push(glua.LString("feedTelnet: refused, telnet connection socket is not in the unconnected state"))
			return 2
		}
		err := sh.Feed(m.world(), telnet.ParseCodes(raw))
		switch {
		case err == nil:
			return pushTrue(L)
		case errors.Is(err, net.ErrFeedLoop):
			who := "a trigger"
			if m.curTrig != "" {
				who = "trigger '" + m.curTrig + "'"
			}
			L.RaiseError("feedTelnet stopped to prevent a crash: %s (or another trigger it feeds) is stuck in an endless loop - the data being fed keeps re-matching a trigger and "+
				"firing it again and again. Change the trigger's pattern or the fed data so they don't match each other.", who)
			return 0
		default:
			// connected (the only other way a feed is refused)
			L.Push(glua.LNil)
			L.Push(glua.LString("feedTelnet: refused, telnet connection socket is not in the unconnected state"))
			return 2
		}
	})
}

// feedBytes is feedTriggers' data in the server encoding: UTF-8 text transcoded into it (refused
// when it has a character the encoding cannot carry), or, with utf8 false, taken as already
// encoded.
func (m *Layer) feedBytes(text string, utf8 bool) ([]byte, string) {
	// cTelnet::processSocketData drops a NUL from a game's text, so drop it here too; and every
	// CR, as a line ends at each one, except one that ends the text (it flushes a line being fed)
	text = strings.ReplaceAll(text, "\x00", "")
	if strings.Contains(text, "\r") {
		flush := strings.HasSuffix(text, "\r")
		text = strings.ReplaceAll(text, "\r", "")
		if flush {
			text += "\r"
		}
	}
	if !utf8 {
		return []byte(text), ""
	}
	cs := m.charset()
	b, err := cs.Encode(text)
	if err != nil {
		return nil, fmt.Sprintf("cannot send '%s' as it contains one or more characters that cannot be conveyed in the current game server encoding of '%s'", text, mudletEncoding(cs.Name()))
	}
	return b, ""
}

// ansiDecoder is the decoder for text fed to the triggers (TBuffer's ANSI handling); its colour
// state carries from one feed to the next, as TBuffer's does.
func (m *Layer) ansiDecoder() *line.Decoder {
	if m.ansi == nil {
		m.ansi = line.NewDecoder(line.Options{MXP: line.Off, Pueblo: line.Off})
	}
	return m.ansi
}

// SpansOfLine converts a decoded line to wire spans (what Layer.Line and the console take).
func SpansOfLine(l line.Line) []proto.Span {
	out := make([]proto.Span, 0, len(l.Spans))
	for _, s := range l.Spans {
		if s.Text == "" {
			continue
		}
		sp := proto.Span{S: s.Text, Fg: protoColor(s.Fg), Bg: protoColor(s.Bg),
			B: s.Attr&line.Bold != 0, Dim: s.Attr&line.Dim != 0, I: s.Attr&line.Italic != 0, U: s.Attr&line.Underline != 0,
			St: s.Attr&line.Strike != 0, Blink: s.Attr&line.Blink != 0, Rev: s.Attr&line.Reverse != 0}
		if n := len(out); n > 0 && out[n-1].SameStyle(sp) {
			out[n-1].S += sp.S
			continue
		}
		out = append(out, sp)
	}
	return out
}

func protoColor(c line.Color) *proto.Color {
	switch c.Kind {
	case line.Indexed:
		p := proto.Palette(c.Index)
		return &p
	case line.RGB:
		p := proto.RGB(uint8(c.RGB>>16), uint8(c.RGB>>8), uint8(c.RGB))
		return &p
	}
	return nil
}
