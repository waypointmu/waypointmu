// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// The input line, keys and the macro list.

package tfe

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/waypointmu/gtfparser2/engine"
	"github.com/waypointmu/gtfparser2/perm"
)

// InputBuffer is the line being typed.
type InputBuffer struct {
	text     string
	pos      int
	OnChange func()
}

func (b *InputBuffer) Text() string { return b.text }
func (b *InputBuffer) Cursor() int  { return b.pos }

// Set replaces the line and the cursor's byte offset; a cursor outside the line is its end.
func (b *InputBuffer) Set(text string, cursor int) {
	if cursor < 0 || cursor > len(text) {
		cursor = len(text) // -1 is the end
	}
	b.text, b.pos = text, cursor
	if b.OnChange != nil {
		b.OnChange()
	}
}

// Input is the input line.
func (in *Interp) Input() *InputBuffer { return &in.input }

// SubmitInput enters the input line as typed.
func (in *Interp) SubmitInput() Value {
	line := in.input.text
	in.input.Set("", 0)
	in.scripted, in.recalling = false, recallState{}
	nested := in.busy > 0
	done := in.enter()
	secret := !in.LocalEcho("")
	if secret {
		in.e.SetSecretInput(true)
		defer in.e.SetSecretInput(false)
	}
	// %kecho: the engine does not echo what is typed.
	if !secret && in.e.Var("kecho") == "on" {
		in.Host.Echo(in.e.Var("kprefix") + line)
	}
	done()
	if !nested {
		o, ran := in.queue(engine.Work{Input: &engine.Input{Text: line, World: in.world},
			Source: engine.Source{Channel: perm.Typed, Typed: true}})
		if ran {
			return o.Value
		}
		// the debugger holds a run and this is its own command: run it now, as typed
	}
	defer in.enter()()
	if in.world == "" {
		return in.e.Type(line)
	}
	return in.e.TypeIn(engine.Context{Kind: engine.KindWorld, Name: in.world}, line)
}

// enterLine is /dokey newline. It counts as typed only for a key the person pressed, with
// nothing in the line that a script put there.
func (in *Interp) enterLine() {
	if in.inKey && !in.scripted {
		in.SubmitInput()
		return
	}
	line := in.input.text
	in.input.Set("", 0)
	in.scripted, in.recalling = false, recallState{}
	if in.scriptLines == nil {
		in.scriptLines = map[string]bool{}
	}
	in.scriptLines[line] = true         // in the history, but never the player's own words
	if line != "" && in.LocalEcho("") { // tf keeps no empty lines
		in.e.RecordHistory(engine.HistoryID{Kind: engine.HistoryInput}, engine.HistoryLine{Text: line, Time: time.Now()})
	}
	in.run(line)
}

// ---- macros ----

// Macro is a definition, as /list shows it.
type Macro struct {
	ID                    int
	Name, Body            string
	Cond, Bind, Keyname   string
	World                 string
	Trigger, Hook         string
	Trig                  *Pattern
	Priority, Shots, Prob int
	// Runs by cause (name, trigger, hook, key). Always zero: the engine does not count
	// them yet (docs/gtfparser2-wiring.md).
	Used              [4]int
	IsHook, Invisible bool
	Gag, Quiet, Fall  bool
}

// Pattern is a trigger's text and match style.
type Pattern struct{ Str, Style string }

const captureCommand = "tfe_capture"

// lines is what a listing command prints, one line at a time, without showing or recording it.
func (in *Interp) lines(command string) []string {
	var out []string
	old := in.capture
	in.capture = func(l string) { out = append(out, l) }
	defer func() { in.capture = old }()
	defer in.enter()()
	in.e.Exec("/quote -S /"+captureCommand+" `"+command, in.source())
	return out
}

// Macros are the definitions, oldest first.
func (in *Interp) Macros() []*Macro {
	if in.macros == nil {
		ds := in.e.Definitions()
		slices.SortFunc(ds, func(a, b engine.Definition) int { return a.Number - b.Number })
		ms := make([]*Macro, 0, len(ds))
		for _, d := range ds {
			ms = append(ms, in.macro(d))
		}
		in.macros = ms
	}
	return in.macros
}

func (in *Interp) macro(d engine.Definition) *Macro {
	m := &Macro{ID: d.Number, Name: d.Name, Body: d.Body, Cond: d.Condition, Bind: d.Key, Keyname: d.KeyName,
		World: d.World, Trigger: d.Trigger, Hook: d.Hook, IsHook: d.Hook != "", Priority: d.Priority,
		Prob: d.Chance, Shots: d.Shots, Invisible: d.Invisible, Gag: strings.Contains(d.Attrs, "g"),
		Quiet: d.Quiet, Fall: d.FallThrough}
	if m.Trigger != "" {
		style := d.Match
		if style == "" {
			style = in.e.Var("matching")
		}
		m.Trig = &Pattern{Str: m.Trigger, Style: style}
	}
	return m
}

