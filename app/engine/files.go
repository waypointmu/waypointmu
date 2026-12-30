// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"

	"github.com/waypointmu/waypointmu/tfe"
)

// Every file a script, or a name a script sets, can make the engine open goes through here, so
// that Options.Files (phones) confines it. Without Options.Files the host's files are used.

// scriptOptions gives the interpreter the application's name and the view of the files.
func (e *Engine) scriptOptions() []tfe.Option {
	opts := []tfe.Option{tfe.WithIdentity(e.identity()), tfe.WithHome(e.named(e.o.Home)), tfe.WithPlatform(e.platform())}
	if v := e.o.Files; v != nil {
		opts = append(opts, tfe.WithFS(v.TF()))
	}
	return opts
}

// platformOS is %gtf_os; tests change it.
var platformOS = runtime.GOOS

// platform is what TinyFugue is told before any library loads (gtfparser2 SEAM-APP-77). The page or
// the app draws the input line, so no editing keys are bound here; a phone or tablet is taken to
// have no keyboard, as the app is not told when one is attached.
func (e *Engine) platform() tfe.Platform {
	p := tfe.Platform{Kind: "desktop", OS: platformOS, OwnEditor: true,
		Capabilities: []string{"charset_menu", "dialogs"}} // /charset_menu (charsetcmd.go), wpmu_dialog
	if e.phone() {
		p.Kind, p.NoKeyboard = "mobile", true
	}
	return p
}

// confine gives TinyFugue the view of the files.
func (e *Engine) confine() {
	v := e.o.Files
	if v == nil {
		return
	}
	// (asked by method, so this builds against a gtfparser that does not have it yet)
	through, ok := any(e.in).(interface{ OpensThroughFS() bool })
	e.in.Policy = v.Policy(ok && through.OpensThroughFS())
}

// readScript is a script's source by the name it was asked for: absolute, or relative to dir (on
// a phone the player's own folder is looked in first).
func (e *Engine) readScript(name, dir string) ([]byte, error) {
	if v := e.o.Files; v != nil {
		return v.ReadScript(name, dir)
	}
	if !filepath.IsAbs(name) {
		name = filepath.Join(dir, filepath.FromSlash(name))
	}
	return os.ReadFile(name)
}

// openNamed opens a file a script can name (%TFHELP).
func (e *Engine) openNamed(name string) (io.ReadCloser, error) {
	if v := e.o.Files; v != nil {
		return v.TF().Open(name)
	}
	return os.Open(name)
}

// statNamed, readNamed and writeNamed are the widget editor's: its paths come from widget
// definitions, which a script can make.
func (e *Engine) statNamed(name string) (fs.FileInfo, error) {
	if v := e.o.Files; v != nil {
		return v.Stat(name)
	}
	return os.Stat(name)
}

func (e *Engine) readNamed(name string) ([]byte, error) {
	if v := e.o.Files; v != nil {
		return v.ReadFile(name)
	}
	return os.ReadFile(name)
}

func (e *Engine) writeNamed(name string, b []byte) error {
	if v := e.o.Files; v != nil {
		return v.WriteFile(name, b)
	}
	return os.WriteFile(name, b, 0o644)
}

// localFiles is the package manager's Options.Local: the player's files, and what the engine
// itself downloaded or unpacked.
func (e *Engine) localFiles(data string) func(string) (string, error) {
	v := e.o.Files
	if v == nil {
		return nil
	}
	return func(name string) (string, error) {
		return v.Local(name, filepath.Join(data, "cache"), filepath.Join(data, "packages"), filepath.Join(data, "mudlet"))
	}
}

// LocalDir holds "/extensions dev <id> <folder>" to the same files.
func (h extHost) LocalDir(dir string) (string, error) {
	if local := h.e.localFiles(h.e.data); local != nil {
		return local(dir)
	}
	return dir, nil
}

// named is how scripts and messages name a real path: on a phone, its virtual name (fsview), so that
// the interpreter is never handed a real one.
func (e *Engine) named(path string) string {
	if v := e.o.Files; v != nil {
		return v.Virtual(path)
	}
	return path
}
