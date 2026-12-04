// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/gtfparser/pcre"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// Permanent items: the player's own trees and the ones each Mudlet package brings
// (docs/design/07 "Permanent triggers"), kept in the world's itemtree.Tree (itemtree.go).
// Triggers, aliases, timers, keys, buttons and scripts are kept in tree order, every package's
// trees after the previous one's, and all of them before the temp items, as Mudlet keeps them.
// Each item is owned by the profile or its package (pkg:<name>), so RemoveOwned takes a
// package's all.

// pitem is the running state of one permanent item or group (its Item.Runtime). parent and
// children mirror the tree; the player's switch is it.Active.
type pitem struct {
	it       *mpkg.Item
	owner    string
	parent   *pitem
	children []*pitem
	removed  bool
	id       int
	broken   bool // its script or a pattern did not compile (Mudlet's mOK_code false)
	act      bool // timers: Mudlet's mActive, the switch the timer engine sets

	code *glua.LFunction // the item's script (nil when empty)

	// triggers
	res  []*pcre.Regexp    // per pattern (regex patterns)
	luas []*glua.LFunction // per pattern (Lua code patterns)
	cols [][2]int          // per pattern (colour patterns): fg, bg; -1 ignore, -2 default
	keep int               // lines the chain stays open (mKeepFiring)
	ml   []*mlState        // AND triggers: partial matches
	fg   *proto.Color      // colorizer
	bg   *proto.Color      //
	re   *pcre.Regexp      // aliases
	tm   func()            // timers: cancel
	due  float64           // timers: when it fires next
	push bool              // buttons: pushed down
	hnd  []string          // scripts: events registered
}

// mlState is one partial match of an AND (multi-line) trigger.
type mlState struct {
	next  int        // the pattern to match next
	lines int        // lines since the last condition matched
	skip  int        // line spacer: lines still to skip
	caps  [][]string // each condition's captures
}

// items is the world's tree and the layer's mirror of it.
type items struct {
	trigs   []*pitem
	aliases []*pitem
	timers  []*pitem
	keys    []*pitem
	buttons []*pitem
	scripts []*pitem

	tree       *itemtree.Tree
	cancel     func()         // stops the tree's Watch
	errs       *[]string      // where building an item reports what did not compile
	next       map[string]int // id series of the kinds that have no temporary items
	seen       map[string]int // highest ids a host's tree held at Install
	dirty      bool           // the player's items changed since the last save
	saveQueued bool
	autosave   string // the file this session's autosaves write
}

// on: the item's own switch is up and it compiled (Mudlet's isActive for every kind but timers).
func (p *pitem) on() bool { return !p.removed && p.it.Active && !p.broken }

// active: it and every group above it are on.
func (p *pitem) active() bool {
	for q := p; q != nil; q = q.parent {
		if !q.on() {
			return false
		}
	}
	return true
}

func (p *pitem) walk(f func(*pitem)) {
	f(p)
	for _, c := range p.children {
		c.walk(f)
	}
}

func walkAll(ps []*pitem, f func(*pitem)) {
	for _, p := range ps {
		p.walk(f)
	}
}

// compileCode compiles an item's script in the shared environment ("" gives nil).
func (m *Layer) compileCode(name, src string) (*glua.LFunction, error) {
	if strings.TrimSpace(src) == "" {
		return nil, nil
	}
	fn, err := lua.Load(m.L, strings.NewReader(src), "="+name)
	if err != nil {
		return nil, err
	}
	fn.Env = m.env
	return fn, nil
}

var colorPat = regexp.MustCompile(`^ANSI_COLORS_F\{(\d+|DEFAULT|IGNORE)\}_B\{(\d+|DEFAULT|IGNORE)\}$`)

func colorCode(s string) int {
	switch s {
	case "IGNORE":
		return -1
	case "DEFAULT":
		return -2
	}
	n, _ := strconv.Atoi(s)
	return n
}

// hexColor reads "#rrggbb" ("" and anything else: nil).
func hexColor(s string) *proto.Color {
	s = strings.TrimSpace(s)
	if len(s) != 7 || s[0] != '#' {
		return nil
	}
	v, err := strconv.ParseUint(s[1:], 16, 32)
	if err != nil {
		return nil
	}
	c := proto.RGB(uint8(v>>16), uint8(v>>8), uint8(v))
	return &c
}

