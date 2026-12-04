// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"sort"
	"strings"
	"sync"
)

// Overlay is a copy-on-write view of a read-only folder (docs/design/25 1.4): a Mudlet package's
// library copy seen by one world as /profile/<name>/. Reads fall through to the lower folder
// (the library copy); every write goes to the upper folder (the world's data,
// <data>/packages/<world>/data/<name>/), a file of the lower folder being copied up first when it
// is appended to; a deletion of something the lower folder holds is recorded as a whiteout. Two
// worlds over one library copy have two upper folders, so neither sees the other's writes, and
// removing the upper folder ("reset this world's data") gives the package's own files back.
//
// Whiteouts are marker files in the upper folder, as OCI image layers record them: ".wh.<name>"
// hides <name> of the lower folder, and ".wh..wh..opq" in a folder hides all of the lower
// folder's entries there (a folder removed and made again). Names starting with ".wh." are the
// overlay's own: they are never listed, and a script cannot make, open or remove one
// (ErrReserved). The upper folder holds nothing else, so it can be read as it is.
type Overlay struct {
	lower FS   // nil: nothing below (the view is the upper folder alone)
	upper *Dir // writable
	mu    sync.Mutex
}

// ErrReserved is returned for a name the overlay keeps for its whiteouts (".wh.*").
var ErrReserved = errors.New("vfs: name reserved for the overlay's records")

// Whiteout markers (the OCI image layer convention).
const (
	WhiteoutPrefix = ".wh."
	WhiteoutOpaque = ".wh..wh..opq"
)

// NewOverlay opens a copy-on-write view of the folder lower ("" for none) whose writes go to the
// folder upper, which is made when missing. o applies to the upper folder (its caps); the lower
// folder is opened read-only with the same read cap.
func NewOverlay(lower, upper string, o Options) (*Overlay, error) {
	o.Create, o.ReadOnly = true, false
	u, err := NewDir(upper, o)
	if err != nil {
		return nil, err
	}
	ov := &Overlay{upper: u}
	if lower != "" {
		l, err := NewDir(lower, Options{ReadOnly: true, MaxRead: o.MaxRead})
		if err != nil {
			_ = u.Close()
			return nil, err
		}
		ov.lower = l
	}
	return ov, nil
}

// Close releases both folders.
func (o *Overlay) Close() error {
	err := o.upper.Close()
	if c, ok := o.lower.(interface{ Close() error }); ok {
		err = errors.Join(err, c.Close())
	}
	return err
}

// Upper is the folder writes go to (for the user's eyes: "Open data folder").
func (o *Overlay) Upper() string { return o.upper.real }

// orel cleans a name and refuses the overlay's own names.
func orel(name string) (string, error) {
	r, err := clean(name)
	if err != nil {
		return "", err
	}
	if r == "." {
		return r, nil
	}
	for _, el := range strings.Split(r, "/") {
		if strings.HasPrefix(el, WhiteoutPrefix) {
			return "", fmt.Errorf("%w: %q", ErrReserved, name)
		}
	}
	return r, nil
}

func split(rel string) (dir, base string) {
	d, b := path.Split(rel)
	d = strings.TrimSuffix(d, "/")
	if d == "" {
		d = "."
	}
	return d, b
}

func join(dir, base string) string {
	if dir == "." || dir == "" {
		return base
	}
	return dir + "/" + base
}

func notExist(op, name string) error {
	return &fs.PathError{Op: op, Path: name, Err: fs.ErrNotExist}
}

// upperStat is the upper folder's entry (not following a last symlink is not needed: os.Root
// keeps any link inside the folder).
func (o *Overlay) upperStat(rel string) (fs.FileInfo, bool) {
	st, err := o.upper.root.Stat(rel)
	return st, err == nil
}

func (o *Overlay) whitedOut(rel string) bool {
	if rel == "." {
		return false
	}
	d, b := split(rel)
	_, ok := o.upperStat(join(d, WhiteoutPrefix+b))
	return ok
}

func (o *Overlay) opaque(rel string) bool {
	_, ok := o.upperStat(join(rel, WhiteoutOpaque))
	return ok
}

// lowerVisible reports whether the lower folder shows through at rel: nothing on the way down is
// whited out, made opaque, or replaced by a file in the upper folder.
func (o *Overlay) lowerVisible(rel string) bool {
	if o.lower == nil {
		return false
	}
	if rel == "." {
		return true
	}
	parts := strings.Split(rel, "/")
	cur := "."
	for i, el := range parts {
		next := join(cur, el)
		if o.whitedOut(next) {
			return false
		}
		if i < len(parts)-1 {
			if st, ok := o.upperStat(next); ok && (!st.IsDir() || o.opaque(next)) {
				return false
			}
		}
		cur = next
	}
	return true
}

