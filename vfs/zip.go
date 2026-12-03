// SPDX-License-Identifier: GPL-3.0-or-later

package vfs

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

// ErrArchive is a zip archive that cannot be read, or an entry over the size cap.
var ErrArchive = errors.New("vfs: bad archive")

// OpenZip reads the zip archive at name in f (at most Options.MaxRead bytes, like ReadFile).
func OpenZip(f FS, name string) (*zip.Reader, error) {
	b, err := f.ReadFile(name)
	if err != nil {
		return nil, err
	}
	r, err := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	if err != nil {
		return nil, fmt.Errorf("%w: %v", ErrArchive, err)
	}
	return r, nil
}

// ReadZipEntry reads one entry whole, checking its CRC, refusing more than max bytes (a zip bomb
// stops at the cap; 0 = DefaultMaxFile).
func ReadZipEntry(zf *zip.File, max int64) ([]byte, error) {
	if max <= 0 {
		max = DefaultMaxFile
	}
	rc, err := zf.Open()
	if err != nil {
		return nil, err
	}
	defer rc.Close()
	b, err := io.ReadAll(io.LimitReader(rc, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, fmt.Errorf("%w: %s is larger than %d bytes", ErrArchive, zf.Name, max)
	}
	return b, nil
}

// ExtractZip extracts every entry of the archive at srcName in src into the folder dst of to,
// making folders as needed (also those the archive has no entries of its own for). A backslash in
// an entry's name is a separator. Every entry is checked before anything is written: when one would
// land outside dst ("Zip Slip"), the whole archive is refused (ErrEscape), as Mudlet's utils::unzip
// does.
func ExtractZip(src FS, srcName string, to FS, dst string) error {
	r, err := OpenZip(src, srcName)
	if err != nil {
		return err
	}
	dst = path.Clean(dst)
	inside := func(target string, dir bool) bool {
		switch {
		case target == dst:
			return dir && dst != "."
		case dst == ".":
			return target != ".." && !strings.HasPrefix(target, "../") && !strings.HasPrefix(target, "/")
		}
		return strings.HasPrefix(target, dst+"/")
	}
	type entry struct {
		zf     *zip.File
		target string
		dir    bool
	}
	var entries []entry
	for _, zf := range r.File {
		name := strings.ReplaceAll(zf.Name, "\\", "/")
		target := path.Clean(dst + "/" + name)
		dir := strings.HasSuffix(name, "/")
		if !inside(target, dir) && !(dst == "." && dir && target == ".") {
			return fmt.Errorf("%w: refusing the archive, its entry %q would be written outside the destination", ErrEscape, zf.Name)
		}
		entries = append(entries, entry{zf, target, dir})
	}
	for _, e := range entries {
		folder := e.target
		if !e.dir {
			folder = path.Dir(e.target)
		}
		if err := mkdirAll(to, folder); err != nil {
			return err
		}
	}
	for _, e := range entries {
		if e.dir {
			continue
		}
		b, err := ReadZipEntry(e.zf, 0)
		if err != nil {
			return err
		}
		if err := to.WriteFile(e.target, b); err != nil {
			return err
		}
	}
	return nil
}

// mkdirAll makes name and its parents in f.
func mkdirAll(f FS, name string) error {
	name = path.Clean(name)
	if name == "." || name == "/" || name == "" {
		return nil
	}
	if st, err := f.Stat(name); err == nil {
		if st.IsDir() {
			return nil
		}
		return fmt.Errorf("%s: not a folder", name)
	}
	if err := mkdirAll(f, path.Dir(name)); err != nil {
		return err
	}
	if err := f.Mkdir(name); err != nil {
		if st, serr := f.Stat(name); serr == nil && st.IsDir() {
			return nil
		}
		return err
	}
	return nil
}
