// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"math"
	"path"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/gopher-lua/parse"
	"github.com/itsnotyoutoday/gtfparser/pcre"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/itemtree"
)

// Mudlet's permanent items made from Lua (perm*), and the functions that find and read items in
// the trees (findItems, ancestors, isAncestorsActive, exists, isActive, getScript, setScript,
// getKeyCode, getProfileStats, saveProfile): thin hooks over the world's itemtree.Tree
// (itemtree.go), with TLuaInterpreter's arguments, ids, answers and messages.
//
// Differs (sandbox): an item a package's code makes belongs to that package wherever it is put,
// so it goes when the package goes and is never saved into the player's profile, where it would
// run with the player's rights; Mudlet keeps such an item in the profile.

// qtKeyUnknown is Qt::Key_unknown, the highest key code.
const qtKeyUnknown = 0x01ffffff

// autosaveDelay is how soon after a change the player's items are saved.
const autosaveDelay = 2 * time.Second

// itemTypes is Mudlet's csmItemTypes, in its order.
var itemTypes = []string{"alias", "button", "script", "keybind", "timer", "trigger"}

// treeKind maps Mudlet's item type names to tree kinds ("" for an unknown one).
func treeKind(t string) string {
	switch strings.ToLower(t) {
	case "trigger":
		return itemtree.KindTrigger
	case "alias":
		return itemtree.KindAlias
	case "timer":
		return itemtree.KindTimer
	case "keybind":
		return itemtree.KindKey
	case "button":
		return itemtree.KindAction
	case "script":
		return itemtree.KindScript
	}
	return ""
}

// ---------------------------------------------------------------- Mudlet's argument checks

func luaTypename(L *glua.LState, i int) string {
	if i > L.GetTop() {
		return "no value"
	}
	return L.Get(i).Type().String()
}

// argType raises TLuaInterpreter::errorArgumentType's message.
func mxTypeErr(L *glua.LState, fn string, pos int, what, typ string, optional bool) {
	if optional {
		L.RaiseError("%s: bad argument #%d type (%s as %s is optional, got %s!)", fn, pos, what, typ, luaTypename(L, pos))
	}
	L.RaiseError("%s: bad argument #%d type (%s as %s expected, got %s!)", fn, pos, what, typ, luaTypename(L, pos))
}

// isLuaString is lua_isstring: a string or a number.
func isLuaString(v glua.LValue) bool {
	switch v.(type) {
	case glua.LString, glua.LNumber:
		return true
	}
	return false
}

// toNumber is lua_tonumber for lua_isnumber values (numbers and numeric strings).
func toNumber(v glua.LValue) (float64, bool) {
	switch x := v.(type) {
	case glua.LNumber:
		return float64(x), true
	case glua.LString:
		f, err := strconv.ParseFloat(strings.TrimSpace(string(x)), 64)
		return f, err == nil
	}
	return 0, false
}

func mxStr(L *glua.LState, fn string, pos int, what string) string {
	v := L.Get(pos)
	if !isLuaString(v) || pos > L.GetTop() {
		mxTypeErr(L, fn, pos, what, "string", false)
	}
	return glua.LVAsString(v)
}

func mxNum(L *glua.LState, fn string, pos int, what string) float64 {
	f, ok := toNumber(L.Get(pos))
	if !ok || pos > L.GetTop() {
		mxTypeErr(L, fn, pos, what, "number", false)
	}
	return f
}

func mxInt(L *glua.LState, fn string, pos int, what string, optional bool) int {
	f, ok := toNumber(L.Get(pos))
	if !ok || pos > L.GetTop() {
		mxTypeErr(L, fn, pos, what, "number", optional)
	}
	if !(f > math.MinInt32-1.0 && f < math.MaxInt32+1.0) {
		L.RaiseError("%s: integer over/under-flow in argument #%d (%s as an integer, provided value %s is outside of valid range %d to %d!)",
			fn, pos, what, glua.LVAsString(L.Get(pos)), math.MinInt32, math.MaxInt32)
	}
	return int(f)
}

func mxBool(L *glua.LState, fn string, pos int, what string, optional bool) bool {
	b, ok := L.Get(pos).(glua.LBool)
	if !ok || pos > L.GetTop() {
		mxTypeErr(L, fn, pos, what, "boolean", optional)
	}
	return bool(b)
}