// build makes the running state of an item that joined the tree, and of everything below it;
// errors are collected per item (errs may be nil), as Mudlet lists the items that did not compile
// and loads the rest.
func (m *Layer) build(it *mpkg.Item, parent *pitem, errs *[]string) *pitem {
	p := &pitem{it: it, owner: runOwner(it.Owner), parent: parent, id: it.ID}
	it.Runtime = p
	m.compileItem(p, errs)
	for _, c := range it.Children {
		p.children = append(p.children, m.build(c, p, errs))
	}
	return p
}

// chunkName is the name an item's script is compiled under (Mudlet's "Trigger: name", "Script:
// name", ...).
func chunkName(it *mpkg.Item) string {
	k := map[string]string{mpkg.KindTrigger: "Trigger", mpkg.KindTimer: "Timer", mpkg.KindAlias: "Alias",
		mpkg.KindAction: "Button", mpkg.KindScript: "Script", mpkg.KindKey: "Key"}[it.Kind]
	return k + ": " + it.Name
}

// compileItem compiles an item's script and patterns.
func (m *Layer) compileItem(p *pitem, errs *[]string) {
	it := p.it
	p.broken = false
	fail := func(format string, a ...any) {
		p.broken = true
		if errs != nil {
			// Mudlet's XMLimport: "name: error", in document order
			*errs = append(*errs, fmt.Sprintf("%s: %s", it.Name, fmt.Sprintf(format, a...)))
		}
	}
	p.code = nil
	if msg := itemCompileError(it); msg != "" {
		fail("%s", msg)
	} else if code, err := m.compileCode(chunkName(it), it.Script); err != nil {
		fail("%s", luaMessage(chunkName(it), err))
	} else {
		p.code = code
	}
	switch it.Kind {
	case mpkg.KindTrigger:
		p.res = make([]*pcre.Regexp, len(it.Patterns))
		p.luas = make([]*glua.LFunction, len(it.Patterns))
		p.cols = make([][2]int, len(it.Patterns))
		for i, pt := range it.Patterns {
			switch pt.Type {
			case mpkg.PatRegex:
				re, err := pcre.Compile(pt.Text, pcre.Options{UTF: true})
				if err != nil {
					fail(`Error: in item %d, perl regex "%s" failed to compile, reason: "%v".`, i+1, pt.Text, err)
				}
				p.res[i] = re
			case mpkg.PatLua:
				fn, err := m.compileCode(it.Name+" pattern", pt.Text)
				if err != nil {
					fail(`Error: in item %d, lua function "%s" failed to compile, reason: "%s".`, i+1, pt.Text, luaMessage(it.Name+" pattern", err))
				}
				p.luas[i] = fn
			case mpkg.PatColor:
				if sm := colorPat.FindStringSubmatch(pt.Text); sm != nil {
					p.cols[i] = [2]int{colorCode(sm[1]), colorCode(sm[2])}
				} else {
					p.cols[i] = [2]int{-1, -1}
				}
			}
		}
		if it.Colorizer {
			p.fg, p.bg = hexColor(it.Fg), hexColor(it.Bg)
		}
	case mpkg.KindAlias:
		if it.Regex != "" {
			re, err := pcre.Compile(it.Regex, pcre.Options{UTF: true})
			if err != nil {
				fail(`Error: in "Pattern:", faulty regular expression, reason: "%v".`, err)
			}
			p.re = re
		}
	case mpkg.KindAction:
		p.push = it.State
	}
}

// ---------------------------------------------------------------- triggers

// processPerm runs the permanent trigger trees over line y (before the temp triggers).
func (m *Layer) processPerm(l *mline, text, world string) {
	for _, p := range append([]*pitem(nil), m.items.trigs...) {
		m.matchTrigger(p, l, text, world, false)
	}
}

