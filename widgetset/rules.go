// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

// rules.go: when a widget is suggested. A widget has several Rules; any one that matches suggests
// it. NotIn holds a suggestion back for kinds of game. Nothing here is ever required to come from
// out-of-band data: a game type, an exact world or a pattern in ordinary text is enough.
//
// Order of precedence, most specific first: an exact world (a world id), a game kind (cobramush,
// circlemud...), a family (mush, diku...) or a TinyFugue world type (tiny.mush). A rule that names
// something more specific than the NotIn entry that matches the game beats it; an OOB message or a
// text pattern names nothing about the game, so a NotIn entry holds those back. Suggesting only
// ever offers: it never switches a widget on.

import (
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/session"
)

// Rule kinds.
const (
	RuleOOB   = "oob"   // the game sends this GMCP or MSDP message name (a prefix: Room matches Room.Info)
	RuleGame  = "game"  // the game is of this kind, family or TinyFugue world type
	RuleWorld = "world" // the world with this id (World Manager)
	RuleText  = "text"  // this text appears on an ordinary line of the game
)

// Rule is one reason to suggest a widget.
type Rule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	// Label is a world's name when the rule was made, to show if the world is gone.
	Label string `json:"label,omitempty"`
	// Regex says a text rule's Value is a regular expression (else a plain, case-insensitive substring).
	Regex bool `json:"regex,omitempty"`
}

// Limits.
const (
	MaxRules      = 16
	MaxNotIn      = 24
	MaxPattern    = 200
	maxProgram    = 400  // instructions in a compiled pattern
	maxTextLine   = 2048 // bytes of a line looked at
	maxTextPerSec = 300  // lines a world's text rules look at in a second
	textRecheck   = 2 * time.Second
)

// families are the game families (session.GameKind.Family).
var families = func() []string {
	var out []string
	for _, k := range session.GameKinds {
		if k.Family != "" && !slices.Contains(out, k.Family) {
			out = append(out, k.Family)
		}
	}
	return out
}()

func isFamily(v string) bool { return slices.Contains(families, v) }

// GameInfo is what a client knows of a world's game.
type GameInfo struct {
	Type    string // game kind ("" until settled)
	Family  string
	TFType  string // the world record's TinyFugue type (tiny.mush...)
	WorldID string // the saved world's id ("" for a quick connect)
	Known   bool   // the game type is settled
}

// GameHost is what a Host adds to evaluate game-type, exact-world and hold-back rules.
type GameHost interface {
	Game(world string) GameInfo
}

func (s *Set) game(world string) (GameInfo, bool) {
	switch h := s.host.(type) {
	case GameHost:
		return h.Game(world), true
	case FamilyHost:
		fam, known := h.GameFamily(world)
		return GameInfo{Family: fam, Known: known}, true
	}
	return GameInfo{}, false
}

// Rank of what a game rule or a NotIn entry names: the higher is more specific.
const (
	rankGeneral = 0 // an OOB name or a text pattern
	rankFamily  = 1 // a family or a TinyFugue world type
	rankKind    = 2
	rankWorld   = 3
)

// gameMatches reports whether v (a kind, a family or a TinyFugue world type) names the game.
func gameMatches(v string, g GameInfo) (bool, int) {
	v = strings.ToLower(v)
	if isFamily(v) {
		return g.Known && g.Family == v, rankFamily
	}
	if _, ok := session.GameKindOf(v); ok {
		return g.Known && g.Type == v, rankKind
	}
	tf := strings.ToLower(g.TFType)
	return tf != "" && (tf == v || strings.HasPrefix(tf, v+".")), rankFamily
}

func gameLabel(v string) string {
	v = strings.ToLower(v)
	switch {
	case v == "mush":
		return "MUSH-type"
	case isFamily(v):
		return v
	}
	if _, ok := session.GameKindOf(v); ok {
		return session.GameTypeName(v)
	}
	return "TinyFugue " + v
}

var tfTypePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// CompilePattern checks and compiles a text rule's pattern: its length and the size of the
// program are capped (Go's regular expressions run in linear time).
func CompilePattern(p string) (*regexp.Regexp, error) {
	if p == "" || len(p) > MaxPattern {
		return nil, fmt.Errorf("a pattern is 1 to %d characters", MaxPattern)
	}
	re, err := syntax.Parse(p, syntax.Perl)
	if err != nil {
		return nil, fmt.Errorf("pattern: %v", err)
	}
	prog, err := syntax.Compile(re.Simplify())
	if err != nil {
		return nil, fmt.Errorf("pattern: %v", err)
	}
	if len(prog.Inst) > maxProgram {
		return nil, errors.New("that pattern is too complicated")
	}
	return regexp.Compile(p)
}