// layer is where rel is seen: the upper folder, the lower one, or nowhere.
type layer int

const (
	none layer = iota
	upperL
	lowerL
)

func (o *Overlay) stat(rel string) (fs.FileInfo, layer) {
	if st, ok := o.upperStat(rel); ok {
		return st, upperL
	}
	if o.lowerVisible(rel) {
		if st, err := o.lower.Stat(rel); err == nil {
			return st, lowerL
		}
	}
	return nil, none
}

// Stat implements FS.
func (o *Overlay) Stat(name string) (fs.FileInfo, error) {
	r, err := orel(name)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	if l == none {
		return nil, notExist("stat", name)
	}
	if r == "." {
		return renamed{st, "."}, nil
	}
	return st, nil
}

// renamed gives a FileInfo another name.
type renamed struct {
	fs.FileInfo
	name string
}

func (r renamed) Name() string { return r.name }

// ReadFile implements FS.
func (o *Overlay) ReadFile(name string) ([]byte, error) {
	r, err := orel(name)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	switch _, l := o.stat(r); l {
	case upperL:
		return o.upper.ReadFile(r)
	case lowerL:
		return o.lower.ReadFile(r)
	}
	return nil, notExist("open", name)
}

// Open implements FS. A folder opened is the merged folder: its ReadDir lists both layers.
func (o *Overlay) Open(name string) (fs.File, error) {
	r, err := orel(name)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	var f fs.File
	switch l {
	case upperL:
		f, err = o.upper.Open(r)
	case lowerL:
		f, err = o.lower.Open(r)
	default:
		return nil, notExist("open", name)
	}
	if err != nil || !st.IsDir() {
		return f, err
	}
	ents, err := o.readDir(r)
	if err != nil {
		f.Close()
		return nil, err
	}
	return &mergedDir{File: f, ents: ents}, nil
}

// mergedDir is a folder of the overlay, opened.
type mergedDir struct {
	fs.File
	ents []fs.DirEntry
	off  int
}

func (d *mergedDir) ReadDir(n int) ([]fs.DirEntry, error) {
	rest := d.ents[d.off:]
	if n <= 0 {
		d.off = len(d.ents)
		return rest, nil
	}
	if len(rest) == 0 {
		return nil, io.EOF
	}
	if n > len(rest) {
		n = len(rest)
	}
	d.off += n
	return rest[:n], nil
}

// ReadDir implements FS: the upper folder's entries, then the lower folder's that are neither
// whited out nor replaced, in name order.
func (o *Overlay) ReadDir(name string) ([]fs.DirEntry, error) {
	r, err := orel(name)
	if err != nil {
		return nil, err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	if l == none {
		return nil, notExist("open", name)
	}
	if !st.IsDir() {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: errors.New("not a directory")}
	}
	return o.readDir(r)
}

