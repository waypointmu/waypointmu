// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// mxp.go: MXP and Pueblo (waypointmu docs/design/10-mxp-pueblo.md), as wpmu decodes them. Every
// game line goes through the session's line.Decoder (ANSI always; MXP once the game turns option
// 91 on, Pueblo once its banner is answered). Links reach the window as spans carrying the link:
// a click on a send link is sent to the world as typed text at the send boundary (SendLink), never
// parsed as a TinyFugue command, so a link cannot run a client script; a prompt link fills the
// input line; a URL opens after the window asks.
//
// %mxp and %pueblo (auto, on, off; empty = auto) are TinyFugue variables, as in wpmu; a world's
// own setting (the world editor) wins over them.

import (
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/line"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/net/proto/mxp"
	"github.com/waypointmu/waypointmu/net/telnet"
)

func parseSetting(v string) (line.Setting, bool) {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "", "auto":
		return line.Auto, true
	case "on", "1", "yes":
		return line.On, true
	case "off", "0", "no":
		return line.Off, true
	}
	return line.Auto, false
}

// mxpSetting is a world's mxp or pueblo setting: its own, else the TF variable.
func (e *Engine) mxpSetting(world, name, own string) line.Setting {
	if own != "" {
		if v, ok := parseSetting(own); ok {
			return v
		}
	}
	v, ok := parseSetting(e.in.Var(name))
	if !ok {
		e.echo("% " + name + ": " + strconv.Quote(e.in.Var(name)) + " is not auto, on or off; using auto")
	}
	return v
}

// newDecoder makes the decoder of a new connection.
func (e *Engine) newDecoder(s *session) *line.Decoder {
	return line.NewDecoder(line.Options{Client: WireName, Version: e.o.Version,
		MXP: e.mxpSetting(s.id(), "mxp", s.mxpOwn), Pueblo: e.mxpSetting(s.id(), "pueblo", s.puebloOwn)})
}

// mxpWithout is the telnet options a connection refuses: MXP when it is off.
func (e *Engine) mxpWithout(s *session) []byte {
	if e.mxpSetting(s.id(), "mxp", s.mxpOwn) == line.Off {
		return []byte{telnet.OptMXP}
	}
	return nil
}

// mxpOption follows option 91: on, and the server's start message, turn MXP parsing on.
func (e *Engine) mxpOption(s *session, name string) {
	switch name {
	case mxp.On, mxp.Start:
		s.dec.EnableMXP(true)
	case mxp.Off:
		s.dec.EnableMXP(false)
	}
}

// decodeLines decodes one raw game line into the lines it shows: one line normally, none when
// markup swallowed it (an element definition), several for MXP's <br> and the like. Replies the
// markup asks for (Pueblo's handshake, MXP's <version>) are sent.
func (e *Engine) decodeLines(s *session, raw string) [][]gui.Span {
	active := s.dec.MXP() || s.dec.Pueblo()
	res := s.dec.Decode(raw)
	for _, r := range res.Replies {
		if s.open() {
			_ = s.write(func(c *gnet.Conn) error { return c.SendLine(r) })
		}
	}
	for _, ev := range res.Events {
		switch x := ev.(type) {
		case line.PuebloStartEvent:
			e.echoTo(s, "", "% Pueblo "+x.Version+" enhanced world: links and styles on (/set pueblo=off to turn them off).")
		case line.WarningEvent:
			e.echoTo(s, "", "% mxp: "+x.Message)
		}
	}
	out := make([][]gui.Span, 0, len(res.Lines))
	for _, l := range res.Lines {
		sp := gui.SpansFrom(l.Spans)
		if len(sp) == 0 {
			sp = []gui.Span{{S: ""}}
		}
		out = append(out, sp)
	}
	if len(out) == 0 && !active && !s.dec.MXP() && !s.dec.Pueblo() {
		out = append(out, []gui.Span{{S: ""}}) // a blank line stays a blank line
	}
	return out
}

// SendLink is a click on a link that sends: the text goes to the world as the player would type
// it, through the send boundary (Lua and JS aliases, C14) and echoed, but never through
// TinyFugue, so a link cannot run a client command.
func (e *Engine) SendLink(id, text string) error {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil || !s.open() {
			err = errNotConnected
			return
		}
		text = strings.ReplaceAll(strings.ReplaceAll(text, "\r", ""), "\n", " ")
		out, ok := e.atSend(id, text)
		if !ok {
			return
		}
		e.show(s, gui.Line{Kind: gui.KindEcho, Spans: []gui.Span{{S: out}}})
		err = s.sendLine(out)
	})
	return err
}
