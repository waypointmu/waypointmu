// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.ui.commands and wpmu.ui.chrome: the window chrome's command registry and what a package may
// read about the chrome (docs/guide/abi/chrome.md).
//
//	wpmu.ui.commands.set({id, items: [{id, label, icon?, hint?, order?, where?: ["toolbar","menu","palette"], menu?, run}], hide?: [builtinId]})
//	wpmu.ui.commands.remove(id)
//	wpmu.ui.chrome.info() -> {platform, device, titleBar, menuStyle, widthClass, launcher}
//	wpmu.events.on("chrome.changed", fn(info))
//
// A set adds buttons to the toolbar, entries to a menu (menu: "Tools", "Tools/Layouts"...) and
// commands to the Quick palette; hide lists built-in command ids (see the guide) the host leaves
// out while the set exists. Needs ui:client (the section calls' permission, so no new prompt) and a
// client-level extension. chrome.info needs nothing: it is the window's own look, read-only.

import (
	"encoding/json"
	"errors"
	"fmt"
	"sort"
	"strings"
	"unicode"
)

// Limits of a command set.
const (
	MaxCommandItems = 24
	MaxCommandSets  = 4 // per package
	MaxHidden       = 24
)

// ChromeInfo is what the host reports about its window (Options.ChromeInfo).
type ChromeInfo struct {
	Platform   string `json:"platform"`   // "mac", "windows", "linux", "web", "ios", "android"
	Device     string `json:"device"`     // "phone", "tablet", "desktop" ("" from a host = "desktop")
	TitleBar   string `json:"titleBar"`   // "system", "themed", "integrated", "none" (web)
	MenuStyle  string `json:"menuStyle"`  // "menubar", "hamburger", "native" (macOS)
	WidthClass string `json:"widthClass"` // "narrow" (under 720 px), "medium", "wide"
	// Launcher is true when the host draws the brand launcher (every host does).
	Launcher bool `json:"launcher"`
}

func (i ChromeInfo) filled() ChromeInfo {
	if i.Device == "" {
		i.Device = "desktop"
	}
	return i
}

// ChromeChanged raises chrome.changed with what ui.chrome.info now answers, for the client-level
// scripts and those of each of sessions. A host calls it on the loop when its window's chrome changed.
func (rs *Runtimes) ChromeChanged(info ChromeInfo, sessions []string) {
	b, err := json.Marshal(info.filled())
	var ev map[string]any
	if err != nil || json.Unmarshal(b, &ev) != nil {
		return
	}
	rs.bus.Raise("", "chrome.changed", ev)
	for _, s := range sessions {
		rs.bus.Raise(s, "chrome.changed", ev)
	}
}

// ChromeCommand is one contributed command as a host draws it.
type ChromeCommand struct {
	ID    string   `json:"id"`
	Label string   `json:"label"`
	Icon  string   `json:"icon,omitempty"`
	Hint  string   `json:"hint,omitempty"`
	Order int      `json:"order"`
	Where []string `json:"where"`
	Menu  string   `json:"menu,omitempty"`
	// Replaces is the id of a built-in command this one takes the place of (first-party packages only).
	Replaces string `json:"replaces,omitempty"`
}

// ChromeCommandSet is the commands (and hidden built-ins) of one package set.
type ChromeCommandSet struct {
	Package string          `json:"package"`
	ID      string          `json:"id"`
	Items   []ChromeCommand `json:"items"`
	Hide    []string        `json:"hide"`
}

type commandSet struct {
	view ChromeCommandSet
	cbs  map[string]int
}

var chromeAPI = []APIEntry{
	{"ui.commands.set", Sync, []string{"spec"}},
	{"ui.commands.remove", Sync, []string{"id"}},
	{"ui.chrome.info", Sync, nil},
}

func (r *Realm) commandsChanged() {
	if f := r.rt.rs.o.OnChromeCommands; f != nil {
		f()
	}
}

// ChromeCommands lists every loaded extension's command sets, by order of package then id. Loop only.
func (rs *Runtimes) ChromeCommands() []ChromeCommandSet {
	out := []ChromeCommandSet{}
	rt := rs.worlds[""]
	if rt == nil {
		return out
	}
	ids := make([]string, 0, len(rt.realms))
	for id := range rt.realms {
		ids = append(ids, id)
	}
	sort.Strings(ids)
	for _, id := range ids {
		r := rt.realms[id]
		if r.closed || r.off {
			continue
		}
		sids := make([]string, 0, len(r.cmdSets))
		for s := range r.cmdSets {
			sids = append(sids, s)
		}
		sort.Strings(sids)
		for _, s := range sids {
			out = append(out, r.cmdSets[s].view)
		}
	}
	return out
}

// RunChromeCommand runs a contributed command's callback with the world in front. Loop only.
func (rs *Runtimes) RunChromeCommand(pkg, set, item, world string) error {
	rt := rs.worlds[""]
	if rt == nil {
		return errors.New("no such command")
	}
	r := rt.realms[pkg]
	if r == nil || r.closed || r.off || r.cmdSets[set] == nil {
		return errors.New("no such command")
	}
	cb, ok := r.cmdSets[set].cbs[item]
	if !ok {
		return errors.New("no such command")
	}
	_, err := r.fire(callHandler, "command "+set+"/"+item, cb, world)
	return err
}

