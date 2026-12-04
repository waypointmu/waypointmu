// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/session"
)

// sessHost is the fake host with a game session (wpmu.session).
type sessHost struct {
	*fakeHost
	charset string
	fed     []string
	dc      int
	online  bool
	gt      *session.Detector
}

func (h *sessHost) GameType(string) session.GameType { return h.gt.Result() }
func (h *sessHost) SetGameType(_, t string) error {
	_, err := h.gt.SetOverride(t, session.GameSourceUser)
	return err
}

func (h *sessHost) Charset(string) string { return h.charset }
func (h *sessHost) SetCharset(_, name string) error {
	cs, err := net.LookupCharset(name)
	if err != nil {
		return err
	}
	h.charset = cs.Name()
	return nil
}
func (h *sessHost) Disconnect(string) error      { h.dc++; return nil }
func (h *sessHost) CharacterName(string) string  { return "Bob" }
func (h *sessHost) Latency(string) time.Duration { return 250 * time.Millisecond }
func (h *sessHost) Feed(_ string, data []byte) error {
	if h.online {
		return ErrFeedConnected
	}
	h.fed = append(h.fed, string(data))
	return nil
}

func TestSessionTable(t *testing.T) {
	h := &sessHost{fakeHost: newFakeHost(), charset: "UTF-8"}
	r := New(h, Options{Clock: h.fakeHost})
	h.rt = r
	t.Cleanup(r.Close)
	mustLoad(t, r, `
		local s = wpmu.session
		results = {}
		table.insert(results, s.charset())
		table.insert(results, tostring(s.set_charset("cp437")))
		table.insert(results, s.charset())
		local ok, err = s.set_charset("klingon")
		table.insert(results, tostring(ok) .. ":" .. tostring(err ~= nil))
		table.insert(results, tostring(#s.charsets() > 40) .. ":" .. s.charsets()[1])
		table.insert(results, tostring(s.feed("<T_IAC><T_GA>", true)))
		table.insert(results, tostring(s.disconnect()))
		table.insert(results, s.character() .. ":" .. s.latency())
		wpmu.echo(table.concat(results, "|"), "w")
	`)
	want := "UTF-8|true|CP437|nil:true|true:ASCII|true|true|Bob:0.25"
	if len(h.echoes) != 1 || h.echoes[0][0].S != want {
		t.Errorf("got  %v\nwant %s", h.echoes, want)
	}
	if len(h.fed) != 1 || h.fed[0] != "\xff\xf9" || h.dc != 1 {
		t.Errorf("fed %q dc %d", h.fed, h.dc)
	}
	h.online = true
	if err := h.Feed("w", nil); !errors.Is(err, ErrFeedConnected) {
		t.Error(err)
	}
}

func TestSessionGameType(t *testing.T) {
	h := &sessHost{fakeHost: newFakeHost(), charset: "UTF-8", gt: session.NewDetector("", "")}
	h.gt.MSSP("CODEBASE", "PennMUSH 1.8.8p0")
	r := New(h, Options{Clock: h.fakeHost})
	h.rt = r
	t.Cleanup(r.Close)
	mustLoad(t, r, `
		local s = wpmu.session
		local g = s.game_type()
		local out = g.type .. ":" .. g.family .. ":" .. g.source
		out = out .. "|" .. tostring(s.set_game_type("cobramush"))
		g = s.game_type()
		out = out .. "|" .. g.type .. ":" .. g.source .. ":" .. g.detected .. ":" .. g.confidence
		local ok, err = s.set_game_type("klingon")
		out = out .. "|" .. tostring(ok) .. ":" .. tostring(err ~= nil)
		wpmu.echo(out, "w")
	`)
	want := "pennmush:mush:mssp|true|cobramush:user:pennmush:1|nil:true"
	if len(h.echoes) != 1 || h.echoes[0][0].S != want {
		t.Errorf("got  %v\nwant %s", h.echoes, want)
	}
}
