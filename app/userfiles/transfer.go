// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package userfiles

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

const manifestName = "waypointmu-export.json"

// Exported is what Export made.
type Exported struct {
	File string `json:"file"` // a real path in Staging, for the shell to hand on
	// Count is how many files are in it.
	Count int `json:"count"`
	// Skipped are files left out because they hold secrets or are too large.
	Skipped []string `json:"skipped"`
	// Redacted are files from which saved passwords or keys were removed.
	Redacted []string `json:"redacted"`
}

// read is a file as it may leave the app.
func (a Area) read(p string) (data []byte, redacted bool, err error) {
	full, st, err := a.find(p)
	if err != nil {
		return nil, false, err
	}
	if st.Size() > MaxFile {
		return nil, false, errTooLarge
	}
	b, err := os.ReadFile(full)
	if err != nil {
		return nil, false, errors.New("the file could not be read")
	}
	out, changed := redact(st.Name(), b)
	return out, changed, nil
}

var errTooLarge = errors.New("over 16 MB")

// Export writes one file, or a zip of the files and folders named (none: everything), to a new
// folder in Staging. Saved secrets are never in it.
func (a Area) Export(paths []string, now time.Time) (Exported, error) {
	out := Exported{Skipped: []string{}, Redacted: []string{}}
	single := false
	if len(paths) == 1 {
		if _, st, err := a.find(paths[0]); err == nil && !st.IsDir() {
			single = true
		}
	}
	if len(paths) == 0 {
		paths = []string{Config, Home}
	}
	var files []string
	for _, p := range paths {
		f, s, err := a.walk(p)
		if err != nil {
			return out, err
		}
		files = append(files, f...)
		out.Skipped = append(out.Skipped, s...)
	}
	slices.Sort(files)
	files = slices.Compact(files)
	if len(files) == 0 {
		return out, errors.New("there is nothing to export")
	}
	if err := os.MkdirAll(a.Staging, 0o700); err != nil {
		return out, errors.New("the export could not be made")
	}
	dir, err := os.MkdirTemp(a.Staging, "export-")
	if err != nil {
		return out, errors.New("the export could not be made")
	}
	if single {
		data, redacted, err := a.read(files[0])
		if err != nil {
			return out, err
		}
		out.File = filepath.Join(dir, path.Base(files[0]))
		if err := os.WriteFile(out.File, data, 0o600); err != nil {
			return out, errors.New("the export could not be made")
		}
		out.Count = 1
		if redacted {
			out.Redacted = append(out.Redacted, files[0])
		}
		return out, nil
	}
	var buf bytes.Buffer
	z := zip.NewWriter(&buf)
	add := func(name string, data []byte) error {
		w, err := z.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: now})
		if err == nil {
			_, err = w.Write(data)
		}
		return err
	}
	if err := add(manifestName, []byte(`{"v":1}`+"\n")); err != nil {
		return out, err
	}
	total := 0
	for _, p := range files {
		data, redacted, err := a.read(p)
		if errors.Is(err, errTooLarge) {
			out.Skipped = append(out.Skipped, p)
			continue
		}
		if err != nil {
			return out, err
		}
		if total += len(data); total > MaxTotal {
			return out, errors.New("the files are too large to export at once")
		}
		if err := add(p, data); err != nil {
			return out, errors.New("the export could not be made")
		}
		out.Count++
		if redacted {
			out.Redacted = append(out.Redacted, p)
		}
	}
	if err := z.Close(); err != nil {
		return out, errors.New("the export could not be made")
	}
	out.File = filepath.Join(dir, "WaypointMU-files-"+now.Format("2006-01-02")+".zip")
	if err := os.WriteFile(out.File, buf.Bytes(), 0o600); err != nil {
		return out, errors.New("the export could not be made")
	}
	return out, nil
}

// Plan is what an import would do.
type Plan struct {
	Add     []string  `json:"add"`
	Replace []string  `json:"replace"`
	Same    []string  `json:"same"`
	Skipped []Skipped `json:"skipped"`
	// Restart: it changes the configuration, which is read at the next start.
	Restart bool `json:"restart"`
	// Backup names the copy of what was replaced, after an import.
	Backup string `json:"backup,omitempty"`
}

// Skipped is a file of an archive that will not be taken.
type Skipped struct {
	Path string `json:"path"`
	Why  string `json:"why"`
}

type incoming struct {
	path string
	data []byte
}