// FindMacro is the latest macro of a name, or nil.
func (in *Interp) FindMacro(name string) *Macro {
	ms := in.Macros()
	for i := len(ms) - 1; i >= 0; i-- {
		if name != "" && ms[i].Name == name {
			return ms[i]
		}
	}
	return nil
}

// UndefID removes a macro by number.
func (in *Interp) UndefID(id int) bool {
	defer in.enter()()
	return in.e.Undefine(id)
}

// ---- keys ----

// Binding is a key sequence, as the terminal sends it, and its macro.
type Binding struct {
	Seq   string
	Macro *Macro
}

// Bindings are the key bindings, one per sequence, the latest winning.
func (in *Interp) Bindings() []Binding {
	byID := map[int]*Macro{}
	for _, m := range in.Macros() {
		byID[m.ID] = m
	}
	best := map[string]*Macro{}
	for _, k := range in.e.KeyBindings() {
		seq := ""
		if k.Key != "" {
			seq = PrintToAscii(k.Key)
		} else if h, ok := in.Host.(KeyHost); ok && k.KeyName != "" {
			seq = h.KeyCode(k.KeyName)
		}
		if m := byID[k.Number]; m != nil && seq != "" && (best[seq] == nil || best[seq].ID < m.ID) {
			best[seq] = m
		}
	}
	out := make([]Binding, 0, len(best))
	for s, m := range best {
		out = append(out, Binding{s, m})
	}
	slices.SortFunc(out, func(a, b Binding) int { return strings.Compare(a.Seq, b.Seq) })
	return out
}

// FindKey is the macro bound to exactly seq.
func (in *Interp) FindKey(seq string) (*Macro, bool) {
	for _, b := range in.Bindings() {
		if b.Seq == seq {
			return b.Macro, true
		}
	}
	return nil, false
}

// LastKeyTime is when a key was last pressed.
func (in *Interp) LastKeyTime() time.Time { return in.keyTime }

// KeyPressed takes bytes from the keyboard: a bound sequence runs its macro, the start of one
// is held, and other printable text goes into the input line.
func (in *Interp) KeyPressed(seq string) {
	in.keyTime = time.Now()
	in.keys += seq
	in.processKeys(false)
}

// FlushKeys stops waiting for the rest of a sequence.
func (in *Interp) FlushKeys() { in.processKeys(true) }

func (in *Interp) processKeys(force bool) {
	for in.keys != "" {
		bs := in.Bindings()
		match := -1
		longer := false
		for i, b := range bs {
			if strings.HasPrefix(in.keys, b.Seq) && (match < 0 || len(b.Seq) > len(bs[match].Seq)) {
				match = i
			}
			if len(b.Seq) > len(in.keys) && strings.HasPrefix(b.Seq, in.keys) {
				longer = true
			}
		}
		if longer && !force {
			return
		}
		if match >= 0 {
			b := bs[match]
			in.keys = in.keys[len(b.Seq):]
			if in.busy == 0 && b.Macro.Bind != "" {
				// queued, so that the run may /await and the debugger may hold it
				in.inKey = true
				in.queue(engine.Work{Key: b.Macro.Bind})
				in.inKey = false
				continue
			}
			done := in.enter()
			in.inKey = true
			switch {
			case b.Macro.Bind != "" && in.e.PressKey(b.Macro.Bind):
			case b.Macro.Name != "":
				in.e.Exec("/"+b.Macro.Name, in.source())
			default: // bound by key name (-B), which the engine cannot run: its body is run here
				in.ExecFull(b.Macro.Body)
			}
			in.inKey = false
			done()
			continue
		}
		c := in.keys[0]
		in.keys = in.keys[1:]
		t, p := in.input.text, in.input.pos
		switch {
		case c == '\r' || c == '\n': // Enter and Backspace need no binding, as in tf
			in.inKey = true
			in.enterLine()
			in.inKey = false
		case c == 0x7f || c == '\b':
			if p > 0 {
				_, n := utf8.DecodeLastRuneInString(t[:p])
				in.input.Set(t[:p-n]+t[p:], p-n)
			}
		case c >= 0x20:
			in.input.Set(t[:p]+string([]byte{c})+t[p:], p+1)
		}
	}
}

// option reads an option's argument, quoted or not, from the start of s.
func option(s string) (arg, rest string) {
	if s == "" {
		return "", ""
	}
	if q := s[0]; q == '\'' || q == '"' || q == '`' {
		var b strings.Builder
		for i := 1; i < len(s); i++ {
			switch {
			case s[i] == '\\' && i+1 < len(s) && (s[i+1] == q || s[i+1] == '\\'):
				i++
			case s[i] == q:
				return b.String(), s[i+1:]
			}
			b.WriteByte(s[i])
		}
		return b.String(), ""
	}
	arg, rest, _ = strings.Cut(s, " ")
	return arg, rest
}

// typedBefore reports a line in the input history that the player entered and no script wrote.
func (in *Interp) typedBefore(line string) bool {
	if line == "" || in.scriptLines[line] {
		return false
	}
	return slices.Contains(in.InputHistory(), line)
}