// matchTrigger is TTrigger::match for one item and, as its state says, its children.
func (m *Layer) matchTrigger(p *pitem, l *mline, text, world string, isCapture bool) bool {
	if !p.on() {
		return false
	}
	it := p.it
	met := false
	var caps []*capture
	if it.Multiline && len(it.Patterns) > 0 {
		met = m.matchAnd(p, l, text, world)
	} else {
		for i, pt := range it.Patterns {
			c := m.matchPattern(p, i, pt, l, text, world)
			if len(c) == 0 {
				continue
			}
			caps = c
			met = true
			p.keep = it.StayOpen
			m.firePerm(p, c, nil, world)
			break
		}
	}
	if !it.Filter {
		if met || len(it.Patterns) == 0 {
			for _, c := range p.children {
				m.matchTrigger(c, l, text, world, isCapture)
			}
		}
	} else if met {
		// a filter passes its children only what it matched (its groups, else the whole match)
		for _, c := range caps {
			gs := c.groups
			if len(gs) > 1 {
				gs = gs[1:]
			}
			for _, g := range gs {
				for _, ch := range p.children {
					m.matchTrigger(ch, l, g, world, true)
				}
			}
		}
	}
	if p.keep > 0 && !met {
		p.keep--
		for _, c := range p.children {
			m.matchTrigger(c, l, text, world, isCapture)
		}
		return true
	}
	return met
}

// matchPattern tests pattern i against the line; the captures of each match (one, or all of them
// with the /g option), nil when it does not match.
func (m *Layer) matchPattern(p *pitem, i int, pt mpkg.Pattern, l *mline, text, world string) []*capture {
	switch pt.Type {
	case mpkg.PatSubstring:
		if pt.Text == "" {
			return nil
		}
		at := strings.Index(text, pt.Text)
		if at < 0 {
			return nil
		}
		out := []*capture{plainCapture(text, at, pt.Text)}
		if p.it.PerlG {
			for off := at + len(pt.Text); ; {
				j := strings.Index(text[off:], pt.Text)
				if j < 0 {
					break
				}
				out = append(out, plainCapture(text, off+j, pt.Text))
				off += j + len(pt.Text)
			}
		}
		return out
	case mpkg.PatBegin:
		if pt.Text != "" && strings.HasPrefix(text, pt.Text) {
			return []*capture{plainCapture(text, 0, pt.Text)}
		}
	case mpkg.PatExact:
		if text == pt.Text {
			return []*capture{plainCapture(text, 0, pt.Text)}
		}
	case mpkg.PatRegex:
		re := p.res[i]
		if re == nil {
			return nil
		}
		c := regexCapture(re, text)
		if c == nil {
			return nil
		}
		out := []*capture{c}
		if p.it.PerlG {
			out = append(out, regexAll(re, text)...)
		}
		return out
	case mpkg.PatLua:
		fn := p.luas[i]
		if fn == nil {
			return nil
		}
		v, err := m.r.Call(lua.CallHandler, p.owner, world, fn)
		if err != nil || !glua.LVAsBool(v) {
			return nil
		}
		return []*capture{plainCapture(text, 0, text)}
	case mpkg.PatColor:
		if l == nil {
			return nil
		}
		return colorCaptures(l, text, p.cols[i])
	case mpkg.PatPrompt:
		if l != nil && l.prompt {
			return []*capture{plainCapture(text, 0, text)}
		}
	}
	return nil
}

// regexAll is the /g option: the captures of every match after the first.
func regexAll(re *pcre.Regexp, text string) []*capture {
	var out []*capture
	idx := re.Match(text, 0, false)
	for idx != nil {
		end := idx[1]
		if end == idx[0] {
			if end >= len(text) {
				break
			}
			_, w := utf8.DecodeRuneInString(text[end:])
			end += w
		}
		idx = re.Match(text, end, false)
		if idx == nil {
			break
		}
		c := &capture{}
		for g := 0; g+1 < len(idx); g += 2 {
			if idx[g] < 0 {
				c.groups = append(c.groups, "")
				c.pos = append(c.pos, [2]int{0, 0})
				continue
			}
			s := text[idx[g]:idx[g+1]]
			c.groups = append(c.groups, s)
			c.pos = append(c.pos, [2]int{utf8.RuneCountInString(text[:idx[g]]), utf8.RuneCountInString(s)})
		}
		out = append(out, c)
	}
	return out
}