// CleanRules checks and tidies a list of rules (an error names the first bad one).
func CleanRules(in []Rule) ([]Rule, error) {
	var out []Rule
	for _, r := range in {
		r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
		r.Value = strings.TrimSpace(r.Value)
		r.Label = strings.TrimSpace(r.Label)
		if len(r.Label) > 100 {
			r.Label = r.Label[:100]
		}
		switch r.Kind {
		case RuleOOB:
			r.Regex, r.Label = false, ""
			if r.Value == "" || len(r.Value) > 100 || strings.ContainsAny(r.Value, " \t\r\n") {
				return nil, fmt.Errorf("%q is not a message name (like Room.Info)", r.Value)
			}
		case RuleGame:
			r.Regex, r.Label = false, ""
			r.Value = strings.ToLower(r.Value)
			if !tfTypePattern.MatchString(r.Value) {
				return nil, fmt.Errorf("%q is not a game type or family", r.Value)
			}
		case RuleWorld:
			r.Regex = false
			if r.Value == "" || len(r.Value) > 100 || strings.ContainsFunc(r.Value, func(c rune) bool { return c < ' ' }) {
				return nil, errors.New("choose a world")
			}
		case RuleText:
			r.Label = ""
			if r.Regex {
				if _, err := CompilePattern(r.Value); err != nil {
					return nil, err
				}
			} else if r.Value == "" || len(r.Value) > MaxPattern {
				return nil, fmt.Errorf("the text is 1 to %d characters", MaxPattern)
			}
		default:
			return nil, fmt.Errorf("%q is not a kind of rule (oob, game, world or text)", r.Kind)
		}
		if !slices.Contains(out, r) {
			out = append(out, r)
		}
	}
	if len(out) > MaxRules {
		return nil, fmt.Errorf("a widget has up to %d rules", MaxRules)
	}
	return out, nil
}

// CleanNotIn checks the "do not suggest in" list.
func CleanNotIn(in []string) ([]string, error) {
	var out []string
	for _, v := range in {
		v = strings.ToLower(strings.TrimSpace(v))
		if v == "" {
			continue
		}
		if !tfTypePattern.MatchString(v) {
			return nil, fmt.Errorf("%q is not a game type or family", v)
		}
		if !slices.Contains(out, v) {
			out = append(out, v)
		}
	}
	if len(out) > MaxNotIn {
		return nil, fmt.Errorf("up to %d entries in the do-not-suggest list", MaxNotIn)
	}
	return out, nil
}

// normalized is d as the rest of the code reads it: the old Suggest names are oob rules, and the
// old Families (allow-only) are the NotIn of every other family.
func normalized(d Def) Def {
	rules := slices.Clone(d.Rules)
	for _, n := range d.Suggest {
		if n = strings.TrimSpace(n); n != "" && !slices.Contains(rules, Rule{Kind: RuleOOB, Value: n}) {
			rules = append(rules, Rule{Kind: RuleOOB, Value: n})
		}
	}
	d.Rules, d.Suggest = rules, nil
	notIn := slices.Clone(d.NotIn)
	if len(d.Families) > 0 {
		for _, f := range families {
			if !slices.Contains(d.Families, f) && !slices.Contains(notIn, f) {
				notIn = append(notIn, f)
			}
		}
		d.Families = nil
	}
	d.NotIn = notIn
	return d
}

// verdict is how a widget's rules see a world.
type verdict struct {
	matched bool
	why     string // the plain reason it is suggested
	held    string // the plain reason it is not (while matched)
}

func nameMatches(n, want string) bool {
	w := strings.ToLower(want)
	return n == w || strings.HasPrefix(n, w+".")
}

// evaluate applies d's rules to world. d is normalized.
func (s *Set) evaluate(world string, d Def) verdict {
	g, haveGame := s.game(world)
	best, why := -1, ""
	take := func(rank int, w string) {
		if rank > best {
			best, why = rank, w
		}
	}
	s.mu.Lock()
	seen := s.seen[world]
	hit := s.textHit[world][d.ID]
	s.mu.Unlock()
	for _, r := range d.Rules {
		switch r.Kind {
		case RuleOOB:
			for n := range seen {
				if nameMatches(n, r.Value) {
					take(rankGeneral, "the game sends "+r.Value)
					break
				}
			}
		case RuleText:
			if hit {
				take(rankGeneral, "the game's text matched "+fmt.Sprintf("%q", r.Value))
			}
		case RuleGame:
			if haveGame {
				if ok, rank := gameMatches(r.Value, g); ok {
					take(rank, "this is a "+gameLabel(r.Value)+" game")
				}
			}
		case RuleWorld:
			if haveGame && g.WorldID != "" && g.WorldID == r.Value {
				take(rankWorld, "you chose this world for it")
			}
		}
	}
	if best < 0 {
		return verdict{}
	}
	v := verdict{matched: true, why: why}
	if len(d.NotIn) == 0 || !haveGame || best == rankWorld {
		return v
	}
	if !g.Known {
		v.held = "waiting to learn what kind of game this is"
		return v
	}
	for _, n := range d.NotIn {
		if ok, rank := gameMatches(n, g); ok && rank >= best {
			v.held = fmt.Sprintf("it is not suggested for %s games", gameLabel(n))
			return v
		}
	}
	return v
}

