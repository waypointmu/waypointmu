// SPDX-License-Identifier: GPL-3.0-or-later

package wm

import "fmt"

// targetcaps.go: what each front end can do with wpmu.ui.target (docs/design 38). It replaces the
// one boolean of FrontCaps for screen items; wpmu.ui.targets() returns it.

// Availability is how a front end stands to a feature.
type Availability string

// Availability values. "yet" says the feature is meant for that front end and not coded; "no"
// says it never will be.
const (
	Available Availability = "available"
	NotYet    Availability = "not available yet"
	Never     Availability = "not available"
)

// Feature is one thing a front end may or may not do.
type Feature struct {
	Status Availability `json:"status"`
	Note   string       `json:"note,omitempty"`
}

// OK reports whether the feature works.
func (f Feature) OK() bool { return f.Status == Available }

// TargetCaps is what a front end supports for items on screen.
type TargetCaps struct {
	Front string `json:"front"`
	// Shell is per slot: input.above, input.below, status.left, status.right, header.right.
	Shell map[string]Feature `json:"shell"`
	// Window is items on windows, regions and the text area.
	Window Feature `json:"window"`
	// Modes: inline, edge, over.
	Modes map[string]Feature `json:"modes"`
	// Content: items, layout, canvas.
	Content map[string]Feature `json:"content"`
}

// AllSlots are every shell slot name, offered or not.
var AllSlots = []string{"input.above", "input.below", "status.left", "status.right", "header.right"}

// FrontKind sorts a front key into "gui", "tui" or "mobile".
func FrontKind(front string) string {
	switch {
	case front == "gui" || front == "":
		return "gui"
	case front == "tui" || front == "terminal" || front == "reader" || front == "headless":
		return "tui"
	}
	return "mobile"
}

// TargetsOf is what front supports.
func TargetsOf(front string) TargetCaps {
	c := TargetCaps{Front: front, Shell: map[string]Feature{}, Modes: map[string]Feature{}, Content: map[string]Feature{}}
	ok := Feature{Status: Available}
	switch FrontKind(front) {
	case "gui":
		for _, s := range AllSlots {
			c.Shell[s] = ok
		}
		c.Window = ok
		for _, m := range []string{"inline", "edge", "over"} {
			c.Modes[m] = ok
		}
		for _, m := range []string{"items", "layout", "canvas"} {
			c.Content[m] = ok
		}
	case "tui":
		c.Shell["input.above"] = Feature{NotYet, "planned as one line above the input line, used with Alt+1 to Alt+9 or the mouse"}
		for _, s := range AllSlots[1:] {
			c.Shell[s] = Feature{NotYet, "planned for the status line where the terminal has one"}
		}
		c.Window = Feature{NotYet, "planned as text rows in tiled windows"}
		c.Modes["inline"], c.Modes["edge"] = Feature{Status: NotYet}, Feature{Status: NotYet}
		c.Modes["over"] = Feature{Never, "the text is never covered in the terminal"}
		c.Content["items"], c.Content["layout"] = Feature{Status: NotYet}, Feature{Status: NotYet}
		c.Content["canvas"] = Feature{NotYet, "planned as a cell rendering; the alt text is what a reader gets"}
	default:
		c.Shell["input.above"] = Feature{NotYet, "planned as a row of quick-access buttons above the keyboard"}
		for _, s := range AllSlots[1:] {
			c.Shell[s] = Feature{Never, "the phone shell has no such place"}
		}
		c.Window = Feature{NotYet, ""}
		c.Modes["inline"], c.Modes["edge"] = Feature{Status: NotYet}, Feature{Status: NotYet}
		c.Modes["over"] = Feature{Never, "the screen is too small to cover"}
		c.Content["items"], c.Content["layout"], c.Content["canvas"] = Feature{Status: NotYet}, Feature{Status: NotYet}, Feature{Status: NotYet}
	}
	return c
}

type notAvailableErr struct {
	what string
	f    Feature
}

func (e notAvailableErr) Error() string {
	s := fmt.Sprintf("%s is %s on this front end", e.what, "not available")
	if e.f.Status == NotYet {
		s += " yet"
	}
	if e.f.Note != "" {
		s += " (" + e.f.Note + ")"
	}
	return s
}

// Is makes errors.Is(err, ErrNotAvailable) true.
func (e notAvailableErr) Is(t error) bool { return t == ErrNotAvailable }

// Need returns nil when f works, else the "not available" error for what.
func (f Feature) Need(what string) error {
	if f.OK() {
		return nil
	}
	if f.Status == "" {
		f.Status = Never
	}
	return notAvailableErr{what, f}
}
