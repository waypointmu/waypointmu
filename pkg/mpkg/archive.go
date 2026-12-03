// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"archive/zip"
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
)

// Limits of a Mudlet package archive.
const (
	MaxArchive  = 64 << 20  // the .mpackage itself
	MaxUnpacked = 256 << 20 // everything in it, unpacked (07: the world's Mudlet area quota)
	MaxEntries  = 8192
)

// Archive is a Mudlet package read into memory: a .mpackage or .zip (config.lua, the package
// documents at its root, and its resources), or a lone .xml document.
type Archive struct {
	Name  string            // the install name: config.lua's mpackage, else the file's name (SanitizeName)
	Info  map[string]string // config.lua's fields (nil for a lone .xml)
	Docs  map[string]*Doc   // the package documents at the root, by file name
	Files map[string][]byte // every file of the archive by slash path (a lone .xml: just it)
	// ConfigErr is why config.lua could not be read (the package still installs, under its file
	// name, as in Mudlet).
	ConfigErr error
}

// DocNames are the package documents in the order Mudlet reads them (by name).
func (a *Archive) DocNames() []string {
	var out []string
	for n := range a.Docs {
		out = append(out, n)
	}
	sort.Strings(out)
	return out
}

// IsArchiveName reports whether name ends in one of the package endings Mudlet accepts.
func IsArchiveName(name string) bool {
	l := strings.ToLower(name)
	return strings.HasSuffix(l, ".mpackage") || strings.HasSuffix(l, ".zip") || strings.HasSuffix(l, ".xml")
}

var errNoDoc = errors.New("no Mudlet package document (.xml) at the root of the archive")

// ReadArchive reads data, named fileName (which decides the format and the default name).
func ReadArchive(fileName string, data []byte) (*Archive, error) {
	if len(data) > MaxArchive {
		return nil, fmt.Errorf("%s is larger than %d MiB", fileName, MaxArchive>>20)
	}
	a := &Archive{Name: SanitizeName(fileName), Docs: map[string]*Doc{}, Files: map[string][]byte{}}
	if bytes.HasPrefix(data, []byte("PK")) {
		return a, a.readZip(data)
	}
	if !strings.HasSuffix(strings.ToLower(fileName), ".xml") && !bytes.Contains(data[:min(len(data), 512)], []byte("<")) {
		return nil, fmt.Errorf("%s is neither a zip archive nor a Mudlet XML document", fileName)
	}
	d, err := Parse(bytes.NewReader(data))
	if err != nil {
		return nil, err
	}
	base := path.Base(filepath.ToSlash(fileName))
	a.Docs[base] = d
	a.Files[base] = data
	return a, CheckName(a.Name)
}

func (a *Archive) readZip(data []byte) error {
	zr, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return fmt.Errorf("not a readable zip archive: %w", err)
	}
	if len(zr.File) > MaxEntries {
		return fmt.Errorf("the archive holds more than %d files", MaxEntries)
	}
	var total int64
	for _, f := range zr.File {
		name := strings.TrimPrefix(strings.ReplaceAll(f.Name, `\`, "/"), "./")
		if f.FileInfo().IsDir() || strings.HasSuffix(name, "/") {
			continue
		}
		if !SafePath(name) {
			return fmt.Errorf("the archive holds a file outside its folder: %q", f.Name)
		}
		if !f.Mode().IsRegular() && f.Mode().Type() != 0 {
			continue // links and devices are not unpacked
		}
		rc, err := f.Open()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		b, err := io.ReadAll(io.LimitReader(rc, MaxUnpacked-total+1))
		rc.Close()
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		total += int64(len(b))
		if total > MaxUnpacked {
			return fmt.Errorf("the archive unpacks to more than %d MiB", MaxUnpacked>>20)
		}
		a.Files[name] = b
	}
	if src, ok := a.Files["config.lua"]; ok {
		info, err := ReadConfig(string(src))
		if err != nil {
			a.ConfigErr = err
		} else {
			a.Info = info
			if n := info["mpackage"]; n != "" {
				if s := SanitizeName(n); s != "" {
					a.Name = s
				}
			}
		}
	}
	for name, b := range a.Files {
		if strings.Contains(name, "/") || !strings.HasSuffix(strings.ToLower(name), ".xml") {
			continue
		}
		d, err := Parse(bytes.NewReader(b))
		if err != nil {
			return fmt.Errorf("%s: %w", name, err)
		}
		a.Docs[name] = d
	}
	if len(a.Docs) == 0 {
		return errNoDoc
	}
	return CheckName(a.Name)
}

// SafePath reports whether a slash path stays inside the folder it is unpacked into.
func SafePath(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.Contains(p, "\x00") || strings.Contains(p, ":") {
		return false
	}
	for _, e := range strings.Split(p, "/") {
		if e == ".." {
			return false
		}
	}
	return path.Clean(p) == p || path.Clean(p)+"/" == p
}

// Unpack writes the archive's files into dir (created; it must not exist or be empty).
func (a *Archive) Unpack(dir string) error {
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	for name, b := range a.Files {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return err
		}
	}
	return nil
}

// ReadFolder reads a package that runs in place (/package link): a folder with config.lua and
// package documents at its root, or a single .xml file. Resources stay where they are; only the
// documents and config.lua are read.
func ReadFolder(p string) (*Archive, error) {
	st, err := os.Stat(p)
	if err != nil {
		return nil, err
	}
	if !st.IsDir() {
		data, err := os.ReadFile(p)
		if err != nil {
			return nil, err
		}
		if !strings.HasSuffix(strings.ToLower(p), ".xml") {
			return nil, fmt.Errorf("%s: link a folder or a .xml file (an archive is installed, not linked)", p)
		}
		return ReadArchive(filepath.Base(p), data)
	}
	a := &Archive{Name: SanitizeName(filepath.Base(p)), Docs: map[string]*Doc{}, Files: map[string][]byte{}}
	if src, err := os.ReadFile(filepath.Join(p, "config.lua")); err == nil {
		if info, err := ReadConfig(string(src)); err != nil {
			a.ConfigErr = err
		} else {
			a.Info = info
			if n := SanitizeName(info["mpackage"]); n != "" {
				a.Name = n
			}
		}
	}
	ents, err := os.ReadDir(p)
	if err != nil {
		return nil, err
	}
	for _, e := range ents {
		if e.IsDir() || !strings.HasSuffix(strings.ToLower(e.Name()), ".xml") {
			continue
		}
		b, err := os.ReadFile(filepath.Join(p, e.Name()))
		if err != nil {
			return nil, err
		}
		d, err := Parse(bytes.NewReader(b))
		if err != nil {
			return nil, fmt.Errorf("%s: %w", e.Name(), err)
		}
		a.Docs[e.Name()] = d
	}
	if len(a.Docs) == 0 {
		return nil, fmt.Errorf("%s: %w", p, errNoDoc)
	}
	return a, CheckName(a.Name)
}
