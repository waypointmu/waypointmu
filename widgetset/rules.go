// SPDX-License-Identifier: GPL-3.0-or-later

package widgetset

// rules.go: when a widget is suggested. A widget has two expression trees, When ("suggest when")
// and Never ("never suggest when"). A tree is nested groups, each joined by AND (op "all") or OR
// (op "any") and optionally negated, with conditions as leaves. A condition names a kind and one or
// more values that mean any-of:
//
//	oob    the game sends one of these GMCP or MSDP message names (a prefix: Room matches Room.Info)
//	game   the game is one of these kinds, families or TinyFugue world types
//	world  the world is one of these (by World Manager id, so renames do not break it)
//	text   a line of the game's ordinary text contains (or, with regex, matches) one of these
//
// The widget is suggested when When is true and Never is not. An exact-world condition the player
// put in When wins over Never. Nothing is ever required to come from out-of-band data. Suggesting
// only offers: it never switches a widget on or installs anything.

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"regexp/syntax"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/session"
)

// Condition kinds.
const (
	RuleOOB   = "oob"
	RuleGame  = "game"
	RuleWorld = "world"
	RuleText  = "text"
)

// Rule is the old flat rule (files written before the expression trees): read, converted, never written.
type Rule struct {
	Kind  string `json:"kind"`
	Value string `json:"value"`
	Label string `json:"label,omitempty"`
	Regex bool   `json:"regex,omitempty"`
}

// Node is a group (Kind empty: Op "all" or "any" over Items) or a condition (Kind set, Values any-of).
type Node struct {
	Op     string   `json:"op,omitempty"`
	Not    bool     `json:"not,omitempty"`
	Items  []Node   `json:"items,omitempty"`
	Kind   string   `json:"kind,omitempty"`
	Values []string `json:"values,omitempty"`
	// Regex says a text condition's values are regular expressions (else plain, case-insensitive substrings).
	Regex bool `json:"regex,omitempty"`
	// Labels are world names when chosen, parallel to Values, to show if a world is gone.
	Labels []string `json:"labels,omitempty"`
}

// IsCond reports whether n is a condition.
func (n Node) IsCond() bool { return n.Kind != "" }

