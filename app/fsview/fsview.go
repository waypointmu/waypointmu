// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package fsview is the file layer of the phone apps: what a script sees of the device.
//
// Scripts and the player are told virtual names only (Views.Virtual makes them): the program never
// hands the interpreter a real path.
//
// There are two real folders. SystemDir is the engine's own (settings, worlds, pins, history,
// packages): a script never sees it, except that system/etc, system/usr and system/var are
// readable as /etc, /usr and /var, and installed packages and libraries under Installed. UserDir is the player's (the Files app shows it): it is
// /home/waypoint, readable and writable, and its real path works too, since that is what a file
// picker hands over and what ~ expands to. Nothing else exists.
//
// Desktop and web builds do not use this package (engine.Options.Files stays nil).
package fsview

import (
	"errors"
	"io"
	"io/fs"
	"os"
	pathpkg "path"
	"path/filepath"
	"slices"
	"strings"
	"syscall"

	"github.com/waypointmu/waypointmu/tfe"
	"github.com/waypointmu/waypointmu/vfs"
)

// Home is the player's folder as scripts name it, the same as in the web client.
const Home = "/home/waypoint"

// Layout names the two real folders.
type Layout struct {
	SystemDir string // the engine's data folder
	UserDir   string // the player's files
}

// Views are the two ways into those folders.
type Views struct {
	Script   vfs.FS // /etc, /usr, /var (read only) and /home/waypoint
	Platform vfs.FS // all of SystemDir, for the engine itself

	user   *vfs.Dir
	users  []string // UserDir as given and with symlinks resolved (/var and /private/var)
	system []string // likewise SystemDir
}

var (
	errOutside = errors.New("not one of your files (they are under " + Home + ")")
	errProgram = errors.New("programs cannot be run on this device")
	errLcd     = errors.New("the folder cannot be changed on this device")
)

// New makes the folders that are missing and opens the views.
func New(l Layout) (*Views, error) {
	if l.SystemDir == "" || l.UserDir == "" {
		return nil, errors.New("fsview: the system and user folders are both needed")
	}
	dir := func(p string, ro bool) (*vfs.Dir, error) {
		if err := os.MkdirAll(p, 0o700); err != nil {
			return nil, err
		}
		return vfs.NewDir(p, vfs.Options{ReadOnly: ro})
	}
	v := &Views{}
	var err error
	if v.user, err = dir(l.UserDir, false); err != nil {
		return nil, err
	}
	platform, err := dir(l.SystemDir, false)
	if err != nil {
		return nil, err
	}
	v.Platform = platform
	v.users, v.system = forms(l.UserDir), forms(l.SystemDir)
	for _, a := range v.users {
		for _, b := range v.system {
			if within(a, b) || within(b, a) {
				return nil, errors.New("fsview: the user folder and the system folder must be apart")
			}
		}
	}
	mux := vfs.NewMux(nil)
	for _, n := range []string{"etc", "usr", "var"} {
		d, err := dir(filepath.Join(l.SystemDir, n), true)
		if err != nil {
			return nil, err
		}
		if err := mux.Mount("/"+n, d); err != nil {
			return nil, err
		}
	}
	if err := mux.Mount(Home, v.user); err != nil {
		return nil, err
	}
	v.Script = mux
	return v, nil
}

// UserDir is the player's real folder: what HOME should be, and the working folder.
func (v *Views) UserDir() string { return v.users[0] }

// Installed is where scripts see the packages and libraries the engine installed, read only.
const Installed = "/usr/local/share/waypointmu/installed"

// installed is Installed's folders and where each is in the system folder.
var installed = map[string]string{"pkgs": "pkgs", "lib": "lib", "libs": "libs", "packages": "packages/library",
	"shipped": "cache/shipped", "offers": "cache/offers",
	"gtflib": "shipped/gtflib"}

// ownFiles are the engine's own startup files at the top of the system folder, readable under Installed.
var ownFiles = []string{"a11y-rules.tf", "clientrc", "common.rc", "gui.rc"}

