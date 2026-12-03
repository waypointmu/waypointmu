// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/itsnotyoutoday/waypointmu/trigger"
)

type cursor struct {
	text string
	gag  bool
}

func (c *cursor) Text() string        { return c.text }
func (c *cursor) Gag()                { c.gag = true }
func (c *cursor) Gagged() bool        { return c.gag }
func (c *cursor) Replace(text string) { c.text = text }

// tfStage stands in for lang/tf's stage: it records what it saw and may gag.
type tfStage struct {
	seen []string
	gag  bool
}

func (s *tfStage) Lang() string                                      { return trigger.LangTF }
func (s *tfStage) Compile(trigger.Pattern) (trigger.Compiled, error) { return nil, nil }
func (s *tfStage) Dispatch(k trigger.Kind, _ []*trigger.Def, c *trigger.Context) bool {
	if c.Cursor != nil {
		s.seen = append(s.seen, "tf:"+c.Cursor.Text())
		if s.gag {
			c.Cursor.Gag()
		}
	}
	return false
}

func newRegistry(t *testing.T) (*trigger.Registry, *Worlds, *fakeHost, *tfStage) {
	t.Helper()
	h := newFakeHost()
	ws := NewWorlds(func(string) Host { return h }, Options{})
	t.Cleanup(ws.CloseAll)
	reg := trigger.New(trigger.Options{})
	tf := &tfStage{}
	if err := reg.RegisterMatcher(tf); err != nil {
		t.Fatal(err)
	}
	if err := reg.RegisterMatcher(Matcher{Worlds: ws}); err != nil {
		t.Fatal(err)
	}
	return reg, ws, h, tf
}

// TF runs first; Lua sees TF's gag as line.gagged, gags and replaces after it; worlds without a
// Lua runtime are skipped.
func TestMatcherLineOrderGagReplace(t *testing.T) {
	reg, ws, h, tf := newRegistry(t)
	tf.gag = true
	rt := ws.Get("w")
	if err := rt.Exec("w", `wpmu.on("line", function(l)
		wpmu.send("lua saw " .. l.text .. " gagged=" .. tostring(l.gagged))
		return {spans = {{s = "REPLACED"}}}
	end)`); err != nil {
		t.Fatal(err)
	}
	c := &cursor{text: "hello"}
	reg.DispatchLine(&trigger.Context{World: "w", Cursor: c})
	if len(tf.seen) != 1 || tf.seen[0] != "tf:hello" {
		t.Fatalf("tf saw %v", tf.seen)
	}
	if len(h.sends) != 1 || h.sends[0].text != "lua saw hello gagged=true" {
		t.Fatalf("lua sent %v", h.sends)
	}
	if c.text != "REPLACED" || !c.gag {
		t.Fatalf("cursor = %+v", c)
	}
	c2 := &cursor{text: "other world"}
	reg.DispatchLine(&trigger.Context{World: "none", Cursor: c2})
	if c2.text != "other world" {
		t.Fatal("a world with no Lua runtime must be untouched")
	}
}

// An alias at the send boundary consumes the line; a non-matching line passes through unchanged.
func TestMatcherAliasAtSend(t *testing.T) {
	reg, ws, h, _ := newRegistry(t)
	if err := ws.Get("w").Exec("w", `wpmu.alias{match = "^kk (\\w+)$", regex = true, fn = function(m) wpmu.send("kill " .. m[1]) end}`); err != nil {
		t.Fatal(err)
	}
	if out, ok := reg.AtSend("s", "w", "kk orc"); ok || out != "" {
		t.Fatalf("alias line not consumed: %q %v", out, ok)
	}
	if len(h.sends) != 1 || h.sends[0].text != "kill orc" {
		t.Fatalf("sent %v", h.sends)
	}
	if out, ok := reg.AtSend("s", "w", "look"); !ok || out != "look" {
		t.Fatalf("plain line changed: %q %v", out, ok)
	}
}
