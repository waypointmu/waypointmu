// SPDX-License-Identifier: GPL-3.0-or-later

// Package hints is the app-wide hints service of docs/design/19-window-management.md §8.5: one
// per head. Contexts register short hints; the hint bar (wpmu) or strip (the WaypointMU Client)
// shows the best one for what is going on now. Window management is one context among many: the
// emoji input, DevTools, a disconnected session, safe mode and package consent use it too.
//
// A Service is not safe for concurrent use: call it on the client's loop.
package hints

import (
	"errors"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode/utf8"
)

// Kinds.
const (
	Context = "context" // shows whenever its context is active; never dismissed
	Once    = "once"    // teaches a feature: shown up to OnceShows times or until dismissed
)

// OnceShows is how many times a one-time hint is shown (owner decision 10).
const OnceShows = 3

// Built-in categories.
var Categories = []string{"windows", "devtools", "emoji", "packages", "session", "firstuse", "modes"}

// Modes of %hints.
const (
	ModeAuto = "auto"
	ModeOn   = "on"
	ModeOff  = "off"
)

// Limits (19 §8.5).
const (
	MaxText      = 120
	MaxPerOwner  = 32
	RatePerSec   = 5
	UserPrioCap  = 60
	OtherPrioCap = 50
)

// Hint is one record.
type Hint struct {
	ID       string    `json:"id"`
	Category string    `json:"category"`
	Context  string    `json:"context"` // world | panel:<key> | winmode | menu | numbers | prefix:^X | input:<s> | session:<s> | boot:<s> | consent | firstuse:<f>
	Text     string    `json:"text"`    // keys marked {^X n}
	Short    string    `json:"short,omitempty"`
	Priority int       `json:"priority"`
	Kind     string    `json:"kind"`
	Owner    string    `json:"owner"` // "" client/engine, "user", "ext:<id>", "pkg:<id>"
	Expires  time.Time `json:"expires,omitzero"`
	seq      int
}

// State is what persists per front end (state.json "hints"): the mode, the per-category switches,
// the dismissed one-time hints and how often each was shown.
type State struct {
	Mode       string          `json:"mode,omitempty"`
	Categories map[string]bool `json:"categories,omitempty"`
	Dismissed  []string        `json:"dismissed,omitempty"`
	Shown      map[string]int  `json:"shown,omitempty"`
}

// Service holds the hints of one head.
type Service struct {
	now     func() time.Time
	hints   map[string]*Hint // by owner + "\x00" + id
	active  map[string]bool  // the active contexts
	st      State
	seq     int
	rate    map[string][]time.Time
	counted map[string]bool // one-time hints counted in this showing
	// Save is called when State changed (dismissals, show counts, switches).
	Save func(State)
}

// New returns a service with the given saved state.
func New(st State, now func() time.Time) *Service {
	if now == nil {
		now = time.Now
	}
	if st.Mode == "" {
		st.Mode = ModeAuto
	}
	if st.Categories == nil {
		st.Categories = map[string]bool{}
	}
	if st.Shown == nil {
		st.Shown = map[string]int{}
	}
	s := &Service{now: now, hints: map[string]*Hint{}, active: map[string]bool{}, st: st, rate: map[string][]time.Time{}, counted: map[string]bool{}}
	s.builtins()
	return s
}

// State returns the persistent state.
func (s *Service) State() State { return s.st }

func (s *Service) save() {
	if s.Save != nil {
		s.Save(s.st)
	}
}

func hkey(owner, id string) string { return owner + "\x00" + id }

// OwnerCategory is the category an owner's hints fall in by default.
func OwnerCategory(owner string) string {
	switch {
	case owner == "":
		return ""
	case owner == "user":
		return "user"
	}
	return owner // "pkg:<id>", "ext:<id>"
}