// colorCaptures finds the runs of the line whose colours match (fg, bg: an ANSI number, -1
// ignore, -2 the default colour).
func colorCaptures(l *mline, text string, want [2]int) []*capture {
	if want[0] == -1 && want[1] == -1 {
		return nil
	}
	ok := func(c *proto.Color, w int) bool {
		switch {
		case w == -1:
			return true
		case w == -2:
			return c == nil
		case c == nil:
			return false
		case c.IsTrueColor():
			p := proto.Palette(uint8(w))
			return rgbOf(c, defaultFg) == rgbOf(&p, defaultFg)
		}
		return int(c.Index()) == w
	}
	var out []*capture
	runes := []rune(text)
	start := -1
	flush := func(end int) {
		if start >= 0 && end > start && end <= len(runes) {
			s := string(runes[start:end])
			out = append(out, &capture{groups: []string{s}, pos: [][2]int{{start, end - start}}})
		}
		start = -1
	}
	for x, ce := range l.cells {
		if ok(ce.f.fg, want[0]) && ok(ce.f.bg, want[1]) {
			if start < 0 {
				start = x
			}
			continue
		}
		flush(x)
	}
	flush(len(l.cells))
	return out
}

// matchAnd is an AND trigger: every pattern must match, in order, each within Delta lines of the
// one before (a line spacer pattern skips its number of lines).
func (m *Layer) matchAnd(p *pitem, l *mline, text, world string) bool {
	it := p.it
	delta := max(it.Delta, 0)
	var keep []*mlState
	fired := false
	try := func(st *mlState) bool {
		// advance st as far as this line allows; true when it is complete
		for st.next < len(it.Patterns) {
			pt := it.Patterns[st.next]
			if pt.Type == mpkg.PatLineSpacer {
				n, _ := strconv.Atoi(strings.TrimSpace(pt.Text))
				st.skip = n
				st.next++
				continue
			}
			if st.skip > 0 {
				st.skip--
				return false
			}
			c := m.matchPattern(p, st.next, pt, l, text, world)
			if len(c) == 0 {
				return false
			}
			st.caps = append(st.caps, c[0].groups)
			st.next++
			st.lines = 0
			if st.next < len(it.Patterns) && it.Patterns[st.next].Type != mpkg.PatLineSpacer {
				return false // the next condition is tested on a later line
			}
		}
		return true
	}
	for _, st := range p.ml {
		st.lines++
		if try(st) {
			m.fireAnd(p, st, world)
			fired = true
			continue
		}
		if st.lines <= delta || st.skip > 0 {
			keep = append(keep, st)
		}
	}
	st := &mlState{}
	if try(st) {
		m.fireAnd(p, st, world)
		fired = true
	} else if st.next > 0 {
		keep = append(keep, st)
	}
	if len(keep) > 64 {
		keep = keep[len(keep)-64:]
	}
	p.ml = keep
	return fired
}

func (m *Layer) fireAnd(p *pitem, st *mlState, world string) {
	p.keep = p.it.StayOpen
	var last *capture
	if n := len(st.caps); n > 0 {
		last = &capture{groups: st.caps[n-1]}
	} else {
		last = &capture{groups: []string{""}}
	}
	m.firePerm(p, []*capture{last}, st.caps, world)
}

// firePerm sets matches (and multimatches), highlights a colorizer's matches, runs the script and
// sends the command.
func (m *Layer) firePerm(p *pitem, caps []*capture, multi [][]string, world string) {
	L := m.L
	mt := L.NewTable()
	n := 0
	for _, c := range caps {
		for _, g := range c.groups {
			n++
			mt.RawSetInt(n, glua.LString(g))
		}
		for k, v := range c.named {
			mt.RawSetString(k, glua.LString(v))
		}
	}
	m.env.RawSetString("matches", mt)
	if multi != nil {
		mm := L.NewTable()
		for i, gs := range multi {
			t := L.NewTable()
			for j, g := range gs {
				t.RawSetInt(j+1, glua.LString(g))
			}
			mm.RawSetInt(i+1, t)
		}
		m.env.RawSetString("multimatches", mm)
	} else {
		m.env.RawSetString("multimatches", glua.LNil)
	}
	if len(caps) > 0 {
		m.caps = caps[0]
	}
	if p.it.Colorizer && (p.fg != nil || p.bg != nil) {
		for _, c := range caps {
			if len(c.pos) == 0 {
				continue
			}
			if m.main.selectSection(c.pos[0][0], c.pos[0][1]) {
				fg, bg := p.fg, p.bg
				m.main.apply(func(f *format) {
					if fg != nil {
						f.fg = fg
					}
					if bg != nil {
						f.bg = bg
					}
				})
			}
		}
		m.main.deselect()
	}
	m.runItem(p, world)
}