// nameOrID is getVerifiedStringOrInteger: a number is an id (rounded), a string a name.
func nameOrID(L *glua.LState, fn string, pos int, what string) (isID bool, s string) {
	switch v := L.Get(pos).(type) {
	case glua.LNumber:
		return true, strconv.Itoa(int(math.Round(float64(v))))
	case glua.LString:
		return false, string(v)
	}
	mxTypeErr(L, fn, pos, what, "string or integer", false)
	return false, ""
}

// warn is TLuaInterpreter::warnArgumentValue: nil and the message.
func mxWarn(L *glua.LState, msg string) int {
	L.Push(glua.LNil)
	L.Push(glua.LString(msg))
	return 2
}

// warnChoice is warnArgumentChoice for the item type.
func warnItemType(L *glua.LState, got string) int {
	q := make([]string, len(itemTypes))
	for i, t := range itemTypes {
		q[i] = `"` + t + `"`
	}
	return mxWarn(L, fmt.Sprintf(`item type must be %s or %s, got "%s"`, strings.Join(q[:len(q)-1], ", "), q[len(q)-1], got))
}

func invalidItemID(L *glua.LState, pos int) int {
	return mxWarn(L, fmt.Sprintf("item ID as %s does not seem to be parseable as a positive integer", glua.LVAsString(L.Get(pos))))
}

// ---------------------------------------------------------------- Lua code and its errors

var (
	parseErrRE   = regexp.MustCompile(`(?s)^(.*?) line:(\d+)\(column:\d+\) near '(.*?)':\s*(.*?)\s*$`)
	compileErrRE = regexp.MustCompile(`(?s)^compile error near line\((\d+)\) (.*?): (.*?)\s*$`)
)

// luaMessage gives a gopher-lua compile error as Lua 5.1 words it, under chunk:
// [string "chunk"]:line: message near 'token'.
func luaMessage(chunk string, err error) string {
	msg := err.Error()
	var ae *glua.ApiError
	if errors.As(err, &ae) {
		msg = ae.Object.String()
	}
	if s := parseErrRE.FindStringSubmatch(msg); s != nil {
		return fmt.Sprintf(`[string "%s"]:%s: %s near '%s'`, chunk, s[2], s[4], s[3])
	}
	if s := compileErrRE.FindStringSubmatch(msg); s != nil {
		return fmt.Sprintf(`[string "%s"]:%s: %s`, chunk, s[1], s[3])
	}
	return msg
}

// validLuaCode is TLuaInterpreter::validLuaCode: the code parses (the chunk named after itself).
func validLuaCode(code string) (bool, string) {
	if _, err := parse.Parse(strings.NewReader(code), "x"); err != nil {
		name := code
		if i := strings.IndexByte(name, '\n'); i >= 0 {
			name = name[:i] + "..."
		}
		return false, "invalid Lua code: " + luaMessage(name, err)
	}
	return true, ""
}

// luaCodeArg is reportInvalidLuaCodeParam: the code at pos, raising when it is not Lua.
func luaCodeArg(L *glua.LState, fn string, pos int) string {
	v := L.Get(pos)
	if !isLuaString(v) || pos > L.GetTop() {
		L.RaiseError("%s: bad argument #%d (lua script as string expected, got %s!)", fn, pos, luaTypename(L, pos))
	}
	code := glua.LVAsString(v)
	if ok, msg := validLuaCode(code); !ok {
		L.RaiseError("%s: bad argument #%d (%s)", fn, pos, msg)
	}
	return code
}

// itemCompileError checks an item's script the way Mudlet compiles it: every kind but scripts
// runs its code as the body of a function, so what a function body may not hold ("..." outside a
// vararg function) fails too. It answers the error as Lua words it, "" when it compiles.
func itemCompileError(it *itemtree.Item) string {
	if strings.TrimSpace(it.Script) == "" {
		return ""
	}
	src := it.Script
	if it.Kind != itemtree.KindScript {
		src = "local function mudletItem()\n" + it.Script + "\nend"
	}
	chunk, err := parse.Parse(strings.NewReader(src), "="+chunkName(it))
	if err == nil {
		_, err = glua.Compile(chunk, "="+chunkName(it))
	}
	if err != nil {
		return luaMessage(chunkName(it), err)
	}
	return ""
}

