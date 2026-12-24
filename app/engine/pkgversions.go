// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// pkgversions.go: the window's Update, Reload, Pin/Unpin and Rollback controls. Each runs what
// /package runs (waypointmu pkg/mpkg: Manager.Update, Reload, Pin, Rollback). The reasons a
// control is off are read here from the same record and library fields those operations decide
// by (mpkg manager.go updateOne and Reload, ops.go Rollback, packagecmd.go runningVersion), so
// keep them in step when the engine version changes.

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// PkgVersion is what one world runs of a package and which version controls apply there
// (frontend contract: PkgVersion). A "...No" field is why that control is off ("" it is on).
type PkgVersion struct {
	Running string `json:"running"`
	// Pinned is the library's pin ("" none): it holds for every world.
	Pinned     string `json:"pinned,omitempty"`
	Linked     bool   `json:"linked,omitempty"`
	Enabled    bool   `json:"enabled"`
	UpdateNo   string `json:"updateNo,omitempty"`
	ReloadNo   string `json:"reloadNo,omitempty"`
	PinNo      string `json:"pinNo,omitempty"`
	RollbackNo string `json:"rollbackNo,omitempty"`
	// RollbackTo is the version Roll back switches the world to.
	RollbackTo string `json:"rollbackTo,omitempty"`
	// ResetsData: a rollback starts the world's data for it afresh (a Mudlet package).
	ResetsData bool `json:"resetsData,omitempty"`
	// EveryWorld: a .mudcpk has one version, so a rollback changes every world that has it.
	EveryWorld bool `json:"everyWorld,omitempty"`
}

func versionName(version, key string) string { return nzs(version, key) }

func pkgVersion(entry mpkg.LibEntry, r mpkg.Record) *PkgVersion {
	v := &PkgVersion{Running: versionName(r.Version, r.LibKey), Pinned: entry.Pinned, Linked: r.Linked, Enabled: r.Enabled}

	switch {
	case r.Linked:
		v.UpdateNo = "A linked folder has nothing to download. Reload picks up your edits."
	case entry.Pinned != "":
		v.UpdateNo = "Pinned to " + entry.Pinned + ". Unpin it to update."
	case !hasUpdateSource(r):
		v.UpdateNo = "Nothing to update from. Install the version you want again."
	}

	switch {
	case !r.Enabled:
		v.ReloadNo = "Not active in this world. Activate it first."
	case entry.Suspended:
		v.ReloadNo = "Suspended everywhere. Resume it first."
	}

	switch {
	case r.Linked:
		v.PinNo = "A linked folder always runs the folder's files."
	case v.Running == "":
		v.PinNo = "It has no version to pin."
	}

	// the version installed before the one the world runs, as Manager.Rollback picks it
	vs := slices.Clone(entry.Versions)
	slices.SortStableFunc(vs, func(a, b *mpkg.LibVersion) int { return a.Installed.Compare(b.Installed) })
	var prev *mpkg.LibVersion
	for _, x := range vs {
		if x.Key == r.LibKey {
			break
		}
		if !x.Linked {
			prev = x
		}
	}
	if prev == nil {
		v.RollbackNo = "No earlier version is in the library (a version goes when nothing uses it)."
	} else {
		v.RollbackTo = versionName(prev.Version, prev.Key)
		v.ResetsData = entry.Kind == mpkg.KindMudlet
		v.EveryWorld = entry.Kind == mpkg.KindStd
	}
	return v
}

// hasUpdateSource reports whether /package update has somewhere to look for this record.
func hasUpdateSource(r mpkg.Record) bool {
	switch {
	case r.Kind == mpkg.KindStd, r.Kind == mpkg.KindWPK, r.Origin == mpkg.OriginRepo:
		return true
	case r.Origin == mpkg.OriginFile:
		st, err := os.Stat(r.Source)
		return err == nil && !st.IsDir()
	case r.Origin == mpkg.OriginURL, r.Origin == mpkg.OriginGame, r.Origin == mpkg.OriginScript:
		l := strings.ToLower(r.Source)
		return strings.HasPrefix(l, "https://") || strings.HasPrefix(l, "http://")
	}
	return false
}

// pinPackage is /package pin: arg is a version, "off" to unpin, or "" for the version world runs
// (else the library's newest). On the loop.
func pinPackage(m *mpkg.Manager, world, id, arg string) (string, error) {
	v := strings.TrimSpace(arg)
	switch {
	case strings.EqualFold(v, "off"):
		v = ""
	case v == "":
		if r, ok := m.Get(world, id); world != "" && ok && !r.Linked {
			v = versionName(r.Version, r.LibKey)
		} else if e, ok := m.Entry(id); ok {
			if n := e.Newest(); n != nil && !n.Linked {
				v = versionName(n.Version, n.Key)
			}
		}
		if v == "" {
			return "", fmt.Errorf("pin %s to which version? (/package info %s lists them)", id, id)
		}
	}
	return m.Pin(id, v)
}

// PkgUpdate is one package's outcome of "Update all" (frontend contract: PackageUpdate).
type PkgUpdate struct {
	ID      string `json:"id"`
	Message string `json:"message,omitempty"`
	Error   string `json:"error,omitempty"`
}

// UpdateWorldPackages is /package update with no package named: every package of the world, one
// after another, each asking what its update asks. It returns when the last one ended.
func (e *Engine) UpdateWorldPackages(world string) ([]PkgUpdate, error) {
	if strings.TrimSpace(world) == "" {
		return nil, errors.New("update: which world?")
	}
	ch := make(chan []PkgUpdate, 1)
	_ = e.Do(func() {
		m := e.pkgManager()
		// the app's own packages are not updated here (Manager.Update leaves them out)
		recs := slices.DeleteFunc(m.List(world), func(r mpkg.Record) bool { return m.IsManaged(r.Name) })
		out := []PkgUpdate{}
		if len(recs) == 0 {
			ch <- out
			return
		}
		// Manager.Update calls done once for each package, in the list's order
		m.Update(world, "", func(msg string, err error) {
			if len(out) >= len(recs) {
				return
			}
			u := PkgUpdate{ID: recs[len(out)].Name, Message: msg}
			if err != nil {
				u.Error = err.Error()
			}
			if out = append(out, u); len(out) == len(recs) {
				ch <- out
			}
		})
	})
	defer e.emitEvent(world, "packages:"+world, "packages", map[string]any{"world": world})
	select {
	case out := <-ch:
		return out, nil
	case <-e.done:
		return nil, errors.New("the client is closing")
	case <-time.After(pkgWaitMax):
		return nil, errors.New("the updates did not finish")
	}
}