// runItem runs an item's script, then sends its command (through the aliases, as Mudlet's
// Host::send does).
func (m *Layer) runItem(p *pitem, world string) {
	if p.code != nil {
		_, _ = m.r.Call(lua.CallHandler, p.owner, world, p.code)
	}
	if cmd := p.it.Command; cmd != "" {
		m.sendCommand(cmd, world)
	}
}

func (m *Layer) sendCommand(cmd, world string) {
	for _, line := range strings.Split(cmd, "\n") {
		if !m.runAliases(line, world) {
			m.sendData(world, line)
		}
	}
}

// ---------------------------------------------------------------- aliases

// runPermAliases runs the permanent alias trees over a typed line; true when one matched.
func (m *Layer) runPermAliases(text, world string) bool {
	matched := false
	var walk func([]*pitem)
	walk = func(ps []*pitem) {
		for _, p := range ps {
			if !p.on() {
				continue
			}
			hit := false
			if p.re != nil {
				if c := regexCapture(p.re, text); c != nil {
					hit, matched = true, true
					mt := m.L.NewTable()
					for i, g := range c.groups {
						mt.RawSetInt(i+1, glua.LString(g))
					}
					for k, v := range c.named {
						mt.RawSetString(k, glua.LString(v))
					}
					m.env.RawSetString("matches", mt)
					m.caps = c
					m.runItem(p, world)
				}
			}
			if hit || p.re == nil {
				walk(p.children)
			}
		}
	}
	walk(append([]*pitem(nil), m.items.aliases...))
	return matched
}

// ---------------------------------------------------------------- timers

// The timer engine follows TTimer and TimerUnit: an item's own switch (it.Active, Mudlet's
// mUserActiveState) and the engine's (act, mActive) are kept apart, a group switched off stops
// every timer below it outright (their act goes down, their switches stay), and a timer runs while
// its whole chain of switches is up.

// okInit is TTimer::validateTime: a timer that is not a group, temporary or offset needs a time.
func (p *pitem) okInit() bool {
	it := p.it
	return it.Folder || it.Temp || it.Offset || it.Interval > 0
}

func (p *pitem) canActivate() bool { return !p.removed && p.it.Active && p.okInit() && !p.broken }

func (p *pitem) activate() bool {
	p.act = p.canActivate()
	return p.act
}

// timerOn is TTimer's isActive.
func (p *pitem) timerOn() bool { return p.act && p.canActivate() }

// timerShown is what isActive and ancestors report for a timer (an offset timer's own switch).
func (p *pitem) timerShown() bool {
	if p.it.Offset {
		return p.it.Active && !p.removed
	}
	return p.timerOn()
}

// timerAncestorsOn is TTimer::shouldAncestorsBeActive.
func (p *pitem) timerAncestorsOn() bool {
	for q := p.parent; q != nil; q = q.parent {
		if !q.timerShown() {
			return false
		}
	}
	return true
}

// unlocked is TTimer::canBeUnlocked: its switch and every one above it are up.
func (p *pitem) unlocked() bool {
	for q := p; q != nil; q = q.parent {
		if !q.it.Active {
			return false
		}
	}
	return true
}

func (p *pitem) payload() bool { return p.code != nil || p.it.Command != "" }

// timerStart starts (or restarts) a timer's clock; a group has none.
func (m *Layer) timerStart(p *pitem) {
	p.stop()
	if p.it.Folder {
		return
	}
	d := p.it.Interval
	if !p.it.Offset {
		d = max(d, minRepeat)
	}
	m.armPerm(p, d)
}

// timerSetIsActive is TTimer::setIsActive.
func (m *Layer) timerSetIsActive(p *pitem, on bool) bool {
	p.it.Active = on
	c1 := false
	if on {
		c1 = p.activate()
	} else {
		p.act = false
	}
	if c1 && p.unlocked() {
		m.timerStart(p)
		return true
	}
	p.stop()
	return false
}

// timerEnableFamily is TTimer::enableTimer(): it and the timers below it that are not offset.
func (m *Layer) timerEnableFamily(p *pitem) {
	if p.unlocked() {
		if p.activate() {
			startable := p.payload()
			if p.it.Offset {
				startable = p.code != nil
			}
			if startable {
				m.timerStart(p)
			}
		} else {
			p.act = false
			p.stop()
		}
	}
	if !p.it.Offset {
		for _, c := range p.children {
			if !c.it.Offset {
				m.timerEnableFamily(c)
			}
		}
	}
}

