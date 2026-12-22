// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// arrangement.go: a world's current arrangement as scripts read and replace it
// (wpmu.ui.arrangement): the placement of one front's panels and widgets (edges, slots, tabs,
// floats, sizes, folds), which is the world's automatic profile. Client-neutral: a host passes the
// file's path, the world, the front and the head. Core keeps this one arrangement per world and
// front; what a package makes of several of them is the package's.

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

// ErrNotAvailable is what a script gets for a feature this front end does not have.
var ErrNotAvailable = errors.New("not available on this front end")

// FrontCaps is what a front end supports.
type FrontCaps struct {
	// InputBarModes: the input bar can be pinned, docked beside the text or floated (the desktop GUI
	// and the web client). Mobile and the terminal keep their own fixed input behaviour.
	InputBarModes bool `json:"inputBarModes"`
	// ActionBar: a row of script-filled buttons can sit above the input line (wpmu.ui.bar; the
	// desktop GUI and the web client).
	ActionBar bool `json:"actionBar"`
	// Slots are the places the front end lays out for scripts (wpmu.ui.slot, SlotsOf).
	Slots []string `json:"slots"`
}

// CapsOf is a front key's capabilities ("gui" is the desktop and web shells).
func CapsOf(front string) FrontCaps {
	return FrontCaps{InputBarModes: front == "gui", ActionBar: front == "gui", Slots: SlotsOf(front)}
}

// GUISlots are the named places the desktop and web shells lay out for scripts (wpmu.ui.slot).
var GUISlots = []string{"input.above", "input.below", "status.left", "status.right", "header.right"}

// SlotsOf is the slots a front end offers; none for the terminal and mobile.
func SlotsOf(front string) []string {
	if front == "gui" {
		return append([]string(nil), GUISlots...)
	}
	return []string{}
}

// MaxArrangement is the most bytes of an arrangement a script may set.
const MaxArrangement = 1 << 20

// ReadArrangement is the head's current arrangement as JSON. m may be nil (the world has no window
// manager yet): the kept one is read from the file.
func ReadArrangement(m *WM, path, head, front string) (json.RawMessage, error) {
	var p *Profile
	if m != nil {
		p = m.Profile(head)
	} else {
		p = LoadProfile(path, DefaultProfile, front)
	}
	if p == nil {
		p = &Profile{}
	}
	if !CapsOf(front).InputBarModes && (p.Input != "" || p.InputBox != nil) {
		p = p.Clone() // the field is not this front end's: scripts do not see it
		p.Input, p.InputBox = "", nil
	}
	return json.Marshal(p)
}

// SetArrangement replaces it: open windows move at once, and it is kept as the world's
// arrangement for windows opened later and the next session. "{}" is the empty arrangement.
func SetArrangement(m *WM, path, world, head, front string, data []byte, now time.Time) error {
	if len(data) > MaxArrangement {
		return fmt.Errorf("arrangement: larger than %d bytes", MaxArrangement)
	}
	var p *Profile
	if err := json.Unmarshal(data, &p); err != nil || p == nil {
		return errors.New("arrangement: an object as get returns it expected")
	}
	if !CapsOf(front).InputBarModes {
		if p.Input != "" || p.InputBox != nil {
			return fmt.Errorf("arrangement: the input bar modes are %w", ErrNotAvailable)
		}
		// the field is kept as it was saved (another front end's) even though this one cannot see it
		var was *Profile
		if m != nil {
			was = m.Profile(head)
		} else {
			was = LoadProfile(path, DefaultProfile, front)
		}
		if was != nil {
			p.Input = was.Input
			if was.InputBox != nil {
				b := *was.InputBox
				p.InputBox = &b
			}
		}
	}
	doc, err := json.Marshal(LayoutFile{Version: LayoutsVersion, Profiles: map[string]map[string]*Profile{DefaultProfile: {front: p}}})
	if err != nil {
		return err
	}
	if _, err := ValidateLayouts(doc); err != nil {
		return fmt.Errorf("arrangement: %w", err)
	}
	if p.InputBox != nil {
		b := p.InputBox.Clamp()
		p.InputBox = &b
	}
	if err := SaveProfile(path, world, DefaultProfile, front, p, nil, now); err != nil {
		return err
	}
	if m != nil {
		m.SetProfile(head, p.Clone())
	}
	return nil
}
