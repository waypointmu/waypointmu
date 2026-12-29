// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"slices"
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/line"
	"github.com/waypointmu/waypointmu/swp/proto"
)

// ring keeps one screen's lines for the window's scrollback. Loop-owned.
type ring struct {
	lines []gui.Line
	cap   int
	seq   uint64 // the last seq handed out
	// keep is the screen's /limit filter (nil: every line is shown). Hidden lines stay in the
	// ring, as tf keeps them, and come back when the limit goes.
	keep func(gui.Line) bool
	// floor is where the current page starts (Pueblo's <xch_page clear=text>): lines up to it stay
	// in the ring, and in the history the engine writes elsewhere, but the window is not given them.
	floor uint64
}

// shown reports whether the screen's /limit lets l be seen.
func (r *ring) shown(l gui.Line) bool { return r.keep == nil || r.keep(l) }

// low is the index of the oldest line the window may be given: within the ring's capacity and after
// the page boundary.
func (r *ring) low() int {
	low := max(len(r.lines)-r.cap, 0)
	for low < len(r.lines) && r.lines[low].Seq <= r.floor {
		low++
	}
	return low
}

// visible counts the lines the screen shows under its filter.
func (r *ring) visible() int {
	n := 0
	for _, l := range r.lines[r.low():] {
		if r.shown(l) {
			n++
		}
	}
	return n
}

func newRing(n int) *ring { return &ring{cap: n} }

func (r *ring) add(l gui.Line) gui.Line {
	r.seq++
	l.Seq = r.seq
	r.lines = append(r.lines, l)
	if over := len(r.lines) - r.cap; over > 0 {
		// trim in chunks so appends stay amortised O(1)
		if over < r.cap/8 && len(r.lines) < r.cap+r.cap/8 {
			return l
		}
		r.lines = append([]gui.Line(nil), r.lines[len(r.lines)-r.cap:]...)
	}
	return l
}

// before returns up to limit lines older than seq (0 = the newest), oldest first.
func (r *ring) before(seq uint64, limit int) []gui.Line {
	end := len(r.lines)
	if seq > 0 {
		for end > 0 && r.lines[end-1].Seq >= seq {
			end--
		}
	}
	low := r.low()
	if r.keep != nil { // under a /limit: the newest limit lines it shows
		var out []gui.Line
		for i := end - 1; i >= low && len(out) < limit; i-- {
			if r.keep(r.lines[i]) {
				out = append(out, r.lines[i])
			}
		}
		slices.Reverse(out)
		return out
	}
	start := max(end-limit, low)
	return append([]gui.Line(nil), r.lines[start:end]...)
}

// after returns the lines newer than seq that the screen shows.
func (r *ring) after(seq uint64) []gui.Line {
	i := len(r.lines)
	for i > 0 && r.lines[i-1].Seq > seq {
		i--
	}
	i = max(i, r.low())
	if r.keep == nil {
		return append([]gui.Line(nil), r.lines[i:]...)
	}
	var out []gui.Line
	for _, l := range r.lines[i:] {
		if r.keep(l) {
			out = append(out, l)
		}
	}
	return out
}

// clear starts a new page: the lines so far are not given to the window any more, and later lines
// go on from the same sequence numbers, so what a window asks for next ("after the last line I
// saw") stays meaningful.
func (r *ring) clear() { r.floor = r.seq }

func (r *ring) first() uint64 {
	low := r.low()
	if low >= len(r.lines) {
		return r.seq + 1
	}
	return r.lines[low].Seq
}

// ---- where output goes ----

// screen is a session's output, or the console's when s is nil.
func (e *Engine) ringOf(s *session) *ring {
	if s == nil {
		return e.console
	}
	return s.out
}

// show adds a line to s's screen (nil: the console) and forwards it to the heads.
func (e *Engine) show(s *session, l gui.Line) {
	l.Session = ""
	if s != nil {
		l.Session = s.id()
	}
	if l.Ts == 0 {
		l.Ts = e.o.Now().UnixMilli()
	}
	r := e.ringOf(s)
	l = r.add(l)
	if !r.shown(l) { // hidden by the screen's /limit; it shows again when the limit goes
		return
	}
	if s != nil {
		s.lastText = l.Text()
		if s != e.fg && l.Kind == gui.KindGame {
			s.unread++
		}
	}
	e.hub.Post(head.Message{Class: head.Entry, Session: l.Session, Seq: l.Seq, Size: 64 + len(l.Spans)*24, Payload: l})
}

