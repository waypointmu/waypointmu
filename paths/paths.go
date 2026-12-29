// SPDX-License-Identifier: GPL-3.0-or-later

// Package paths says where wpmu and the WaypointMU Client keep their files, so both agree
// (docs/design/06-preferences-security.md, "Where the files are").
//
//	                 macOS and Linux                   Windows
//	data folder      ~/.wpmu                           %APPDATA%\WaypointMU
//	tui startup      ~/.tfrc (or ~/tfrc), ~/.wpmurc    %USERPROFILE%\.tfrc (or tfrc), <data>\wpmurc.tf
//	gui startup      ~/.wpmurc, <data>/clientrc        <data>\wpmurc.tf, <data>\clientrc.tf
//
// $WPMU_HOME overrides the data folder (tests, portable installs). The data folder holds libs/,
// packages.json, cache/, the script folders, the world list (worlds.tf) and client.json.
// %wpmu_front (tui or gui) is set and tf-lib is loaded before any startup file; a missing shared
// startup file, and the GUI's clientrc, are created as commented starters (Starter).
package paths

import (
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Front ends.
const (
	TUI = "tui"
	GUI = "gui"
	WEB = "web"
)

// Env is what the locations depend on; System() is the running program's.
type Env struct {
	GOOS   string
	Home   string              // the user's home folder
	Getenv func(string) string // environment lookup (nil: none set)
	// Exe is the running program's path, symlinks resolved ("" when unknown): the places beside
	// it are searched first.
	Exe string
	// Stat answers whether a path exists (nil: os.Stat); tests give a fake disk.
	Stat func(string) (fs.FileInfo, error)
	// SystemDir replaces the administrator's configuration folder (tests); "" is /etc/wpmu.
	SystemDir string
}

// System is the running program's environment.
func System() Env {
	h, _ := os.UserHomeDir()
	exe, _ := os.Executable()
	if r, err := filepath.EvalSymlinks(exe); err == nil {
		exe = r
	}
	return Env{GOOS: runtime.GOOS, Home: h, Getenv: os.Getenv, Exe: exe}
}

func (e Env) env(k string) string {
	if e.Getenv == nil {
		return ""
	}
	return e.Getenv(k)
}

func (e Env) windows() bool { return e.GOOS == "windows" }

// join joins with the separator of e's system (filepath on this machine, "\" for Windows).
func (e Env) join(parts ...string) string {
	if !e.windows() {
		return filepath.Join(parts...)
	}
	var out []string
	for i, p := range parts {
		p = strings.ReplaceAll(p, "/", `\`)
		if i > 0 {
			p = strings.Trim(p, `\`)
		} else {
			p = strings.TrimRight(p, `\`)
		}
		if p != "" {
			out = append(out, p)
		}
	}
	return strings.Join(out, `\`)
}

// DataDirFor is the data folder: $WPMU_HOME, else %APPDATA%\WaypointMU on Windows (or
// <home>\AppData\Roaming\WaypointMU), else ~/.wpmu.
func DataDirFor(e Env) string {
	if d := e.env("WPMU_HOME"); d != "" {
		return d
	}
	if e.windows() {
		app := e.env("APPDATA")
		if app == "" {
			app = e.join(e.Home, "AppData", "Roaming")
		}
		return e.join(app, "WaypointMU")
	}
	return e.join(e.Home, ".wpmu")
}

// DataDir is the running program's data folder.
func DataDir() string { return DataDirFor(System()) }

// Layers say where a file lives: the machine's administrator (system), a distribution package
// (distro), the user's own account (user), or the directory the program was started in.
const (
	LayerSystem = "system"
	LayerDistro = "distro"
	LayerUser   = "user"
	LayerDir    = "directory"
)

// RC is one startup file slot. Paths are the names it may have, in order. Normally the first that
// exists is loaded; with All every one that exists is, in order. Starter, when not "", is the
// commented file to create at Paths[0] when none exists (Starter). System slots are the
// administrator's: the program checks them with SafeSystemFile before running them.
type RC struct {
	Paths   []string
	Starter string // "shared" or "client"
	All     bool
	Layer   string
	Name    string // what to call it in a listing: "common", "tui", "gui", "tfrc"
}

// System reports whether the slot is the administrator's.
func (r RC) System() bool { return r.Layer == LayerSystem }

func (e Env) rcExt() string {
	if e.windows() {
		return ".tf"
	}
	return ".rc"
}

// RCFilesFor lists a front end's startup files in the order they run. They overlay: each runs
// after the ones before it, so a later one changes what an earlier one set.
//
//	1  system, both front ends   /etc/wpmu/common.rc, /etc/wpmurc    %ProgramData%\WaypointMU\common.tf
//	2  system, this front end    /etc/wpmu/tui.rc or gui.rc          %ProgramData%\WaypointMU\tui.tf or gui.tf
//	3  TinyFugue's (tui only)    the first of ~/.tfrc, ~/tfrc, ./.tfrc, ./tfrc
//	4  user, both front ends     ~/.wpmurc, <data>/common.rc         <data>\wpmurc.tf, <data>\common.tf
//	5  user, this front end      <data>/tui.rc; gui: <data>/gui.rc, <data>/clientrc
//
// An administrator's /restrict in 1 or 2 stays in force: it can be raised later, never lowered.
func RCFilesFor(e Env, front string) []RC {
	data := DataDirFor(e)
	ext := e.rcExt()
	sys := e.SystemConfigDir()
	var out []RC
	common := []string{e.join(sys, "common"+ext)}
	if !e.windows() {
		common = append(common, "/etc/wpmurc")
	}
	out = append(out,
		RC{Paths: common, All: true, Layer: LayerSystem, Name: "common"},
		RC{Paths: []string{e.join(sys, front+ext)}, All: true, Layer: LayerSystem, Name: front})
	if front == TUI {
		var tfrc []string
		if h := e.tfHome(); h != "" {
			tfrc = append(tfrc, e.join(h, ".tfrc"), e.join(h, "tfrc"))
		}
		tfrc = append(tfrc, "./.tfrc", "./tfrc")
		out = append(out, RC{Paths: tfrc, Layer: LayerUser, Name: "tfrc"})
	}
	shared := []string{e.join(data, "common"+ext)}
	if e.windows() {
		shared = append([]string{e.join(data, "wpmurc.tf")}, shared...)
	} else if e.Home != "" {
		shared = append([]string{e.join(e.Home, ".wpmurc")}, shared...)
	}
	out = append(out, RC{Paths: shared, Starter: "shared", All: true, Layer: LayerUser, Name: "common"})
	if front == GUI || front == WEB {
		old := "clientrc"
		if e.windows() {
			old = "clientrc.tf"
		}
		name := front // gui or web
		out = append(out, RC{Paths: []string{e.join(data, name+ext), e.join(data, old)}, Starter: "client", All: true, Layer: LayerUser, Name: name})
	} else {
		out = append(out, RC{Paths: []string{e.join(data, "tui"+ext)}, All: true, Layer: LayerUser, Name: "tui"})
	}
	return out
}

// tfHome is where TinyFugue's own startup files are looked for: the home folder, which on
// Windows is %USERPROFILE%.
func (e Env) tfHome() string {
	if e.windows() {
		if p := e.env("USERPROFILE"); p != "" {
			return p
		}
	}
	return e.Home
}

// RCFiles lists the running program's startup files for a front end.
func RCFiles(front string) []RC { return RCFilesFor(System(), front) }

// Starter is the commented starter of a startup file ("shared" or "client"): examples only, every
// line a comment, so a new file changes nothing.
func Starter(kind string) string {
	if kind == "mobile" {
		return mobileStarter
	}
	if kind == "client" {
		return clientStarter
	}
	return sharedStarter
}

const mobileStarter = `;;; The startup file of WaypointMU on your phone or tablet, run when the app starts. It is its own file,
;;; apart from the computer's ~/.wpmurc, so syncing keeps the two settings separate.
;;; TinyFugue commands; ";" starts a comment.
;;;
;;; /set kecho=on
;;; /load ~/mytriggers.tf
`

const examples = `;;;
;;; %wpmu_front says which client runs the file: "gui" (the WaypointMU Client) or "tui" (wpmu).
;;; Stock TinyFugue leaves it unset and skips a guarded block.
;;;
;;; /if (wpmu_front =~ "gui") /set kecho=on%; /endif
;;; /if (wpmu_front =~ "tui") /set visual=on%; /endif
;;;
;;; A startup banner:
;;;
;;; /echo -aBCcyan +--------------------------------------+
;;; /echo -aBCcyan |  Welcome back. Type /help for help.  |
;;; /echo -aBCcyan +--------------------------------------+
;;;
;;; Load more of your own files:
;;;
;;; /load ~/mytriggers.tf
;;;
;;; A world (name, character, password, host, port); the clients also keep a world list of their
;;; own in the data folder (worlds.tf), shared by both:
;;;
;;; /addworld mygame alice secret game.example.org 4201
`

const sharedStarter = `;;; The WaypointMU startup file, read by both clients at start: wpmu (after TinyFugue's ~/.tfrc)
;;; and the WaypointMU Client (before its own clientrc). TinyFugue commands; ";" starts a comment.
` + examples

const clientStarter = `;;; The WaypointMU Client's own startup file, read after the shared WaypointMU startup file.
;;; The client never reads TinyFugue's ~/.tfrc (wpmu does); to use it here too: /load ~/.tfrc
` + examples
