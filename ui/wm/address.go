// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// address.go: the one string that names a place on screen (docs/design 38, ui surfaces):
//
//	address = [ scope "/" ] target
//	scope   = "world:" WORLD | "client"                 omitted: the caller's own world
//	target  = "shell:" SLOT
//	        | "window:" WINKEY [ "#" REGION ]
//	WINKEY  = "textport"                                the text area (aliases console, main)
//	        | OWNER "/" ID                              pkg:c/waypointmu/waypoint-room/room, user/side, game/frame.side
//	        | ID                                        shorthand for the caller's own window
//
// The bracket shorthand world[<name>].window[<name>].region[<name>] (also .shell[<slot>] and
// client.window[...]) is read as the same address. Parsing does not look at the windows that are
// open; Resolve does.

import (
	"errors"
	"fmt"
	"regexp"
	"strings"
)

// TextWindow is the canonical name of the text area; ConsoleID is the engine's id for it.
const TextWindow = "textport"

// textAliases are the accepted names of the text area (the canonical one first).
var textAliases = []string{TextWindow, "console", "main"}

// IsTextName reports whether s names the text area.
func IsTextName(s string) bool {
	for _, a := range textAliases {
		if s == a {
			return true
		}
	}
	return false
}

// ErrReservedName is returned when a package opens a window named like the text area.
var ErrReservedName = errors.New("wm: textport, main and console are reserved names for the text area")

// Address scopes.
const (
	ScopeOwn    = ""       // the caller's own world
	ScopeWorld  = "world"  // world:<w>/
	ScopeClient = "client" // client/
)

// Address kinds.
const (
	KindShell  = "shell"
	KindWindow = "window"
)

// Address is a parsed address. For a window, Window is the canonical key ("textport" or
// "<owner>/<id>") or, for the shorthand, empty with Short set to the bare id.
type Address struct {
	Scope  string
	World  string
	Kind   string
	Slot   string
	Window string
	Short  string
	Region string
}

var (
	idRe     = regexp.MustCompile(`^[a-z0-9._-]{1,48}$`)
	ownerRe  = regexp.MustCompile(`^[A-Za-z0-9._:/-]{1,128}$`)
	slotRe   = regexp.MustCompile(`^[a-z]+(\.[a-z-]+)?$`)
	bracketR = regexp.MustCompile(`^(world|window|region|shell)\[([^\]]*)\]`)
)

// ParseAddress reads an address, long or bracket form. The error names what is wrong.
func ParseAddress(s string) (Address, error) {
	s = strings.TrimSpace(s)
	if s == "" {
		return Address{}, errors.New("address: empty (shell:<slot>, window:<key> or window:<key>#<region>)")
	}
	if len(s) > 300 {
		return Address{}, errors.New("address: too long")
	}
	if strings.HasPrefix(s, "world[") || strings.HasPrefix(s, "window[") || strings.HasPrefix(s, "shell[") || strings.HasPrefix(s, "client.") {
		return parseBracket(s)
	}
	var a Address
	switch {
	case s == "client" || strings.HasPrefix(s, "client/"):
		a.Scope = ScopeClient
		s = strings.TrimPrefix(strings.TrimPrefix(s, "client"), "/")
	case strings.HasPrefix(s, "world:"):
		rest := s[len("world:"):]
		i := strings.Index(rest, "/")
		if i <= 0 {
			return Address{}, fmt.Errorf("address %q: world:<name>/ must be followed by a target", s)
		}
		a.Scope, a.World = ScopeWorld, rest[:i]
		s = rest[i+1:]
	}
	switch {
	case strings.HasPrefix(s, "shell:"):
		a.Kind, a.Slot = KindShell, strings.TrimPrefix(s, "shell:")
		if !slotRe.MatchString(a.Slot) {
			return Address{}, fmt.Errorf("address: %q is not a shell slot name", a.Slot)
		}
	case strings.HasPrefix(s, "window:"):
		a.Kind = KindWindow
		key, region, _ := strings.Cut(strings.TrimPrefix(s, "window:"), "#")
		if err := a.setWindow(key); err != nil {
			return Address{}, err
		}
		if strings.Contains(s, "#") {
			if !idRe.MatchString(region) {
				return Address{}, fmt.Errorf("address: region %q: a-z 0-9 . _ - up to 48", region)
			}
			a.Region = region
		}
	default:
		return Address{}, fmt.Errorf("address %q: expected shell:<slot> or window:<key>[#<region>]", s)
	}
	return a, nil
}

