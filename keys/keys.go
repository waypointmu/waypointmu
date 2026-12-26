// SPDX-License-Identifier: GPL-3.0-or-later

// Package keys is the global key bindings behind wpmu.keys (Mudlet's enableKey, disableKey,
// tempKey and killKey): a package binds a key chord to a function or a typed command and gets an
// id back. The engine decides before the line input sees a key; see Dispatch for the head's side
// of that contract.
package keys

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// MaxBindings caps the bindings one owner (a package or script) may hold at once.
const MaxBindings = 256

// Errors the binding calls return.
var (
	ErrNoSuchBinding = errors.New("keys: no such binding")
	ErrNotOwner      = errors.New("keys: the binding belongs to another package")
	ErrTooMany       = fmt.Errorf("keys: a package may hold %d bindings", MaxBindings)
)

// Canonical returns the chord in its one spelling: modifiers in the order Ctrl, Alt, Shift, Meta,
// then the key, joined by "+". Modifier names are case-insensitive and accept Control, Option,
// Cmd, Command and Super as aliases. The key is a single character (a letter is lowercased), a
// function key F1..F24, or one of the names Enter, Esc, Tab, Backspace, Delete, Insert, Space,
// Up, Down, Left, Right, Home, End, PageUp, PageDown, or a key of the number pad: Num0..Num9,
// NumAdd, NumSubtract, NumMultiply, NumDivide, NumDecimal, NumEnter, NumEqual (Numpad... and
// KP... are accepted too). A number pad key is its own key, whatever Num Lock says. "Ctrl+Shift+F5" and "control+shift+f5"
// name the same chord. An error says why a chord is not one.
func Canonical(chord string) (string, error) {
	parts := strings.Split(chord, "+")
	var ctrl, alt, shift, meta bool
	var key string
	for i, p := range parts {
		t := strings.TrimSpace(p)
		if t == "" {
			return "", fmt.Errorf("keys: empty part in chord %q", chord)
		}
		if i < len(parts)-1 {
			switch strings.ToLower(t) {
			case "ctrl", "control":
				ctrl = true
			case "alt", "option":
				alt = true
			case "shift":
				shift = true
			case "meta", "cmd", "command", "super":
				meta = true
			default:
				return "", fmt.Errorf("keys: %q is not a modifier (Ctrl, Alt, Shift, Meta)", t)
			}
			continue
		}
		k, err := keyName(t)
		if err != nil {
			return "", err
		}
		key = k
	}
	if key == "" {
		return "", fmt.Errorf("keys: chord %q has no key", chord)
	}
	var b strings.Builder
	for _, m := range []struct {
		on   bool
		name string
	}{{ctrl, "Ctrl"}, {alt, "Alt"}, {shift, "Shift"}, {meta, "Meta"}} {
		if m.on {
			b.WriteString(m.name)
			b.WriteByte('+')
		}
	}
	b.WriteString(key)
	return b.String(), nil
}

var named = map[string]string{
	"enter": "Enter", "return": "Enter", "esc": "Esc", "escape": "Esc", "tab": "Tab",
	"backspace": "Backspace", "delete": "Delete", "del": "Delete", "insert": "Insert",
	"space": "Space", "up": "Up", "down": "Down", "left": "Left", "right": "Right",
	"home": "Home", "end": "End", "pageup": "PageUp", "pagedown": "PageDown",
}

var numpad = map[string]string{
	"0": "0", "1": "1", "2": "2", "3": "3", "4": "4", "5": "5", "6": "6", "7": "7", "8": "8", "9": "9",
	"add": "Add", "plus": "Add", "subtract": "Subtract", "minus": "Subtract", "multiply": "Multiply",
	"divide": "Divide", "decimal": "Decimal", "enter": "Enter", "equal": "Equal",
}

func keyName(t string) (string, error) {
	low := strings.ToLower(t)
	for _, prefix := range []string{"numpad", "num", "kp"} {
		if rest, ok := strings.CutPrefix(low, prefix); ok {
			if n, ok := numpad[rest]; ok {
				return "Num" + n, nil
			}
		}
	}
	if n, ok := named[strings.ToLower(t)]; ok {
		return n, nil
	}
	if len(t) >= 2 && (t[0] == 'F' || t[0] == 'f') {
		var n int
		if _, err := fmt.Sscanf(t[1:], "%d", &n); err == nil && n >= 1 && n <= 24 && fmt.Sprint(n) == t[1:] {
			return fmt.Sprintf("F%d", n), nil
		}
	}
	if r := []rune(t); len(r) == 1 {
		if r[0] <= ' ' || r[0] == 0x7f {
			return "", fmt.Errorf("keys: %q is not a key", t)
		}
		return strings.ToLower(t), nil
	}
	return "", fmt.Errorf("keys: %q is not a key name", t)
}

type binding struct {
	id     int
	owner  string
	chord  string
	on     bool
	action func()
}

// Registry holds every package's bindings. Its methods are safe from any goroutine. post runs a
// function on the engine loop; a binding's action always runs there, never inside Dispatch.
type Registry struct {
	post func(func())

	mu       sync.Mutex
	next     int
	all      []*binding // in bind order
	onChange func()
}

// OnChange sets fn to be run through post after the set of bindings changes, for a head that keeps
// its own copy of the bound chords.
func (r *Registry) OnChange(fn func()) {
	r.mu.Lock()
	r.onChange = fn
	r.mu.Unlock()
}