// errorText is the message of a Lua error a script raised (Lua's own text for an error object
// that is not a string).
func errorText(err error) string {
	var ae *glua.ApiError
	if errors.As(err, &ae) && ae.Object != nil {
		switch o := ae.Object.(type) {
		case glua.LString:
			return string(o)
		case *glua.LNilType:
			return "error object is a nil value"
		default:
			if s, ok := o.(glua.LNumber); ok {
				return s.String()
			}
			return "error object is a " + o.Type().String() + " value"
		}
	}
	return err.Error()
}

// ---------------------------------------------------------------- finding items

// runOwner is who an item's code runs as: the player's items as the player's own scripts.
func runOwner(owner string) string {
	if owner == itemtree.OwnerProfile {
		return ""
	}
	return owner
}

// creator is the owner a new item gets: a package's code makes the package's items ("": the
// parent's, the profile's at the top).
func (m *Layer) creator() string {
	if o := m.owner(); strings.HasPrefix(o, "pkg:") {
		return o
	}
	return ""
}

// parentFor finds the group a perm* function puts a new item in: the item of that name made last
// (Mudlet's name lookup table), for scripts the first by id (ScriptUnit::findItems).
func (m *Layer) parentFor(kind, name string) *pitem {
	t := m.items.tree
	if kind == itemtree.KindScript {
		if ids := t.Find(kind, name, true, true); len(ids) > 0 {
			return rt(t.Get(kind, ids[0]))
		}
		return nil
	}
	return rt(t.Newest(kind, name))
}

// permItem resolves an item by kind and id.
func (m *Layer) permItem(kind string, id int) *pitem { return rt(m.items.tree.Get(kind, id)) }

// tempItem is a temporary item, for the functions that see every item of a kind.
type tempItem struct {
	id     int
	name   string
	active bool
}

// temps lists the live temporary items of a kind.
func (m *Layer) temps(kind string) []tempItem {
	var out []tempItem
	switch kind {
	case itemtree.KindTrigger:
		for _, t := range m.trigs {
			if !t.removed {
				out = append(out, tempItem{t.id, t.name, t.enabled})
			}
		}
	case itemtree.KindAlias:
		for _, t := range m.aliases {
			if !t.removed {
				out = append(out, tempItem{t.id, t.name, t.enabled})
			}
		}
	case itemtree.KindTimer:
		for _, t := range m.timers {
			if !t.killed {
				out = append(out, tempItem{t.id, t.name, t.enabled})
			}
		}
	case itemtree.KindKey:
		for _, k := range m.tkeys {
			if !k.removed {
				out = append(out, tempItem{k.id, strconv.Itoa(k.id), !k.off})
			}
		}
	}
	return out
}

// shown is an item's isActive (a timer's as the timer engine keeps it).
func (p *pitem) shown() bool {
	if p.it.Kind == itemtree.KindTimer {
		return p.timerShown()
	}
	return p.on()
}

// ancestorsOn is ancestorsActive (shouldAncestorsBeActive for timers).
func (p *pitem) ancestorsOn() bool {
	if p.it.Kind == itemtree.KindTimer {
		return p.timerAncestorsOn()
	}
	for q := p.parent; q != nil; q = q.parent {
		if !q.on() {
			return false
		}
	}
	return true
}

// ---------------------------------------------------------------- the functions

func (m *Layer) installItems() {
	m.installPerm()
	m.installFind()
	m.installScriptCode()
	m.installKeyItems()
	m.installProfile()
	m.installStopWatches()
	m.installPackagePaths()
}

// newItem adds a perm* item under the named parent ("" at the top), as the caller's.
func (m *Layer) newItem(kind, parent string, it *itemtree.Item) (*pitem, string) {
	var pp *pitem
	if parent != "" {
		if pp = m.parentFor(kind, parent); pp == nil {
			return nil, fmt.Sprintf("parent '%s' not found", parent)
		}
	}
	it.Kind = kind
	it.Owner = m.creator()
	return m.addItem(pp, it, nil), ""
}

