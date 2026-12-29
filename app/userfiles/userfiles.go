// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package userfiles is the file area a phone app shows its player: their own folder ("home/...")
// and the client's configuration ("config/..."). It lists and reads them, exports them without
// saved passwords, tokens or keys, imports them back with a backup of what is replaced, and gives
// cloud sync its three calls (scan, read, swap).
//
// The engine holds its configuration in memory, so an imported configuration file waits in
// import-pending until the next start (ApplyPending).
package userfiles

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode/utf8"
)

// The two top folders of the area.
const (
	Home   = "home"
	Config = "config"
)

const (
	// MaxFile is the largest file read into memory, exported redacted or imported.
	MaxFile = 16 << 20
	// MaxTotal bounds what one archive may unpack to.
	MaxTotal = 200 << 20
	// MaxEntries bounds the files of one archive or walk.
	MaxEntries = 5000
	// maxView is how much of a text file the viewer is given.
	maxView = 256 << 10

	pendingDir = "import-pending"
	backupDir  = "import-backups"
)

// Area is one client's files.
type Area struct {
	User    string // the player's folder
	System  string // the engine's folder
	Staging string // where exports are made and imports are taken from
}

// Entry is one file or folder of a listing.
type Entry struct {
	Path     string `json:"path"` // "home/notes.txt"
	Name     string `json:"name"`
	Dir      bool   `json:"dir"`
	Size     int64  `json:"size"`
	Modified int64  `json:"modified"` // unix ms
	// Private: it holds secrets by its name, so it is shown but never read out.
	Private bool `json:"private,omitempty"`
}

// Text is a file as the viewer shows it.
type Text struct {
	Text      string `json:"text"`
	Binary    bool   `json:"binary,omitempty"`
	Truncated bool   `json:"truncated,omitempty"`
	// Redacted: saved passwords or keys were left out of what is shown.
	Redacted bool `json:"redacted,omitempty"`
}

var errNotFound = errors.New("there is no such file")

// clean checks a path of the area and splits it into its top folder and the name under it. ""
// is the area itself.
func clean(p string) (top, rel string, err error) {
	if p == "" {
		return "", "", nil
	}
	if !utf8.ValidString(p) || strings.ContainsAny(p, "\\\x00") || path.IsAbs(p) || path.Clean(p) != p {
		return "", "", fmt.Errorf("%.200q is not a file name of this app", p)
	}
	for _, s := range strings.Split(p, "/") {
		if s == ".." || s == "." || s == "" {
			return "", "", fmt.Errorf("%.200q is not a file name of this app", p)
		}
	}
	top, rel, _ = strings.Cut(p, "/")
	if top != Home && top != Config {
		return "", "", fmt.Errorf("%.200q is not a file name of this app", p)
	}
	return top, rel, nil
}

// configAllowed says whether a name under config/ is one the area shows: the settings and worlds,
// the layouts, and what packages keep in their own files folders. Everything else in the engine's
// folder (identity, certificate pins, permissions, history, package databases) stays inside.
func configAllowed(rel string, dir bool) bool {
	s := strings.Split(rel, "/")
	switch s[0] {
	case "worlds.tf", "client.json", "a11y-rules.tf", "screen-items.json":
		return len(s) == 1 && !dir
	case "ui-layouts":
		return len(s) > 1 || dir
	case "js-storage": // js-storage/<world>/<package>/files/...
		if len(s) >= 4 && s[3] != "files" {
			return false
		}
		return len(s) > 4 || dir
	}
	return false
}

// real is the file on disk of a checked name. A link anywhere on the way is refused.
func (a Area) real(top, rel string) (string, error) {
	root := a.User
	if top == Config {
		root = a.System
	}
	at := root
	if rel == "" {
		return at, nil
	}
	for _, s := range strings.Split(rel, "/") {
		at = filepath.Join(at, s)
		st, err := os.Lstat(at)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return "", errNotFound
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			return "", errors.New("links are not followed")
		}
	}
	return at, nil
}

