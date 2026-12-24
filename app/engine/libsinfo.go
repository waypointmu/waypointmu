// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// libsinfo.go: Preferences > Scripting > Built-in libraries: what is installed (wpmu --libs: each
// library this client needs, its version and where it is loaded from), the registry check for
// newer releases, and installing them.

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/lang/tf"
	"github.com/waypointmu/waypointmu/pkg"
)

var _ tf.Extensioner = (*Engine)(nil) // /extensions (extensions.go)

// LibEntry is one library the client needs (frontend contract: LibEntry).
type LibEntry struct {
	ID        string `json:"id"`
	Range     string `json:"range"`   // the versions this client works with
	Version   string `json:"version"` // installed ("" unknown or not installed)
	Dir       string `json:"dir"`     // where it is loaded from
	Source    string `json:"source"`  // ~/.wpmu/libs, $TFLIBDIR, $WPMU_SCRIPTLIBS, development folder
	Signed    bool   `json:"signed"`  // a registry-signed release recorded in libs.lock
	Installed bool   `json:"installed"`
	Latest    string `json:"latest,omitempty"` // the registry's newest release in Range (after a check)
	Update    bool   `json:"update,omitempty"` // Latest is newer than Version
	// Decision and AutoUpdate are what the decisions file (~/.wpmu/state.json, shared with wpmu)
	// records, or a session /set of %wpstate_* (lang/tf/boot): installed|declined|ask, ask|on|off.
	Decision   string `json:"decision"`
	AutoUpdate string `json:"autoUpdate"`
}

// libEntries lists libNeeds as installed (no network).
func (e *Engine) libEntries() []LibEntry {
	lock, _ := newLibs(e.data, "").Lock()
	scl := pkg.Override(e.data, "WPMU_SCRIPTLIBS")
	var out []LibEntry
	for _, n := range libNeeds {
		le := LibEntry{ID: n.ID, Range: n.Range}
		var dir string
		var ok bool
		switch {
		case n.ID == "tf-lib" && e.libDir != "":
			dir, ok = e.libDir, true
		default:
			dir, ok = e.scriptLibAny(n.ID)
		}
		if ok {
			le.Installed, le.Dir = true, dir
			switch {
			case n.ID == "tf-lib" && os.Getenv("TFLIBDIR") != "" && sameDir(dir, os.Getenv("TFLIBDIR")):
				le.Source = "$TFLIBDIR"
			case e.extSwitches().Dev(n.ID) != "" && sameDir(dir, e.extSwitches().Dev(n.ID)):
				le.Source = "development folder"
			case scl != "" && strings.HasPrefix(dir, scl):
				le.Source = "DEVELOPER folder, unchecked ($WPMU_SCRIPTLIBS)"
			default:
				le.Source = "library folder"
			}
			if l, ok := lock.Libs[n.ID]; ok && sameDir(l.Dir, dir) {
				le.Version, le.Signed, le.Source = l.Version, true, "~/.wpmu/libs"
			} else if m, ok := readExtManifest(dir); ok {
				le.Version = m.Version
			}
		}
		le.Decision, le.AutoUpdate = e.libDecision(n.ID)
		out = append(out, le)
	}
	return out
}

// scriptLibAny is scriptLib for any library (tf-lib and mudlet-lua have no <id>.js).
func (e *Engine) scriptLibAny(id string) (string, bool) {
	if d, ok := e.devLib(id); ok {
		return d, true
	}
	return findLib(e.data, id)
}

// Libraries lists the libraries the client needs and what is installed of each (wpmu --libs).
func (e *Engine) Libraries() []LibEntry {
	var out []LibEntry
	_ = e.Do(func() { out = e.libEntries() })
	return out
}

// latestReleases asks the registry for the newest release of each need within its range. Not on
// the loop.
func (e *Engine) latestReleases(ctx context.Context) (map[string]pkg.Missing, error) {
	tmp, err := os.MkdirTemp("", "wpmu-libcheck-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(tmp)
	// a store with nothing installed resolves every need; the downloads cache stays the real one
	l := newLibs(e.data, e.o.Version)
	l.Home = tmp
	out := map[string]pkg.Missing{}
	for _, n := range libNeeds {
		m, err := l.Resolve(ctx, []pkg.Need{n})
		if err != nil {
			if errors.Is(err, pkg.ErrNotFound) {
				continue
			}
			return out, err
		}
		for _, x := range m {
			out[x.Need.ID] = x
		}
	}
	return out, nil
}

func newer(latest, have string) bool {
	lv, err := pkg.ParseVersion(latest)
	if err != nil {
		return false
	}
	hv, err := pkg.ParseVersion(have)
	if err != nil {
		return true
	}
	return lv.Compare(hv) > 0
}

// CheckLibraryUpdates is Libraries with the registry's newest release of each (this may take a
// few seconds). Not on the loop.
func (e *Engine) CheckLibraryUpdates() ([]LibEntry, error) {
	ents := e.Libraries()
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	rel, err := e.latestReleases(ctx)
	if err != nil {
		return ents, fmt.Errorf("cannot reach the library registry: %w", err)
	}
	for i := range ents {
		if m, ok := rel[ents[i].ID]; ok {
			ents[i].Latest = m.Release.Version
			// a library loaded from a development or override folder is not replaced
			ents[i].Update = ents[i].Signed && newer(m.Release.Version, ents[i].Version) && !e.IsManaged(ents[i].ID)
		}
	}
	return ents, nil
}

// UpdateLibraries installs the newer releases CheckLibraryUpdates finds (and any library not
// installed), then uses them: extensions are reloaded where they run; a new tf-lib is used at the
// next start. Not on the loop; one line per library.
func (e *Engine) UpdateLibraries() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	ents := e.Libraries()
	rel, err := e.latestReleases(ctx)
	if err != nil {
		return nil, fmt.Errorf("cannot reach the library registry: %w", err)
	}
	l := newLibs(e.data, e.o.Version)
	var done []string
	var reload []string
	for _, le := range ents {
		m, ok := rel[le.ID]
		if e.IsManaged(le.ID) {
			continue // part of the app: it changes when the app does
		}
		if !ok || (le.Installed && !(le.Signed && newer(m.Release.Version, le.Version))) {
			continue
		}
		f, err := l.Install(ctx, m)
		if err != nil {
			return done, fmt.Errorf("%s: %w", le.ID, err)
		}
		done = append(done, fmt.Sprintf("Installed %s %s in %s", f.ID, f.Version, f.Dir))
		if le.ID == "tf-lib" && le.Installed {
			done = append(done, "The new tf-lib is used at the next start")
		}
		reload = append(reload, le.ID)
	}
	if len(done) > 0 {
		_ = os.Remove(declinedFile(e.data))
	}
	_ = e.Do(func() {
		for _, d := range done {
			e.echo("% " + d + ".")
		}
		e.useNewLibraries()
		for _, id := range reload {
			_ = extHost{e}.ReloadExtension("", id) // an error for an id this client does not start: nothing to reload
		}
		e.emitOnce("", "extensions", map[string]any{})
	})
	return done, nil
}

// LibFolder is the folder libraries are downloaded to (~/.wpmu/libs).
func (e *Engine) LibFolder() string { return filepath.Join(e.data, "lib") }