func (m *Layer) installPerm() {
	// TTrigger made by permSubstringTrigger and friends: one pattern type for the list; at the
	// top, more than one pattern makes an AND trigger (TTrigger's constructor), below a group it
	// does not.
	trig := func(fn string, typ int, listWhat string) {
		m.fn(fn, func(L *glua.LState) int {
			name := mxStr(L, fn, 1, "trigger name")
			parent := mxStr(L, fn, 2, "trigger parent")
			t, ok := L.Get(3).(*glua.LTable)
			if !ok {
				L.RaiseError("%s: bad argument #3 type (%s list as table expected, got %s!)", fn, listWhat, luaTypename(L, 3))
			}
			code := luaCodeArg(L, fn, 4)
			var pats []itemtree.Pattern
			t.ForEach(func(_, v glua.LValue) {
				if s, ok := v.(glua.LString); ok {
					pats = append(pats, itemtree.Pattern{Type: typ, Text: string(s)})
				}
			})
			if typ == itemtree.PatRegex {
				for _, p := range pats {
					if _, err := pcre.Compile(p.Text, pcre.Options{UTF: true}); err != nil {
						return mxWarn(L, fmt.Sprintf("invalid regular expression '%s': %v", p.Text, err))
					}
				}
			}
			it := &itemtree.Item{Name: name, Script: code, Active: true, Patterns: pats, Folder: len(pats) == 0,
				Multiline: parent == "" && len(pats) > 1}
			p, msg := m.newItem(itemtree.KindTrigger, parent, it)
			if p == nil {
				L.RaiseError("%s: cannot create trigger (%s)", fn, msg)
			}
			L.Push(glua.LNumber(p.id))
			return 1
		})
	}
	trig("permSubstringTrigger", itemtree.PatSubstring, "sub-strings")
	trig("permRegexTrigger", itemtree.PatRegex, "sub-strings")
	trig("permBeginOfLineStringTrigger", itemtree.PatBegin, "sub-strings")
	trig("permExactMatchTrigger", itemtree.PatExact, "exact match patterns")

	m.fn("permPromptTrigger", func(L *glua.LState) int {
		const fn = "permPromptTrigger"
		name := mxStr(L, fn, 1, "trigger name")
		parent := mxStr(L, fn, 2, "parent trigger name")
		code := luaCodeArg(L, fn, 3)
		it := &itemtree.Item{Name: name, Script: code, Active: true, Patterns: []itemtree.Pattern{{Type: itemtree.PatPrompt}}}
		p, msg := m.newItem(itemtree.KindTrigger, parent, it)
		if p == nil {
			L.RaiseError("%s: cannot create trigger (%s)", fn, msg)
		}
		L.Push(glua.LNumber(p.id))
		return 1
	})

	m.fn("permAlias", func(L *glua.LState) int {
		const fn = "permAlias"
		name := mxStr(L, fn, 1, "alias name")
		parent := mxStr(L, fn, 2, "alias group/parent")
		regex := mxStr(L, fn, 3, "regexp pattern")
		code := luaCodeArg(L, fn, 4)
		if regex != "" {
			if _, err := pcre.Compile(regex, pcre.Options{UTF: true}); err != nil {
				return mxWarn(L, fmt.Sprintf("invalid regular expression '%s': %v", regex, err))
			}
		}
		it := &itemtree.Item{Name: name, Script: code, Active: true, Regex: regex, Folder: regex == "" && code == ""}
		p, msg := m.newItem(itemtree.KindAlias, parent, it)
		if p == nil {
			L.RaiseError("%s: cannot create alias (%s)", fn, msg)
		}
		L.Push(glua.LNumber(p.id))
		return 1
	})

	// permTimer: created switched off (enableTimer starts it); a time of 0 with no code is a group.
	m.fn("permTimer", func(L *glua.LState) int {
		const fn = "permTimer"
		name := mxStr(L, fn, 1, "timer name")
		parent := mxStr(L, fn, 2, "timer parent name")
		secs := mxNum(L, fn, 3, "time in seconds")
		ms := math.Round(secs * 1000)
		if !(secs >= 0) || ms >= 86400000 {
			L.RaiseError("%s: bad argument #3 value (time in seconds must be at least 0 and less than 86400, got %s)", fn, glua.LNumber(secs).String())
		}
		code := luaCodeArg(L, fn, 4)
		it := &itemtree.Item{Kind: itemtree.KindTimer, Name: name, Script: code, Interval: time.Duration(ms) * time.Millisecond,
			Folder: secs == 0 && code == ""}
		if msg := itemCompileError(it); msg != "" {
			L.RaiseError("%s: cannot create timer (unable to compile \"%s\", reason: %s)", fn, code, msg)
		}
		p, msg := m.newItem(itemtree.KindTimer, parent, it)
		if p == nil {
			L.RaiseError("%s: cannot create timer (%s)", fn, msg)
		}
		L.Push(glua.LNumber(p.id))
		return 1
	})

	// permScript: the body runs as it is made (TScript::compileScript); a body that raises
	// makes nothing. The script is then switched off, a group too.
	m.fn("permScript", func(L *glua.LState) int {
		const fn = "permScript"
		name := mxStr(L, fn, 1, "script name")
		parent := mxStr(L, fn, 2, "script parent name")
		code := luaCodeArg(L, fn, 3)
		var pp *pitem
		if parent != "" {
			if pp = m.parentFor(itemtree.KindScript, parent); pp == nil {
				L.RaiseError("%s: cannot create script (parent '%s' not found)", fn, parent)
			}
		}
		it := &itemtree.Item{Kind: itemtree.KindScript, Name: name, Script: code, Folder: code == "", Active: true}
		if msg := m.runScriptBody(it); msg != "" {
			L.RaiseError("%s: cannot create script (unable to compile \"%s\", reason: %s)", fn, code, msg)
		}
		it.Active = false
		it.Owner = m.creator()
		p := m.addItem(pp, it, nil)
		L.Push(glua.LNumber(p.id))
		return 1
	})

	// permKey: name, parent[, modifier], key code, code; key code -1 makes a group.
	m.fn("permKey", func(L *glua.LState) int {
		const fn = "permKey"
		name := mxStr(L, fn, 1, "key name")
		parent := mxStr(L, fn, 2, "key parent group")
		arg, mods := 3, 0
		if L.GetTop() > 4 {
			mods = mxInt(L, fn, 3, "key modifier", true)
			arg++
		}
		codeAt := arg
		code := mxInt(L, fn, codeAt, "key code", false)
		script := luaCodeArg(L, fn, arg+1)
		if code != -1 && (code < 0 || code > qtKeyUnknown) {
			L.RaiseError("%s: bad argument #%d (%d is not a key code)", fn, codeAt, code)
		}
		it := &itemtree.Item{Name: name, Script: script, Active: true, Folder: code == -1, KeyCode: keyCode(code), KeyMods: mods}
		p, msg := m.newItem(itemtree.KindKey, parent, it)
		if p == nil {
			L.RaiseError("%s: cannot create key (%s)", fn, msg)
		}
		L.Push(glua.LNumber(p.id))
		return 1
	})
}