func (a *Address) setWindow(key string) error {
	switch {
	case key == "":
		return errors.New("address: a window name is missing")
	case IsTextName(key):
		a.Window = TextWindow
	case !strings.Contains(key, "/"):
		if !idRe.MatchString(key) {
			return fmt.Errorf("address: window %q: a-z 0-9 . _ - up to 48", key)
		}
		a.Short = key
	default:
		i := strings.LastIndex(key, "/")
		owner, id := key[:i], key[i+1:]
		if !ownerRe.MatchString(owner) || !idRe.MatchString(id) {
			return fmt.Errorf("address: window key %q is <owner>/<id>", key)
		}
		a.Window = key
	}
	return nil
}

// parseBracket reads world[<w>].window[<k>].region[<r>] and its parts.
func parseBracket(s string) (Address, error) {
	orig := s
	var a Address
	if strings.HasPrefix(s, "client.") {
		a.Scope = ScopeClient
		s = strings.TrimPrefix(s, "client.")
	}
	first := true
	var win, shell string
	var hasWin, hasShell, hasRegion bool
	for s != "" {
		m := bracketR.FindStringSubmatch(s)
		if m == nil {
			return Address{}, fmt.Errorf("address %q: expected world[..], window[..], region[..] or shell[..]", orig)
		}
		switch m[1] {
		case "world":
			if !first || a.Scope != "" {
				return Address{}, fmt.Errorf("address %q: world[..] comes first", orig)
			}
			if m[2] == "" {
				return Address{}, fmt.Errorf("address %q: a world name is missing", orig)
			}
			a.Scope, a.World = ScopeWorld, m[2]
		case "window":
			if hasWin || hasShell {
				return Address{}, fmt.Errorf("address %q: one window[..] or shell[..]", orig)
			}
			hasWin, win = true, m[2]
		case "shell":
			if hasWin || hasShell {
				return Address{}, fmt.Errorf("address %q: one window[..] or shell[..]", orig)
			}
			hasShell, shell = true, m[2]
		case "region":
			if !hasWin || hasRegion {
				return Address{}, fmt.Errorf("address %q: region[..] follows window[..]", orig)
			}
			hasRegion = true
			if !idRe.MatchString(m[2]) {
				return Address{}, fmt.Errorf("address: region %q: a-z 0-9 . _ - up to 48", m[2])
			}
			a.Region = m[2]
		}
		first = false
		s = s[len(m[0]):]
		if s != "" {
			if s[0] != '.' {
				return Address{}, fmt.Errorf("address %q: unexpected %q", orig, s)
			}
			s = s[1:]
		}
	}
	switch {
	case hasShell:
		if !slotRe.MatchString(shell) {
			return Address{}, fmt.Errorf("address: %q is not a shell slot name", shell)
		}
		a.Kind, a.Slot = KindShell, shell
	case hasWin:
		a.Kind = KindWindow
		if err := a.setWindow(win); err != nil {
			return Address{}, err
		}
	default:
		return Address{}, fmt.Errorf("address %q: no window[..] or shell[..]", orig)
	}
	return a, nil
}

// String is the normalised long form, the one list() and events show. A shorthand window is
// shown as its bare id until it is resolved.
func (a Address) String() string {
	var b strings.Builder
	switch a.Scope {
	case ScopeClient:
		b.WriteString("client/")
	case ScopeWorld:
		b.WriteString("world:" + a.World + "/")
	}
	if a.Kind == KindShell {
		b.WriteString("shell:" + a.Slot)
		return b.String()
	}
	b.WriteString("window:")
	if a.Window != "" {
		b.WriteString(a.Window)
	} else {
		b.WriteString(a.Short)
	}
	if a.Region != "" {
		b.WriteString("#" + a.Region)
	}
	return b.String()
}