// timerEnableID is TTimer::enableTimer(id) on its own item: how a package's timers start, and
// how a parent arms its offset children.
func (m *Layer) timerEnableID(p *pitem) {
	if p.unlocked() {
		if p.activate() {
			if p.payload() {
				m.timerStart(p)
			}
		} else {
			p.act = false
			p.stop()
		}
	}
	if p.it.Folder {
		for _, c := range p.children {
			if !c.it.Offset {
				m.timerEnableID(c)
			}
		}
	}
}

// timerDisableFamily is TTimer::disableTimer(): it and everything below it stop.
func (m *Layer) timerDisableFamily(p *pitem) {
	p.act = false
	p.stop()
	for _, c := range p.children {
		m.timerDisableFamily(c)
	}
}

// timerSet is TimerUnit::enableTimer / disableTimer for one timer.
func (m *Layer) timerSet(p *pitem, on bool) {
	if on {
		if !p.it.Offset {
			m.timerSetIsActive(p, true)
		} else {
			p.it.Active = true
		}
		if p.it.Folder || p.it.Offset {
			if p.it.Active {
				m.timerEnableFamily(p)
			} else {
				m.timerDisableFamily(p)
			}
		}
		return
	}
	if p.it.Offset {
		p.it.Active = false
	} else {
		m.timerSetIsActive(p, false)
	}
	m.timerDisableFamily(p)
}

// armTimers starts the timers of the given trees as they load (a package's folder, the
// profile's top timers), as Mudlet enables them after reading them.
func (m *Layer) armTimers(ps []*pitem) {
	for _, p := range ps {
		m.timerEnableID(p)
	}
}

func (m *Layer) armPerm(p *pitem, d time.Duration) {
	gen := m.gen
	p.due = m.r.Now() + d.Seconds()
	p.tm = m.r.Host().Schedule(d, func() {
		p.tm = nil
		if m.gen != gen || p.removed {
			return
		}
		if !p.it.Offset {
			m.armPerm(p, d) // a QTimer of a permanent timer repeats
		}
		m.timerExecute(p)
		m.emit()
	})
}

// timerExecute is TTimer::execute for a permanent timer.
func (m *Layer) timerExecute(p *pitem) {
	if !p.timerOn() || p.it.Folder {
		p.stop()
		return
	}
	if (len(p.children) > 0) || p.it.Offset {
		for _, c := range p.children {
			if c.it.Offset {
				m.timerEnableID(c)
			}
		}
		if p.it.Offset {
			p.act = false
			p.stop()
		}
	}
	m.runItem(p, m.opts.World)
}

func (p *pitem) stop() {
	if p.tm != nil {
		p.tm()
		p.tm = nil
	}
}

// ---------------------------------------------------------------- keys

// Mudlet's key modifiers (Qt::KeyboardModifier).
const (
	ModShift   = 0x02000000
	ModControl = 0x04000000
	ModAlt     = 0x08000000
	ModMeta    = 0x10000000
	ModKeypad  = 0x20000000
)

// Key runs the enabled key bindings for a key press: code is a Qt key code (mudlet.key), mods the
// Qt modifier flags (mudlet.keymodifier). It reports whether a binding took the key. Call it on
// the loop.
func (m *Layer) Key(code, mods int) bool {
	if !m.ok() {
		return false
	}
	mods &= keyMods
	took := false
	walkAll(append([]*pitem(nil), m.items.keys...), func(p *pitem) {
		if !p.keyMatches(code, mods) {
			return
		}
		took = true
		m.runItem(p, m.opts.World)
	})
	for _, k := range append([]*tkey(nil), m.tkeys...) {
		if !k.matches(code, mods) {
			continue
		}
		took = true
		_, _ = m.r.Call(lua.CallHandler, nz(k.owner, "mudlet key"), m.opts.World, k.fn)
	}
	if took {
		m.emit()
	}
	return took
}

// KeyBound reports whether an enabled key binding (a permanent key item or a tempKey) would take
// the key, without running it: a front end asks before its own handling of a key, so every key
// can reach Mudlet's bindings and the ones no binding takes stay the front end's. Key's arguments;
// call it on the loop.
func (m *Layer) KeyBound(code, mods int) bool {
	if !m.ok() {
		return false
	}
	mods &= keyMods
	bound := false
	walkAll(m.items.keys, func(p *pitem) { bound = bound || p.keyMatches(code, mods) })
	for _, k := range m.tkeys {
		bound = bound || k.matches(code, mods)
	}
	return bound
}

