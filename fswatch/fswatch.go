// SPDX-License-Identifier: GPL-3.0-or-later

// Package fswatch tells a script that a file of its own changed (wpmu.fs.watch). It polls: the
// engine looks at each watched file's size and modification time once every Interval, so a change
// reaches the script up to a second late, and a change that leaves both the size and the time the
// same is not seen.
package fswatch

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Interval is how often a watched file is looked at: once a second, at most.
const Interval = time.Second

// Stat looks at a file by its name in the package's own folder (or storage), as vfs.FS.Stat does.
type Stat func(name string) (fs.FileInfo, error)

// DirStat is a Stat over the folder dir: a name opens only inside dir (os.OpenInRoot).
func DirStat(dir string) Stat {
	return func(name string) (fs.FileInfo, error) {
		f, err := os.OpenInRoot(dir, filepath.FromSlash(name))
		if err != nil {
			return nil, err
		}
		defer f.Close()
		return f.Stat()
	}
}

// Stamp is what a file looked like when it was last looked at.
type Stamp struct {
	Exists bool
	Size   int64
	Mod    time.Time
}

// ErrName is returned for a name that is not a plain relative path inside the folder.
var ErrName = errors.New("fswatch: the path must be a relative path inside the package's own files")

// Watch is one watched file.
type Watch struct {
	stat Stat
	name string
	last Stamp
}

// New starts watching name: it records the file as it is now. The name must be a clean relative
// path (fs.ValidPath, no backslash): anything else is ErrName, and nothing is watched.
func New(stat Stat, name string) (*Watch, error) {
	if name == "" || !fs.ValidPath(name) || filepath.IsAbs(name) || containsBackslash(name) {
		return nil, ErrName
	}
	return &Watch{stat: stat, name: name, last: stampOf(stat, name)}, nil
}

// Changed looks at the file again and reports whether it differs from the last look (appeared,
// vanished, or a new size or time). It remembers the new look either way.
func (w *Watch) Changed() bool {
	now := stampOf(w.stat, w.name)
	changed := now.Exists != w.last.Exists || now.Size != w.last.Size || !now.Mod.Equal(w.last.Mod)
	w.last = now
	return changed
}

// Name is the watched file's path.
func (w *Watch) Name() string { return w.name }

func stampOf(stat Stat, name string) Stamp {
	fi, err := stat(name)
	if err != nil {
		return Stamp{}
	}
	return Stamp{Exists: true, Size: fi.Size(), Mod: fi.ModTime()}
}

func containsBackslash(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' {
			return true
		}
	}
	return false
}
