// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// FS is rooted at the owner's folder.
type FS interface {
	Open(name string) (fs.File, error)
	ReadFile(name string) ([]byte, error) // capped at Options.MaxRead (16 MiB)
	WriteFile(name string, b []byte) error
	Append(name string, b []byte) error
	Remove(name string) error
	Rename(old, newName string) error
	Mkdir(name string) error
	ReadDir(name string) ([]fs.DirEntry, error)
	Stat(name string) (fs.FileInfo, error)
	// Real maps a vfs name to a host path for the user's eyes only (never given to scripts).
	Real(name string) (string, error)
}

var (
	ErrEscape     = errors.New("vfs: path leaves the folder") // "..", absolute, symlink out
	ErrTooLarge   = errors.New("vfs: file over the size cap")
	ErrReadOnly   = errors.New("vfs: folder is read-only")
	ErrCrossMount = errors.New("vfs: rename across folders")
	ErrNoMount    = errors.New("vfs: no folder at that path")
)

// Default caps.
const (
	DefaultMaxRead = 16 << 20 // 02-concurrency.md rule 2
	DefaultMaxFile = 64 << 20
)

// Options configure a Dir.
type Options struct {
	MaxRead  int64 // ReadFile cap; 0 = DefaultMaxRead
	MaxFile  int64 // largest file WriteFile or Append may leave behind; 0 = DefaultMaxFile
	ReadOnly bool  // read-only resources (a Mudlet package's own files)
	Create   bool  // create the folder if it does not exist
}

// Dir is an FS over one host folder.
type Dir struct {
	root *os.Root
	real string // the folder with symlinks resolved
	o    Options
}

// NewDir opens the folder dir as an FS.
func NewDir(dir string, o Options) (*Dir, error) {
	if o.MaxRead <= 0 {
		o.MaxRead = DefaultMaxRead
	}
	if o.MaxFile <= 0 {
		o.MaxFile = DefaultMaxFile
	}
	if o.Create {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			return nil, err
		}
	}
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return nil, err
	}
	real, err = filepath.Abs(real)
	if err != nil {
		return nil, err
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return nil, err
	}
	return &Dir{root: r, real: real, o: o}, nil
}

// Moved points the Dir at its folder's new place (the folder was renamed, as a world's
// /profile folder is when the world is renamed): the handle is opened again there. Call it where
// the Dir is used (the loop), with no file operation in progress.
func (d *Dir) Moved(dir string) error {
	real, err := filepath.EvalSymlinks(dir)
	if err != nil {
		return err
	}
	if real, err = filepath.Abs(real); err != nil {
		return err
	}
	r, err := os.OpenRoot(real)
	if err != nil {
		return err
	}
	old := d.root
	d.root, d.real = r, real
	return old.Close()
}

// Close releases the folder handle.
func (d *Dir) Close() error { return d.root.Close() }

// CleanName checks a name as every FS here does: relative to the root ("." for the root itself),
// with ErrEscape for one that would leave it. For an FS built outside this package.
func CleanName(name string) (string, error) { return clean(name) }

// clean turns a vfs name into a name relative to the root ("." for the root itself).
func clean(name string) (string, error) {
	if strings.ContainsAny(name, "\\\x00") || (len(name) >= 2 && name[1] == ':') {
		return "", fmt.Errorf("%w: %q", ErrEscape, name)
	}
	for _, el := range strings.Split(name, "/") {
		if el == ".." {
			return "", fmt.Errorf("%w: %q", ErrEscape, name)
		}
	}
	c := path.Clean("/" + name)
	if c == "/" {
		return ".", nil
	}
	return c[1:], nil
}

func (d *Dir) rel(name string) (string, error) { return clean(name) }

func (d *Dir) writable() error {
	if d.o.ReadOnly {
		return ErrReadOnly
	}
	return nil
}

func mapErr(err error) error {
	// os.Root reports a path that leaves it as an *os.PathError wrapping an unexported error;
	// its text is stable ("path escapes from parent").
	if err != nil && strings.Contains(err.Error(), "escapes from parent") {
		return fmt.Errorf("%w: %v", ErrEscape, err)
	}
	return err
}

