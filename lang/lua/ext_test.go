// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/trigger"
)

// styledCursor is a head's cursor that carries spans and takes extra lines.
type styledCursor struct {
	cursor
	spans []proto.Span
	after [][]proto.Span
}

func (c *styledCursor) Spans() []proto.Span       { return c.spans }
func (c *styledCursor) SetSpans(s []proto.Span)   { c.spans = s; c.text = plainOf(s) }
func (c *styledCursor) AppendLine(s []proto.Span) { c.after = append(c.after, s) }

// testExt restyles lines containing "x", adds a line after them, takes typed "ext" and counts
// events; it reinstalls a global on every Install.
type testExt struct {
	installs, closes, events int
	env                      *glua.LTable
}

func (e *testExt) Install(r *Runtime) error {
	e.installs++
	e.env = r.NewEnv("ext")
	e.env.RawSetString("shared", glua.LString("yes"))
	return nil
}
func (e *testExt) Line(world string, ln *LineEdit) {
	if plainOf(ln.Spans) == "x" {
		red := proto.RGB(255, 0, 0)
		ln.Spans, ln.Modified = []proto.Span{{S: "X", Fg: &red}}, true
		ln.After = append(ln.After, []proto.Span{{S: "after"}})
	}
}
func (e *testExt) Input(world, text string) bool         { return text == "ext" }
func (e *testExt) Event(world, name string, payload any) { e.events++ }
func (e *testExt) Close()                                { e.closes++ }
func (e *testExt) ScriptEnv() *glua.LTable               { return e.env }

func TestExtensionStage(t *testing.T) {
	reg, ws, _, _ := newRegistry(t)
	rt := ws.Get("w")
	ext := &testExt{}
	if err := rt.Use(ext); err != nil {
		t.Fatal(err)
	}
	c := &styledCursor{cursor: cursor{text: "x"}, spans: []proto.Span{{S: "x"}}}
	reg.DispatchLine(&trigger.Context{World: "w", Cursor: c})
	if c.text != "X" || len(c.spans) != 1 || c.spans[0].Fg == nil || len(c.after) != 1 || c.after[0][0].S != "after" {
		t.Fatalf("cursor %+v", c)
	}
	if !rt.OnInput("w", "ext") || rt.OnInput("w", "other") {
		t.Error("extension input stage")
	}
	rt.FireEventFor("w", "connect", nil, true)
	if ext.events != 1 {
		t.Errorf("events = %d", ext.events)
	}
	// Scripts run in the extension's environment.
	if err := rt.LoadString("s", `seen = shared`); err != nil {
		t.Fatal(err)
	}
	if ext.env.RawGetString("seen").String() != "yes" {
		t.Error("script did not run in the extension's environment")
	}
	if err := rt.Reload(); err != nil {
		t.Fatal(err)
	}
	if ext.installs != 2 || ext.closes != 1 || ext.env.RawGetString("seen").String() != "yes" {
		t.Errorf("reload: installs %d closes %d", ext.installs, ext.closes)
	}
}
