// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Received lines and the histories.

package tfe

import (
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

func itoa(n int) string { return strconv.Itoa(n) }

// ProcessText runs the triggers over a line. The engine records it in the world's history.
func (in *Interp) ProcessText(li LineInput) *LineResult {
	nested := in.busy > 0
	defer in.enter()()
	src := AttrString{Text: li.Text, Attr: li.Attr}
	if li.Line != nil {
		src = *li.Line
	}
	world := li.World
	if world == "" {
		world = in.world
	}
	l := engine.Line{World: world, Text: src.Text}
	if src.Attr != 0 {
		l.Attrs = src.Attr.String()
	}
	l.Spans = in.spansOf(src)
	var r engine.LineResult
	if li.Dry {
		r = in.e.Preview(l)
	} else {
		ref := &styled{world: world, text: src.Text, own: li.OwnRecord}
		l.Styled = ref
		old := in.world
		in.world = world
		var p *engine.LineResult
		if !nested {
			in.busy--
			o, _ := in.queue(engine.Work{Line: &l})
			in.busy++
			p = o.Line
		}
		if p == nil && !nested && in.paused() {
			// held by the debugger: shown as it came, its triggers run after the pause
			p = &engine.LineResult{}
		}
		if p == nil {
			p = in.e.ProcessLine(l)
		}
		in.world, in.skipLine = old, false
		r, in.pending = *p, ref
		if ref.own {
			r.NoHistory, in.pending = ref.noHistory, nil
		}
	}
	out := &LineResult{Original: src.Text, Line: src, Gag: r.Gag, NoLog: r.NoLog, NoHistory: r.NoHistory,
		NoActivity: r.NoActivity, Bell: r.Bell, Substituted: r.Changed, Count: r.Count}
	if r.Changed {
		out.Line = AttrString{Text: r.Text, Attr: src.Attr}
	}
	out.Line.Chars = nil
	if len(r.Spans) > 0 {
		out.Line.Chars = in.line(out.Line.Text, "", r.Spans).Chars
	}
	if r.Attrs != "" {
		out.Line.Attr = in.AttrCtx().Adj(out.Line.Attr, in.attr(r.Attrs))
	}
	return out
}

// spansOf is the attributes of parts of a line, as the engine takes them.
func (in *Interp) spansOf(s AttrString) []engine.HistorySpan {
	if s.Chars == nil {
		return nil
	}
	var out []engine.HistorySpan
	for i := 0; i < len(s.Text) && i < len(s.Chars); {
		j := i + 1
		for j < len(s.Text) && j < len(s.Chars) && s.Chars[j] == s.Chars[i] {
			j++
		}
		if s.Chars[i] != 0 {
			out = append(out, engine.HistorySpan{Start: i, End: j, Attrs: s.Chars[i].String()})
		}
		i = j
	}
	return out
}

// CheckWatch is false: the engine does not hide lines for %watchdog and %watchname.
func (in *Interp) CheckWatch(string, string) bool { return false }

// LimitFilter says which lines a world's /limit hides, nil when there is none.
func (in *Interp) LimitFilter(world string) func(line, attrs string) bool {
	if !in.limits[strings.ToLower(world)] {
		return nil
	}
	return func(line, attrs string) bool {
		return !in.e.PassesLimit(world, engine.HistoryLine{Text: line, Attrs: attrs})
	}
}

// RecordLocalLine puts a line of the client's own in the local history.
func (in *Interp) RecordLocalLine(line string) {
	if in.showing > 0 || line == in.reported {
		return
	}
	in.e.RecordHistory(engine.HistoryID{Kind: engine.HistoryLocal}, engine.HistoryLine{Text: line, Time: time.Now()})
}

func (in *Interp) RecordWorldLine(world, line string) {
	in.RecordWorldLineAt(world, line, "", nil, time.Now())
}

func (in *Interp) RecordWorldLineStyled(world, line, attrs string, styled any) {
	in.RecordWorldLineAt(world, line, attrs, styled, time.Now())
}

// RecordWorldLineAt records a line. For the line just processed, which the engine has already
// recorded, only the display form is added.
func (in *Interp) RecordWorldLineAt(world, line, attrs string, display any, t time.Time) {
	if p := in.pending; p != nil && strings.EqualFold(p.world, world) && p.text == line {
		p.v, in.pending = display, nil
		return
	}
	if line == in.reported && strings.EqualFold(world, in.reportedIn) {
		return
	}
	if in.showing > 0 { // one of the engine's own lines (a connection message): already in the histories
		return
	}
	in.e.RecordHistory(engine.HistoryID{Kind: engine.HistoryWorld, World: world},
		engine.HistoryLine{Text: line, Attrs: attrs, Styled: display, Time: t})
}

// SeedHistory puts saved lines before a world's history.
func (in *Interp) SeedHistory(world string, lines []HistLine) int {
	ls := make([]engine.HistoryLine, len(lines))
	for i, l := range lines {
		ls[i] = engine.HistoryLine{Text: l.Text, Time: l.Time, Attrs: l.Attrs, Styled: l.Styled}
	}
	in.e.RestoreHistory(engine.HistoryID{Kind: engine.HistoryWorld, World: world}, ls)
	return len(ls)
}

// AddHistoryWorld does nothing: the engine makes a world's history when a line arrives.
func (in *Interp) AddHistoryWorld(string) {}

func (in *Interp) history(id engine.HistoryID) []string {
	var out []string
	for _, l := range in.e.History(id) {
		out = append(out, l.Text)
	}
	return out
}

// HistoryLines are a history's texts; kind is HistInput, HistLocal, HistGlobal or "" for world.
func (in *Interp) HistoryLines(kind, world string) []string {
	id := engine.HistoryID{Kind: engine.HistoryWorld, World: world}
	switch kind {
	case HistInput:
		id = engine.HistoryID{Kind: engine.HistoryInput}
	case HistLocal:
		id = engine.HistoryID{Kind: engine.HistoryLocal}
	case HistGlobal:
		id = engine.HistoryID{Kind: engine.HistoryGlobal}
	}
	return in.history(id)
}

// InputHistory is what was typed, oldest first.
func (in *Interp) InputHistory() []string {
	return in.history(engine.HistoryID{Kind: engine.HistoryInput})
}

// limit is a /limit just asked for.
type limit struct{ world, args string }

// countLimit redraws under a new /limit; one that matches nothing is undone, as tf does.
func (in *Interp) countLimit() {
	l := in.newLimit
	in.newLimit = nil
	h, ok := in.Host.(LimitHost)
	if !ok {
		return
	}
	key := strings.ToLower(l.world)
	if h.Redraw(l.world) > 0 {
		in.limitArgs[key] = l.args
		return
	}
	old := in.world
	in.world = l.world
	// The filter goes off, and the one before it stays for /relimit.
	if prev, had := in.limitArgs[key]; had {
		in.run("/limit " + prev)
	}
	in.run("/unlimit")
	in.world = old
	in.newLimit = nil
	h.Redraw(l.world)
	in.Echo("% No lines matched criteria.")
}