// KeyBindings lists the keys (Qt code and modifiers) the enabled key bindings take, sorted and
// without repeats: a key item matches with or without the keypad flag, so it is listed both ways.
// A front end that must decide at once whether a key is Mudlet's (a browser's key handler, which
// cannot wait for the loop) keeps this list and asks again when it may have changed; KeyBound
// answers for one key. Call it on the loop.
func (m *Layer) KeyBindings() [][2]int {
	if !m.ok() {
		return nil
	}
	set := map[[2]int]bool{}
	walkAll(m.items.keys, func(p *pitem) {
		if !p.it.Folder && p.active() {
			mods := p.it.KeyMods & keyMods &^ ModKeypad
			set[[2]int{p.it.KeyCode, mods}] = true
			set[[2]int{p.it.KeyCode, mods | ModKeypad}] = true
		}
	})
	for _, k := range m.tkeys {
		if !k.removed {
			set[[2]int{k.code, k.mods}] = true
		}
	}
	out := make([][2]int, 0, len(set))
	for k := range set {
		out = append(out, k)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i][0] != out[j][0] {
			return out[i][0] < out[j][0]
		}
		return out[i][1] < out[j][1]
	})
	return out
}

// keyMods are the modifier flags a binding is matched on.
const keyMods = ModShift | ModControl | ModAlt | ModMeta | ModKeypad

// keyMatches: an enabled key item bound to the key (the keypad flag is not compared).
func (p *pitem) keyMatches(code, mods int) bool {
	return !p.it.Folder && p.active() && p.it.KeyCode == code && p.it.KeyMods&^ModKeypad == mods&^ModKeypad
}

// tkey is a tempKey binding.
type tkey struct {
	id         int
	code, mods int
	fn         *glua.LFunction
	owner      string
	removed    bool // killed (freed at the next line, as KeyUnit's deferred cleanup frees it)
	off        bool // disabled
}

// freeKilledKeys frees the killed temp keys (KeyUnit's deferred cleanup, run with the others').
func (m *Layer) freeKilledKeys() {
	out := m.tkeys[:0]
	for _, k := range m.tkeys {
		if !k.removed {
			out = append(out, k)
		}
	}
	for i := len(out); i < len(m.tkeys); i++ {
		m.tkeys[i] = nil
	}
	m.tkeys = out
}

func (k *tkey) matches(code, mods int) bool {
	return !k.removed && !k.off && k.code == code && k.mods == mods
}

func nz(s, d string) string {
	if s == "" {
		return d
	}
	return s
}

// ---------------------------------------------------------------- scripts and variables

// runScripts runs a package's scripts in tree order and registers their event handlers: an event
// calls the global function named like the script (TScript::callEventHandler).
func (m *Layer) runScripts(ps []*pitem, world string) []string {
	var errs []string
	walkAll(ps, func(p *pitem) {
		if !p.active() {
			return
		}
		if p.code != nil {
			if _, err := m.r.Call(lua.CallLoad, p.owner, world, p.code); err != nil {
				errs = append(errs, fmt.Sprintf("script %q: %v", p.it.Name, err))
			}
		}
		for _, ev := range p.it.Handlers {
			m.addHandler(ev, glua.LString(p.it.Name), p.owner, p)
		}
	})
	return errs
}

// setVariables restores a package's saved variables into the shared globals.
func (m *Layer) setVariables(vs []mpkg.Variable) {
	for _, v := range vs {
		m.env.RawSetString(v.Name, m.varValue(v))
	}
}

func (m *Layer) varValue(v mpkg.Variable) glua.LValue {
	switch v.ValueType {
	case 1:
		return glua.LBool(v.Value == "true")
	case 3:
		f, _ := strconv.ParseFloat(strings.TrimSpace(v.Value), 64)
		return glua.LNumber(f)
	case 5:
		t := m.L.NewTable()
		for _, c := range v.Children {
			val := m.varValue(c)
			if c.KeyType == 3 {
				if n, err := strconv.ParseFloat(c.Name, 64); err == nil {
					t.RawSet(glua.LNumber(n), val)
					continue
				}
			}
			t.RawSetString(c.Name, val)
		}
		return t
	}
	return glua.LString(v.Value)
}