// Show adds or replaces a hint. Client hints (owner "") may use anything; the rules of 19 §8.5
// bound the others.
func (s *Service) Show(h Hint) error {
	if h.ID == "" {
		return errors.New("hints: a hint needs an id")
	}
	h.Text = strings.TrimSpace(h.Text)
	if h.Text == "" {
		return errors.New("hints: a hint needs text")
	}
	if utf8.RuneCountInString(h.Text) > MaxText || utf8.RuneCountInString(h.Short) > MaxText {
		return fmt.Errorf("hints: text is limited to %d characters", MaxText)
	}
	if strings.ContainsAny(h.Text, "\x1b\r\n") {
		return errors.New("hints: plain text only (no colours, no line breaks)")
	}
	if h.Kind == "" {
		h.Kind = Context
	}
	if h.Kind != Context && h.Kind != Once {
		return fmt.Errorf("hints: kind %q", h.Kind)
	}
	if h.Context == "" {
		h.Context = "world"
	}
	if h.Owner != "" {
		if err := s.allowed(&h); err != nil {
			return err
		}
		now := s.now()
		r := s.rate[h.Owner][:0]
		for _, t := range s.rate[h.Owner] {
			if now.Sub(t) < time.Second {
				r = append(r, t)
			}
		}
		if len(r) >= RatePerSec {
			s.rate[h.Owner] = r
			return errors.New("hints: too many changes (5 a second)")
		}
		s.rate[h.Owner] = append(r, now)
		n := 0
		for _, x := range s.hints {
			if x.Owner == h.Owner && x.ID != h.ID {
				n++
			}
		}
		if n >= MaxPerOwner {
			return fmt.Errorf("hints: at most %d hints per owner", MaxPerOwner)
		}
	}
	s.seq++
	h.seq = s.seq
	s.hints[hkey(h.Owner, h.ID)] = &h
	return nil
}

// allowed applies the per-owner rules: category, contexts, priority cap.
func (s *Service) allowed(h *Hint) error {
	own := OwnerCategory(h.Owner)
	switch {
	case h.Owner == "user":
		if h.Category == "" || slices.Contains(Categories, h.Category) {
			h.Category = "user"
		}
		h.Priority = min(h.Priority, UserPrioCap)
	case strings.HasPrefix(h.Owner, "ext:"):
		h.Category = own
		h.Priority = min(h.Priority, OtherPrioCap)
		id := strings.TrimPrefix(h.Owner, "ext:")
		ok := h.Context == "world" || strings.HasPrefix(h.Context, "panel:ext:"+id+"/") ||
			strings.HasPrefix(h.Context, "firstuse:"+id)
		if !ok {
			return fmt.Errorf("hints: an extension's hints may use world, its own panels or firstuse:%s...", id)
		}
	case strings.HasPrefix(h.Owner, "pkg:"):
		h.Category = own
		h.Priority = min(h.Priority, OtherPrioCap)
		if !strings.HasPrefix(h.Context, "panel:"+h.Owner+"/") {
			return errors.New("hints: a game package's hints show only on its own panels")
		}
	default:
		return fmt.Errorf("hints: unknown owner %q", h.Owner)
	}
	return nil
}

// Clear removes one of owner's hints, or all of them when id is "".
func (s *Service) Clear(owner, id string) {
	for k, h := range s.hints {
		if h.Owner == owner && (id == "" || h.ID == id) {
			delete(s.hints, k)
		}
	}
}

// SetActive sets the active contexts (the client recomputes them on each change).
func (s *Service) SetActive(contexts ...string) {
	next := map[string]bool{}
	for _, c := range contexts {
		next[c] = true
	}
	s.active = next
}

// Active reports whether a context is active.
func (s *Service) Active(c string) bool { return s.active[c] }

// Mode is %hints: auto, on or off.
func (s *Service) Mode() string { return s.st.Mode }

// SetMode sets %hints.
func (s *Service) SetMode(m string) error {
	switch m {
	case ModeAuto, ModeOn, ModeOff:
	default:
		return fmt.Errorf("hints: mode %q: on, off or auto", m)
	}
	s.st.Mode = m
	s.save()
	return nil
}

// CategoryOn reports whether a category shows.
func (s *Service) CategoryOn(cat string) bool {
	on, set := s.st.Categories[cat]
	return !set || on
}

// SetCategory turns one category on or off.
func (s *Service) SetCategory(cat string, on bool) {
	if on {
		delete(s.st.Categories, cat)
	} else {
		s.st.Categories[cat] = false
	}
	s.save()
}

// Dismiss dismisses a one-time hint (by id, or the one showing now when id is "").
func (s *Service) Dismiss(id string) bool {
	if id == "" {
		h, ok := s.Current()
		if !ok || h.Kind != Once {
			return false
		}
		id = h.ID
	}
	if !slices.Contains(s.st.Dismissed, id) {
		s.st.Dismissed = append(s.st.Dismissed, id)
		s.save()
	}
	return true
}

