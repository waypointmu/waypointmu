// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// layoutnames.go: the named window layouts a script keeps (wpmu.ui.layout, 19 §7.4): whole
// placements of one front's panels saved as profiles in the world's panel-layouts file, next to
// the auto-saved default. Client-neutral: a host passes the file's path, the world, the front and
// the head.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"
)

// Limits of the named layouts of one world.
const (
	MaxLayoutName   = 64      // characters of a layout's name
	MaxLayoutImport = 1 << 20 // bytes of an imported document
	MaxLayouts      = 64      // named layouts (profiles besides the default) in one world's file
)

// CheckLayoutName reports whether name may be a script's layout: 1 to 64 printable characters
// without a path separator, not the reserved default.
func CheckLayoutName(name string) error {
	n := strings.TrimSpace(name)
	switch {
	case n == "" || n != name:
		return errors.New("layout: a name without leading or trailing spaces expected")
	case len([]rune(name)) > MaxLayoutName:
		return fmt.Errorf("layout: a name of up to %d characters expected", MaxLayoutName)
	case name == DefaultProfile:
		return fmt.Errorf("layout: %q is the automatic layout, not a name for a saved one", DefaultProfile)
	case strings.ContainsAny(name, "/\\") || strings.ContainsFunc(name, func(r rune) bool { return unicode.IsControl(r) || r == '�' }):
		return errors.New("layout: no slashes or control characters in a name")
	case strings.Contains(name, ".."):
		return errors.New("layout: no \"..\" in a name")
	}
	return nil
}

// LayoutNames lists a world's named layouts (not the default), sorted.
func LayoutNames(path string) []string { return ProfileNames(path)[1:] }

// SaveNamedLayout stores the head's current placement as the named layout (front's list only).
// m may be nil for a world without a window manager: the layout is then a copy of the default.
func SaveNamedLayout(m *WM, path, world, name, head, front string, now time.Time) error {
	if err := CheckLayoutName(name); err != nil {
		return err
	}
	var p *Profile
	if m != nil {
		p = m.Profile(head)
	} else {
		p = LoadProfile(path, DefaultProfile, front)
	}
	if !slices.Contains(LayoutNames(path), name) && len(LayoutNames(path)) >= MaxLayouts {
		return fmt.Errorf("layout: a world keeps up to %d saved layouts", MaxLayouts)
	}
	return SaveProfile(path, world, name, front, p, nil, now)
}

// LoadNamedLayout makes the named layout the head's placement: open windows move at once (m's
// profile is replaced and the manager announces it), and the same placement becomes the world's
// automatic one, so windows opened later and the next session find it. m may be nil (the world has
// no window manager yet): only the file changes.
func LoadNamedLayout(m *WM, path, world, name, head, front string, now time.Time) error {
	if name != DefaultProfile {
		if err := CheckLayoutName(name); err != nil {
			return err
		}
	}
	f, err := ReadLayouts(path)
	if err != nil {
		return err
	}
	fronts, ok := f.Profiles[name]
	if !ok || fronts[front] == nil {
		return fmt.Errorf("layout: no saved layout %q", name)
	}
	p := fronts[front].Clone()
	if name != DefaultProfile {
		if err := SaveProfile(path, world, DefaultProfile, front, p, nil, now); err != nil {
			return err
		}
	}
	if m != nil {
		m.SetProfile(head, p)
	}
	return nil
}

// ImportLayoutData validates a document a script handed over (an export of ExportLayouts, one
// profile or more) and merges it into the world's file. It refuses more than MaxLayoutImport bytes,
// a document that is not a layouts file, the reserved default name, a name that is no layout name,
// and a world that would hold more than MaxLayouts layouts. It returns the names imported.
func ImportLayoutData(path, world string, data []byte) ([]string, error) {
	if len(data) > MaxLayoutImport {
		return nil, fmt.Errorf("layout: import is larger than %d bytes", MaxLayoutImport)
	}
	if !json.Valid(data) {
		return nil, errors.New("layout: import is not JSON")
	}
	in, err := ValidateLayouts(data)
	if err != nil {
		return nil, err
	}
	var names []string
	for name := range in.Profiles {
		if err := CheckLayoutName(name); err != nil {
			return nil, err
		}
		names = append(names, name)
	}
	have := LayoutNames(path)
	extra := 0
	for _, n := range names {
		if !slices.Contains(have, n) {
			extra++
		}
	}
	if len(have)+extra > MaxLayouts {
		return nil, fmt.Errorf("layout: a world keeps up to %d saved layouts", MaxLayouts)
	}
	if err := ImportLayouts(path, world, in); err != nil {
		return nil, err
	}
	slices.Sort(names)
	return names, nil
}
