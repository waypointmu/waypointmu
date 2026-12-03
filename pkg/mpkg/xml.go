// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"regexp"
	"strconv"
	"strings"
	"time"
)

// Trigger pattern types (Mudlet's TTrigger REGEX_* values, the regexCodePropertyList entries).
const (
	PatSubstring  = 0
	PatRegex      = 1
	PatBegin      = 2
	PatExact      = 3
	PatLua        = 4
	PatLineSpacer = 5
	PatColor      = 6
	PatPrompt     = 7
)

// Item kinds.
const (
	KindTrigger = "trigger"
	KindTimer   = "timer"
	KindAlias   = "alias"
	KindAction  = "button"
	KindScript  = "script"
	KindKey     = "key"
)

// Pattern is one entry of a trigger's pattern list.
type Pattern struct {
	Type int
	Text string
}

// Item is one trigger, timer, alias, button, script or key of a Mudlet package, or a group
// (folder) of them, with its children in the package's order.
type Item struct {
	Kind   string
	Name   string
	Script string
	// Command is sent to the game when the item fires (mCommand / command); for a button it is
	// commandButtonUp.
	Command string
	Active  bool
	Folder  bool

	// triggers
	Patterns   []Pattern
	Multiline  bool // an AND trigger: every pattern within Delta lines
	Delta      int  // conditonLineDelta
	StayOpen   int  // mStayOpen: lines a chain stays open after its head fires
	Filter     bool // isFilterTrigger: children see only the match
	PerlG      bool // isPerlSlashGOption: every match on the line
	Colorizer  bool // isColorizerTrigger: highlight the match with Fg/Bg
	Fg, Bg     string
	Sound      bool
	SoundFile  string
	ColorFg    string // colorTriggerFgColor (only for the colour flags; patterns carry the codes)
	ColorBg    string
	ColorFlags bool // isColorTrigger

	// aliases
	Regex string

	// timers
	Interval time.Duration // time hh:mm:ss.zzz
	Offset   bool          // isOffsetTimer: fires Interval after its parent fires
	Temp     bool          // isTempTimer / isTempTrigger: Mudlet does not save these; we skip them

	// scripts
	Handlers []string // eventHandlerList

	// keys (Qt key code and modifier flags)
	KeyCode int
	KeyMods int

	// buttons (ActionPackage)
	ButtonDown  string // commandButtonDown
	CSS         string
	Icon        string
	Push        bool // isPushButton: a toggle
	Flat        bool
	State       bool // mButtonState: pushed down
	Orientation int  // 0 horizontal, 1 vertical (toolbars)
	Location    int  // 0 top, 1 bottom? (Mudlet: 0 top, 2 left, 3 right, 4 floating)
	Columns     int

	Children []*Item
}

// Variable is one entry of the VariablePackage: a saved global (or table field) and its value.
type Variable struct {
	Name      string
	KeyType   int // Lua type of the key: 3 number, 4 string
	ValueType int // 1 boolean, 3 number, 4 string, 5 table
	Value     string
	Children  []Variable
}

// Doc is a parsed MudletPackage document.
type Doc struct {
	Version   string
	Triggers  []*Item
	Timers    []*Item
	Aliases   []*Item
	Buttons   []*Item
	Scripts   []*Item
	Keys      []*Item
	Variables []Variable
	Hidden    []string
	// Ignored lists what the document holds that we do not import (element names, once each):
	// the help package, sounds of sound triggers, unknown elements of a newer Mudlet.
	Ignored []string
}

// Count is how many items of each kind the document holds (groups included).
func (d *Doc) Count() map[string]int {
	out := map[string]int{}
	var walk func([]*Item)
	walk = func(is []*Item) {
		for _, it := range is {
			out[it.Kind]++
			walk(it.Children)
		}
	}
	for _, l := range [][]*Item{d.Triggers, d.Timers, d.Aliases, d.Buttons, d.Scripts, d.Keys} {
		walk(l)
	}
	if n := countVars(d.Variables); n > 0 {
		out["variable"] = n
	}
	return out
}

func countVars(vs []Variable) int {
	n := 0
	for _, v := range vs {
		n += 1 + countVars(v.Children)
	}
	return n
}

// node is a generic XML element.
type node struct {
	XMLName xml.Name
	Attrs   []xml.Attr `xml:",any,attr"`
	Text    string     `xml:",chardata"`
	Nodes   []node     `xml:",any"`
}

func (n *node) attr(k string) string {
	for _, a := range n.Attrs {
		if a.Name.Local == k {
			return a.Value
		}
	}
	return ""
}

func (n *node) yes(k string) bool { return n.attr(k) == "yes" }