// changed tells the head; r.mu is not held.
func (r *Registry) changed() {
	r.mu.Lock()
	fn := r.onChange
	r.mu.Unlock()
	if fn == nil {
		return
	}
	if r.post != nil {
		r.post(fn)
	} else {
		fn()
	}
}

// inWorld says whether an owner's bindings work in world. An owner of a script or package is
// "<language>\x00<world>\x00<name>"; one with no world ("") works in every world.
func inWorld(owner, world string) bool {
	p := strings.Split(owner, "\x00")
	return len(p) != 3 || p[1] == "" || p[1] == world
}

// Chords lists the enabled chords a press in world can reach, sorted and without repeats.
func (r *Registry) Chords(world string) []string {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := []string{}
	for _, b := range r.all {
		if b.on && inWorld(b.owner, world) {
			out = append(out, b.chord)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// NewRegistry returns an empty registry whose actions run through post (the engine loop).
func NewRegistry(post func(func())) *Registry {
	return &Registry{post: post}
}

// Bind binds chord (canonicalised) for owner and returns the binding's id. The most recent enabled
// binding of a chord wins a press; Dispatch runs only that one.
func (r *Registry) Bind(owner, chord string, action func()) (int, error) {
	c, err := Canonical(chord)
	if err != nil {
		return 0, err
	}
	// a key that types a character cannot be bound by itself: it would hear the player type
	if k := strings.TrimPrefix(c, "Shift+"); k == "Space" || len([]rune(k)) == 1 {
		return 0, fmt.Errorf("keys: %q is what the player types: bind it with Ctrl, Alt or Meta", chord)
	}
	defer r.changed() // runs after the unlock below
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.count(owner) >= MaxBindings {
		return 0, ErrTooMany
	}
	r.next++
	r.all = append(r.all, &binding{id: r.next, owner: owner, chord: c, on: true, action: action})
	return r.next, nil
}

// Unbind removes binding id, which owner must hold.
func (r *Registry) Unbind(owner string, id int) error {
	defer r.changed()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, i := r.find(id)
	if b == nil {
		return ErrNoSuchBinding
	}
	if b.owner != owner {
		return ErrNotOwner
	}
	r.all = append(r.all[:i], r.all[i+1:]...)
	return nil
}

// Enable turns binding id on or off (off keeps it bound, so a later enable works).
func (r *Registry) Enable(owner string, id int, on bool) error {
	defer r.changed()
	r.mu.Lock()
	defer r.mu.Unlock()
	b, _ := r.find(id)
	if b == nil {
		return ErrNoSuchBinding
	}
	if b.owner != owner {
		return ErrNotOwner
	}
	b.on = on
	return nil
}

// RemoveOwner drops every binding of owner: a package unloads, or its realm closes.
func (r *Registry) RemoveOwner(owner string) {
	r.RemoveIf(func(o string) bool { return o == owner })
}

// RemoveIf drops every binding whose owner matches pred.
func (r *Registry) RemoveIf(pred func(owner string) bool) {
	defer r.changed()
	r.mu.Lock()
	defer r.mu.Unlock()
	kept := r.all[:0]
	for _, b := range r.all {
		if !pred(b.owner) {
			kept = append(kept, b)
		}
	}
	r.all = kept
}

// Dispatch is the head's call for one key press, given as a canonical or any spelling of a chord
// (an unknown chord is no binding). It reports whether a binding took the key: when it did, the
// head must not send the key to the line input; when it did not, the head sends it on as usual.
// The chosen binding's action is posted to the engine loop, so the head may call Dispatch from its
// own event goroutine and answer at once.
func (r *Registry) Dispatch(chord string) bool {
	return r.dispatch(chord, func(string) bool { return true })
}

// DispatchIn is Dispatch for a press in one world: only that world's bindings, and those with no
// world, can take it.
func (r *Registry) DispatchIn(world, chord string) bool {
	return r.dispatch(chord, func(owner string) bool { return inWorld(owner, world) })
}

func (r *Registry) dispatch(chord string, may func(owner string) bool) bool {
	c, err := Canonical(chord)
	if err != nil {
		return false
	}
	r.mu.Lock()
	var act func()
	for i := len(r.all) - 1; i >= 0; i-- {
		if b := r.all[i]; b.chord == c && b.on && may(b.owner) {
			act = b.action
			break
		}
	}
	r.mu.Unlock()
	if act == nil {
		return false
	}
	if r.post != nil {
		r.post(act)
	} else {
		act()
	}
	return true
}

// Owned lists the chords owner holds, in bind order, with their ids and whether each is on.
func (r *Registry) Owned(owner string) []Info {
	r.mu.Lock()
	defer r.mu.Unlock()
	var out []Info
	for _, b := range r.all {
		if b.owner == owner {
			out = append(out, Info{ID: b.id, Chord: b.chord, On: b.on})
		}
	}
	return out
}

// Info describes one binding.
type Info struct {
	ID    int
	Chord string
	On    bool
}

func (r *Registry) find(id int) (*binding, int) {
	for i, b := range r.all {
		if b.id == id {
			return b, i
		}
	}
	return nil, -1
}

func (r *Registry) count(owner string) int {
	n := 0
	for _, b := range r.all {
		if b.owner == owner {
			n++
		}
	}
	return n
}