// keyCode is TKey::setKeyCode: anything outside Qt's key range is Key_unknown.
func keyCode(c int) int {
	if c < 0 || c > qtKeyUnknown {
		return qtKeyUnknown
	}
	return c
}

// runScriptBody compiles and runs a script's body as Mudlet does when a script is set; the
// error as Lua words it, "" when it ran.
func (m *Layer) runScriptBody(it *itemtree.Item) string {
	if msg := itemCompileError(it); msg != "" {
		return msg
	}
	fn, err := m.compileCode(chunkName(it), it.Script)
	if err != nil {
		return luaMessage(chunkName(it), err)
	}
	if fn == nil {
		return ""
	}
	if _, err := m.r.Call(lua.CallLoad, runOwner(nz(it.Owner, m.owner())), m.world(), fn); err != nil {
		return errorText(err)
	}
	return ""
}

func (m *Layer) installFind() {
	m.fn("findItems", func(L *glua.LState) int {
		const fn = "findItems"
		name := mxStr(L, fn, 1, "item name")
		typ := mxStr(L, fn, 2, "item type")
		exact, cs := true, true
		if L.GetTop() > 2 {
			exact = mxBool(L, fn, 3, "exact match", true)
		}
		if L.GetTop() > 3 {
			cs = mxBool(L, fn, 4, "case sensitive", true)
		}
		kind := treeKind(typ)
		if kind == "" {
			return warnItemType(L, typ)
		}
		ids := m.items.tree.Find(kind, name, exact, cs)
		match := func(s string) bool {
			if !cs {
				s, name := strings.ToLower(s), strings.ToLower(name)
				return s == name || (!exact && strings.Contains(s, name))
			}
			return s == name || (!exact && strings.Contains(s, name))
		}
		for _, t := range m.temps(kind) {
			if match(t.name) {
				ids = append(ids, t.id)
			}
		}
		sort.Ints(ids)
		out := L.NewTable()
		for i, id := range ids {
			out.RawSetInt(i+1, glua.LNumber(id))
		}
		L.Push(out)
		return 1
	})
	lookup := func(L *glua.LState, fn string) (*pitem, bool, int) {
		id := mxInt(L, fn, 1, "item ID", false)
		typ := glua.LVAsString(L.Get(2))
		if !isLuaString(L.Get(2)) {
			mxTypeErr(L, fn, 2, "item type", "string", false)
		}
		if id < 0 {
			return nil, false, invalidItemID(L, 1)
		}
		kind := treeKind(typ)
		if kind == "" {
			return nil, false, warnItemType(L, typ)
		}
		if p := m.permItem(kind, id); p != nil {
			return p, true, 0
		}
		for _, t := range m.temps(kind) {
			if t.id == id {
				return nil, true, 0 // a temporary item: at the top, nothing above it
			}
		}
		return nil, false, mxWarn(L, fmt.Sprintf("%s item ID %d does not exist", strings.ToLower(typ), id))
	}
	m.fn("isAncestorsActive", func(L *glua.LState) int {
		p, ok, n := lookup(L, "isAncestorsActive")
		if !ok {
			return n
		}
		L.Push(glua.LBool(p == nil || p.ancestorsOn()))
		return 1
	})
	m.fn("ancestors", func(L *glua.LState) int {
		p, ok, n := lookup(L, "ancestors")
		if !ok {
			return n
		}
		out := L.NewTable()
		if p != nil {
			for i, q := 1, p.parent; q != nil; i, q = i+1, q.parent {
				t := L.NewTable()
				t.RawSetString("id", glua.LNumber(q.id))
				t.RawSetString("name", glua.LString(q.it.Name))
				node := "item"
				if q.it.Folder {
					node = "group"
					if q.it.PackageName != "" && q.it.PackageName == q.it.Name {
						node = "package"
					}
				}
				t.RawSetString("node", glua.LString(node))
				t.RawSetString("isActive", glua.LBool(q.shown()))
				out.RawSetInt(i, t)
			}
		}
		L.Push(out)
		return 1
	})

	// exists and isActive: by id (one item) or by name (how many).
	count := func(L *glua.LState, fn string, active bool) int {
		v := L.Get(1)
		if _, ok := v.(glua.LNumber); !ok && !isStringVal(v) {
			mxTypeErr(L, fn, 1, map[bool]string{false: "itemID or item name", true: "item name or ID"}[active], "string or integer", false)
		}
		if !isStringVal(L.Get(2)) {
			mxTypeErr(L, fn, 2, "item type", "string", false)
		}
		isID, nid := nameOrID(L, fn, 1, "item name or ID")
		id, _ := strconv.Atoi(nid)
		if isID && id < 0 {
			return invalidItemID(L, 1)
		}
		anc := false
		if active && L.GetTop() > 2 {
			anc = mxBool(L, fn, 3, "also check ancestors", true)
		}
		typ := string(L.Get(2).(glua.LString))
		kind := treeKind(typ)
		if kind == "" {
			if !active {
				typ = strings.ToLower(typ)
			}
			return warnItemType(L, typ)
		}
		n := 0
		ok := func(p *pitem) bool { return !active || (p.shown() && (!anc || p.ancestorsOn())) }
		if isID {
			if p := m.permItem(kind, id); p != nil && ok(p) {
				n = 1
			}
		} else {
			for _, it := range m.items.tree.Named(kind, nid) {
				if p := rt(it); p != nil && ok(p) {
					n++
				}
			}
		}
		for _, t := range m.temps(kind) {
			if (isID && t.id == id) || (!isID && t.name == nid) {
				if !active || t.active {
					n++
				}
			}
		}
		if isID && n > 1 {
			n = 1
		}
		L.Push(glua.LNumber(n))
		return 1
	}
	m.fn("exists", func(L *glua.LState) int { return count(L, "exists", false) })
	m.fn("isActive", func(L *glua.LState) int { return count(L, "isActive", true) })
}