func (n *node) child(k string) *node {
	for i := range n.Nodes {
		if n.Nodes[i].XMLName.Local == k {
			return &n.Nodes[i]
		}
	}
	return nil
}

func (n *node) str(k string) string {
	if c := n.child(k); c != nil {
		return unprotect(c.Text)
	}
	return ""
}

func (n *node) num(k string) int {
	v, _ := strconv.Atoi(strings.TrimSpace(n.str(k)))
	return v
}

// Control characters other than tab, newline and carriage return are not allowed in XML 1.0, but
// Mudlet writes them (ANSI escapes in scripts) as character references or raw. They are moved to
// the private use area while parsing and back afterwards.
const ctlBase = 0xF0000

var charRef = regexp.MustCompile(`&#(x[0-9a-fA-F]+|[0-9]+);`)

func protect(b []byte) []byte {
	b = charRef.ReplaceAllFunc(b, func(ref []byte) []byte {
		s := string(ref[2 : len(ref)-1])
		var v int64
		var err error
		if s[0] == 'x' {
			v, err = strconv.ParseInt(s[1:], 16, 32)
		} else {
			v, err = strconv.ParseInt(s, 10, 32)
		}
		if err != nil || !isCtl(rune(v)) {
			return ref
		}
		return []byte(string(rune(ctlBase + v)))
	})
	var out bytes.Buffer
	for _, r := range string(b) {
		if isCtl(r) {
			out.WriteRune(ctlBase + r)
			continue
		}
		out.WriteRune(r)
	}
	return out.Bytes()
}

func isCtl(r rune) bool { return (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f }

func unprotect(s string) string {
	if !strings.ContainsFunc(s, func(r rune) bool { return r >= ctlBase && r <= ctlBase+0x7f }) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if r >= ctlBase && r <= ctlBase+0x7f {
			return r - ctlBase
		}
		return r
	}, s)
}

// MaxXML caps one package document.
const MaxXML = 64 << 20

// Parse reads a MudletPackage document (also a MudletPackage holding a single unit, as Mudlet
// exports them).
func Parse(r io.Reader) (*Doc, error) {
	b, err := io.ReadAll(io.LimitReader(r, MaxXML+1))
	if err != nil {
		return nil, err
	}
	if len(b) > MaxXML {
		return nil, fmt.Errorf("mpkg: package document larger than %d MiB", MaxXML>>20)
	}
	var root node
	dec := xml.NewDecoder(bytes.NewReader(protect(b)))
	dec.Strict = false
	dec.CharsetReader = func(_ string, in io.Reader) (io.Reader, error) { return in, nil }
	if err := dec.Decode(&root); err != nil {
		return nil, fmt.Errorf("mpkg: not a Mudlet package document: %w", err)
	}
	if root.XMLName.Local != "MudletPackage" {
		return nil, fmt.Errorf("mpkg: not a Mudlet package document (root element %s)", root.XMLName.Local)
	}
	d := &Doc{Version: root.attr("version")}
	ignored := map[string]bool{}
	ignore := func(s string) {
		if !ignored[s] {
			ignored[s] = true
			d.Ignored = append(d.Ignored, s)
		}
	}
	for i := range root.Nodes {
		u := &root.Nodes[i]
		switch u.XMLName.Local {
		case "TriggerPackage":
			d.Triggers = items(u, KindTrigger, "Trigger", "TriggerGroup", ignore)
		case "TimerPackage":
			d.Timers = items(u, KindTimer, "Timer", "TimerGroup", ignore)
		case "AliasPackage":
			d.Aliases = items(u, KindAlias, "Alias", "AliasGroup", ignore)
		case "ActionPackage":
			d.Buttons = items(u, KindAction, "Action", "ActionGroup", ignore)
		case "ScriptPackage":
			d.Scripts = items(u, KindScript, "Script", "ScriptGroup", ignore)
		case "KeyPackage":
			d.Keys = items(u, KindKey, "Key", "KeyGroup", ignore)
		case "VariablePackage":
			for j := range u.Nodes {
				v := &u.Nodes[j]
				switch v.XMLName.Local {
				case "HiddenVariables":
					for k := range v.Nodes {
						if v.Nodes[k].XMLName.Local == "name" {
							d.Hidden = append(d.Hidden, unprotect(v.Nodes[k].Text))
						}
					}
				case "Variable", "VariableGroup":
					d.Variables = append(d.Variables, variable(v))
				}
			}
		case "HelpPackage":
			ignore("HelpPackage")
		default:
			ignore(u.XMLName.Local)
		}
	}
	return d, nil
}

func variable(n *node) Variable {
	v := Variable{Name: n.str("name"), KeyType: n.num("keyType"), ValueType: n.num("valueType"), Value: n.str("value")}
	for i := range n.Nodes {
		c := &n.Nodes[i]
		if c.XMLName.Local == "Variable" || c.XMLName.Local == "VariableGroup" {
			v.Children = append(v.Children, variable(c))
		}
	}
	return v
}

