// SPDX-License-Identifier: GPL-3.0-or-later

package trigger

// Multi-condition (AND, multi-line) triggers, language-neutral: a definition with several
// conditions fires when all of them have matched, in order, each on the same line as the one before
// or within Delta lines after it. This is Mudlet's rule (TTrigger::match with mIsMultiline,
// TMatchState): every condition is tried on every line until one fails that no partial match is
// waiting for; condition 0 matching starts a new partial match; condition i matching advances every
// partial match waiting for i; a partial match that has seen more than Delta lines since it
// started without completing is dropped. A completed match hands the captures of each condition
// (Mudlet's multimatches).
//
// lang/js and native Lua run their AND triggers through it; the Mudlet layer runs
// tempComplexRegexTrigger and package AND triggers through it.

// Captures are one condition's captures: the whole match first, then the groups; named groups by
// name in pattern order.
type Captures struct {
	Groups []string
	Named  [][2]string // name, value
}

// MaxAndPartials bounds the partial matches one AND trigger keeps; the oldest are dropped past it
// (a game cannot make a trigger hold unbounded state).
const MaxAndPartials = 256

// And is the state of one AND trigger. Loop-owned, like the Registry.
type And struct {
	// Conditions is the number of conditions (patterns).
	Conditions int
	// Delta is how many lines after the line a partial match started on the rest may match.
	Delta int
	// Spacer reports whether condition i is a line spacer and how many lines it skips (Mudlet's
	// "line spacer" pattern). nil: none is.
	Spacer func(i int) (lines int, ok bool)

	partials []*andPartial
}

type andPartial struct {
	next   int // the condition this partial match waits for
	lines  int // lines seen since it started (1 on its own line)
	spacer int // lines a spacer has skipped
	caps   []Captures
}

// Pending is the number of partial matches the trigger holds.
func (a *And) Pending() int { return len(a.partials) }

// Reset drops every partial match.
func (a *And) Reset() { a.partials = nil }

// Line runs one line. test(i) tries condition i on the line (it is called in condition order,
// stopping after a condition fails that no partial match was waiting for at the start of the
// line); it returns the condition's captures and whether it matched. Line returns the matches the
// line completed, oldest first, each with one Captures per condition.
func (a *And) Line(test func(i int) (Captures, bool)) [][]Captures {
	if a.Conditions <= 0 {
		return nil
	}
	highest := 0
	for _, p := range a.partials {
		p.lines++
		if p.next > highest {
			highest = p.next
		}
	}
	for i := 0; i < a.Conditions; i++ {
		ok := false
		if n, spacer := a.spacer(i); spacer {
			for _, p := range a.partials {
				if p.next == i {
					if p.spacer >= n {
						p.spacer = 0
						p.next++
						p.caps = append(p.caps, Captures{})
					} else {
						p.spacer++
					}
				}
			}
			ok = true
		} else {
			var caps Captures
			caps, ok = test(i)
			if ok {
				if i == 0 {
					a.partials = append(a.partials, &andPartial{next: 1, lines: 1, caps: []Captures{caps}})
					if len(a.partials) > MaxAndPartials {
						a.partials = a.partials[len(a.partials)-MaxAndPartials:]
					}
				} else {
					for _, p := range a.partials {
						if p.next == i {
							p.next++
							p.caps = append(p.caps, caps)
						}
					}
				}
			}
		}
		if !ok && i >= highest {
			break
		}
	}
	var done [][]Captures
	keep := a.partials[:0]
	for _, p := range a.partials {
		switch {
		case p.next >= a.Conditions:
			done = append(done, p.caps)
		case p.lines <= a.Delta:
			keep = append(keep, p)
		}
	}
	for i := len(keep); i < len(a.partials); i++ {
		a.partials[i] = nil
	}
	a.partials = keep
	return done
}

func (a *And) spacer(i int) (int, bool) {
	if a.Spacer == nil {
		return 0, false
	}
	return a.Spacer(i)
}

// FireLength is the "fire length" rule (Mudlet's mStayOpen): after a definition fires it stays
// open for Lines more lines, and fires on each of them that its conditions did not match.
type FireLength struct {
	Lines int // the length set on the definition
	open  int // lines it is still open for
}

// Matched records that the definition's conditions matched this line (it opens for Lines more).
func (f *FireLength) Matched() { f.open = f.Lines }

// Open reports whether the definition is still open, and Next uses up one line of it: call Next
// on a line the conditions did not match; true means the definition fires on it.
func (f *FireLength) Next() bool {
	if f.open <= 0 {
		return false
	}
	f.open--
	return true
}

// Open reports how many lines the definition is still open for.
func (f *FireLength) Open() int { return f.open }

// SetOpen sets the lines it stays open for (Mudlet's setTriggerStayOpen).
func (f *FireLength) SetOpen(n int) { f.open = max(n, 0) }