// open reads the staged file: an archive's files, or the one file itself for home/.
func (a Area) open(staged string) ([]incoming, []Skipped, error) {
	real, err := filepath.EvalSymlinks(staged)
	root, rerr := filepath.EvalSymlinks(a.Staging)
	if err != nil || rerr != nil {
		return nil, nil, errNotFound
	}
	if rel, err := filepath.Rel(root, real); err != nil || !filepath.IsLocal(rel) {
		return nil, nil, errors.New("that file was not handed over for an import")
	}
	st, err := os.Stat(real)
	if err != nil || !st.Mode().IsRegular() {
		return nil, nil, errNotFound
	}
	if st.Size() > MaxTotal {
		return nil, nil, errors.New("the file is too large to import")
	}
	b, err := os.ReadFile(real)
	if err != nil {
		return nil, nil, errors.New("the file could not be read")
	}
	name := filepath.Base(staged)
	if !strings.EqualFold(filepath.Ext(name), ".zip") {
		if _, _, err := clean(Home + "/" + name); err != nil {
			return nil, nil, err
		}
		if len(b) > MaxFile {
			return nil, nil, errors.New("the file is over 16 MB")
		}
		return []incoming{{Home + "/" + name, b}}, nil, nil
	}
	z, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, nil, errors.New("that is not a zip file that can be read")
	}
	if len(z.File) > MaxEntries {
		return nil, nil, errors.New("the archive has too many files")
	}
	// our own export says where each file belongs; anybody else's goes to the player's folder
	ours := slices.ContainsFunc(z.File, func(f *zip.File) bool { return f.Name == manifestName })
	var in []incoming
	var skipped []Skipped
	total := 0
	seen := map[string]bool{}
	for _, f := range z.File {
		n := f.Name
		// one bad name condemns the archive: it was made to reach outside
		if strings.HasPrefix(n, "/") || strings.ContainsAny(n, "\\\x00") || slices.Contains(strings.Split(n, "/"), "..") {
			return nil, nil, fmt.Errorf("the archive is not safe to import: %.100q reaches outside its folder", n)
		}
		if strings.HasSuffix(n, "/") || n == manifestName || strings.HasPrefix(n, "__MACOSX/") || path.Base(n) == ".DS_Store" {
			continue
		}
		p := n
		if !ours {
			p = Home + "/" + n
		}
		top, rel, err := clean(p)
		switch {
		case err != nil || rel == "":
			return nil, nil, fmt.Errorf("the archive is not safe to import: %.100q is not a file name", n)
		case !f.Mode().IsRegular():
			skipped = append(skipped, Skipped{p, "links and special files are not taken"})
			continue
		case top == Config && !configAllowed(rel, false):
			skipped = append(skipped, Skipped{p, "not a file this app imports"})
			continue
		case secretName(path.Base(p)):
			skipped = append(skipped, Skipped{p, "passwords and keys are not imported"})
			continue
		case seen[strings.ToLower(p)]:
			skipped = append(skipped, Skipped{p, "the archive has it twice"})
			continue
		}
		seen[strings.ToLower(p)] = true
		r, err := f.Open()
		if err != nil {
			return nil, nil, errors.New("the archive is damaged")
		}
		data, err := io.ReadAll(io.LimitReader(r, MaxFile+1))
		r.Close()
		if err != nil {
			return nil, nil, errors.New("the archive is damaged")
		}
		if len(data) > MaxFile {
			skipped = append(skipped, Skipped{p, "over 16 MB"})
			continue
		}
		if total += len(data); total > MaxTotal {
			return nil, nil, errors.New("the archive unpacks to more than the app takes")
		}
		in = append(in, incoming{p, data})
	}
	return in, skipped, nil
}

// plan sorts what comes in against what is here. A file that differs from ours only by the
// secrets an export leaves out is the same file: importing it must not blank them.
func (a Area) plan(in []incoming, skipped []Skipped) (Plan, []incoming, error) {
	p := Plan{Add: []string{}, Replace: []string{}, Same: []string{}, Skipped: append([]Skipped{}, skipped...)}
	var write []incoming
	for _, f := range in {
		top, rel, err := clean(f.path)
		if err != nil {
			return p, nil, err
		}
		full, err := a.real(top, rel)
		if err != nil {
			p.Skipped = append(p.Skipped, Skipped{f.path, err.Error()})
			continue
		}
		have, err := os.ReadFile(full)
		switch {
		case errors.Is(err, fs.ErrNotExist):
			p.Add = append(p.Add, f.path)
		case err != nil:
			p.Skipped = append(p.Skipped, Skipped{f.path, "something else has that name here"})
			continue
		default:
			shown, _ := redact(path.Base(f.path), have)
			if bytes.Equal(have, f.data) || bytes.Equal(shown, f.data) {
				p.Same = append(p.Same, f.path)
				continue
			}
			p.Replace = append(p.Replace, f.path)
		}
		p.Restart = p.Restart || top == Config
		write = append(write, f)
	}
	return p, write, nil
}

