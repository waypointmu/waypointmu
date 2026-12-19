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

// decoded is what the decoder made of one call: the lines to show, and the clears the game asked
// for (each says how many of the lines come before it).
type decoded struct {
	lines   [][]gui.Span
	clears  []line.ClearEvent
	expires []string // MXP <EXPIRE name>: links of these groups stop working (after the lines)
}

// decodeLines decodes one raw game line into the lines it shows: one line normally, none when
// markup swallowed it (an element definition) or carried it over to the next line (Pueblo's
// purehtml mode, MXP's <NOBR>), several for <br> and the like. Replies the markup asks for
// (Pueblo's handshake, MXP's <version>) are sent.
func (e *Engine) decodeLines(s *session, raw string) decoded {
	active := s.dec.MXP() || s.dec.Pueblo()
	return e.decodeResult(s, s.dec.Decode(raw), active)
}

// decodeResult sends what a decode asked for, acts on its events and converts its lines for the window.
func (e *Engine) decodeResult(s *session, res line.Result, active bool) decoded {
	for _, r := range res.Replies {
		if s.open() {
			_ = s.write(func(c *gnet.Conn) error { return c.SendLine(r) })
		}
	}
	var d decoded
	for _, ev := range res.Events {
		switch x := ev.(type) {
		case line.PuebloStartEvent:
			e.echoTo(s, "", "% Pueblo "+x.Version+" enhanced world: links, styles and pictures on (to turn Pueblo off for this world: Preferences > Protocols, or /set pueblo=off).")
		case line.WarningEvent:
			e.echoTo(s, "", "% mxp: "+x.Message)
		case line.ClearEvent:
			d.clears = append(d.clears, x)
		case line.ExpireEvent:
			d.expires = append(d.expires, x.Name)
		}
	}
	d.lines = make([][]gui.Span, 0, len(res.Lines))
	for _, l := range res.Lines {
		sp := gui.SpansFrom(l.Spans)
		if len(sp) == 0 {
			sp = []gui.Span{{S: ""}}
		}
		d.lines = append(d.lines, sp)
	}
	if len(d.lines) == 0 && !active && !s.dec.MXP() && !s.dec.Pueblo() {
		d.lines = append(d.lines, []gui.Span{{S: ""}}) // a blank line stays a blank line
	}
	return d
}

// showDecoded puts decoded lines through the pipeline, carrying out the clears the game asked for between
// them: the lines before a clear are shown and then cleared with the rest of the window.
func (e *Engine) showDecoded(s *session, d decoded) {
	next := 0
	for i := 0; i <= len(d.lines); i++ {
		for ; next < len(d.clears) && d.clears[next].After <= i; next++ {
			s.clearText(d.clears[next].What)
		}
		if i < len(d.lines) {
			e.processLine(s, d.lines[i])
		}
	}
	for ; next < len(d.clears); next++ {
		s.clearText(d.clears[next].What)
	}
	for _, name := range d.expires {
		s.expireLinks(name)
	}
}

// expireLinks carries out MXP's <EXPIRE name>: the links of that group in the output the engine
// holds become plain text, and the window does the same with the lines it shows. (The decoder has
// already done it to the lines of the call that carried the tag.)
func (s *session) expireLinks(name string) {
	for i := range s.out.lines {
		for j := range s.out.lines[i].Spans {
			if sp := &s.out.lines[i].Spans[j]; sp.Expire == name && sp.Link != "" {
				sp.Link, sp.LinkKind, sp.Hint, sp.Expire = "", "", "", ""
			}
		}
	}
	s.e.emitOnce(s.id(), "expire", map[string]any{"session": s.id(), "name": name})
}

// clearText carries out Pueblo's <xch_page clear=...>, one thing at a time: "text" and "all" start a
// new page (the window shows nothing from before; the lines stay in the engine's history), "links"
// makes the links already shown plain text. A game sends clear="links plugins" before every look,
// so the links go without the window reloading, and the page is only cleared when it says text.
func (s *session) clearText(what string) {
	switch what {
	case "text", "all":
		s.out.clear()
		s.e.emitOnce(s.id(), "reset", map[string]any{"session": s.id()})
		if what == "all" {
			s.clearLinks()
		}
	case "links":
		s.clearLinks()
	}
	// plugins, and anything else the game names: nothing here to clear
}

// clearLinks makes every command link (send and prompt) of the output plain text; address links
// stay. The window does the same to what it shows on the "expire" event with no name.
func (s *session) clearLinks() {
	for i := range s.out.lines {
		for j := range s.out.lines[i].Spans {
			if sp := &s.out.lines[i].Spans[j]; sp.LinkKind == "send" || sp.LinkKind == "prompt" {
				sp.Link, sp.LinkKind, sp.Hint, sp.Expire = "", "", "", ""
			}
		}
	}
	s.e.emitOnce(s.id(), "expire", map[string]any{"session": s.id(), "name": "", "all": true})
}

// holdFlush shows the line the decoder is carrying over, when nothing more has come for a moment.
func (e *Engine) holdFlush(s *session) {
	if s.dec != nil && s.dec.Pending() {
		e.showDecoded(s, e.decodeResult(s, s.dec.Flush(), true))
	}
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
