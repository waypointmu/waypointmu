// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"os"
	"path/filepath"
	"sort"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/paths"
)

// Packages that come with a program. Each installer puts the signed .mudcpk releases of the base
// set (the libraries, the help, the object editor) in a libs folder beside the program, and the
// program installs from there the ones the user's data folder lacks, with no network and no
// question (Libs.InstallShipped, mpkg.Manager.InstallShipped). Whatever the user downloaded or
// updated is never replaced, so the data folder (~/.wpmu, %APPDATA%) overrides the program's folder.
//
// Where the folder is, relative to the program:
//
//	libs/                          Windows (the install folder), a build run in place, a plain unpacked archive
//	../Resources/libs              macOS, inside WaypointMU.app
//	../share/waypointmu/libs       Linux and the BSDs: /usr/share/waypointmu/libs for a .deb or .rpm, ~/.local/share/waypointmu/libs for a user install
//
// $WPMU_SHIPPED names one more folder first (development and tests).

// ShippedDirs are the folders to look in for the packages that came with the program (the
// list is waypointmu/paths': beside the program, the administrator's and the distribution's
// libs/ folders, $WPMU_SHIPPED).
func ShippedDirs() []string { return paths.System().ShippedDirs() }

// ShippedPackage is one signed release that came with the program.
type ShippedPackage struct {
	ID, Version, Name string
	Data              []byte
}

// ReadShipped reads the packages in ShippedDirs: the newest release of each id, by id. A file that
// is not a package is skipped; the install checks the signature.
func ReadShipped() []ShippedPackage { return ReadShippedFrom(ShippedDirs()) }

// ReadShippedFrom is ReadShipped for the given folders.
func ReadShippedFrom(dirs []string) []ShippedPackage {
	best := map[string]ShippedPackage{}
	for _, dir := range dirs {
		if dir == "" {
			continue
		}
		files, _ := filepath.Glob(filepath.Join(dir, "*.mudcpk"))
		for _, f := range files {
			b, err := os.ReadFile(f)
			if err != nil {
				continue
			}
			p, err := gmcpkg.Open(b)
			if err != nil {
				continue
			}
			id, v := p.Manifest.ID, p.Manifest.Version
			if old, ok := best[id]; ok && gmcpkg.InRange(old.Version, ">="+v) {
				continue
			}
			best[id] = ShippedPackage{ID: id, Version: v, Name: filepath.Base(f), Data: b}
		}
	}
	out := make([]ShippedPackage, 0, len(best))
	for _, p := range best {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// ShippedIDs are the ids of the packages that came with the program.
func ShippedIDs() []string {
	var ids []string
	for _, p := range ReadShipped() {
		ids = append(ids, p.ID)
	}
	return ids
}
