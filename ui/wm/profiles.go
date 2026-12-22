// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// profiles.go: the layouts file of one world, ~/.wpmu/panel-layouts/<world>.json (19 §6,
// Appendix B; owner decision 4). Each profile holds one placement list per front end ("tui",
// "gui"); a writer changes only its own front's lists, under the ledger's lock, by rename, so wpmu
// and the WaypointMU Client on one machine never overwrite each other. Nothing secret is stored.

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/ledger"
)

// LayoutsDir is the folder under the data directory.
const LayoutsDir = "panel-layouts"

// LayoutsVersion is the file's schema version.
const LayoutsVersion = 1

// DefaultProfile is every world's auto-saved profile.
const DefaultProfile = "default"

// StaleAfter: a key unseen this long is dropped on the next save (19 §5.5).
const StaleAfter = 90 * 24 * time.Hour

// LayoutFile is one world's file.
type LayoutFile struct {
	Version  int                            `json:"version"`
	World    string                         `json:"world"`
	Profiles map[string]map[string]*Profile `json:"profiles"` // name -> front -> placement list
}

// LayoutPath is the file of a world under a data directory. The world's name is made safe for a
// file name (remote worlds, world@host, keep their @).
func LayoutPath(dataDir, world string) string {
	return filepath.Join(dataDir, LayoutsDir, SafeName(world)+".json")
}

// RenameLayouts moves a world's layouts file to its new name (the world was renamed), recording
// the new name in it. A file the new name had already (left by a deleted world) is kept aside as
// <file>.replaced-<n>. A world without layouts is nothing to move.
func RenameLayouts(dataDir, world, newName string) error {
	from, to := LayoutPath(dataDir, world), LayoutPath(dataDir, newName)
	if _, err := os.Stat(from); err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	if from != to {
		if _, err := os.Stat(to); err == nil && !sameFile(from, to) {
			for n := 1; ; n++ {
				aside := fmt.Sprintf("%s.replaced-%d", to, n)
				if _, err := os.Stat(aside); os.IsNotExist(err) {
					if err := os.Rename(to, aside); err != nil {
						return err
					}
					break
				}
			}
		}
		if err := os.Rename(from, to); err != nil {
			return err
		}
	}
	return UpdateLayouts(to, newName, func(*LayoutFile) error { return nil })
}

// sameFile reports whether two paths name one file (a case-only rename on a case-insensitive disk).
func sameFile(a, b string) bool {
	x, e1 := os.Stat(a)
	y, e2 := os.Stat(b)
	return e1 == nil && e2 == nil && os.SameFile(x, y)
}

// SafeName keeps letters, digits, '-', '_', '.', '@'; everything else becomes '_'.
func SafeName(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '-', r == '_', r == '.' && b.Len() > 0, r == '@':
			b.WriteRune(r)
		default:
			b.WriteByte('_')
		}
	}
	if b.Len() == 0 {
		return "_"
	}
	return b.String()
}

// ReadLayouts reads a world's file; a missing file is empty, an unreadable one an error.
func ReadLayouts(path string) (*LayoutFile, error) {
	f := &LayoutFile{Version: LayoutsVersion, Profiles: map[string]map[string]*Profile{}}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return f, err
	}
	if err := json.Unmarshal(b, f); err != nil {
		return &LayoutFile{Version: LayoutsVersion, Profiles: map[string]map[string]*Profile{}}, fmt.Errorf("%s: %w", path, err)
	}
	if f.Profiles == nil {
		f.Profiles = map[string]map[string]*Profile{}
	}
	return f, nil
}

// LoadProfile returns one front's list of a named profile (empty when none).
func LoadProfile(path, name, front string) *Profile {
	f, _ := ReadLayouts(path)
	if p := f.Profiles[name][front]; p != nil {
		return p
	}
	return &Profile{}
}

// UpdateLayouts changes the file under the lock: fn gets the fresh contents.
func UpdateLayouts(path, world string, fn func(f *LayoutFile) error) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	unlock, err := ledger.LockFile(path)
	if err != nil {
		return err
	}
	defer unlock()
	f, rerr := ReadLayouts(path)
	if rerr != nil {
		_ = os.Rename(path, path+".bad") // kept for a person to look at
	}
	if err := fn(f); err != nil {
		return err
	}
	f.Version, f.World = LayoutsVersion, world
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", path, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, path); err != nil {
		os.Remove(tmp)
		return err
	}
	return nil
}

// SaveProfile writes one front's list of a named profile, leaving the other front's alone. Keys
// unseen for 90 days (by today's date and the prefs' LastSeen) are dropped; live keys are marked
// seen today.
func SaveProfile(path, world, name, front string, p *Profile, live []string, today time.Time) error {
	p = p.Clone()
	day := today.Format("2006-01-02")
	for _, k := range live {
		p.Prefs(k).LastSeen = day
	}
	for k, pp := range p.Panels {
		if pp.LastSeen == "" {
			continue
		}
		if t, err := time.Parse("2006-01-02", pp.LastSeen); err == nil && today.Sub(t) > StaleAfter {
			delete(p.Panels, k)
			p.Remove(k)
		}
	}
	return UpdateLayouts(path, world, func(f *LayoutFile) error {
		if f.Profiles[name] == nil {
			f.Profiles[name] = map[string]*Profile{}
		}
		f.Profiles[name][front] = p
		return nil
	})
}