// find resolves a path of the area that must be shown to the player.
func (a Area) find(p string) (string, fs.FileInfo, error) {
	top, rel, err := clean(p)
	if err != nil {
		return "", nil, err
	}
	if top == "" {
		return "", nil, errNotFound
	}
	full, err := a.real(top, rel)
	if err != nil {
		return "", nil, err
	}
	st, err := os.Lstat(full)
	if err != nil {
		return "", nil, errNotFound
	}
	if top == Config && rel != "" && !configAllowed(rel, st.IsDir()) {
		return "", nil, errNotFound
	}
	return full, st, nil
}

// List is one folder: "" gives the two top folders.
func (a Area) List(p string) ([]Entry, error) {
	if p == "" {
		return []Entry{{Path: Home, Name: Home, Dir: true}, {Path: Config, Name: Config, Dir: true}}, nil
	}
	top, rel, err := clean(p)
	if err != nil {
		return nil, err
	}
	full, st, err := a.find(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		return nil, errors.New("that is not a folder")
	}
	found, err := os.ReadDir(full)
	if err != nil {
		return nil, errors.New("the folder could not be read")
	}
	out := []Entry{}
	for _, f := range found {
		info, err := f.Info()
		if err != nil || !(info.Mode().IsRegular() || info.IsDir()) {
			continue
		}
		name := f.Name()
		if !utf8.ValidString(name) || name == ".DS_Store" {
			continue
		}
		if top == Config && !configAllowed(path.Join(rel, name), info.IsDir()) {
			continue
		}
		e := Entry{Path: p + "/" + name, Name: name, Dir: info.IsDir(), Modified: info.ModTime().UnixMilli()}
		if !e.Dir {
			e.Size, e.Private = info.Size(), secretName(name)
		}
		out = append(out, e)
	}
	slices.SortStableFunc(out, func(x, y Entry) int {
		if x.Dir != y.Dir {
			if x.Dir {
				return -1
			}
			return 1
		}
		return strings.Compare(strings.ToLower(x.Name), strings.ToLower(y.Name))
	})
	return out, nil
}

// Read is a file as text, with saved secrets left out. A long one is cut at the start of a line.
func (a Area) Read(p string) (Text, error) {
	full, st, err := a.find(p)
	if err != nil {
		return Text{}, err
	}
	if st.IsDir() {
		return Text{}, errors.New("that is a folder")
	}
	if secretName(st.Name()) {
		return Text{}, errors.New("this file holds saved secrets and is not shown")
	}
	f, err := os.Open(full)
	if err != nil {
		return Text{}, errors.New("the file could not be read")
	}
	defer f.Close()
	// a log grows without bound: its end is what is wanted
	var t Text
	if st.Size() > maxView {
		if _, err := f.Seek(st.Size()-maxView, io.SeekStart); err != nil {
			return Text{}, errors.New("the file could not be read")
		}
		t.Truncated = true
	}
	b, err := io.ReadAll(io.LimitReader(f, maxView))
	if err != nil {
		return Text{}, errors.New("the file could not be read")
	}
	if t.Truncated {
		if i := strings.IndexByte(string(b), '\n'); i >= 0 {
			b = b[i+1:]
		}
	}
	if !isText(b) {
		return Text{Binary: true}, nil
	}
	out, changed := redact(st.Name(), b)
	t.Text, t.Redacted = string(out), changed
	return t, nil
}

func isText(b []byte) bool {
	return utf8.Valid(b) && !strings.ContainsRune(string(b), 0)
}

// walk lists the regular files under a path of the area that may leave it: not links, not files
// that are secret by name. skipped names what was left out.
func (a Area) walk(p string) (files []string, skipped []string, err error) {
	_, st, err := a.find(p)
	if err != nil {
		return nil, nil, err
	}
	if !st.IsDir() {
		if secretName(st.Name()) {
			return nil, []string{p}, nil
		}
		return []string{p}, nil, nil
	}
	list, err := a.List(p)
	if err != nil {
		return nil, nil, err
	}
	for _, e := range list {
		if len(files) > MaxEntries {
			return nil, nil, errors.New("there are too many files to export at once")
		}
		f, s, err := a.walk(e.Path)
		if err != nil {
			return nil, nil, err
		}
		files, skipped = append(files, f...), append(skipped, s...)
	}
	return files, skipped, nil
}