// screenFor is the screen of the world being processed, else the foreground one, else the console.
func (e *Engine) screenFor() *session {
	if cw := e.in.CurrentWorld(); cw != "" {
		if s := e.sessions[cw]; s != nil {
			return s
		}
	}
	return e.fg
}

// ---- the tab a command was typed in ----

// origin is the tab a command was typed in: its output, and the output of what it started that
// finishes later (a download, an answered question), goes there, as tf shows a command's messages
// on the screen it was typed at. tab is a direct world's session, an attached world's tab
// ("@<relay>/<id>"), or "" for Home.
type origin struct {
	set bool
	tab string
}

// typedIn runs f as a command typed in tab (see origin).
func (e *Engine) typedIn(tab string, f func()) {
	old := e.org
	e.org = origin{set: true, tab: tab}
	defer func() { e.org = old }()
	f()
}

// carry returns f to run later on the loop (a command's asynchronous continuation) as the command
// that is running now: its output goes to the same tab.
func (e *Engine) carry(f func()) func() {
	o := e.org
	return func() {
		old := e.org
		e.org = o
		defer func() { e.org = old }()
		f()
	}
}

// carryBool is carry for an answer callback.
func (e *Engine) carryBool(f func(bool)) func(bool) {
	o := e.org
	return func(b bool) {
		old := e.org
		e.org = o
		defer func() { e.org = old }()
		f(b)
	}
}

// processing is the world whose text or event is being processed, "" when none is: the
// interpreter's current world names the foreground world between events (TF types to it), which
// is not a world being processed.
func (e *Engine) processing() string {
	if e.xworld != "" {
		return e.xworld
	}
	if cw := e.in.CurrentWorld(); cw != "" && (e.fg == nil || cw != e.fg.id()) {
		return cw
	}
	return ""
}

// outTab is a tab client output goes to: a direct world's session (nil: Home), an attached
// world, or an attached tab whose scripts do not run here (win).
type outTab struct {
	s   *session
	aw  *attWorld
	win string
}

// out is where the client's own output goes: the world being processed (a trigger's, a script's,
// a world event's), else the tab the running command was typed in, else the current screen (the
// foreground world, or Home).
func (e *Engine) out() outTab {
	if w := e.processing(); w != "" {
		if aw := e.attached(w); aw != nil {
			return outTab{aw: aw}
		}
		if s := e.sessions[w]; s != nil {
			return outTab{s: s}
		}
	}
	if e.org.set {
		t := e.org.tab
		if t == "" {
			return outTab{} // Home
		}
		if aw := e.attached(t); aw != nil && aw.window != "" {
			return outTab{aw: aw}
		}
		if s := e.sessions[t]; s != nil {
			return outTab{s: s}
		}
		if isWindowID(t) && e.att.show != nil {
			return outTab{win: t}
		}
		// the tab is gone: the current screen
	}
	if aw := e.attached(""); aw != nil {
		return outTab{aw: aw}
	}
	return outTab{s: e.screenFor()}
}

// outText shows client text (one line per newline, ANSI colours decoded, a TF attribute list
// applied) on t.
func (e *Engine) outText(t outTab, attrs, text string) {
	switch {
	case t.aw != nil:
		e.attShowText(t.aw, text) // an attached world's tab (attached.go)
	case t.win != "":
		for ln := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
			e.att.show(t.win, ansiSpans(ln))
		}
	default:
		e.echoTo(t.s, attrs, text)
	}
}

// echo shows text (one line per newline) as the client's own output where it belongs (out).
func (e *Engine) echo(text string) { e.outText(e.out(), "", text) }

// printTab is the tab a tf.Target names: -w<world>, -wFOREGROUND, else where output goes (out).
func (e *Engine) printTab(t tf.Target) outTab {
	if t.World != "" {
		if aw := e.attached(t.World); aw != nil {
			return outTab{aw: aw}
		}
		if s := e.sessions[t.World]; s != nil {
			return outTab{s: s}
		}
	}
	if t.Fg {
		return outTab{s: e.fg}
	}
	return e.out()
}