// Target is the address without its scope: what a world's items are keyed by.
func (a Address) Target() string {
	a.Scope, a.World = ScopeOwn, ""
	return a.String()
}

// OwnerOf splits a window key into its owner and id: "pkg:c/waypointmu/chat/main" is
// ("pkg:c/waypointmu/chat", "main"); the text area has no owner.
func OwnerOf(key string) (owner, id string) {
	if key == TextWindow {
		return "", TextWindow
	}
	i := strings.LastIndex(key, "/")
	if i < 0 {
		return "", key
	}
	return key[:i], key[i+1:]
}

// NamespaceOfOwner is the publisher of a window owner: the first two parts of a package id.
// "pkg:mu/typhon/nexus-ui" and "ext:mu/typhon/x" are "mu/typhon"; "game" is "game"; "user" is "user".
func NamespaceOfOwner(owner string) string {
	o := owner
	for _, p := range []string{"pkg:", "ext:"} {
		o = strings.TrimPrefix(o, p)
	}
	if p := strings.Split(o, "/"); len(p) >= 3 {
		return p[0] + "/" + p[1]
	}
	return o
}

// Builtin regions every window has: content is the whole content rectangle, the others a band of
// it along that edge. A window may declare more (WindowSpec.Regions).
var BuiltinRegions = []string{"content", "top", "bottom", "left", "right"}

// WindowRef is one open window as the address resolver sees it.
type WindowRef struct {
	Key     string   `json:"key"`
	Name    string   `json:"name"` // the author's id; "textport" for the text area
	Owner   string   `json:"owner"`
	Title   string   `json:"title,omitempty"`
	Regions []string `json:"regions"`
}

// WindowRefs lists every open window, owner-agnostic (the text area first, as "textport"). Hosted
// viewscreens are not windows a head places and are left out.
func (w *WM) WindowRefs() []WindowRef {
	out := []WindowRef{}
	for id, win := range w.windows {
		if win.Hosted() {
			continue
		}
		key := w.PanelKey(win)
		name := win.Spec.ID
		if id == ConsoleID {
			key, name = TextWindow, TextWindow
		}
		regs := append([]string(nil), BuiltinRegions...)
		for _, r := range win.Spec.Regions {
			if idRe.MatchString(r) && !contains(regs, r) {
				regs = append(regs, r)
			}
		}
		out = append(out, WindowRef{Key: key, Name: name, Owner: string(win.Owner), Title: win.Spec.Title, Regions: regs})
	}
	sortRefs(out)
	return out
}

func contains(l []string, s string) bool {
	for _, x := range l {
		if x == s {
			return true
		}
	}
	return false
}

func sortRefs(l []WindowRef) {
	for i := 1; i < len(l); i++ {
		for j := i; j > 0 && refLess(l[j], l[j-1]); j-- {
			l[j], l[j-1] = l[j-1], l[j]
		}
	}
}

func refLess(a, b WindowRef) bool {
	if (a.Key == TextWindow) != (b.Key == TextWindow) {
		return a.Key == TextWindow
	}
	return a.Key < b.Key
}

// ResolveWindow finds the window an address names among refs (a WindowRefs result), expanding the
// shorthand against own (the caller's owner prefix, "pkg:<id>"), and checks the region. It returns
// the canonical address and the window.
func ResolveWindow(refs []WindowRef, a Address, own string) (Address, WindowRef, error) {
	if a.Kind != KindWindow {
		return a, WindowRef{}, errors.New("address: not a window")
	}
	key := a.Window
	if key == "" {
		// the shorthand names the caller's own window and nothing else
		if own == "" {
			return a, WindowRef{}, fmt.Errorf("no such window %q (wpmu.ui.windows() lists the open ones)", a.Short)
		}
		key = own + "/" + a.Short
	}
	for _, r := range refs {
		if r.Key == key {
			if a.Region != "" && !contains(r.Regions, a.Region) {
				return a, r, fmt.Errorf("no such region %q in window %q (it has: %s)", a.Region, key, strings.Join(r.Regions, ", "))
			}
			a.Window, a.Short = key, ""
			return a, r, nil
		}
	}
	return a, WindowRef{}, fmt.Errorf("no such window %q (wpmu.ui.windows() lists the open ones)", key)
}
