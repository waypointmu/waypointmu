// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// a11ycmd.go: /a11y, the accessibility announcement commands a TF script (usually a trigger or a
// hook) can use. They are an extension of the client, not part of the TinyFugue core: they only
// say how the window should speak.
//
//	/a11y say [-i] [-a] <text>   speak text for this line (-i important, -a the line is still spoken too)
//	/a11y sound [<name>]         play a cue (name "beep" or none: the accessibility beep)
//	/a11y category <name>        tag the line: channel, page, combat, system or any name
//	/a11y mute | unmute          do not speak this line (it still displays, logs and matches triggers)
//	/a11y off | on               every /a11y command but list/on/off does nothing while off
//	/a11y list [-j]              the announcement rules (macros named a11y_<n>); -j sends them to the window as the "a11y-rules" event
//
// While a game line goes through the triggers the commands annotate that line (the annotation
// travels with the line to the window, gui.Line.A11y). Anywhere else, in a hook such as CONNECT
// or PROMPT or typed at the prompt, say and sound are announced at once through the "a11y"
// event. Several commands on one line add up: says are joined in the order the triggers ran,
// important and category and sound are the last one set, mute follows the last mute or unmute.

import (
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/front/gui"
)

const a11yUsage = "% usage: /a11y say [-i] [-a] <text> | sound [<name>] | category <name> | mute | unmute | on | off | list"

// a11yMaxSay bounds what one line may ask to be spoken.
const a11yMaxSay = 500

type a11yState struct {
	mu   sync.Mutex
	cur  map[string]*gui.A11y // by world: the annotation of the line in the triggers now
	disa bool                 // /a11y off
}

// a11yBegin starts the annotation of a world's line.
func (e *Engine) a11yBegin(world string) {
	e.a11y.mu.Lock()
	defer e.a11y.mu.Unlock()
	if e.a11y.cur == nil {
		e.a11y.cur = map[string]*gui.A11y{}
	}
	e.a11y.cur[world] = &gui.A11y{}
}

// a11yTake ends it and returns the annotation (nil when nothing was said).
func (e *Engine) a11yTake(world string) *gui.A11y {
	e.a11y.mu.Lock()
	defer e.a11y.mu.Unlock()
	a := e.a11y.cur[world]
	delete(e.a11y.cur, world)
	if a.Empty() {
		return nil
	}
	return a
}

// a11yLeftover announces what a line that was not shown (gagged) asked to say or play. Mute and
// category mean nothing for it.
func (e *Engine) a11yLeftover(s *session) {
	a := s.nextNote
	s.nextNote = nil
	if a == nil || (a.Say == "" && a.Sound == "") {
		return
	}
	e.a11yEvent(s.id(), &gui.A11y{Say: a.Say, Important: a.Important, Sound: a.Sound, Category: a.Category})
}

func (e *Engine) a11yEvent(session string, a *gui.A11y) {
	e.emitOnce(session, "a11y", map[string]any{"session": session, "a11y": a})
}