func isStringVal(v glua.LValue) bool {
	_, ok := v.(glua.LString)
	return ok
}

func (m *Layer) installScriptCode() {
	m.fn("getScript", func(L *glua.LState) int {
		const fn = "getScript"
		name := mxStr(L, fn, 1, "script name")
		pos := 1
		if L.GetTop() > 1 {
			pos = mxInt(L, fn, 2, "script position", false)
		}
		ids := m.items.tree.Find(itemtree.KindScript, name, true, true)
		if pos >= 1 && pos <= len(ids) {
			if it := m.items.tree.Get(itemtree.KindScript, ids[pos-1]); it != nil {
				L.Push(glua.LString(it.Script))
				L.Push(glua.LNumber(it.ID))
				return 2
			}
		}
		L.Push(glua.LNumber(-1))
		L.Push(glua.LString(fmt.Sprintf(`script "%s" at position %d not found`, name, pos)))
		return 2
	})
	// setScript: the new body runs at once; one that does not compile or raises leaves the old
	// one in place.
	m.fn("setScript", func(L *glua.LState) int {
		const fn = "setScript"
		name := mxStr(L, fn, 1, "script name")
		code := luaCodeArg(L, fn, 2)
		pos := 1
		if L.GetTop() > 2 {
			pos = mxInt(L, fn, 3, "script position", false)
		}
		fail := func(msg string) int {
			L.RaiseError("%s: cannot set script (%s)", fn, msg)
			return 0
		}
		if name == "" {
			return fail("cannot have an empty string as name")
		}
		ids := m.items.tree.Find(itemtree.KindScript, name, true, true)
		var it *itemtree.Item
		if pos >= 1 && pos <= len(ids) {
			it = m.items.tree.Get(itemtree.KindScript, ids[pos-1])
		}
		if it == nil {
			return fail(fmt.Sprintf(`script "%s" at position %d not found`, name, pos))
		}
		old := it.Script
		it.Script = code
		if msg := m.runScriptBody(it); msg != "" {
			it.Script = old
			return fail(fmt.Sprintf(`unable to compile "%s" for the script "%s" at position %d, reason: %s`, code, name, pos, msg))
		}
		if p := rt(it); p != nil {
			m.compileItem(p, nil)
			m.touched(p)
		}
		L.Push(glua.LNumber(it.ID))
		return 1
	})
}

