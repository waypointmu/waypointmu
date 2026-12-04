// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// ring.go: the focus ring (19 §2.2) and attention signals (19 §3.4). Place 1 is always the world
// ("world"); then every place a head shows, in reading order. Numbers count every member, next and
// prev skip cycle=false places.

import (
	"strconv"
	"strings"
	"time"
)

// WorldKey is the world's place in every ring.
const WorldKey = "world"

// RingPlace is one member of a ring.
type RingPlace struct {
	Key   string
	Cycle bool
	Box   Rect
}

// Ring builds a head's ring from a resolution: the world, then the shown places whose focus kind
// is not none.
func Ring(r Resolved) []RingPlace {
	out := []RingPlace{{Key: WorldKey, Cycle: true, Box: r.Centre}}
	for _, k := range r.Order {
		p := r.Places[k]
		if p == nil || p.Focus == FocusNone {
			continue
		}
		out = append(out, RingPlace{Key: k, Cycle: p.Cycle, Box: p.Box})
	}
	return out
}

func ringIndex(ring []RingPlace, key string) int {
	for i, p := range ring {
		if p.Key == key {
			return i
		}
	}
	return 0
}

// Step moves d places (+1 next, -1 prev) from cur, skipping cycle=false places; the world is
// always a stop. It returns cur when nothing else cycles.
func Step(ring []RingPlace, cur string, d int) string {
	if len(ring) == 0 {
		return WorldKey
	}
	at := ringIndex(ring, cur)
	for range ring {
		at = (at + d + len(ring)) % len(ring)
		if ring[at].Cycle || ring[at].Key == WorldKey {
			return ring[at].Key
		}
	}
	return cur
}

// Badge is a place's label: 1..9, then a..z (19 §2.2).
func Badge(i int) string {
	switch {
	case i < 9:
		return strconv.Itoa(i + 1)
	case i < 9+26:
		return string(rune('a' + i - 9))
	}
	return ""
}

// ByBadge finds the place a badge label (or a number) names.
func ByBadge(ring []RingPlace, label string) (string, bool) {
	label = strings.TrimSpace(label)
	for i, p := range ring {
		if Badge(i) == label {
			return p.Key, true
		}
	}
	if n, err := strconv.Atoi(label); err == nil && n >= 1 && n <= len(ring) {
		return ring[n-1].Key, true
	}
	return "", false
}

// Toward finds the nearest place in a direction (left, right, up, down) from cur: places whose box
// lies that way and overlaps cur's on the other axis, nearest first (19 §2.3). The world counts.
func Toward(ring []RingPlace, cur, dir string) (string, bool) {
	from := ring[ringIndex(ring, cur)].Box
	best, bestD := "", 1e18
	for _, p := range ring {
		if p.Key == cur {
			continue
		}
		b := p.Box
		var d float64
		var overlap bool
		switch dir {
		case "left":
			d = from.X - (b.X + b.W)
			overlap = b.Y < from.Y+from.H && from.Y < b.Y+b.H
			if b.X >= from.X {
				continue
			}
		case "right":
			d = b.X - (from.X + from.W)
			overlap = b.Y < from.Y+from.H && from.Y < b.Y+b.H
			if b.X+b.W <= from.X+from.W {
				continue
			}
		case "up":
			d = from.Y - (b.Y + b.H)
			overlap = b.X < from.X+from.W && from.X < b.X+b.W
			if b.Y >= from.Y {
				continue
			}
		case "down":
			d = b.Y - (from.Y + from.H)
			overlap = b.X < from.X+from.W && from.X < b.X+b.W
			if b.Y+b.H <= from.Y+from.H {
				continue
			}
		default:
			return "", false
		}
		if !overlap {
			continue
		}
		if d < bestD {
			best, bestD = p.Key, d
		}
	}
	return best, best != ""
}

// Attention levels (19 §3.4).
const (
	AttnActivity = "activity"
	AttnRequest  = "request"
	AttnUrgent   = "urgent"
)

// Signal is one panel's pending attention.
type Signal struct {
	Key   string
	Level string
	Since time.Time
	Count int
	Text  string // "Map wants to show"
}

// Attention keeps the panels' signals with the rate limits: one per panel per 2 s, one urgent
// per owner per 10 s.
type Attention struct {
	now     func() time.Time
	sig     map[string]*Signal
	last    map[string]time.Time // per panel
	urgent  map[string]time.Time // per owner
	Changed func()
}

// NewAttention returns an empty set; now may be nil (time.Now).
func NewAttention(now func() time.Time) *Attention {
	if now == nil {
		now = time.Now
	}
	return &Attention{now: now, sig: map[string]*Signal{}, last: map[string]time.Time{}, urgent: map[string]time.Time{}}
}

func levelRank(l string) int {
	switch l {
	case AttnUrgent:
		return 3
	case AttnRequest:
		return 2
	case AttnActivity:
		return 1
	}
	return 0
}

// Raise flags a panel. Activity coalesces into a count; request and urgent are rate limited and
// report false when dropped.
func (a *Attention) Raise(key, owner, level, text string) bool {
	now := a.now()
	s := a.sig[key]
	if level == AttnActivity && s != nil {
		s.Count++
		return true
	}
	if level != AttnActivity {
		if t, ok := a.last[key]; ok && now.Sub(t) < 2*time.Second {
			return false
		}
		if level == AttnUrgent {
			if t, ok := a.urgent[owner]; ok && now.Sub(t) < 10*time.Second {
				return false
			}
			a.urgent[owner] = now
		}
		a.last[key] = now
	}
	if s == nil {
		s = &Signal{Key: key, Since: now}
		a.sig[key] = s
	}
	if levelRank(level) >= levelRank(s.Level) {
		s.Level = level
		if text != "" {
			s.Text = text
		}
	}
	s.Count++
	if a.Changed != nil {
		a.Changed()
	}
	return true
}

// Clear drops a panel's signal (it was focused or closed).
func (a *Attention) Clear(key string) {
	if _, ok := a.sig[key]; ok {
		delete(a.sig, key)
		if a.Changed != nil {
			a.Changed()
		}
	}
}

// Get returns a panel's signal.
func (a *Attention) Get(key string) (Signal, bool) {
	s, ok := a.sig[key]
	if !ok {
		return Signal{}, false
	}
	return *s, true
}

// Oldest is the panel ^X a goes to: the oldest request or urgent signal, else the oldest
// activity.
func (a *Attention) Oldest() (Signal, bool) {
	var best *Signal
	for _, s := range a.sig {
		if best == nil {
			best = s
			continue
		}
		hi, bhi := levelRank(s.Level) >= 2, levelRank(best.Level) >= 2
		if hi != bhi {
			if hi {
				best = s
			}
			continue
		}
		if s.Since.Before(best.Since) || s.Since.Equal(best.Since) && s.Key < best.Key {
			best = s
		}
	}
	if best == nil {
		return Signal{}, false
	}
	return *best, true
}

// All lists the signals, oldest first.
func (a *Attention) All() []Signal {
	out := make([]Signal, 0, len(a.sig))
	for _, s := range a.sig {
		out = append(out, *s)
	}
	for i := 1; i < len(out); i++ {
		for j := i; j > 0 && (out[j].Since.Before(out[j-1].Since) || out[j].Since.Equal(out[j-1].Since) && out[j].Key < out[j-1].Key); j-- {
			out[j], out[j-1] = out[j-1], out[j]
		}
	}
	return out
}
