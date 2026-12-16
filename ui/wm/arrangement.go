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
	doc, err := json.Marshal(LayoutFile{Version: LayoutsVersion, Profiles: map[string]map[string]*Profile{DefaultProfile: {front: p}}})
	if err != nil {
		return err
	}
	if _, err := ValidateLayouts(doc); err != nil {
		return fmt.Errorf("arrangement: %w", err)
	}
	if err := SaveProfile(path, world, DefaultProfile, front, p, nil, now); err != nil {
		return err
	}
	if m != nil {
		m.SetProfile(head, p.Clone())
	}
	return nil
}