// Used is called when the user uses a feature a one-time hint teaches ("firstuse:devtools" is
// dismissed by switching to DevTools).
func (s *Service) Used(feature string) {
	for _, h := range s.hints {
		if h.Kind == Once && h.Context == "firstuse:"+feature {
			s.Dismiss(h.ID)
		}
	}
}

// Reset re-enables dismissed one-time hints (one category's, or all when cat is "").
func (s *Service) Reset(cat string) {
	if cat == "" {
		s.st.Dismissed, s.st.Shown = nil, map[string]int{}
	} else {
		var keep []string
		for _, id := range s.st.Dismissed {
			if h := s.byID(id); h == nil || h.Category != cat {
				keep = append(keep, id)
			} else {
				delete(s.st.Shown, id)
			}
		}
		s.st.Dismissed = keep
	}
	s.save()
}

func (s *Service) byID(id string) *Hint {
	for _, h := range s.hints {
		if h.ID == id {
			return h
		}
	}
	return nil
}

func (s *Service) dismissed(h *Hint) bool {
	return h.Kind == Once && (slices.Contains(s.st.Dismissed, h.ID) || s.st.Shown[h.ID] >= OnceShows)
}

// specificity: a mode beats a panel beats the world.
func specificity(ctx string) int {
	switch {
	case ctx == "winmode" || ctx == "menu" || ctx == "numbers" || strings.HasPrefix(ctx, "prefix:"):
		return 4
	case strings.HasPrefix(ctx, "boot:") || strings.HasPrefix(ctx, "session:") || ctx == "consent":
		return 3
	case strings.HasPrefix(ctx, "panel:") || strings.HasPrefix(ctx, "input:") || strings.HasPrefix(ctx, "firstuse:"):
		return 2
	}
	return 1
}

// candidates are the eligible hints, best first.
func (s *Service) candidates() []*Hint {
	now := s.now()
	var out []*Hint
	for k, h := range s.hints {
		if !h.Expires.IsZero() && now.After(h.Expires) {
			delete(s.hints, k)
			continue
		}
		if !s.active[h.Context] || !s.CategoryOn(h.Category) || s.dismissed(h) {
			continue
		}
		// a game's hint never shows while the world has focus
		if strings.HasPrefix(h.Owner, "pkg:") && s.active["world"] {
			continue
		}
		out = append(out, h)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if sa, sb := specificity(a.Context), specificity(b.Context); sa != sb {
			return sa > sb
		}
		return a.seq > b.seq
	})
	return out
}

// Current is the hint to show now regardless of the mode (nil when none applies).
func (s *Service) Current() (Hint, bool) {
	c := s.candidates()
	if len(c) == 0 {
		return Hint{}, false
	}
	return *c[0], true
}

// Bar decides what the bar shows: whether it is visible and the hint. places is how many places
// (the world and panels) are open; auto shows the bar when there is something above the generic
// windows/world level to say, or when more than one place is open (19 §8.5). Each new showing of a
// one-time hint counts toward OnceShows.
func (s *Service) Bar(places int) (Hint, bool) {
	if s.st.Mode == ModeOff {
		return Hint{}, false
	}
	h, ok := s.Current()
	if !ok {
		return Hint{}, false
	}
	if s.st.Mode == ModeAuto && places <= 1 && h.Priority <= 10 && h.Context == "world" {
		return Hint{}, false
	}
	if h.Kind == Once && !s.counted[h.ID] {
		s.counted = map[string]bool{h.ID: true}
		s.st.Shown[h.ID]++
		s.save()
	} else if h.Kind != Once {
		s.counted = map[string]bool{}
	}
	return h, true
}

// List is one line per category for /hints list: its state and dismissed one-time hints.
type CategoryInfo struct {
	Name      string
	On        bool
	Dismissed int
	Hints     int
}

// List lists the built-in categories and every owner category in use.
func (s *Service) List() []CategoryInfo {
	cats := slices.Clone(Categories)
	for _, h := range s.hints {
		if !slices.Contains(cats, h.Category) {
			cats = append(cats, h.Category)
		}
	}
	for c := range s.st.Categories {
		if !slices.Contains(cats, c) {
			cats = append(cats, c)
		}
	}
	var out []CategoryInfo
	for _, c := range cats {
		ci := CategoryInfo{Name: c, On: s.CategoryOn(c)}
		for _, h := range s.hints {
			if h.Category == c {
				ci.Hints++
				if s.dismissed(h) {
					ci.Dismissed++
				}
			}
		}
		out = append(out, ci)
	}
	return out
}