// Virtual is the name scripts and messages use for a real path: the player's files under Home, the
// program's tree under /etc, /usr and /var, installed code under Installed, and anything else of the
// engine's under /var/lib/waypointmu (a name only: it cannot be read). Any other name is unchanged.
func (v *Views) Virtual(real string) string {
	if !filepath.IsAbs(real) {
		return real
	}
	p := filepath.Clean(real)
	if rel, ok := under(v.users, p); ok {
		return pathpkg.Join(Home, rel)
	}
	rel, ok := under(v.system, p)
	if !ok {
		return real
	}
	for _, n := range []string{"etc", "usr", "var"} {
		if rel == n || strings.HasPrefix(rel, n+"/") {
			return "/" + rel
		}
	}
	for name, sub := range installed {
		if rel == sub || strings.HasPrefix(rel, sub+"/") {
			return pathpkg.Join(Installed, name, strings.TrimPrefix(rel, sub))
		}
	}
	if slices.Contains(ownFiles, rel) {
		return pathpkg.Join(Installed, rel)
	}
	return pathpkg.Join("/var/lib/waypointmu", rel)
}

// installedAt is the real folder and the name in it behind a name under Installed.
func (v *Views) installedAt(p string) (root, rel string, ok bool) {
	rest, ok := strings.CutPrefix(p, Installed+"/")
	if !ok {
		return "", "", false
	}
	if slices.Contains(ownFiles, rest) {
		return v.system[0], rest, true
	}
	name, rel, _ := strings.Cut(rest, "/")
	sub, ok := installed[name]
	if !ok {
		return "", "", false
	}
	if rel == "" {
		rel = "."
	}
	return filepath.Join(v.system[0], filepath.FromSlash(sub)), rel, true
}

func forms(dir string) []string {
	abs, err := filepath.Abs(dir)
	if err != nil {
		abs = filepath.Clean(dir)
	}
	out := []string{abs}
	if real, err := filepath.EvalSymlinks(abs); err == nil && real != abs {
		out = append(out, real)
	}
	return out
}