// echoTo shows text carrying a TF attribute list (/echo -a) on s's screen.
func (e *Engine) echoTo(s *session, attrs, text string) {
	for ln := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
		spans := ansiSpans(ln)
		if attrs != "" {
			if a, err := e.in.ParseAttrs(attrs); err == nil {
				for i := range spans {
					spans[i] = applyAttr(a, spans[i])
				}
			}
		}
		e.show(s, gui.Line{Kind: gui.KindSystem, Spans: spans})
		if s == nil || s == e.fg {
			e.in.RecordLocalLine(ln)
		}
	}
}

// echoSpans shows a styled line a script wrote (Lua's cecho, Mudlet's echoLink) on s's screen; a
// newline in it starts a new line.
func (e *Engine) echoSpans(s *session, spans []proto.Span) {
	var line []proto.Span
	flush := func() {
		g := guiSpans(line)
		e.show(s, gui.Line{Kind: gui.KindSystem, Spans: g})
		if s == nil || s == e.fg {
			e.in.RecordLocalLine(spansText(g))
		}
		line = nil
	}
	for _, sp := range spans {
		for {
			i := strings.IndexByte(sp.S, '\n')
			if i < 0 {
				break
			}
			if i > 0 {
				part := sp
				part.S = sp.S[:i]
				line = append(line, part)
			}
			flush()
			sp.S = sp.S[i+1:]
		}
		if sp.S != "" {
			line = append(line, sp)
		}
	}
	if len(line) > 0 {
		flush()
	}
}

// ansiSpans decodes ANSI SGR in client-made text (scripts may print colours).
func ansiSpans(text string) []gui.Span {
	if !strings.Contains(text, "\x1b") {
		return []gui.Span{{S: text}}
	}
	d := line.NewDecoder(line.Options{MXP: line.Off, Pueblo: line.Off})
	res := d.Decode(text)
	var out []gui.Span
	for _, l := range res.Lines {
		out = append(out, gui.SpansFrom(l.Spans)...)
	}
	if len(out) == 0 {
		out = []gui.Span{{S: ""}}
	}
	return out
}

// attrSpans renders a TF attributed string.
func (e *Engine) attrSpans(s gtfparser.AttrString) []gui.Span {
	var out []gui.Span
	for _, sp := range s.Spans(tf.AttrCtx(e.in)) {
		out = append(out, applyAttr(sp.Attr, gui.Span{S: sp.Text}))
	}
	if len(out) == 0 {
		out = []gui.Span{{S: ""}}
	}
	return out
}

// applyAttr applies a TF attribute to a span's style.
func applyAttr(a gtfparser.Attr, s gui.Span) gui.Span {
	if a&(gtfparser.AttrNone|gtfparser.AttrExclusive) != 0 {
		s = gui.Span{S: s.S, Link: s.Link, LinkKind: s.LinkKind, Hint: s.Hint}
	}
	if a&gtfparser.AttrUnderline != 0 {
		s.U = true
	}
	if a&gtfparser.AttrReverse != 0 {
		s.Rev = true
	}
	if a&(gtfparser.AttrBold|gtfparser.AttrHilite) != 0 {
		s.B = true
	}
	if a&gtfparser.AttrItalic != 0 {
		s.I = true
	}
	if a.HasFg() {
		s.Fg = a.FgColor()
	}
	if a.HasBg() {
		s.Bg = a.BgColor()
	}
	return s
}

// overlay applies a trigger result's display attributes to the spans decoded from the line
// (byte offsets in the plain text index both).
func (e *Engine) overlay(spans []gui.Span, res *gtfparser.LineResult) []gui.Span {
	if res.Substituted {
		return e.attrSpans(res.Line)
	}
	tfs := res.Spans(e.in)
	if len(tfs) == 0 || (len(tfs) == 1 && tfs[0].Attr&gtfparser.AttrDisplay == 0) {
		return spans
	}
	out := spans
	at := 0
	for _, sp := range tfs {
		end := at + len(sp.Text)
		if sp.Attr&gtfparser.AttrDisplay != 0 && end > at {
			out = splitAt(splitAt(out, at), end)
			pos := 0
			for i := range out {
				n := len(out[i].S)
				if pos >= at && pos+n <= end && n > 0 {
					out[i] = applyAttr(sp.Attr, out[i])
				}
				pos += n
			}
		}
		at = end
	}
	return out
}

