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
// libs.lock, cache/, cmcp/, the script folders, the world list (worlds.tf) and client.json.
// %wpmu_front (tui or gui) is set and tf-lib is loaded before any startup file; a missing shared
// startup file, and the GUI's clientrc, are created as commented starters (Starter).
package paths

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
)

// Front ends.
const (
	TUI = "tui"
	GUI = "gui"
)

// Env is what the locations depend on; System() is the running program's.
type Env struct {
	GOOS   string
	Home   string              // the user's home folder
	Getenv func(string) string // environment lookup (nil: none set)
}

// System is the running program's environment.
func System() Env {
	h, _ := os.UserHomeDir()
	return Env{GOOS: runtime.GOOS, Home: h, Getenv: os.Getenv}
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

// RC is one startup file: the first of Paths that exists is loaded. Starter, when not "", is the
// commented file to create at Paths[0] when none exists (Starter).
type RC struct {
	Paths   []string
	Starter string // "shared" or "client"
}

// RCFilesFor lists a front end's startup files in the order they load.
func RCFilesFor(e Env, front string) []RC {
	data := DataDirFor(e)
	var tfrc RC
	var shared RC
	if e.windows() {
		prof := e.env("USERPROFILE")
		if prof == "" {
			prof = e.Home
		}
		tfrc = RC{Paths: []string{e.join(prof, ".tfrc"), e.join(prof, "tfrc")}}
		shared = RC{Paths: []string{e.join(data, "wpmurc.tf")}, Starter: "shared"}
	} else {
		tfrc = RC{Paths: []string{e.join(e.Home, ".tfrc"), e.join(e.Home, "tfrc")}}
		shared = RC{Paths: []string{e.join(e.Home, ".wpmurc")}, Starter: "shared"}
	}
	if front == GUI {
		name := "clientrc"
		if e.windows() {
			name = "clientrc.tf"
		}
		return []RC{shared, {Paths: []string{e.join(data, name)}, Starter: "client"}}
	}
	return []RC{tfrc, shared}
}

// RCFiles lists the running program's startup files for a front end.
func RCFiles(front string) []RC { return RCFilesFor(System(), front) }

// Starter is the commented starter of a startup file ("shared" or "client"): examples only, every
// line a comment, so a new file changes nothing.
func Starter(kind string) string {
	if kind == "client" {
		return clientStarter
	}
	return sharedStarter
}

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