// Check says what Import would do with the staged file.
func (a Area) Check(staged string) (Plan, error) {
	in, skipped, err := a.open(staged)
	if err != nil {
		return Plan{}, err
	}
	p, _, err := a.plan(in, skipped)
	return p, err
}

// Import takes the staged file, keeping a copy of every file it replaces.
func (a Area) Import(staged string, now time.Time) (Plan, error) {
	in, skipped, err := a.open(staged)
	if err != nil {
		return Plan{}, err
	}
	return a.apply(in, skipped, now)
}

func (a Area) apply(in []incoming, skipped []Skipped, now time.Time) (Plan, error) {
	p, write, err := a.plan(in, skipped)
	if err != nil {
		return p, err
	}
	// every copy is made before anything is replaced
	if len(p.Replace) > 0 {
		p.Backup = now.Format("20060102-150405.000")
		for _, f := range p.Replace {
			top, rel, _ := clean(f)
			full, err := a.real(top, rel)
			if err == nil {
				var b []byte
				if b, err = os.ReadFile(full); err == nil {
					err = writeFile(filepath.Join(a.System, backupDir, p.Backup, filepath.FromSlash(f)), b)
				}
			}
			if err != nil {
				return p, fmt.Errorf("nothing was imported: %s could not be backed up", f)
			}
		}
		a.pruneBackups(5)
	}
	for _, f := range write {
		top, rel, _ := clean(f.path)
		full, err := a.real(top, rel)
		if err == nil && top == Config {
			full = filepath.Join(a.System, pendingDir, filepath.FromSlash(rel))
		}
		if err == nil {
			err = writeFile(full, f.data)
		}
		if err != nil {
			return p, fmt.Errorf("the import stopped at %s; the files it replaced are in the backup", f.path)
		}
	}
	return p, nil
}

func writeFile(full string, b []byte) error {
	if err := os.MkdirAll(filepath.Dir(full), 0o700); err != nil {
		return err
	}
	f, err := os.CreateTemp(filepath.Dir(full), ".writing-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return os.Rename(f.Name(), full)
}

// ApplyPending moves the configuration an import left waiting into place. The engine's start
// calls it before it reads anything.
func ApplyPending(system string) error {
	from := filepath.Join(system, pendingDir)
	var all []string
	err := filepath.WalkDir(from, func(p string, d fs.DirEntry, err error) error {
		if err == nil && d.Type().IsRegular() {
			all = append(all, p)
		}
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, p := range all {
		rel, err := filepath.Rel(from, p)
		if err != nil || !configAllowed(filepath.ToSlash(rel), false) {
			continue
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		if err := writeFile(filepath.Join(system, rel), b); err != nil {
			return err
		}
	}
	return os.RemoveAll(from)
}

// Backup is the copy an import kept.
type Backup struct {
	ID    string   `json:"id"`
	Files []string `json:"files"`
}

// Backups lists them, the newest first.
func (a Area) Backups() []Backup {
	out := []Backup{}
	dirs, _ := os.ReadDir(filepath.Join(a.System, backupDir))
	for _, d := range dirs {
		if !d.IsDir() {
			continue
		}
		b := Backup{ID: d.Name(), Files: []string{}}
		root := filepath.Join(a.System, backupDir, d.Name())
		_ = filepath.WalkDir(root, func(p string, e fs.DirEntry, err error) error {
			if err == nil && e.Type().IsRegular() {
				if rel, err := filepath.Rel(root, p); err == nil {
					b.Files = append(b.Files, filepath.ToSlash(rel))
				}
			}
			return nil
		})
		out = append(out, b)
	}
	slices.SortFunc(out, func(x, y Backup) int { return strings.Compare(y.ID, x.ID) })
	return out
}

func (a Area) pruneBackups(keep int) {
	all := a.Backups()
	for i := keep; i < len(all); i++ {
		_ = os.RemoveAll(filepath.Join(a.System, backupDir, all[i].ID))
	}
}

// Restore puts a backup's files back, keeping a copy of what that replaces.
func (a Area) Restore(id string, now time.Time) (Plan, error) {
	i := slices.IndexFunc(a.Backups(), func(b Backup) bool { return b.ID == id })
	if i < 0 {
		return Plan{}, errors.New("there is no such backup")
	}
	var in []incoming
	for _, f := range a.Backups()[i].Files {
		top, rel, err := clean(f)
		if err != nil || rel == "" || (top == Config && !configAllowed(rel, false)) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(a.System, backupDir, id, filepath.FromSlash(f)))
		if err != nil {
			return Plan{}, errors.New("the backup could not be read")
		}
		in = append(in, incoming{f, b})
	}
	return a.apply(in, nil, now)
}