// splitAt splits the span containing byte offset off so that a span starts there.
func splitAt(spans []gui.Span, off int) []gui.Span {
	pos := 0
	for i, s := range spans {
		n := len(s.S)
		if off > pos && off < pos+n {
			a, b := s, s
			a.S, b.S = s.S[:off-pos], s.S[off-pos:]
			out := make([]gui.Span, 0, len(spans)+1)
			out = append(out, spans[:i]...)
			out = append(out, a, b)
			return append(out, spans[i+1:]...)
		}
		pos += n
	}
	return spans
}

func spansText(spans []gui.Span) string {
	var b strings.Builder
	for _, s := range spans {
		b.WriteString(s.S)
	}
	return b.String()
}

// ---- tf.Output ----

// PrintAttr implements tf.Output.
func (e *Engine) PrintAttr(t tf.Target, s gtfparser.AttrString) bool {
	o := e.printTab(t)
	switch {
	case o.aw != nil:
		e.attShow(o.aw, protoSpans(e.attrSpans(s)))
		return false
	case o.win != "":
		e.att.show(o.win, e.attrSpans(s))
		return false
	}
	e.show(o.s, gui.Line{Kind: gui.KindSystem, Spans: e.attrSpans(s)})
	// the host records the line in the local and global histories (tf Host.echoLocal): recording it
	// here too put every client message in them twice, and /recall showed each "% Loading
	// commands ..." line twice
	return false
}

// PrintText implements tf.Output.
func (e *Engine) PrintText(t tf.Target, attrs, text string) {
	e.outText(e.printTab(t), attrs, text)
}

// PrintRecalled implements tf.RecalledOutput: a line /recall brings back, in the colours it had and
// in the output style of the game's lines, not as a message of the client's own. It is shown, not
// recorded again.
func (e *Engine) PrintRecalled(t tf.Target, prefix string, h gtfparser.HistLine) {
	var spans []gui.Span
	if st, ok := h.Styled.([]gui.Span); ok && len(st) > 0 {
		spans = slices.Clone(st)
	} else {
		spans = ansiSpans(h.Text)
	}
	if prefix != "" {
		spans = append([]gui.Span{{S: prefix}}, spans...)
	}
	o := e.printTab(t)
	switch {
	case o.aw != nil:
		if e.att.showGame != nil && o.aw.window != "" {
			e.att.showGame(o.aw.window, spans)
			return
		}
		e.attShow(o.aw, protoSpans(spans))
	case o.win != "":
		if e.att.showGame != nil {
			e.att.showGame(o.win, spans)
			return
		}
		e.att.show(o.win, spans)
	default:
		e.show(o.s, gui.Line{Kind: gui.KindGame, Spans: spans})
	}
}

// WorldOutput implements tf.Output (tf's world_output: history, log, screen).
func (e *Engine) WorldOutput(world string, t gtfparser.AttrString) {
	if s := e.sessions[world]; s != nil {
		e.showWorldLineKind(s, gui.KindSystem, e.attrSpans(t), t.Text, nil)
	}
}

// DisplayGameLine implements tf.Output (fake_recv after triggers).
func (e *Engine) DisplayGameLine(world, text string) {
	if s := e.sessions[world]; s != nil {
		e.showWorldLine(s, ansiSpans(text), text, nil)
	}
}

// Alert implements tf.Output: the status bar's alert.
func (e *Engine) Alert(text string) {
	e.emitOnce("", "notice", map[string]any{"level": "info", "text": text})
}

// MarkAlert implements tf.Output.
func (e *Engine) MarkAlert(string) {}

// CaptureFailed implements tf.Output. It also counts such a failure (an unknown command, a file
// not loaded) at start-up.
func (e *Engine) CaptureFailed() { e.bootProblem("") }

// ScheduleRender implements tf.Output: the window draws on its own; the TF status fields are sent
// again after this unit of work if they changed.
func (e *Engine) ScheduleRender() { e.statusDirty = true }