// Limits.
const (
	MaxDepth      = 6
	MaxNodes      = 64
	MaxValues     = 24
	MaxPattern    = 200
	maxProgram    = 400  // instructions in a compiled pattern
	maxTextLine   = 2048 // bytes of a line looked at
	maxTextPerSec = 300  // lines a world's text conditions look at in a second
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

// GameHost is what a Host adds to evaluate game-type and exact-world conditions.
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

// needsKnown says whether judging v needs the game type settled (a TinyFugue type does not).
func needsKnown(v string) bool {
	v = strings.ToLower(v)
	if isFamily(v) {
		return true
	}
	_, ok := session.GameKindOf(v)
	return ok
}

// gameMatches reports whether v (a kind, a family or a TinyFugue world type) names the game.
func gameMatches(v string, g GameInfo) bool {
	v = strings.ToLower(v)
	if isFamily(v) {
		return g.Known && g.Family == v
	}
	if _, ok := session.GameKindOf(v); ok {
		return g.Known && g.Type == v
	}
	tf := strings.ToLower(g.TFType)
	return tf != "" && (tf == v || strings.HasPrefix(tf, v+"."))
}

func gameLabel(v string) string {
	v = strings.ToLower(v)
	if n, ok := familyNames[v]; ok {
		return n
	}
	if _, ok := session.GameKindOf(v); ok {
		return session.GameTypeName(v)
	}
	return "TinyFugue " + v
}

// familyNames are what the families are called to a player.
var familyNames = map[string]string{
	"mush": "MUSH-type", "diku": "Diku-style", "lp": "LPmud-type", "moo": "MOO-type", "evennia": "Evennia",
	"muck": "MUCK-type", "cold": "ColdMUD-type", "coffeemud": "CoffeeMUD", "ironrealms": "Iron Realms", "custom": "other MUD",
}

var tfTypePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,31}$`)

// CompilePattern checks and compiles a text condition's pattern: its length and the size of the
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

// ---- validation

// CleanTree checks and tidies an expression tree (nil for an empty one): kinds and values are
// checked, empty groups dropped, depth and size capped.
func CleanTree(n *Node) (*Node, error) {
	if n == nil {
		return nil, nil
	}
	count := 0
	out, err := cleanNode(*n, 1, false, &count)
	if err != nil || out == nil {
		return nil, err
	}
	return out, nil
}

func cleanNode(n Node, depth int, underNot bool, count *int) (*Node, error) {
	if depth > MaxDepth {
		return nil, fmt.Errorf("rules nest up to %d levels", MaxDepth)
	}
	if *count++; *count > MaxNodes {
		return nil, fmt.Errorf("a rule has up to %d parts", MaxNodes)
	}
	if n.IsCond() {
		return cleanCond(n, underNot)
	}
	n.Kind, n.Values, n.Regex, n.Labels = "", nil, false, nil
	switch n.Op = strings.ToLower(strings.TrimSpace(n.Op)); n.Op {
	case "":
		n.Op = "all"
	case "all", "any":
	default:
		return nil, fmt.Errorf("%q is not AND or OR (all or any)", n.Op)
	}
	var items []Node
	for _, it := range n.Items {
		c, err := cleanNode(it, depth+1, underNot || n.Not, count)
		if err != nil {
			return nil, err
		}
		if c != nil {
			items = append(items, *c)
		}
	}
	if len(items) == 0 {
		return nil, nil
	}
	n.Items = items
	return &n, nil
}

func cleanCond(n Node, underNot bool) (*Node, error) {
	n.Op, n.Items = "", nil
	n.Kind = strings.ToLower(strings.TrimSpace(n.Kind))
	var vals, labels []string
	for i, v := range n.Values {
		v = strings.TrimSpace(v)
		if v == "" {
			continue
		}
		switch n.Kind {
		case RuleOOB:
			if len(v) > 100 || strings.ContainsAny(v, " \t\r\n") {
				return nil, fmt.Errorf("%q is not a message name (like Room.Info)", v)
			}
		case RuleGame:
			v = strings.ToLower(v)
			if !tfTypePattern.MatchString(v) {
				return nil, fmt.Errorf("%q is not a game type or family", v)
			}
		case RuleWorld:
			if len(v) > 100 || strings.ContainsFunc(v, func(c rune) bool { return c < ' ' }) {
				return nil, errors.New("choose a world")
			}
		case RuleText:
			if n.Regex {
				if _, err := CompilePattern(v); err != nil {
					return nil, err
				}
			} else if len(v) > MaxPattern {
				return nil, fmt.Errorf("the text is up to %d characters", MaxPattern)
			}
		default:
			return nil, fmt.Errorf("%q is not a kind of condition (oob, game, world or text)", n.Kind)
		}
		if slices.Contains(vals, v) {
			continue
		}
		vals = append(vals, v)
		if n.Kind == RuleWorld && i < len(n.Labels) {
			labels = append(labels, strings.TrimSpace(n.Labels[i]))
		}
	}
	if n.Kind != RuleOOB && n.Kind != RuleGame && n.Kind != RuleWorld && n.Kind != RuleText {
		return nil, fmt.Errorf("%q is not a kind of condition (oob, game, world or text)", n.Kind)
	}
	if len(vals) == 0 {
		return nil, fmt.Errorf("a %s condition needs a value", n.Kind)
	}
	if len(vals) > MaxValues {
		return nil, fmt.Errorf("up to %d values in a condition", MaxValues)
	}
	if n.Kind == RuleText && (n.Not || underNot) {
		return nil, errors.New("a text condition cannot be negated: a line either matched or has not yet")
	}
	if n.Kind != RuleText {
		n.Regex = false
	}
	if len(labels) != len(vals) {
		labels = nil
	}
	n.Values, n.Labels = vals, labels
	return &n, nil
}

// ---- old shapes

// legacyTrees are the trees of an old flat definition: each Rule and each Suggest name is one
// OR-ed condition; NotIn (and the families Families leaves out) is a never-condition.
func legacyTrees(d Def) (when, never *Node) {
	var items []Node
	for _, r := range d.Rules {
		c := Node{Kind: r.Kind, Values: []string{r.Value}, Regex: r.Regex}
		if r.Kind == RuleWorld && r.Label != "" {
			c.Labels = []string{r.Label}
		}
		items = append(items, c)
	}
	for _, n := range d.Suggest {
		if n = strings.TrimSpace(n); n != "" && !slices.ContainsFunc(items, func(c Node) bool { return c.Kind == RuleOOB && c.Values[0] == n }) {
			items = append(items, Node{Kind: RuleOOB, Values: []string{n}})
		}
	}
	switch len(items) {
	case 0:
	case 1:
		when = &items[0]
	default:
		when = &Node{Op: "any", Items: items}
	}
	notIn := slices.Clone(d.NotIn)
	for _, f := range families {
		if len(d.Families) > 0 && !slices.Contains(d.Families, f) && !slices.Contains(notIn, f) {
			notIn = append(notIn, f)
		}
	}
	if len(notIn) > 0 {
		never = &Node{Kind: RuleGame, Values: notIn}
	}
	return when, never
}

// normalized is d as the rest of the code reads it: old flat rules, Suggest, NotIn and Families
// become the trees, and the old fields are empty.
func normalized(d Def) Def {
	if d.When == nil || d.Never == nil {
		when, never := legacyTrees(d)
		if d.When == nil {
			d.When = when
		}
		if d.Never == nil {
			d.Never = never
		}
	}
	d.Rules, d.Suggest, d.NotIn, d.Families = nil, nil, nil, nil
	for i, f := range d.Mine {
		switch f {
		case "rules":
			d.Mine[i] = "when"
		case "notIn":
			d.Mine[i] = "never"
		}
	}
	return d
}

// oobNames are the message names a tree positively waits for (the flat mirror old clients read).
func oobNames(n *Node, under bool, out *[]string) {
	if n == nil {
		return
	}
	if n.IsCond() {
		if n.Kind == RuleOOB && !n.Not && !under {
			for _, v := range n.Values {
				if !slices.Contains(*out, v) {
					*out = append(*out, v)
				}
			}
		}
		return
	}
	for i := range n.Items {
		oobNames(&n.Items[i], under || n.Not, out)
	}
}

func treesEqual(a, b *Node) bool {
	x, _ := json.Marshal(a)
	y, _ := json.Marshal(b)
	return string(x) == string(y)
}

// ---- evaluation

type tri int

const (
	triNo tri = iota
	triYes
	triUnknown
)

type result struct {
	t     tri
	why   string
	world bool // true through a positive exact-world condition
}

type evalCtx struct {
	g        GameInfo
	haveGame bool
	seen     map[string]bool
	hit      map[string]bool // text conditions that matched (id\x00key)
	id       string
	optKey   string // the one text condition (by condKey) counted as matched, to ask if it could still decide
}

func nameMatches(n, want string) bool {
	w := strings.ToLower(want)
	return n == w || strings.HasPrefix(n, w+".")
}

func condKey(n Node) string {
	r := "s"
	if n.Regex {
		r = "r"
	}
	return n.Kind + "\x00" + r + "\x00" + strings.Join(n.Values, "\x00")
}

// cost orders a group's items: cheap conditions first, text last, groups in between.
func cost(n Node) int {
	switch {
	case !n.IsCond():
		return 2
	case n.Kind == RuleText:
		return 3
	case n.Kind == RuleOOB:
		return 1
	}
	return 0
}

func (c *evalCtx) cond(n Node) result {
	r := result{t: triNo}
	switch n.Kind {
	case RuleOOB:
		for _, v := range n.Values {
			for name := range c.seen {
				if nameMatches(name, v) {
					r = result{t: triYes, why: "the game sends " + v}
				}
			}
			if r.t == triYes {
				break
			}
		}
	case RuleText:
		if (c.optKey != "" && c.optKey == condKey(n)) || c.hit[c.id+"\x00"+condKey(n)] {
			r = result{t: triYes, why: "the game's text matched " + fmt.Sprintf("%q", n.Values[0])}
		}
	case RuleGame:
		if !c.haveGame {
			return result{t: triUnknown}
		}
		unknown := false
		for _, v := range n.Values {
			switch {
			case gameMatches(v, c.g):
				r = result{t: triYes, why: "this is a " + gameLabel(v) + " game"}
			case needsKnown(v) && !c.g.Known:
				unknown = true
			}
			if r.t == triYes {
				break
			}
		}
		if r.t != triYes && unknown {
			return result{t: triUnknown}
		}
	case RuleWorld:
		if !c.haveGame {
			return result{t: triUnknown}
		}
		if c.g.WorldID != "" && slices.Contains(n.Values, c.g.WorldID) {
			r = result{t: triYes, why: "you chose this world for it", world: !n.Not}
		}
	}
	return c.negate(r, n.Not)
}

func (c *evalCtx) negate(r result, not bool) result {
	if !not {
		return r
	}
	switch r.t {
	case triYes:
		return result{t: triNo}
	case triNo:
		return result{t: triYes, why: "that does not hold"}
	}
	return r
}

func (c *evalCtx) node(n Node) result {
	if n.IsCond() {
		return c.cond(n)
	}
	items := slices.Clone(n.Items)
	slices.SortStableFunc(items, func(a, b Node) int { return cost(a) - cost(b) })
	isAny := n.Op == "any"
	out := result{t: triNo}
	if !isAny {
		out = result{t: triYes}
	}
	var whys []string
	for _, it := range items {
		r := c.node(it)
		if isAny {
			switch {
			case r.t == triYes && (r.world || out.t != triYes):
				out = r
				if r.world {
					return c.negate(out, n.Not)
				}
			case r.t == triUnknown && out.t == triNo:
				out = r
			}
			continue
		}
		switch r.t {
		case triNo:
			return c.negate(result{t: triNo}, n.Not)
		case triUnknown:
			out.t = triUnknown
		default:
			if r.why != "" {
				whys = append(whys, r.why)
			}
			out.world = out.world || r.world
		}
	}
	if !isAny {
		out.why = strings.Join(whys, " and ")
		if out.t == triUnknown {
			out.why = ""
		}
	}
	return c.negate(out, n.Not)
}

// verdict is how a widget's trees see a world.
type verdict struct {
	matched bool
	why     string // the plain reason it is suggested
	held    string // the plain reason it is not (while matched)
}

func (s *Set) ctx(world string, d Def, optKey string) *evalCtx {
	c := &evalCtx{id: d.ID, optKey: optKey, seen: map[string]bool{}, hit: map[string]bool{}}
	c.g, c.haveGame = s.game(world)
	s.mu.Lock()
	for k := range s.seen[world] {
		c.seen[k] = true
	}
	for k, v := range s.textHit[world] {
		c.hit[k] = v
	}
	s.mu.Unlock()
	return c
}

// evaluate applies d's trees to world. d is normalized.
func (s *Set) evaluate(world string, d Def) verdict {
	if d.When == nil {
		return verdict{}
	}
	c := s.ctx(world, d, "")
	w := c.node(*d.When)
	if w.t != triYes {
		return verdict{}
	}
	v := verdict{matched: true, why: w.why}
	if d.Never == nil || !c.haveGame || w.world {
		return v
	}
	switch n := c.node(*d.Never); n.t {
	case triYes:
		v.held = "held back: " + n.why
	case triUnknown:
		v.held = "waiting to learn what kind of game this is"
	}
	return v
}

// canMatch says whether a text condition (key) could still matter: for one under "suggest when",
// whether When could become true with it matched; for one under "never", whether When holds now.
// It is the cheap check before a text pattern is run on a line.
func (s *Set) canMatch(world string, t textRule) bool {
	d := t.d
	if d.When == nil {
		return false
	}
	if t.never {
		return s.ctx(world, d, "").node(*d.When).t != triNo
	}
	return s.ctx(world, d, t.key).node(*d.When).t != triNo
}

// ---- text conditions: plain lines of the game

type textRule struct {
	d     Def
	never bool // in the never tree
	key   string
	sub   string // lower-case substring, or the literal prefix a pattern needs
	re    *regexp.Regexp
}

type textState struct {
	rules []textRule
	at    time.Time // when the file was last read
}

type rate struct {
	start time.Time
	n     int
}

func collectText(d Def, n *Node, never bool, out *[]textRule) {
	if n == nil {
		return
	}
	if n.IsCond() {
		if n.Kind != RuleText {
			return
		}
		for _, v := range n.Values {
			t := textRule{d: d, never: never, key: condKey(*n)}
			if n.Regex {
				re, err := CompilePattern(v)
				if err != nil {
					continue
				}
				t.re = re
				lit, _ := re.LiteralPrefix()
				t.sub = strings.ToLower(lit)
			} else {
				t.sub = strings.ToLower(v)
			}
			*out = append(*out, t)
		}
		return
	}
	for i := range n.Items {
		collectText(d, &n.Items[i], never, out)
	}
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
			if d.Declared && !s.available(s.installedID(d.Package)) {
				continue
			}
			have[d.ID] = true
			all = append(all, d)
		}
		for _, d := range s.declared() {
			if !have[d.ID] {
				all = append(all, d)
			}
		}
		for _, d := range all {
			d = normalized(d)
			collectText(d, d.When, false, &st.rules)
			collectText(d, d.Never, true, &st.rules)
		}
	}
	s.mu.Lock()
	s.text = st
	s.mu.Unlock()
	return st.rules
}

// Text looks at one ordinary line of a game for the text conditions and returns the widgets it
// newly suggests (each once per world). It is cheap when no widget has a text condition: a
// substring check first, then whether the rest of the widget's expression can still be true, and
// only then the pattern. A world looks at no more than maxTextPerSec lines a second, and a
// condition that has matched in a world stops looking.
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
		k := t.d.ID + "\x00" + t.key
		if hits[k] || slices.Contains(found, k) {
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
		if !s.canMatch(world, t) {
			continue
		}
		if t.re != nil && !t.re.MatchString(line) {
			continue
		}
		found = append(found, k)
	}
	if len(found) == 0 {
		return nil
	}
	s.mu.Lock()
	if s.textHit[world] == nil {
		s.textHit[world] = map[string]bool{}
	}
	for _, k := range found {
		s.textHit[world][k] = true
	}
	s.mu.Unlock()
	return append(s.Reconcile(world), s.newlySuggested(world)...)
}

// ---- words

// Describe is a tree in plain words (world ids shown as given, or by names).
func Describe(n *Node, names map[string]string) string {
	if n == nil {
		return ""
	}
	if n.IsCond() {
		return describeCond(*n, names)
	}
	var parts []string
	for i := range n.Items {
		p := Describe(&n.Items[i], names)
		if !n.Items[i].IsCond() && len(n.Items) > 1 {
			p = "(" + p + ")"
		}
		parts = append(parts, p)
	}
	joiner := " and "
	if n.Op == "any" {
		joiner = " or "
	}
	out := strings.Join(parts, joiner)
	if n.Not {
		out = "not (" + out + ")"
	}
	return out
}

func anyOf(vals []string) string {
	switch len(vals) {
	case 0:
		return ""
	case 1:
		return vals[0]
	}
	return strings.Join(vals[:len(vals)-1], ", ") + " or " + vals[len(vals)-1]
}

func describeCond(n Node, names map[string]string) string {
	var v []string
	for i, x := range n.Values {
		switch n.Kind {
		case RuleGame:
			v = append(v, gameLabel(x))
		case RuleWorld:
			name := names[x]
			if name == "" && i < len(n.Labels) {
				name = n.Labels[i]
			}
			if name == "" {
				name = x
			}
			v = append(v, name)
		default:
			v = append(v, x)
		}
	}
	not := ""
	if n.Not {
		not = "not "
	}
	switch n.Kind {
	case RuleOOB:
		if n.Not {
			return "the game does not send " + anyOf(v)
		}
		return "the game sends " + anyOf(v)
	case RuleGame:
		return "the game is " + not + anyOf(v)
	case RuleWorld:
		return "the world is " + not + anyOf(v)
	case RuleText:
		if n.Regex {
			return "a line of text matches " + anyOf(v)
		}
		return "a line of text contains " + anyOf(v)
	}
	return n.Kind
}

// Choice is one game type a condition can name.
type Choice struct {
	Value string `json:"value"`
	Label string `json:"label"`
	Short string `json:"short"` // for sentences
	Group string `json:"group"` // kind, family or tf
	// Family is a kind's family, so a test can tell what family a game kind is in.
	Family string `json:"family,omitempty"`
}

// tfTypes are the TinyFugue world types worth offering (others can be typed).
var tfTypes = []string{"tiny", "tiny.mush", "tiny.mud", "tiny.muck", "telnet"}

// Choices lists what a "game" condition can name: the families, the engine's kinds and TinyFugue
// world types.
func Choices() []Choice {
	var out []Choice
	for _, f := range families {
		out = append(out, Choice{Value: f, Label: familyNames[f] + " (every game of the family)", Short: familyNames[f], Group: "family"})
	}
	for _, k := range session.GameKinds {
		if isFamily(k.Type) {
			continue
		}
		out = append(out, Choice{Value: k.Type, Label: k.Name, Short: k.Name, Group: "kind", Family: k.Family})
	}
	for _, t := range tfTypes {
		out = append(out, Choice{Value: t, Label: "TinyFugue world type " + t, Short: "TinyFugue " + t, Group: "tf"})
	}
	return out
}

// RuleSummary is a widget's suggestion in one plain sentence.
func RuleSummary(d Def, names map[string]string) string {
	d = normalized(d)
	if d.When == nil {
		return "never suggested"
	}
	s := "suggested when " + Describe(d.When, names)
	if d.Never != nil {
		s += "; never when " + Describe(d.Never, names)
	}
	return s
}