// Span is one piece of a hint's text: plain, or a key ({^X n}).
type Span struct {
	Text string
	Key  bool
}

// Spans splits a hint's text at its {key} marks.
func Spans(text string) []Span {
	var out []Span
	for text != "" {
		i := strings.IndexByte(text, '{')
		j := strings.IndexByte(text, '}')
		if i < 0 || j < i {
			out = append(out, Span{Text: text})
			break
		}
		if i > 0 {
			out = append(out, Span{Text: text[:i]})
		}
		out = append(out, Span{Text: text[i+1 : j], Key: true})
		text = text[j+1:]
	}
	return out
}

// Plain is the text with the key marks removed.
func Plain(text string) string {
	var b strings.Builder
	for _, sp := range Spans(text) {
		b.WriteString(sp.Text)
	}
	return b.String()
}

// Fit picks the form for a width: the full text, else the short form, else the full text cut at a
// "·" boundary with "…" (19 §8.4).
func Fit(h Hint, width int) string {
	full := Plain(h.Text)
	if utf8.RuneCountInString(full) <= width {
		return h.Text
	}
	if h.Short != "" && utf8.RuneCountInString(Plain(h.Short)) <= width {
		return h.Short
	}
	src := h.Text
	if h.Short != "" {
		src = h.Short
	}
	parts := strings.Split(src, " · ")
	for n := len(parts) - 1; n >= 1; n-- {
		t := strings.Join(parts[:n], " · ") + " …"
		if utf8.RuneCountInString(Plain(t)) <= width {
			return t
		}
	}
	r := []rune(Plain(src))
	if width <= 1 {
		return ""
	}
	return string(r[:min(len(r), width-1)]) + "…"
}

// builtins are the client's own hints (19 §8.4, §8.5).
func (s *Service) builtins() {
	for _, h := range []Hint{
		{ID: "windows:world", Category: "windows", Context: "world", Priority: 10,
			Text:  "{^X n}/{p} switch · {^X /} numbers · {^X w} arrange · {^X 0} close · {Esc Esc} world",
			Short: "{^Xn}/{p} next · {^X/} num · {^Xw} arr · {^X0} close · {EscEsc} world"},
		{ID: "windows:prefix", Category: "windows", Context: "prefix:^X", Priority: 70,
			Text:  "^X: {n} next · {p} prev · {/} numbers · {w} arrange · {m} menu · {0} close · {f} focus · {z} zoom · {a} attention",
			Short: "^X: {n} {p} {/} {w} {m} {0} {f} {z} {a} {t}"},
		{ID: "windows:winmode", Category: "windows", Context: "winmode", Priority: 70,
			Text:  "{arrows} size · {l r u d} dock · {f} float · {t} tab · {1-9} size · {=} reset · {Enter} keep · {Esc} cancel",
			Short: "{arrows} size · {lrud} dock · {f} float · {1-9} · {Enter} keep · {Esc} cancel"},
		{ID: "windows:numbers", Category: "windows", Context: "numbers", Priority: 70,
			Text: "type a number or letter to jump · {Esc} cancel"},
		{ID: "windows:menu", Category: "windows", Context: "menu", Priority: 70,
			Text: "{arrows} move · {Enter} run · letters pick · {Esc} close"},
		{ID: "session:disconnected", Category: "session", Context: "session:disconnected", Priority: 80,
			Text: "Disconnected · {/reconnect} · {/world} another"},
		{ID: "modes:safe", Category: "modes", Context: "boot:safe", Priority: 90,
			Text: "Safe mode: no packages loaded"},
		{ID: "packages:consent", Category: "packages", Context: "consent", Priority: 75,
			Text: "A package is asking for permission · {/grant} or the Security tab"},
		{ID: "emoji:input", Category: "emoji", Context: "input:emoji", Priority: 40,
			Text: ":smile → 😄 · {Tab} complete · {^X e} picker"},
		{ID: "firstuse:devtools", Category: "firstuse", Context: "firstuse:devtools", Priority: 30, Kind: Once,
			Text: "DevTools opened · {^X n} to switch to it · {Esc Esc} back"},
		{ID: "firstuse:panels", Category: "firstuse", Context: "firstuse:panels", Priority: 30, Kind: Once,
			Text: "A panel opened · {^X n} switches · {^X w} arranges · {/hints off} hides this bar"},
	} {
		_ = s.Show(h)
	}
}