// ---------------------------------------------------------------- by name

// permNamed calls f for every permanent item of a kind called name (groups too).
func (m *Layer) permNamed(kind, name string, f func(*pitem)) bool {
	var list []*pitem
	switch kind {
	case "trigger":
		list = m.items.trigs
	case "alias":
		list = m.items.aliases
	case "timer":
		list = m.items.timers
	case "key", "keybind":
		list = m.items.keys
	case "button":
		list = m.items.buttons
	case "script":
		list = m.items.scripts
	}
	found := false
	walkAll(list, func(p *pitem) {
		if !p.removed && p.it.Name == name {
			found = true
			f(p)
		}
	})
	return found
}

// setPermEnabled is enableTrigger/disableTrigger (and the other kinds) on permanent items.
func (m *Layer) setPermEnabled(kind, name string, on bool) bool {
	return m.permNamed(kind, name, func(p *pitem) {
		if kind == "timer" {
			m.timerSet(p, on)
		} else {
			p.it.Active = on
		}
		if kind == "button" {
			m.markDirty()
		}
		m.touched(p)
	})
}

// touched marks a change the layer made to an item, so the player's items are saved.
func (m *Layer) touched(p *pitem) {
	if p.owner == itemtree.OwnerProfile {
		m.items.dirty = true
		if !m.items.saveQueued {
			m.queueProfileSave()
		}
	}
}

// ---------------------------------------------------------------- removal

// removeOwnedItems removes every permanent item, temp item, timer, key and handler owner made.
func (m *Layer) removeOwnedItems(owner string) {
	if owner != itemtree.OwnerProfile && m.items.tree != nil {
		m.items.tree.RemoveOwner(owner)
	}
	for _, t := range m.trigs {
		if t.owner == owner {
			t.removed = true
		}
	}
	for _, t := range m.aliases {
		if t.owner == owner {
			t.removed = true
		}
	}
	m.cleanup()
	for k, t := range m.timers {
		if t.owner == owner {
			if t.cancel != nil {
				t.cancel()
			}
			delete(m.timers, k)
		}
	}
	keys := m.tkeys[:0]
	for _, k := range m.tkeys {
		if k.owner != owner {
			keys = append(keys, k)
		}
	}
	m.tkeys = keys
	for ev, hs := range m.handlers {
		out := hs[:0]
		for _, h := range hs {
			if h.owner != owner {
				out = append(out, h)
			}
		}
		m.handlers[ev] = out
	}
	m.killLuaHandlers(owner)
}

// ownedCounts counts what owner has: the package's leftovers check.
func (m *Layer) ownedCounts(owner string) map[string]int {
	c := map[string]int{}
	count := func(kind string, ps []*pitem) {
		walkAll(ps, func(p *pitem) {
			if p.owner == owner && !p.removed && !isPackageFolder(p.it) {
				c[kind]++
			}
		})
	}
	count("triggers", m.items.trigs)
	count("aliases", m.items.aliases)
	count("timers", m.items.timers)
	count("keys", m.items.keys)
	count("buttons", m.items.buttons)
	count("scripts", m.items.scripts)
	for _, t := range m.trigs {
		if t.owner == owner && !t.removed {
			c["temp triggers"]++
		}
	}
	for _, t := range m.aliases {
		if t.owner == owner && !t.removed {
			c["temp aliases"]++
		}
	}
	for _, t := range m.timers {
		if t.owner == owner && !t.killed {
			c["temp timers"]++
		}
	}
	for _, k := range m.tkeys {
		if k.owner == owner && !k.removed {
			c["temp keys"]++
		}
	}
	for _, hs := range m.handlers {
		for _, h := range hs {
			if h.owner == owner {
				c["event handlers"]++
			}
		}
	}
	c["event handlers"] += m.luaHandlerCount(owner)
	for _, w := range m.ws.wins {
		if w.owner == owner {
			c["windows"]++
		}
	}
	for i, by := range m.ws.borderBy {
		if by == owner && m.ws.borders[i] != 0 {
			c["borders"]++
		}
	}
	if _, ok := m.pkgDirs[strings.TrimPrefix(owner, "pkg:")]; ok && strings.HasPrefix(owner, "pkg:") {
		c["folders shown"]++
	}
	for k, v := range c {
		if v == 0 {
			delete(c, k)
		}
	}
	return c
}
