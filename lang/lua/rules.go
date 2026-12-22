package lua

import (
	"fmt"
	"strings"

	glua "github.com/waypointmu/gopher-lua"
	"github.com/waypointmu/waypointmu/trigger"
)

type ruleKind int

const (
	kEvent ruleKind = iota // wpmu.on(event, fn): line, prompt, connect, ...
	kTrigger
	kAlias
)

// rule is one registered handler, trigger or alias.
type rule struct {
	id       int
	seq      int
	kind     ruleKind
	event    string   // for kEvent
	varPat   string   // for a "var" event: the variable names it wants (exact, or a prefix ending in *); "" = all
	slash    string   // a package's slash command ("/mapper"), for HasCommand
	needs    []string // a package's listener for typed lines: delivered only with one of these
	owner    string
	fn       *glua.LFunction
	priority int
	world    string

	// trigger / alias
	re     *rx
	gag    bool
	style  styleMask
	region string // "line" (default) or "match"

	// trigger conditions beyond a text pattern (conds.go)
	color *trigger.ColorCond // the first condition is a colour condition (re is nil)
	all   []ruleCond         // an AND trigger's other conditions
	and   *trigger.And       // its partial matches
	fl    trigger.FireLength // lines it keeps firing on after a match

	removed bool
	off     bool // switched off by wpmu.triggers.enable
}

// ruleBefore reports whether a sorts before b: higher priority first, then
// registration order. This is the single, deterministic ordering rule.
func ruleBefore(a, b *rule) bool {
	if a.priority != b.priority {
		return a.priority > b.priority
	}
	return a.seq < b.seq
}

// addRule inserts ru keeping r.rules sorted. Caller holds mu.
func (r *Runtime) addRule(ru *rule) int {
	r.nextID++
	r.seq++
	ru.id, ru.seq = r.nextID, r.seq
	i := len(r.rules)
	for i > 0 && ruleBefore(ru, r.rules[i-1]) {
		i--
	}
	r.rules = append(r.rules, nil)
	copy(r.rules[i+1:], r.rules[i:])
	r.rules[i] = ru
	return ru.id
}

// remove deletes a rule or timer by id.
func (r *Runtime) remove(id int) bool {
	for i, ru := range r.rules {
		if ru.id == id {
			ru.removed = true
			r.rules = append(r.rules[:i:i], r.rules[i+1:]...)
			return true
		}
	}
	if t, ok := r.timers[id]; ok {
		t.removed = true
		if t.cancel != nil {
			t.cancel()
		}
		delete(r.timers, id)
		return true
	}
	return false
}

// removeOwner unregisters everything a script registered.
func (r *Runtime) removeOwner(name string) {
	r.dropWaits(func(s *coState) bool { return s.owner == name })
	kept := r.rules[:0:0]
	for _, ru := range r.rules {
		if ru.owner == name {
			ru.removed = true
			continue
		}
		kept = append(kept, ru)
	}
	r.rules = kept
	for id, t := range r.timers {
		if t.owner == name {
			t.removed = true
			if t.cancel != nil {
				t.cancel()
			}
			delete(r.timers, id)
		}
	}
}

// snapshot returns the rules for which keep is true, safe to iterate while
// handlers register or remove rules.
func (r *Runtime) snapshot(keep func(*rule) bool) []*rule {
	out := make([]*rule, 0, len(r.rules))
	for _, ru := range r.rules {
		if keep(ru) && !ru.off {
			out = append(out, ru)
		}
	}
	return out
}

// ---------------------------------------------------------------- patterns

const maxPatternLen = 4096

// compilePattern builds the matcher for a trigger or alias. Regex patterns use
// PCRE2 syntax (go-pcre; unanchored search). Non-regex patterns are globs matching the
// whole line: * captures any run, ? matches one character, \* and \? are
// literal.
func (r *Runtime) compilePattern(pat string, isRegex, icase bool) (*rx, error) {
	if len(pat) > maxPatternLen {
		return nil, fmt.Errorf("pattern longer than %d bytes", maxPatternLen)
	}
	expr := pat
	if !isRegex {
		expr = globToRegex(pat)
	}
	if icase {
		expr = "(?i)" + expr
	}
	return r.cachedRegex(expr)
}

func (r *Runtime) cachedRegex(expr string) (*rx, error) {
	if re, ok := r.regexes[expr]; ok {
		return re, nil
	}
	re, err := compileRx(expr)
	if err != nil {
		return nil, err
	}
	if len(r.regexes) >= 256 {
		r.regexes = map[string]*rx{}
	}
	r.regexes[expr] = re
	return re, nil
}

func globToRegex(g string) string {
	var sb strings.Builder
	sb.WriteString(`(?s)\A`)
	for i := 0; i < len(g); i++ {
		switch c := g[i]; c {
		case '*':
			sb.WriteString(`(.*?)`)
		case '?':
			sb.WriteString(`.`)
		case '\\':
			if i+1 < len(g) {
				i++
				sb.WriteString(quoteMeta(string(g[i])))
			} else {
				sb.WriteString(`\\`)
			}
		default:
			sb.WriteString(quoteMeta(string(c)))
		}
	}
	sb.WriteString(`\z`)
	return sb.String()
}

// matchTable builds the table passed to trigger/alias functions:
// m.text, m[0] (whole match), m[1..n] (captures), m.named, m.world, m.live,
// plus m.spans for triggers.
func matchTable(L *glua.LState, re *rx, text string, idx []int, world string, live bool) *glua.LTable {
	t := L.CreateTable(len(idx)/2, 5)
	t.RawSetString("text", glua.LString(text))
	t.RawSetString("world", glua.LString(world))
	t.RawSetString("live", glua.LBool(live))
	named := L.NewTable()
	names := re.subexpNames()
	for g := 0; g*2+1 < len(idx); g++ {
		v := glua.LString("")
		if idx[2*g] >= 0 {
			v = glua.LString(text[idx[2*g]:idx[2*g+1]])
		}
		t.RawSetInt(g, v)
		if g > 0 && names[g] != "" {
			named.RawSetString(names[g], v)
		}
	}
	t.RawSetString("named", named)
	return t
}
