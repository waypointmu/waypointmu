// SPDX-License-Identifier: GPL-3.0-or-later

package paths

import (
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

// PkgHome is a layer's folder holding pkgs/, lib/ and libs.lock: the user's data folder, then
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
// next to the program, then each system share's libs/, then $WPMU_SHIPPED.
func (e Env) ShippedDirs() []string {
	var out []string
	if d := e.env("WPMU_SHIPPED"); d != "" {
		out = append(out, d)
	}
	if e.Exe != "" {
		bin := filepath.Dir(e.Exe)
		out = append(out, e.join(bin, "libs"), e.join(bin, "..", "Resources", "libs"), e.join(bin, "..", "share", "waypointmu", "libs"))
	}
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
