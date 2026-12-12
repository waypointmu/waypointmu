// SPDX-License-Identifier: GPL-3.0-or-later

package paths

import (
	"encoding/json"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// The layered places files are looked for. One machine can have three owners of files: the
// administrator (/usr/local, /etc), a distribution's package manager (/usr), and each user
// (~/.wpmu). Four kinds of thing are looked up, each with its own rule:
//
//	configuration   overlay    every layer runs, in order, later wins       RCFilesFor
//	packages        newest     signed packages; the newest version wins     PkgPlaces
//	overrides       first      loose files shadow a package file by name    LibSearch
//	program folder  first      the program's own scripts, version-matched   ProgramLibs
//
// Configuration is in /etc, never libraries: libraries follow the POSIX layout
// (/usr/local/share for the administrator, /usr/share for a distribution).

// Place is a directory in a layer.
type Place struct {
	Layer string
	Dir   string
}

func (e Env) stat(p string) (fs.FileInfo, error) {
	if e.Stat != nil {
		return e.Stat(p)
	}
	return os.Stat(p)
}

// Exists reports whether p is a file or folder.
func (e Env) Exists(p string) bool {
	_, err := e.stat(p)
	return err == nil
}

// IsDir reports whether p is a folder.
func (e Env) IsDir(p string) bool {
	st, err := e.stat(p)
	return err == nil && st.IsDir()
}

func (e Env) programData() string {
	if d := e.env("ProgramData"); d != "" {
		return d
	}
	return `C:\ProgramData`
}

func (e Env) programFiles() string {
	if d := e.env("ProgramFiles"); d != "" {
		return d
	}
	return `C:\Program Files`
}

// SystemConfigDir is the administrator's configuration folder: /etc/wpmu, or
// %ProgramData%\WaypointMU.
func (e Env) SystemConfigDir() string {
	if e.SystemDir != "" {
		return e.SystemDir
	}
	if e.windows() {
		return e.join(e.programData(), "WaypointMU")
	}
	return "/etc/wpmu"
}

// SystemShares are the administrator's and the distribution's share folders, administrator
// first: a package install (pkgs/), a loose override (lib/) and the shipped libraries (libs/)
// are under each.
func (e Env) SystemShares() []Place {
	if e.windows() {
		return []Place{{LayerSystem, e.join(e.programData(), "WaypointMU")}}
	}
	return []Place{
		{LayerSystem, "/usr/local/share/waypointmu"},
		{LayerDistro, "/usr/share/waypointmu"},
	}
}

// PkgHome is a layer's folder holding pkgs/, lib/ and packages.json: the user's data folder, then
// each system share. Highest priority first, which also breaks a tie between equal versions.
func (e Env) PkgHomes() []Place {
	return append([]Place{{LayerUser, DataDirFor(e)}}, e.SystemShares()...)
}

// PkgsDir is the folder of installed packages under a home: <home>/pkgs/<id>/<version>/.
func PkgsDir(home string) string { return filepath.Join(home, "pkgs") }

// LibSearch is the folders a file of library id is looked for in, first match wins: the user's
// own override, the package that was chosen (pkgDir, of the layer pkgLayer), then the
// administrator's override. The administrator's override only applies over an administrator's
// or distribution's package: a patch written for one version is not applied to a newer package
// the user installed.
func (e Env) LibSearch(id, pkgDir, pkgLayer string) []string {
	var out []string
	if e.Home != "" || e.env("WPMU_HOME") != "" {
		out = append(out, e.join(DataDirFor(e), "lib", id))
	}
	if pkgDir != "" {
		out = append(out, pkgDir)
	}
	if pkgLayer == LayerSystem || pkgLayer == LayerDistro {
		if sh := e.SystemShares(); len(sh) > 0 {
			out = append(out, e.join(sh[0].Dir, "lib", id))
		}
	}
	return out
}

// Candidate is a place the program's own scripts (the wpmu/ folder) may be.
type Candidate struct {
	Place
	Why string
}

// ProgramLibs are the places the program's own scripts are looked for, first match wins:
// beside the program, then the user's, then the system's. wherever the program was put, the
// folder beside it is found.
func (e Env) ProgramLibs() []Candidate {
	var out []Candidate
	add := func(layer, dir, why string) {
		if dir != "" {
			out = append(out, Candidate{Place{layer, dir}, why})
		}
	}
	if d := e.env("WPMU_LIBDIR"); d != "" {
		add(LayerUser, d, "$WPMU_LIBDIR")
	}
	if e.Exe != "" {
		bin := filepath.Dir(e.Exe)
		add(LayerDir, e.join(bin, "..", "lib", "wpmu"), "beside the program")
		add(LayerDir, e.join(bin, "..", "lib", "gtf"), "beside the program (before the rename)")
		add(LayerDir, e.join(bin, "..", "share", "waypointmu", "libs", "wpmu-lib"), "beside the program (share)")
		if e.windows() {
			add(LayerDir, e.join(bin, "lib", "wpmu"), "beside the program")
		}
	}
	if e.Home != "" {
		data := DataDirFor(e)
		add(LayerUser, e.join(data, "lib", "wpmu"), "your data folder")
		if !e.windows() {
			add(LayerUser, e.join(e.Home, ".local", "lib", "wpmu"), "your ~/.local")
			add(LayerUser, e.join(e.Home, "lib", "wpmu"), "your ~/lib")
			add(LayerUser, e.join(e.Home, "lib", "gtf"), "your ~/lib (before the rename)")
		}
	}
	if e.windows() {
		add(LayerSystem, e.join(e.programFiles(), "WaypointMU", "lib", "wpmu"), "the install folder")
		add(LayerSystem, e.join(e.programData(), "WaypointMU", "lib", "wpmu"), "the system folder")
	} else {
		for _, d := range []string{"/usr/local/lib/wpmu", "/usr/local/lib/gtf"} {
			add(LayerSystem, d, "the system's /usr/local")
		}
		for _, d := range []string{"/usr/lib/wpmu", "/usr/lib/gtf"} {
			add(LayerDistro, d, "the distribution's /usr")
		}
	}
	var uniq []Candidate
	seen := map[string]bool{}
	for _, c := range out {
		if !seen[c.Dir] {
			seen[c.Dir] = true
			uniq = append(uniq, c)
		}
	}
	return uniq
}

// ShippedDirs are the folders of signed packages that came with a program, to seed pkgs/ from:
// $WPMU_SHIPPED, next to the program, the user's <data>/libs, then each system share's libs/.
func (e Env) ShippedDirs() []string {
	var out []string
	if d := e.env("WPMU_SHIPPED"); d != "" {
		out = append(out, d)
	}
	if e.Exe != "" {
		bin := filepath.Dir(e.Exe)
		out = append(out, e.join(bin, "libs"), e.join(bin, "..", "Resources", "libs"), e.join(bin, "..", "share", "waypointmu", "libs"))
	}
	// the user's own: an installer for one user puts the signed files here
	out = append(out, e.join(DataDirFor(e), "libs"))
	for _, s := range e.SystemShares() {
		out = append(out, e.join(s.Dir, "libs"))
	}
	if e.windows() {
		out = append(out, e.join(e.programFiles(), "WaypointMU", "libs"))
	}
	return dedupe(out)
}

func dedupe(in []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

// Rel joins a relative slash path to a folder with this system's separator.
func (e Env) Rel(dir, rel string) string {
	return e.join(append([]string{dir}, strings.Split(path.Clean(rel), "/")...)...)
}

func parentOf(p string) string { return filepath.Dir(p) }

// Check is what was found at one Candidate.
type Check struct {
	Candidate
	Exists  bool
	Valid   bool   // it holds the program's scripts, and they are this program's version
	Version string // the version the folder says it is ("" when it does not say)
	Why     string // why it was not taken, or a remark
}

// markers are files that say a folder holds the program's own scripts: wpmu's, or (releases from
// before the signed library downloads) the TinyFugue library's.
var markers = []string{"wpmu/startup.tf", "tf/stdlib.tf"}

// FolderVersion is the version a program-scripts folder says it is: a VERSION file in it, else
// "version" of an install.json in it. "" when it says nothing.
func FolderVersion(dir string) string {
	if b, err := os.ReadFile(filepath.Join(dir, "VERSION")); err == nil {
		if v := strings.TrimSpace(string(b)); v != "" {
			return v
		}
	}
	if b, err := os.ReadFile(filepath.Join(dir, "install.json")); err == nil {
		var r struct {
			Version string `json:"version"`
		}
		if json.Unmarshal(b, &r) == nil {
			return r.Version
		}
	}
	return ""
}

// ProgramLib finds the program's own scripts for a program of the given version: the first
// candidate that has them and is the right version. A folder that says nothing about its version
// is accepted (an install made by another tool), and is marked so in Check.Why; a folder that
// names another version is not, since scripts that do not match the program are the one thing
// that must not be mixed. All of the places are returned with what was found, for a listing.
func (e Env) ProgramLib(version string) (*Check, []Check) {
	var all []Check
	var won *Check
	for _, c := range e.ProgramLibs() {
		ck := Check{Candidate: c}
		if !e.IsDir(c.Dir) {
			ck.Why = "no such folder"
			all = append(all, ck)
			continue
		}
		ck.Exists = true
		has := false
		for _, m := range markers {
			if e.Exists(e.Rel(c.Dir, m)) {
				has = true
				break
			}
		}
		if !has {
			ck.Why = "not the program's scripts (no wpmu/startup.tf)"
			all = append(all, ck)
			continue
		}
		ck.Version = FolderVersion(c.Dir)
		switch {
		case ck.Version != "" && version != "" && ck.Version != version:
			ck.Why = "is version " + ck.Version + ", the program is " + version
		case ck.Version == "":
			ck.Valid, ck.Why = true, "does not say its version"
		default:
			ck.Valid = true
		}
		all = append(all, ck)
		if ck.Valid && won == nil {
			won = &all[len(all)-1]
		}
	}
	return won, all
}