var validWhere = map[string]bool{"toolbar": true, "menu": true, "palette": true}

func (r *Realm) needCommands() error { return r.needSections() }

func init() {
	API = append(API, chromeAPI...)
	syncFns["ui.chrome.info"] = func(r *Realm, a args) (any, error) {
		if f := r.rt.rs.o.ChromeInfo; f != nil {
			return f().filled(), nil
		}
		return ChromeInfo{Platform: "unknown", TitleBar: "system", MenuStyle: "menubar", WidthClass: "wide"}.filled(), nil
	}
	syncFns["ui.commands.set"] = func(r *Realm, a args) (any, error) {
		if err := r.needCommands(); err != nil {
			return nil, err
		}
		var in struct {
			ID    string            `json:"id"`
			Items []json.RawMessage `json:"items"`
			Hide  []string          `json:"hide"`
		}
		if len(a) < 1 || json.Unmarshal(a[0], &in) != nil || !sectionIDRe.MatchString(in.ID) {
			return nil, errors.New("commands.set: {id, items, hide} expected")
		}
		if len(in.Items) > MaxCommandItems || len(in.Hide) > MaxHidden {
			return nil, fmt.Errorf("commands.set: up to %d items and %d hidden ids", MaxCommandItems, MaxHidden)
		}
		if _, replace := r.cmdSets[in.ID]; !replace && len(r.cmdSets) >= MaxCommandSets {
			return nil, fmt.Errorf("commands.set: a package may own %d command sets", MaxCommandSets)
		}
		for _, h := range in.Hide {
			if !sectionIDRe.MatchString(h) {
				return nil, fmt.Errorf("commands.set: hide id %q", h)
			}
		}
		// tiers: own items need ui:client (checked above); hiding built-ins needs ui:chrome.arrange; replacing
		// one is for first-party packages (signed c/waypointmu/*) only, whatever the package claims
		if len(in.Hide) > 0 && !r.mayArrange() {
			return nil, fmt.Errorf("%w: hiding built-in commands needs ui:chrome.arrange", errPermission)
		}
		cs := &commandSet{cbs: map[string]int{}}
		seen := map[string]bool{}
		items := make([]ChromeCommand, 0, len(in.Items))
		for _, b := range in.Items {
			var it struct {
				ID, Label, Icon, Hint, Menu, Replaces string
				Order                                 *int
				Where                                 []string
				Run                                   json.RawMessage
			}
			var cb struct {
				CB int `json:"$cb"`
			}
			if json.Unmarshal(b, &it) != nil || json.Unmarshal(it.Run, &cb) != nil || cb.CB == 0 {
				return nil, errors.New("commands.set: an item is {id, label, run: function}")
			}
			if !sectionIDRe.MatchString(it.ID) || seen[it.ID] {
				return nil, fmt.Errorf("commands.set: item id %q: letters, digits . _ -, up to 64, and distinct", it.ID)
			}
			if strings.TrimSpace(it.Label) == "" || len(it.Label) > 60 || len(it.Hint) > 80 || len(it.Menu) > 80 ||
				strings.ContainsFunc(it.Label+it.Hint+it.Menu, unicode.IsControl) || (it.Icon != "" && !iconRe.MatchString(it.Icon)) {
				return nil, errors.New("commands.set: label 1 to 60 printable characters, hint and menu up to 80, icon a lowercase token")
			}
			if it.Replaces != "" {
				if !sectionIDRe.MatchString(it.Replaces) {
					return nil, fmt.Errorf("commands.set: replaces id %q", it.Replaces)
				}
				if !r.owner.Official {
					return nil, fmt.Errorf("%w: replacing a built-in command is for first-party packages", errPermission)
				}
			}
			if it.Order != nil && *it.Order < arrangeOrder && !r.mayArrange() {
				o := arrangeOrder
				it.Order = &o
			}
			where := it.Where
			if len(where) == 0 {
				where = []string{"toolbar", "menu", "palette"}
			}
			for _, w := range where {
				if !validWhere[w] {
					return nil, fmt.Errorf("commands.set: where is toolbar, menu or palette, not %q", w)
				}
			}
			order := 100
			if it.Order != nil {
				order = *it.Order
			}
			seen[it.ID] = true
			cs.cbs[it.ID] = cb.CB
			items = append(items, ChromeCommand{ID: it.ID, Label: it.Label, Icon: it.Icon, Hint: it.Hint, Order: order, Where: where, Menu: it.Menu, Replaces: it.Replaces})
		}
		hide := in.Hide
		if hide == nil {
			hide = []string{}
		}
		cs.view = ChromeCommandSet{Package: r.id, ID: in.ID, Items: items, Hide: hide}
		if r.cmdSets == nil {
			r.cmdSets = map[string]*commandSet{}
		}
		r.cmdSets[in.ID] = cs
		r.commandsChanged()
		return nil, nil
	}
	syncFns["ui.commands.remove"] = func(r *Realm, a args) (any, error) {
		if err := r.needCommands(); err != nil {
			return nil, err
		}
		if _, ok := r.cmdSets[a.str(0)]; !ok {
			return false, nil
		}
		delete(r.cmdSets, a.str(0))
		r.commandsChanged()
		return true, nil
	}
}