func (o *Overlay) readDir(r string) ([]fs.DirEntry, error) {
	seen := map[string]bool{}
	var out []fs.DirEntry
	opaque := false
	if st, ok := o.upperStat(r); ok {
		if !st.IsDir() {
			return nil, &fs.PathError{Op: "readdir", Path: r, Err: errors.New("not a directory")}
		}
		ents, err := o.upper.ReadDir(r)
		if err != nil {
			return nil, err
		}
		for _, e := range ents {
			n := e.Name()
			switch {
			case n == WhiteoutOpaque:
				opaque = true
			case strings.HasPrefix(n, WhiteoutPrefix):
				seen[strings.TrimPrefix(n, WhiteoutPrefix)] = true
			default:
				seen[n] = true
				out = append(out, e)
			}
		}
	}
	if !opaque && o.lowerVisible(r) {
		if st, err := o.lower.Stat(r); err == nil && st.IsDir() {
			ents, err := o.lower.ReadDir(r)
			if err != nil {
				return nil, err
			}
			for _, e := range ents {
				if !seen[e.Name()] && !strings.HasPrefix(e.Name(), WhiteoutPrefix) {
					out = append(out, e)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })
	return out, nil
}

// prepare makes rel's parent folders in the upper folder (each must be a folder in the view)
// and clears a whiteout of rel itself; it reports whether there was one.
func (o *Overlay) prepare(op, name, rel string) (bool, error) {
	if rel == "." {
		return false, fmt.Errorf("%w: cannot replace the folder itself", ErrEscape)
	}
	d, b := split(rel)
	if d != "." {
		parts := strings.Split(d, "/")
		cur := "."
		for _, el := range parts {
			cur = join(cur, el)
			st, l := o.stat(cur)
			if l == none {
				return false, notExist(op, name)
			}
			if !st.IsDir() {
				return false, &fs.PathError{Op: op, Path: name, Err: errors.New("not a directory")}
			}
			if l == lowerL {
				if err := o.upper.root.Mkdir(cur, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
					return false, mapErr(err)
				}
			}
		}
	}
	wh := join(d, WhiteoutPrefix+b)
	if _, ok := o.upperStat(wh); ok {
		if err := o.upper.root.Remove(wh); err != nil {
			return false, mapErr(err)
		}
		return true, nil
	}
	return false, nil
}

// whiteout records that rel of the lower folder is gone.
func (o *Overlay) whiteout(rel string) error {
	if !o.lowerVisible(rel) {
		return nil
	}
	if _, err := o.lower.Stat(rel); err != nil {
		return nil
	}
	d, b := split(rel)
	f, err := o.upper.root.OpenFile(join(d, WhiteoutPrefix+b), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return mapErr(err)
	}
	return f.Close()
}

// WriteFile implements FS: the file is written in the upper folder.
func (o *Overlay) WriteFile(name string, b []byte) error {
	r, err := orel(name)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if st, l := o.stat(r); l != none && st.IsDir() {
		return &fs.PathError{Op: "open", Path: name, Err: errors.New("is a directory")}
	}
	if int64(len(b)) > o.upper.o.MaxFile {
		return ErrTooLarge
	}
	if _, err := o.prepare("open", name, r); err != nil {
		return err
	}
	return o.upper.WriteFile(r, b)
}

// copyUp copies a lower file into the upper folder.
func (o *Overlay) copyUp(rel string) error {
	in, err := o.lower.Open(rel)
	if err != nil {
		return err
	}
	defer in.Close()
	st, err := in.Stat()
	if err != nil {
		return err
	}
	if st.Size() > o.upper.o.MaxFile {
		return ErrTooLarge
	}
	out, err := o.upper.root.OpenFile(rel, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return mapErr(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// Append implements FS: a lower file is copied up first.
func (o *Overlay) Append(name string, b []byte) error {
	r, err := orel(name)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	if l != none && st.IsDir() {
		return &fs.PathError{Op: "open", Path: name, Err: errors.New("is a directory")}
	}
	if _, err := o.prepare("open", name, r); err != nil {
		return err
	}
	if l == lowerL {
		if err := o.copyUp(r); err != nil {
			return err
		}
	}
	return o.upper.Append(r, b)
}

// Remove implements FS: a file, or an empty folder (empty in the view).
func (o *Overlay) Remove(name string) error {
	r, err := orel(name)
	if err != nil {
		return err
	}
	if r == "." {
		return fmt.Errorf("%w: cannot remove the folder itself", ErrEscape)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	if l == none {
		return notExist("remove", name)
	}
	if st.IsDir() {
		ents, err := o.readDir(r)
		if err != nil {
			return err
		}
		if len(ents) > 0 {
			return &fs.PathError{Op: "remove", Path: name, Err: errors.New("directory not empty")}
		}
	}
	return o.removeAll(r)
}

// RemoveAll removes rel and everything below it from the view.
func (o *Overlay) RemoveAll(name string) error {
	r, err := orel(name)
	if err != nil {
		return err
	}
	if r == "." {
		return fmt.Errorf("%w: cannot remove the folder itself", ErrEscape)
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, l := o.stat(r); l == none {
		return nil
	}
	return o.removeAll(r)
}

func (o *Overlay) removeAll(r string) error {
	if _, ok := o.upperStat(r); ok {
		if err := o.upper.root.RemoveAll(r); err != nil {
			return mapErr(err)
		}
	}
	return o.whiteout(r)
}

// Mkdir implements FS. A folder made where a removed lower folder was is opaque: the old
// entries do not come back.
func (o *Overlay) Mkdir(name string) error {
	r, err := orel(name)
	if err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, l := o.stat(r); l != none {
		return &fs.PathError{Op: "mkdir", Path: name, Err: fs.ErrExist}
	}
	hadWhiteout, err := o.prepare("mkdir", name, r)
	if err != nil {
		return err
	}
	if err := o.upper.root.Mkdir(r, 0o700); err != nil {
		return mapErr(err)
	}
	if hadWhiteout {
		return o.markOpaque(r)
	}
	return nil
}

func (o *Overlay) markOpaque(r string) error {
	f, err := o.upper.root.OpenFile(join(r, WhiteoutOpaque), os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return mapErr(err)
	}
	return f.Close()
}

// Rename implements FS. The renamed file or folder is in the upper folder afterwards (copied up
// when it was the lower folder's) and its old name is whited out where the lower folder has it.
func (o *Overlay) Rename(old, newName string) error {
	from, err := orel(old)
	if err != nil {
		return err
	}
	to, err := orel(newName)
	if err != nil {
		return err
	}
	if from == "." || to == "." {
		return fmt.Errorf("%w: cannot rename the folder itself", ErrEscape)
	}
	if from == to {
		return nil
	}
	if strings.HasPrefix(to, from+"/") {
		return &fs.PathError{Op: "rename", Path: newName, Err: errors.New("invalid argument")}
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(from)
	if l == none {
		return notExist("rename", old)
	}
	if tst, tl := o.stat(to); tl != none {
		switch {
		case tst.IsDir() && !st.IsDir():
			return &fs.PathError{Op: "rename", Path: newName, Err: errors.New("is a directory")}
		case !tst.IsDir() && st.IsDir():
			return &fs.PathError{Op: "rename", Path: newName, Err: errors.New("not a directory")}
		case tst.IsDir():
			if ents, err := o.readDir(to); err != nil || len(ents) > 0 {
				return &fs.PathError{Op: "rename", Path: newName, Err: errors.New("directory not empty")}
			}
		}
		if err := o.removeAll(to); err != nil {
			return err
		}
	}
	if _, err := o.prepare("rename", newName, to); err != nil {
		return err
	}
	if st.IsDir() {
		if err := o.copyTree(from, to); err != nil {
			return err
		}
		if err := o.markOpaque(to); err != nil {
			return err
		}
		return o.removeAll(from)
	}
	if l == upperL {
		if err := o.upper.root.Rename(from, to); err != nil {
			return mapErr(err)
		}
		return o.whiteout(from)
	}
	if err := o.copyUp2(from, to); err != nil {
		return err
	}
	return o.whiteout(from)
}

// copyUp2 copies the view's file from into the upper folder at to.
func (o *Overlay) copyUp2(from, to string) error {
	var in fs.File
	var err error
	if _, l := o.stat(from); l == upperL {
		in, err = o.upper.root.Open(from)
	} else {
		in, err = o.lower.Open(from)
	}
	if err != nil {
		return mapErr(err)
	}
	defer in.Close()
	out, err := o.upper.root.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return mapErr(err)
	}
	if _, err := io.Copy(out, in); err != nil {
		out.Close()
		return err
	}
	return out.Close()
}

// copyTree copies the view's folder from into the upper folder at to (which does not exist).
func (o *Overlay) copyTree(from, to string) error {
	if err := o.upper.root.Mkdir(to, 0o700); err != nil {
		return mapErr(err)
	}
	ents, err := o.readDir(from)
	if err != nil {
		return err
	}
	for _, e := range ents {
		f, t := join(from, e.Name()), join(to, e.Name())
		if e.IsDir() {
			if err := o.copyTree(f, t); err != nil {
				return err
			}
			continue
		}
		if err := o.copyUp2(f, t); err != nil {
			return err
		}
	}
	return nil
}

// Real implements FS: the upper folder's file when it has it, else the lower folder's, else
// where the upper folder would make it.
func (o *Overlay) Real(name string) (string, error) {
	r, err := orel(name)
	if err != nil {
		return "", err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if _, l := o.stat(r); l == lowerL {
		return o.lower.Real(r)
	}
	return o.upper.Real(r)
}

// RealWrite is Real for a file about to be written in place by something that is not the vfs
// (a database driver): a lower file is copied up first, parent folders are made in the upper
// folder, and the upper folder's path is returned.
func (o *Overlay) RealWrite(name string) (string, error) {
	r, err := orel(name)
	if err != nil {
		return "", err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	st, l := o.stat(r)
	if l != none && st.IsDir() {
		return "", &fs.PathError{Op: "open", Path: name, Err: errors.New("is a directory")}
	}
	if l != upperL {
		if _, err := o.prepare("open", name, r); err != nil {
			return "", err
		}
		if l == lowerL {
			if err := o.copyUp(r); err != nil {
				return "", err
			}
		}
	}
	return o.upper.Real(r)
}

// RealWriter is an FS that can hand out a writable host path (Overlay; a Dir's Real already is).
type RealWriter interface {
	RealWrite(name string) (string, error)
}

// RealForWrite is f.RealWrite when f has it, else f.Real.
func RealForWrite(f FS, name string) (string, error) {
	if w, ok := f.(RealWriter); ok {
		return w.RealWrite(name)
	}
	return f.Real(name)
}

var _ FS = (*Overlay)(nil)