// cmdA11y is /a11y.
func (e *Engine) cmdA11y(args string) {
	args = strings.TrimSpace(args)
	sub, rest, _ := strings.Cut(args, " ")
	rest = strings.TrimSpace(rest)
	switch strings.ToLower(sub) {
	case "on", "off":
		e.a11y.mu.Lock()
		e.a11y.disa = strings.EqualFold(sub, "off")
		e.a11y.mu.Unlock()
		e.echo("% a11y: announcements " + strings.ToLower(sub))
		return
	case "list":
		if rest == "-j" {
			e.a11yRules()
		} else {
			e.a11yList()
		}
		return
	}
	e.a11y.mu.Lock()
	disabled := e.a11y.disa
	e.a11y.mu.Unlock()
	if disabled {
		return
	}
	world := e.in.CurrentWorld()
	note := &gui.A11y{}
	switch strings.ToLower(sub) {
	case "say":
		imp, also := false, false
		for strings.HasPrefix(rest, "-") {
			opt, tail, _ := strings.Cut(rest, " ")
			if opt == "--" {
				rest = strings.TrimSpace(tail)
				break
			}
			ok := len(opt) > 1
			for _, c := range opt[1:] {
				switch c {
				case 'i':
					imp = true
				case 'a':
					also = true
				default:
					ok = false
				}
			}
			if !ok {
				e.echo(a11yUsage)
				return
			}
			rest = strings.TrimSpace(tail)
		}
		if rest == "" {
			e.echo(a11yUsage)
			return
		}
		note.Say, note.Important, note.Also = clipRunes(rest, a11yMaxSay), imp, also
	case "sound":
		note.Sound = "beep"
		if rest != "" {
			note.Sound = clipRunes(strings.Fields(rest)[0], 64)
		}
	case "category":
		if rest == "" || strings.ContainsAny(rest, " \t") {
			e.echo(a11yUsage)
			return
		}
		note.Category = clipRunes(strings.ToLower(rest), 32)
	case "mute":
		note.Mute = true
	case "unmute":
	default:
		e.echo(a11yUsage)
		return
	}
	e.a11yApply(world, strings.ToLower(sub), note)
}

// a11yApply adds a command's effect to the line in the triggers, or announces it at once when no
// line of that world is.
func (e *Engine) a11yApply(world, sub string, n *gui.A11y) {
	e.a11y.mu.Lock()
	cur := e.a11y.cur[world]
	if cur != nil {
		switch sub {
		case "say":
			if cur.Say != "" {
				cur.Say += " "
			}
			cur.Say = clipRunes(cur.Say+n.Say, a11yMaxSay)
			cur.Important = cur.Important || n.Important
			cur.Also = cur.Also || n.Also
		case "sound":
			cur.Sound = n.Sound
		case "category":
			cur.Category = n.Category
		case "mute":
			cur.Mute = true
		case "unmute":
			cur.Mute = false
		}
		e.a11y.mu.Unlock()
		return
	}
	e.a11y.mu.Unlock()
	switch sub {
	case "say", "sound":
		n.Mute, n.Also = false, false
		e.a11yEvent(world, n)
	}
}

// A11yRule is a rule of the "a11y-rules" event: a macro named a11y_<n> as the window's rule list needs it.
type A11yRule struct {
	Name     string `json:"name"`
	Pattern  string `json:"pattern"`  // the -t pattern ("" for a hook)
	Style    string `json:"style"`    // glob, regexp or simple
	Hook     bool   `json:"hook"`     // a -h macro (its event is in the name: a11y_<n>_<EVENT>)
	Body     string `json:"body"`     // what the macro runs
	World    string `json:"world"`    // "" for every world
	Enabled  bool   `json:"enabled"`  // false when the macro's -E condition is 0
	Priority int    `json:"priority"` // -p
}

// a11yRules sends the window the announcement rules, the macros named a11y_<n>.
func (e *Engine) a11yRules() {
	rules := []A11yRule{}
	for _, m := range e.in.Macros() {
		if !strings.HasPrefix(m.Name, "a11y_") {
			continue
		}
		r := A11yRule{Name: m.Name, Body: m.Body, World: m.World, Enabled: strings.TrimSpace(m.Cond) != "0", Priority: m.Priority}
		if m.Trig != nil {
			r.Pattern, r.Style = m.Trig.Str, m.Trig.Style
		}
		if m.IsHook {
			r.Hook = true
		}
		rules = append(rules, r)
	}
	e.emitOnce("", "a11y-rules", map[string]any{"rules": rules})
}

// a11yList shows the world's announcement rules: the macros the rule builder writes, named a11y_<n>.
func (e *Engine) a11yList() {
	e.in.Exec("/list -mglob a11y_*")
}

func clipRunes(s string, n int) string {
	if r := []rune(s); len(r) > n {
		return string(r[:n])
	}
	return s
}