func within(root, p string) bool {
	rel, err := filepath.Rel(root, p)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// under is p's name inside one of roots.
func under(roots []string, p string) (string, bool) {
	for _, r := range roots {
		if within(r, p) {
			rel, _ := filepath.Rel(r, p)
			return filepath.ToSlash(rel), true
		}
	}
	return "", false
}

func (v *Views) tilde(name string) string {
	if name == "~" || strings.HasPrefix(name, "~/") {
		return v.users[0] + name[1:]
	}
	return name
}

// resolve finds the folder a script's name is in, and the name inside it. A relative name is in
// the player's folder.
func (v *Views) resolve(name string, write bool) (vfs.FS, string, error) {
	p := v.tilde(name)
	if p == "" {
		return nil, "", fs.ErrNotExist
	}
	if !filepath.IsAbs(p) {
		p = Home + "/" + p
	}
	p = filepath.Clean(p)
	// real paths first: the player's folder on a phone is itself under /var
	if rel, ok := under(v.users, p); ok {
		return v.user, rel, nil
	}
	if root, rel, ok := v.installedAt(p); ok {
		if write {
			return nil, "", vfs.ErrReadOnly
		}
		d, err := vfs.NewDir(root, vfs.Options{ReadOnly: true})
		if err != nil {
			return nil, "", err
		}
		return d, rel, nil
	}
	if _, ok := under(v.system, p); ok {
		return nil, "", errOutside
	}
	for _, n := range []string{"/etc", "/usr", "/var", Home} {
		if p == n || strings.HasPrefix(p, n+"/") {
			return v.Script, p, nil
		}
	}
	return nil, "", errOutside
}

func pathErr(op, name string, err error) error {
	if errors.Is(err, errOutside) || errors.Is(err, vfs.ErrNoMount) || errors.Is(err, vfs.ErrEscape) {
		err = errOutside
	}
	var pe *fs.PathError
	if errors.As(err, &pe) {
		err = pe.Err
	}
	return &fs.PathError{Op: op, Path: name, Err: err}
}

// Stat describes a script's file.
func (v *Views) Stat(name string) (fs.FileInfo, error) {
	f, rel, err := v.resolve(name, false)
	if err != nil {
		return nil, pathErr("stat", name, err)
	}
	st, err := f.Stat(rel)
	if err != nil {
		return nil, pathErr("stat", name, err)
	}
	return st, nil
}

// ReadFile reads a script's file.
func (v *Views) ReadFile(name string) ([]byte, error) {
	f, rel, err := v.resolve(name, false)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	b, err := f.ReadFile(rel)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	return b, nil
}

// WriteFile writes a file where a script may write.
func (v *Views) WriteFile(name string, b []byte) error {
	f, rel, err := v.resolve(name, true)
	if err == nil {
		err = f.WriteFile(rel, b)
	}
	if err != nil {
		return pathErr("open", name, err)
	}
	return nil
}

// ReadScript reads a script by the name a player or a script gave: the player's own file first;
// a relative name they have no file for is looked for in fallback, the engine's script folder.
func (v *Views) ReadScript(name, fallback string) ([]byte, error) {
	b, err := v.ReadFile(name)
	if err == nil || fallback == "" || filepath.IsAbs(v.tilde(name)) || !errors.Is(err, fs.ErrNotExist) {
		return b, err
	}
	d, derr := vfs.NewDir(fallback, vfs.Options{ReadOnly: true})
	if derr != nil {
		return nil, err
	}
	defer d.Close()
	if b, ferr := d.ReadFile(filepath.ToSlash(name)); ferr == nil {
		return b, nil
	}
	return nil, err
}

// Local is the real path of a file or folder the engine may read for the player by name (a
// package to install): one of the player's, or one the engine put in its own cache or package
// folders (extra). The name it returns is checked with symlinks resolved.
func (v *Views) Local(name string, extra ...string) (string, error) {
	p := v.tilde(name)
	switch {
	case !filepath.IsAbs(p):
		p = filepath.Join(v.users[0], p)
	case p == Home || strings.HasPrefix(p, Home+"/"):
		p = filepath.Join(v.users[0], strings.TrimPrefix(p, Home))
	}
	p = filepath.Clean(p)
	real, err := resolveExisting(p)
	if err != nil {
		return "", pathErr("open", name, errOutside)
	}
	if _, ok := under(v.users, real); ok {
		return p, nil
	}
	for _, e := range extra {
		if _, ok := under(forms(e), real); ok {
			return p, nil
		}
	}
	return "", pathErr("open", name, errOutside)
}

// resolveExisting follows the symlinks of as much of p as exists.
func resolveExisting(p string) (string, error) {
	rest := ""
	for cur := p; ; {
		real, err := filepath.EvalSymlinks(cur)
		if err == nil {
			return filepath.Join(real, rest), nil
		}
		if !errors.Is(err, fs.ErrNotExist) && !errors.Is(err, syscall.ENOTDIR) {
			return "", err
		}
		if st, lerr := os.Lstat(cur); lerr == nil && st.Mode()&fs.ModeSymlink != 0 {
			return "", errOutside // a link to nothing: writing through it would make its target
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p, nil
		}
		rest = filepath.Join(filepath.Base(cur), rest)
		cur = parent
	}
}

// ---- TinyFugue ----

// TF is the interpreter's file system (/load, /save, /saveworld, fwrite, /quote ').
func (v *Views) TF() tfe.FS { return tfFS{v} }

type tfFS struct{ v *Views }

// Getwd is the player's folder, by the name scripts know it.
func (t tfFS) Getwd() (string, error) { return Home, nil }

func (t tfFS) Stat(name string) (os.FileInfo, error) { return t.v.Stat(name) }

func (t tfFS) Open(name string) (io.ReadCloser, error) {
	f, rel, err := t.v.resolve(name, false)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	r, err := f.Open(rel)
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	return r, nil
}

// OpenFile opens at once, so a refusal is told to the caller: the interpreter does not look at
// what Close answers.
func (t tfFS) OpenFile(name string, appendMode bool) (io.WriteCloser, error) {
	f, rel, err := t.v.resolve(name, true)
	if err == nil {
		if appendMode {
			err = f.Append(rel, nil)
		} else {
			err = f.WriteFile(rel, nil)
		}
	}
	if err != nil {
		return nil, pathErr("open", name, err)
	}
	return &appender{f, rel}, nil
}

type appender struct {
	f   vfs.FS
	rel string
}

func (a *appender) Write(p []byte) (int, error) {
	if err := a.f.Append(a.rel, p); err != nil {
		return 0, err
	}
	return len(p), nil
}

func (a *appender) Close() error { return nil }

// LogName implements gtfparser's LogNamer: a relative /log name is in logs/ in the player's
// folder. (A name from ~ or %HOME arrives whole and stays where it says.)
func (t tfFS) LogName(name string) string {
	if name == "" || filepath.IsAbs(name) {
		return name
	}
	p := filepath.ToSlash(filepath.Clean("logs/" + name))
	if !strings.HasPrefix(p, "logs/") {
		return name // it climbs out: resolve refuses or confines it like any other name
	}
	if i := strings.LastIndexByte(p, '/'); i > 0 {
		dir := ""
		for _, part := range strings.Split(p[:i], "/") {
			dir = pathpkg.Join(dir, part)
			_ = t.v.user.Mkdir(dir) // already there is fine; a real failure shows at the open
		}
	}
	return Home + "/" + p
}

// Policy refuses programs and /lcd. throughFS says the interpreter opens every script file through
// TF() (gtfparser's OpensThroughFS), which confines them. An older one opens /log and tfopen() on
// the host itself; then a name is allowed only when opening it directly is as safe.
func (v *Views) Policy(throughFS bool) tfe.Policy { return policy{v, throughFS} }

type policy struct {
	v         *Views
	throughFS bool
}

func (p policy) Allow(op tfe.Op, detail string) error {
	if p.throughFS && (op == tfe.OpFileRead || op == tfe.OpFileWrite) {
		return nil
	}
	switch op {
	case tfe.OpShell:
		return errProgram
	case tfe.OpDirChange:
		return errLcd
	case tfe.OpFileRead:
		return p.v.direct(detail, false)
	case tfe.OpFileWrite:
		return p.v.direct(detail, true)
	}
	return nil
}

// direct says whether name may reach a call that opens host files itself. Such a call gets the
// player's real folder, or a virtual path that names nothing on the
// host (where it fails, harmlessly, and FS-backed calls find it in the view).
func (v *Views) direct(name string, write bool) error {
	p := v.tilde(name)
	// ".." is refused: the host follows a link before it, filepath.Clean does not
	if slices.Contains(strings.Split(filepath.ToSlash(p), "/"), "..") {
		return errOutside
	}
	if !filepath.IsAbs(p) {
		wd, err := os.Getwd()
		if err != nil {
			return errOutside
		}
		p = filepath.Join(wd, p)
	}
	p = filepath.Clean(p)
	real, err := resolveExisting(p)
	if err != nil {
		return errOutside
	}
	if _, ok := under(v.users, real); ok {
		return nil
	}
	if _, ok := under(v.system, real); ok {
		return errOutside
	}
	mounts := []string{Home}
	if !write {
		mounts = append(mounts, "/etc", "/usr", "/var")
	}
	for _, m := range mounts {
		if p != m && !strings.HasPrefix(p, m+"/") {
			continue
		}
		probe := p
		if write {
			probe = filepath.Dir(p)
		}
		if _, err := os.Lstat(probe); errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		return errOutside
	}
	if write && (strings.HasPrefix(p, "/etc/") || strings.HasPrefix(p, "/usr/") || strings.HasPrefix(p, "/var/")) {
		return vfs.ErrReadOnly
	}
	return errOutside
}