// ---- text rules: plain lines of the game

type textRule struct {
	id  string
	sub string // lower-case substring, or the literal prefix a pattern needs
	re  *regexp.Regexp
}

type textState struct {
	rules []textRule
	at    time.Time // when the file was last read
}

type rate struct {
	start time.Time
	n     int
}

func (s *Set) textRules(now time.Time) []textRule {
	s.mu.Lock()
	if s.text != nil && now.Sub(s.text.at) < textRecheck {
		r := s.text.rules
		s.mu.Unlock()
		return r
	}
	s.mu.Unlock()
	st := &textState{at: now}
	if f, err := s.read(); err == nil {
		have := map[string]bool{}
		var all []Def
		for _, d := range f.Widgets {
			have[d.ID] = true
			all = append(all, d)
		}
		for _, d := range Known {
			if !have[d.ID] {
				all = append(all, d)
			}
		}
		for _, d := range all {
			for _, r := range d.Rules {
				if r.Kind != RuleText {
					continue
				}
				t := textRule{id: d.ID}
				if r.Regex {
					re, err := CompilePattern(r.Value)
					if err != nil {
						continue
					}
					t.re = re
					lit, _ := re.LiteralPrefix()
					t.sub = strings.ToLower(lit)
				} else {
					t.sub = strings.ToLower(r.Value)
				}
				st.rules = append(st.rules, t)
			}
		}
	}
	s.mu.Lock()
	s.text = st
	s.mu.Unlock()
	return st.rules
}

// Text looks at one ordinary line of a game for the text rules and returns the widgets it newly
// suggests (each once per world). It is cheap when no widget has a text rule (a substring check
// first, the pattern only when that passes), a world looks at no more than maxTextPerSec lines a
// second, and a rule that has matched in a world stops looking.
func (s *Set) Text(world, line string) []Def {
	if world == "" || line == "" {
		return nil
	}
	now := s.now()
	rules := s.textRules(now)
	if len(rules) == 0 {
		return nil
	}
	if len(line) > maxTextLine {
		line = line[:maxTextLine]
	}
	s.mu.Lock()
	r := s.rates[world]
	if r == nil {
		r = &rate{start: now}
		s.rates[world] = r
	}
	if now.Sub(r.start) >= time.Second {
		r.start, r.n = now, 0
	}
	r.n++
	over := r.n > maxTextPerSec
	hits := s.textHit[world]
	s.mu.Unlock()
	if over {
		return nil
	}
	var lower string
	var found []string
	for _, t := range rules {
		if hits[t.id] || slices.Contains(found, t.id) {
			continue
		}
		if t.sub != "" {
			if lower == "" {
				lower = strings.ToLower(line)
			}
			if !strings.Contains(lower, t.sub) {
				continue
			}
		}
		if t.re != nil && !t.re.MatchString(line) {
			continue
		}
		found = append(found, t.id)
	}
	if len(found) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.textHit[world] == nil {
		s.textHit[world] = map[string]bool{}
	}
	for _, id := range found {
		s.textHit[world][id] = true
	}
	s.mu.Unlock()
	return s.newlySuggested(world)
}

// Choice is one game type a rule can name.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Group string `json:"group"` // kind, family or tf
}

// tfTypes are the TinyFugue world types worth offering (others can be typed).
var tfTypes = []string{"tiny", "tiny.mush", "tiny.mud", "tiny.muck", "telnet"}

// Choices lists what a "game type" rule can name: the engine's kinds and families, and TinyFugue
// world types.
func Choices() []Choice {
	var out []Choice
	for _, f := range families {
		name := f
		if k, ok := session.GameKindOf(f); ok && f != "mush" {
			name = k.Name
		} else if f == "mush" {
			name = "MUSH-type"
		} else if f == "lp" {
			name = "LPmud-type"
		} else if f == "moo" {
			name = "MOO-type"
		} else if f == "cold" {
			name = "ColdMUD-type"
		}
		out = append(out, Choice{f, name + " (every game of the family)", "family"})
	}
	for _, k := range session.GameKinds {
		if isFamily(k.Type) {
			continue
		}
		out = append(out, Choice{k.Type, k.Name, "kind"})
	}
	for _, t := range tfTypes {
		out = append(out, Choice{t, "TinyFugue world type " + t, "tf"})
	}
	return out
}

// RuleSummary is a rule in one plain line (for lists and scripts).
func RuleSummary(r Rule) string {
	switch r.Kind {
	case RuleOOB:
		return "the game sends " + r.Value
	case RuleGame:
		return "the game is " + gameLabel(r.Value)
	case RuleWorld:
		if r.Label != "" {
			return "the world " + r.Label
		}
		return "the world " + r.Value
	case RuleText:
		if r.Regex {
			return "text matching " + r.Value
		}
		return "text " + fmt.Sprintf("%q", r.Value)
	}
	return r.Kind + " " + r.Value
}