func (m *Layer) installKeyItems() {
	m.fn("getKeyCode", func(L *glua.LState) int {
		const fn = "getKeyCode"
		isID, s := nameOrID(L, fn, 1, "itemID or item name")
		id, _ := strconv.Atoi(s)
		if isID && id < 0 {
			return invalidItemID(L, 1)
		}
		push := func(code, mods int) int {
			L.Push(glua.LNumber(code))
			L.Push(glua.LNumber(mods))
			return 2
		}
		if isID {
			if p := m.permItem(itemtree.KindKey, id); p != nil {
				return push(keyCode(p.it.KeyCode), p.it.KeyMods)
			}
			for _, k := range m.tkeys {
				if k.id == id && !k.removed {
					return push(k.code, k.mods)
				}
			}
			return mxWarn(L, fmt.Sprintf("keybind ID %s does not exist", s))
		}
		for _, k := range m.tkeys {
			if !k.removed && strconv.Itoa(k.id) == s {
				return push(k.code, k.mods)
			}
		}
		if it := m.items.tree.Newest(itemtree.KindKey, s); it != nil {
			return push(keyCode(it.KeyCode), it.KeyMods)
		}
		return mxWarn(L, fmt.Sprintf("keybind '%s' does not exist", s))
	})
}

func (m *Layer) installProfile() {
	// getProfileStats: how many items of each kind there are, how many are temporary and how many
	// are switched on (the trigger match pool and the test-mode trigger index figures are
	// Mudlet's own machinery and are not reported).
	m.fn("getProfileStats", func(L *glua.LState) int {
		out := L.NewTable()
		unit := func(key, kind string) *glua.LTable {
			total, active, patterns, activePatterns := 0, 0, 0, 0
			m.items.tree.Walk(kind, func(it *itemtree.Item) {
				total++
				patterns += len(it.Patterns)
				if p := rt(it); p != nil && p.shown() && p.ancestorsOn() {
					active++
					activePatterns += len(it.Patterns)
				}
			})
			temp := 0
			switch kind {
			case itemtree.KindKey:
				temp = len(m.tkeys) // killed keys count until they are freed
			case itemtree.KindTrigger:
				temp = len(m.trigs)
			case itemtree.KindAlias:
				temp = len(m.aliases)
			default:
				temp = len(m.temps(kind))
			}
			for _, t := range m.temps(kind) {
				if t.active {
					active++
				}
			}
			t := L.NewTable()
			t.RawSetString("total", glua.LNumber(total+temp))
			t.RawSetString("temp", glua.LNumber(temp))
			t.RawSetString("active", glua.LNumber(active))
			if kind == itemtree.KindTrigger {
				pt := L.NewTable()
				pt.RawSetString("total", glua.LNumber(patterns))
				pt.RawSetString("active", glua.LNumber(activePatterns))
				t.RawSetString("patterns", pt)
			}
			out.RawSetString(key, t)
			return t
		}
		unit("triggers", itemtree.KindTrigger)
		unit("aliases", itemtree.KindAlias)
		unit("timers", itemtree.KindTimer)
		unit("keys", itemtree.KindKey)
		unit("scripts", itemtree.KindScript)
		g := L.NewTable()
		gifTotal, gifActive := m.gifStats() // the labels' movies (labelimg.go)
		g.RawSetString("total", glua.LNumber(gifTotal))
		g.RawSetString("active", glua.LNumber(gifActive))
		out.RawSetString("gifs", g)
		L.Push(out)
		return 1
	})

	// saveProfile([folder[, name]]): the player's items as a Mudlet profile document, by default
	// in /profile/current under the time, as Mudlet names its saves. Paths are the Mudlet file
	// area's (/profile): a script cannot save anywhere else.
	m.fn("saveProfile", func(L *glua.LState) int {
		const fn = "saveProfile"
		dir, name := "", ""
		hasName := false
		if v := L.Get(1); v != glua.LNil {
			if !isLuaString(v) {
				mxTypeErr(L, fn, 1, "folder", "string", true)
			}
			dir = glua.LVAsString(v)
		}
		if v := L.Get(2); v != glua.LNil {
			if !isLuaString(v) {
				mxTypeErr(L, fn, 2, "file name", "string", true)
			}
			name, hasName = glua.LVAsString(v), true
			if dir != "" && (strings.HasPrefix(name, "/") || strings.HasPrefix(name, "\\")) {
				return mxWarn(L, fmt.Sprintf("file name '%s' cannot be an absolute path when a folder is given as well", name))
			}
			if !strings.HasSuffix(strings.ToLower(name), ".xml") {
				name += ".xml"
			}
		}
		var file string
		switch {
		case hasName && dir == "":
			file = "/" + strings.TrimPrefix(name, "/")
		case hasName:
			file = strings.TrimRight(dir, "/") + "/" + name
		case dir != "":
			file = strings.TrimRight(dir, "/") + "/" + m.profileSaveName()
		default:
			file = HomeDir + "/" + ProfileDir + "/" + m.profileSaveName()
		}
		file = path.Clean(strings.ReplaceAll(file, "\\", "/"))
		if err := m.saveProfileTo(file); err != nil {
			return mxWarn(L, fmt.Sprintf("Couldn't save '%s' to '%s' because: %v", m.opts.Profile, file, err))
		}
		if !hasName && dir == "" {
			m.items.autosave = file
			m.items.dirty = false
		}
		L.Push(glua.LTrue)
		L.Push(glua.LString(file))
		return 2
	})
}

// permRemaining is remainingTime for a permanent timer (by id or by name): the seconds left,
// -1 when it is not running; found false when there is no such timer.
func (m *Layer) permRemaining(v glua.LValue) (float64, bool) {
	var p *pitem
	switch x := v.(type) {
	case glua.LNumber:
		p = m.permItem(itemtree.KindTimer, int(x))
	case glua.LString:
		p = rt(m.items.tree.Newest(itemtree.KindTimer, string(x)))
	}
	if p == nil {
		return 0, false
	}
	if p.tm == nil {
		return -1, true
	}
	left := max(p.due-m.r.Now(), 0)
	return float64(int64(left*1000)) / 1000, true
}