func items(u *node, kind, leaf, group string, ignore func(string)) []*Item {
	var out []*Item
	for i := range u.Nodes {
		c := &u.Nodes[i]
		if c.XMLName.Local != leaf && c.XMLName.Local != group {
			continue
		}
		it := item(c, kind, leaf, group, ignore)
		if it.Temp {
			continue // Mudlet never saves temporary items into a package
		}
		out = append(out, it)
	}
	return out
}

func item(n *node, kind, leaf, group string, ignore func(string)) *Item {
	it := &Item{Kind: kind, Name: n.str("name"), Script: n.str("script"), Active: n.yes("isActive"), Folder: n.yes("isFolder")}
	switch kind {
	case KindTrigger:
		it.Temp = n.yes("isTempTrigger")
		it.Multiline = n.yes("isMultiline")
		it.PerlG = n.yes("isPerlSlashGOption")
		it.Colorizer = n.yes("isColorizerTrigger")
		it.Filter = n.yes("isFilterTrigger")
		it.Sound = n.yes("isSoundTrigger")
		it.ColorFlags = n.yes("isColorTrigger")
		it.Command = n.str("mCommand")
		it.Delta = n.num("conditonLineDelta")
		it.StayOpen = n.num("mStayOpen")
		it.Fg, it.Bg = n.str("mFgColor"), n.str("mBgColor")
		it.ColorFg, it.ColorBg = n.str("colorTriggerFgColor"), n.str("colorTriggerBgColor")
		it.SoundFile = n.str("mSoundFile")
		var texts []string
		var types []int
		if c := n.child("regexCodeList"); c != nil {
			for j := range c.Nodes {
				texts = append(texts, unprotect(c.Nodes[j].Text))
			}
		}
		if c := n.child("regexCodePropertyList"); c != nil {
			for j := range c.Nodes {
				v, _ := strconv.Atoi(strings.TrimSpace(c.Nodes[j].Text))
				types = append(types, v)
			}
		}
		for j, t := range texts {
			ty := PatSubstring
			if j < len(types) {
				ty = types[j]
			}
			it.Patterns = append(it.Patterns, Pattern{Type: ty, Text: t})
		}
		if it.Sound && it.SoundFile != "" {
			ignore("sound triggers (mSoundFile)")
		}
	case KindTimer:
		it.Temp = n.yes("isTempTimer")
		it.Offset = n.yes("isOffsetTimer")
		it.Command = n.str("command")
		it.Interval = parseTime(n.str("time"))
	case KindAlias:
		it.Command = n.str("command")
		it.Regex = n.str("regex")
	case KindScript:
		if c := n.child("eventHandlerList"); c != nil {
			for j := range c.Nodes {
				if s := strings.TrimSpace(unprotect(c.Nodes[j].Text)); s != "" {
					it.Handlers = append(it.Handlers, s)
				}
			}
		}
	case KindKey:
		it.Command = n.str("command")
		it.KeyCode = n.num("keyCode")
		it.KeyMods = n.num("keyModifier")
	case KindAction:
		it.Push = n.yes("isPushButton")
		it.Flat = n.yes("isFlatButton")
		it.Command = n.str("commandButtonUp")
		it.ButtonDown = n.str("commandButtonDown")
		it.CSS = n.str("css")
		it.Icon = n.str("icon")
		it.Orientation = n.num("orientation")
		it.Location = n.num("location")
		it.Columns = n.num("buttonColumn")
		it.State = n.num("mButtonState") == 2 || n.str("mButtonState") == "true"
	}
	for i := range n.Nodes {
		c := &n.Nodes[i]
		if c.XMLName.Local == leaf || c.XMLName.Local == group {
			ch := item(c, kind, leaf, group, ignore)
			if !ch.Temp {
				it.Children = append(it.Children, ch)
			}
		}
	}
	if n.XMLName.Local == group && !it.Folder && kind != KindTrigger {
		it.Folder = len(it.Children) > 0 && it.Script == "" && it.Regex == "" && it.Command == ""
	}
	return it
}

// parseTime reads Mudlet's timer time, hh:mm:ss.zzz (also h:m:s and a bare number of seconds).
func parseTime(s string) time.Duration {
	s = strings.TrimSpace(s)
	if s == "" {
		return 0
	}
	parts := strings.Split(s, ":")
	var total float64
	for _, p := range parts {
		v, err := strconv.ParseFloat(p, 64)
		if err != nil {
			return 0
		}
		total = total*60 + v
	}
	return time.Duration(total * float64(time.Second))
}
