// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
)

// Package files a script names are Mudlet paths: /profile/... (the world's Mudlet file area, as
// getMudletHomeDir() gives it) and, in test mode only, /mudlet-lua/... (the library and its spec
// fixtures). installPackage and installModule resolve them through the same sandbox as io.open
// (a package's scripts reach only their own folder unless granted more) before the package
// manager sees a host path; a path anywhere else is refused, so a script can never have the
// manager read an arbitrary file of the player's. A repository name or a URL goes to the manager
// as it is.

// looksLikePath: what Mudlet would take as a file rather than a repository name or a URL.
func looksLikePath(s string) bool {
	l := strings.ToLower(s)
	if strings.HasPrefix(l, "http://") || strings.HasPrefix(l, "https://") {
		return false
	}
	return strings.ContainsAny(s, `/\`) || strings.HasSuffix(l, ".xml") || strings.HasSuffix(l, ".mpackage") ||
		strings.HasSuffix(l, ".zip") || strings.HasPrefix(s, "~")
}

// packagePath resolves a script's package path to a host path the manager may read.
func (m *Layer) packagePath(p string) (string, error) {
	p = strings.ReplaceAll(p, `\`, "/")
	if strings.HasPrefix(p, "~") {
		return "", errOutside
	}
	clean := p
	if !strings.HasPrefix(clean, "/") {
		clean = HomeDir + "/" + clean
	}
	clean = path.Clean(clean)
	if (clean == libPrefix || strings.HasPrefix(clean, libPrefix+"/")) && !m.opts.TestMode {
		return "", errOutside
	}
	f, rel, err := m.resolve(clean)
	if err != nil {
		return "", err
	}
	if _, err := f.Stat(rel); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("%s: No such file or directory", p)
		}
		return "", err
	}
	return f.Real(rel)
}

// installFromScript is installPackage / installModule: the answer is Mudlet's when the manager
// finishes at once (a file the player need not be asked about again, a test), true while the
// player is still being asked.
func (m *Layer) installFromScript(fn string, module bool) glua.LGFunction {
	return func(L *glua.LState) int {
		arg := mxStr(L, fn, 1, map[bool]string{false: "package location path and file name", true: "module location"}[module])
		h := m.opts.Packages
		if h == nil {
			L.RaiseError("%s: this client has no package manager", fn)
		}
		if strings.TrimSpace(arg) == "" {
			return mxWarn(L, "no package file name given")
		}
		target := arg
		if l := strings.ToLower(arg); module && (strings.HasSuffix(l, ".mpackage") || strings.HasSuffix(l, ".zip")) {
			// a module from an archive runs from where Mudlet unpacks it, /profile/<name>
			dir, err := m.unpackModule(arg)
			if err != nil {
				return mxWarn(L, err.Error())
			}
			target = dir
		} else if looksLikePath(arg) {
			p, err := m.packagePath(arg)
			if err != nil {
				return mxWarn(L, fmt.Sprintf("%s: %v", arg, err))
			}
			target = p
		}
		var done bool
		var msg string
		var ferr error
		finish := func(s string, err error) {
			if err != nil && target != arg {
				// the host path stays the client's: the script hears its own path
				err = errors.New(strings.ReplaceAll(err.Error(), target, arg))
			}
			done, msg, ferr = true, s, err
			if err != nil {
				m.r.Logf(lua.LogWarn, "mudlet", "%s(%s): %v", fn, arg, err)
			}
		}
		if module {
			h.Link(m.opts.World, target, finish)
		} else {
			by := m.owner()
			if by == "" {
				by = "a script"
			}
			h.Install(mpkg.Request{World: m.opts.World, Arg: target, Origin: mpkg.OriginScript, By: by}, finish)
		}
		if done && ferr != nil {
			if installed(h, m.opts.World, arg) {
				// installed, but something in it did not load (items that do not compile): Mudlet
				// answers true and the items' errors
				s := ferr.Error()
				if _, rest, ok := strings.Cut(s, " did not work: "); ok && strings.HasPrefix(s, "parts of ") {
					s = rest
				}
				L.Push(glua.LTrue)
				L.Push(glua.LString(s))
				return 2
			}
			return mxWarn(L, ferr.Error())
		}
		L.Push(glua.LTrue)
		_ = msg
		return 1
	}
}

// installed: a package named like the file (its base name) is in the list now.
func installed(h PackageHost, world, arg string) bool {
	base := path.Base(strings.ReplaceAll(arg, `\`, "/"))
	if i := strings.LastIndexByte(base, '.'); i > 0 {
		base = base[:i]
	}
	for _, r := range h.List(world) {
		if strings.EqualFold(r.Name, base) || strings.EqualFold(r.Name, mpkg.SanitizeName(base)) {
			return true
		}
	}
	return false
}

func (m *Layer) installPackagePaths() {
	m.fn("installPackage", m.installFromScript("installPackage", false))
	m.fn("installModule", m.installFromScript("installModule", true))
	m.fn("uninstallPackage", func(L *glua.LState) int {
		const fn = "uninstallPackage"
		name := mxStr(L, fn, 1, "package name")
		h := m.opts.Packages
		if h == nil {
			L.RaiseError("%s: this client has no package manager", fn)
		}
		found := false
		for _, r := range h.List(m.opts.World) {
			if r.Name == name && !r.Linked {
				found = true
			}
		}
		if !found {
			return mxWarn(L, fmt.Sprintf("package '%s' is not installed", name))
		}
		h.Uninstall(m.opts.World, name, func(_ string, err error) {
			if err != nil {
				m.r.Logf(lua.LogWarn, "mudlet", "%s(%s): %v", fn, name, err)
			}
		})
		L.Push(glua.LTrue)
		return 1
	})
}

// stillInstalled: the package manager still lists the package (a sysInstall handler can take it
// away again).
func (m *Layer) stillInstalled(name string) bool {
	if m.opts.Packages == nil {
		return true
	}
	for _, r := range m.opts.Packages.List(m.opts.World) {
		if r.Name == name {
			return true
		}
	}
	return false
}

// unpackModule unpacks a module archive a script names into /profile/<name> (as Mudlet does) and
// answers that folder's host path for the package manager to link.
func (m *Layer) unpackModule(arg string) (string, error) {
	if strings.HasPrefix(strings.ReplaceAll(arg, `\`, "/"), libPrefix+"/") && !m.opts.TestMode {
		return "", fmt.Errorf("%s: %v", arg, errOutside)
	}
	data, err := m.readFile(arg)
	if err != nil {
		return "", fmt.Errorf("%s: %v", arg, err)
	}
	a, err := mpkg.ReadArchive(path.Base(strings.ReplaceAll(arg, `\`, "/")), data)
	if err != nil {
		return "", fmt.Errorf("%s: %v", arg, err)
	}
	dir := HomeDir + "/" + a.Name
	f, rel, err := m.resolveW(dir)
	if err != nil {
		return "", fmt.Errorf("%s: %v", arg, err)
	}
	mkdirAll(f, rel)
	for name, b := range a.Files {
		if !mpkg.SafePath(name) {
			continue
		}
		fp := rel + "/" + name
		if d := path.Dir(fp); d != rel {
			mkdirAll(f, d)
		}
		if strings.HasSuffix(name, "/") {
			continue
		}
		if err := f.WriteFile(fp, b); err != nil {
			return "", fmt.Errorf("%s: %v", arg, err)
		}
	}
	return f.Real(rel)
}
