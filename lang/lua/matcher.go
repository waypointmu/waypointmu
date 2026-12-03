// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// Matcher is Lua's stage in the engine's trigger dispatch (waypointmu/trigger, decision C14). Like
// TF, Lua keeps its own rule table and semantics (priority order, gag does not stop later rules,
// {stop=true} ends Lua's stage): the Registry hands Lua no definitions; Dispatch runs the world's
// Runtime over the line.
//
// Lines and prompts: the Cursor's text is offered to OnLine with Gag set when an earlier stage
// gagged it; Lua's gag gags the Cursor, and changed spans replace its text. Aliases (the send
// boundary): OnInput; a handled line is consumed (*Input = ""). A world with no Runtime yet is
// skipped, so worlds without Lua pay nothing.
type Matcher struct {
	Worlds *Worlds
}

// Lang implements trigger.Matcher.
func (m Matcher) Lang() string { return trigger.LangLua }

// Compile implements trigger.Matcher. Lua rules live in the Runtime, not in the Registry.
func (m Matcher) Compile(trigger.Pattern) (trigger.Compiled, error) { return nil, nil }

// Dispatch implements trigger.Matcher.
func (m Matcher) Dispatch(kind trigger.Kind, _ []*trigger.Def, c *trigger.Context) bool {
	if m.Worlds == nil {
		return false
	}
	rt, ok := m.Worlds.Lookup(c.World)
	if !ok {
		return false
	}
	switch kind {
	case trigger.Line, trigger.Prompt:
		if c.Cursor == nil {
			return false
		}
		in := c.Cursor.Text()
		spans := []proto.Span{{S: in}}
		sc, styled := c.Cursor.(SpanCursor)
		if styled {
			spans = sc.Spans()
		}
		res := rt.OnLine(c.World, proto.Line{Spans: spans, Prompt: kind == trigger.Prompt, Gag: c.Cursor.Gagged()}, true)
		if res.Gag {
			c.Cursor.Gag()
		}
		if len(res.After) > 0 {
			if ap, ok := c.Cursor.(LineAppender); ok {
				for _, a := range res.After {
					ap.AppendLine(a)
				}
			} else {
				for _, a := range res.After {
					rt.host.Echo(c.World, a)
				}
			}
		}
		if res.Modified && styled {
			sc.SetSpans(res.Spans)
			return false
		}
		if res.Modified {
			if out := plainOf(res.Spans); out != in {
				c.Cursor.Replace(out)
			}
		}
		return false
	case trigger.Alias:
		if c.Input == nil || *c.Input == "" {
			return false
		}
		if rt.OnInput(c.World, *c.Input) {
			*c.Input = ""
			return true
		}
	}
	return false
}

var _ trigger.Matcher = Matcher{}