func (d *Dir) Open(name string) (fs.File, error) {
	r, err := d.rel(name)
	if err != nil {
		return nil, err
	}
	f, err := d.root.Open(r)
	return f, mapErr(err)
}

func (d *Dir) ReadFile(name string) ([]byte, error) {
	r, err := d.rel(name)
	if err != nil {
		return nil, err
	}
	f, err := d.root.Open(r)
	if err != nil {
		return nil, mapErr(err)
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, d.o.MaxRead+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > d.o.MaxRead {
		return nil, ErrTooLarge
	}
	return b, nil
}

func (d *Dir) WriteFile(name string, b []byte) error {
	if err := d.writable(); err != nil {
		return err
	}
	if int64(len(b)) > d.o.MaxFile {
		return ErrTooLarge
	}
	r, err := d.rel(name)
	if err != nil {
		return err
	}
	f, err := d.root.OpenFile(r, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return mapErr(err)
	}
	_, err = f.Write(b)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err
}

func (d *Dir) Append(name string, b []byte) error {
	if err := d.writable(); err != nil {
		return err
	}
	r, err := d.rel(name)
	if err != nil {
		return err
	}
	f, err := d.root.OpenFile(r, os.O_WRONLY|os.O_CREATE|os.O_APPEND, 0o600)
	if err != nil {
		return mapErr(err)
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	if st.Size()+int64(len(b)) > d.o.MaxFile {
		return ErrTooLarge
	}
	_, err = f.Write(b)
	return err
}

func (d *Dir) Remove(name string) error {
	if err := d.writable(); err != nil {
		return err
	}
	r, err := d.rel(name)
	if err != nil {
		return err
	}
	if r == "." {
		return fmt.Errorf("%w: cannot remove the folder itself", ErrEscape)
	}
	return mapErr(d.root.Remove(r))
}

func (d *Dir) Mkdir(name string) error {
	if err := d.writable(); err != nil {
		return err
	}
	r, err := d.rel(name)
	if err != nil {
		return err
	}
	return mapErr(d.root.Mkdir(r, 0o700))
}

func (d *Dir) ReadDir(name string) ([]fs.DirEntry, error) {
	r, err := d.rel(name)
	if err != nil {
		return nil, err
	}
	f, err := d.root.Open(r)
	if err != nil {
		return nil, mapErr(err)
	}
	defer f.Close()
	return f.ReadDir(-1)
}

func (d *Dir) Stat(name string) (fs.FileInfo, error) {
	r, err := d.rel(name)
	if err != nil {
		return nil, err
	}
	st, err := d.root.Stat(r)
	return st, mapErr(err)
}

// Rename moves a file within the folder. os.Root has no Rename before Go 1.25, so both paths
// are resolved and checked here (resolve), then renamed with os.Rename.
func (d *Dir) Rename(old, newName string) error {
	if err := d.writable(); err != nil {
		return err
	}
	from, err := d.resolve(old)
	if err != nil {
		return err
	}
	to, err := d.resolve(newName)
	if err != nil {
		return err
	}
	if from == d.real || to == d.real {
		return fmt.Errorf("%w: cannot rename the folder itself", ErrEscape)
	}
	return os.Rename(from, to)
}

// Real maps a vfs name to a host path for the user's eyes only.
func (d *Dir) Real(name string) (string, error) { return d.resolve(name) }

// resolve joins name to the folder and checks that no existing component is a symlink that
// leads outside it. The last component may not exist yet.
func (d *Dir) resolve(name string) (string, error) {
	r, err := d.rel(name)
	if err != nil {
		return "", err
	}
	p := d.real
	if r == "." {
		return p, nil
	}
	parts := strings.Split(r, "/")
	for i, el := range parts {
		next := filepath.Join(p, el)
		st, err := os.Lstat(next)
		if errors.Is(err, fs.ErrNotExist) {
			if i != len(parts)-1 {
				return "", err
			}
			return next, nil
		}
		if err != nil {
			return "", err
		}
		if st.Mode()&fs.ModeSymlink != 0 {
			t, err := filepath.EvalSymlinks(next)
			if err != nil {
				return "", err
			}
			if !within(d.real, t) {
				return "", fmt.Errorf("%w: %q", ErrEscape, name)
			}
			next = t
		}
		p = next
	}
	return p, nil
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