// DeleteProfile removes a named profile (every front). The default cannot be deleted, only reset.
func DeleteProfile(path, world, name string) error {
	if name == DefaultProfile {
		return errors.New("the default profile cannot be deleted; /winnav layout reset empties it")
	}
	return UpdateLayouts(path, world, func(f *LayoutFile) error {
		if _, ok := f.Profiles[name]; !ok {
			return fmt.Errorf("no profile %q", name)
		}
		delete(f.Profiles, name)
		return nil
	})
}

// ProfileNames lists the profiles in a world's file, the default first.
func ProfileNames(path string) []string {
	f, _ := ReadLayouts(path)
	var out []string
	for n := range f.Profiles {
		if n != DefaultProfile {
			out = append(out, n)
		}
	}
	slices.Sort(out)
	return append([]string{DefaultProfile}, out...)
}

// HeadFront is the front key of a remote display's lists: one per display, keyed by its paired
// device id (docs/design/19 §9, 05 "Window management over the link").
func HeadFront(device string) string { return "head:" + SafeName(device) }

// ValidFront reports whether a front key is one a layouts file may hold: "tui", "gui" or a
// display's HeadFront.
func ValidFront(front string) bool {
	if front == "tui" || front == "gui" {
		return true
	}
	d, ok := strings.CutPrefix(front, "head:")
	return ok && d != "" && SafeName(d) == d && len(d) <= 128
}

// ValidateLayouts checks an imported document: the version, known edges, slots with tabs, sane
// fractions. Unknown keys are kept (they may belong to panels that appear later).
func ValidateLayouts(b []byte) (*LayoutFile, error) {
	var f LayoutFile
	dec := json.NewDecoder(strings.NewReader(string(b)))
	if err := dec.Decode(&f); err != nil {
		return nil, fmt.Errorf("not a layouts file: %w", err)
	}
	if f.Version != LayoutsVersion {
		return nil, fmt.Errorf("layouts file version %d, want %d", f.Version, LayoutsVersion)
	}
	if len(f.Profiles) == 0 {
		return nil, errors.New("layouts file has no profiles")
	}
	for name, fronts := range f.Profiles {
		if name == "" || strings.ContainsAny(name, "/\\") {
			return nil, fmt.Errorf("bad profile name %q", name)
		}
		for front, p := range fronts {
			if !ValidFront(front) {
				return nil, fmt.Errorf("profile %s: unknown front %q", name, front)
			}
			if p == nil {
				continue
			}
			if p.Corners != "" && p.Corners != "sides" && p.Corners != "ends" {
				return nil, fmt.Errorf("profile %s: corners %q", name, p.Corners)
			}
			if p.Input != "" && p.Input != InputFull && p.Input != InputBetween && p.Input != InputFloat {
				return nil, fmt.Errorf("profile %s: input %q", name, p.Input)
			}
			if b := p.InputBox; b != nil && (math.IsNaN(b.X+b.Y+b.W+b.H) || math.IsInf(b.X+b.Y+b.W+b.H, 0) || b.W <= 0 || b.H <= 0) {
				return nil, fmt.Errorf("profile %s: bad input box", name)
			}
			for e, el := range p.Edges {
				if !slices.Contains(Edges, e) {
					return nil, fmt.Errorf("profile %s: unknown edge %q", name, e)
				}
				if el == nil || el.Depth.Frac < 0 || el.Depth.Frac > 1 || el.Depth.Cells < 0 {
					return nil, fmt.Errorf("profile %s: edge %s: bad depth", name, e)
				}
				for _, s := range el.Slots {
					if len(s.Tabs) == 0 || s.Fr < 0 {
						return nil, fmt.Errorf("profile %s: edge %s: an empty slot", name, e)
					}
				}
			}
			for _, fl := range p.Floats {
				if fl.Key == "" || fl.Frac.W < 0 || fl.Frac.W > 1 || fl.Frac.H < 0 || fl.Frac.H > 1 {
					return nil, fmt.Errorf("profile %s: a float with a bad box", name)
				}
			}
		}
	}
	return &f, nil
}

// ImportLayouts merges a validated document into a world's file: its profiles replace those of
// the same name, front by front.
func ImportLayouts(path, world string, in *LayoutFile) error {
	return UpdateLayouts(path, world, func(f *LayoutFile) error {
		for name, fronts := range in.Profiles {
			if f.Profiles[name] == nil {
				f.Profiles[name] = map[string]*Profile{}
			}
			for front, p := range fronts {
				f.Profiles[name][front] = p
			}
		}
		return nil
	})
}

// ExportLayouts returns a world's file (or one profile of it) as JSON.
func ExportLayouts(path, profile string) ([]byte, error) {
	f, err := ReadLayouts(path)
	if err != nil {
		return nil, err
	}
	if profile != "" {
		p, ok := f.Profiles[profile]
		if !ok {
			return nil, fmt.Errorf("no profile %q", profile)
		}
		f.Profiles = map[string]map[string]*Profile{profile: p}
	}
	f.Version = LayoutsVersion
	return json.MarshalIndent(f, "", "  ")
}
