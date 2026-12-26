// SPDX-License-Identifier: GPL-3.0-or-later

package headless

// Several packages at once, and the links between them. A client asks gmcpkg whether two
// installed packages are linked; a preview of source folders applies the developer-mode rule:
// one namespace and a declared requirement whose range the other's version meets.

import (
	"errors"
	"fmt"
	"os"
	"slices"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/lang/lua"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/ui/wm"
)

type loadedPack struct {
	info    Info
	f       found
	main    bool
	running bool
	also    []string // the languages of the entry's also scripts that run
	reads   []string // linked libraries of files: nothing to call, their models may be named
}

// look reports a look package with code, whose entry runs only while it is selected.
func (p *loadedPack) look() bool {
	return p.f.manifest.Kind == "world" && p.info.Look != "" && len(p.info.Linked) > 0 && p.f.entry != nil
}

// findAll reads the package and those beside it, ordered so that a dependency comes before what
// requires it.
func (h *Host) findAll(s Spec) ([]*loadedPack, error) {
	specs := append([]Spec{s}, s.With...)
	var packs []*loadedPack
	for i, one := range specs {
		f, err := h.find(one)
		if err != nil {
			return nil, err
		}
		id := f.manifest.ID
		if slices.ContainsFunc(packs, func(p *loadedPack) bool { return p.info.ID == id }) {
			return nil, fmt.Errorf("headless: %s is given twice", id)
		}
		p := &loadedPack{f: f, main: i == 0, info: Info{ID: id, Version: f.manifest.Version, Dir: f.dir,
			Permissions: append([]string{}, f.allow...), GMCPPlus: mpkg.IsGMCPPlus(f.manifest)}}
		if f.entry != nil {
			p.info.Lang, p.info.Entry = f.entry.Lang, f.entry.File
		}
		if p.info.GMCPPlus {
			look, err := declaredLook(f)
			if err != nil {
				return nil, err
			}
			p.info.Look = look
			// what a connected game would allow its own package
			if f.entry != nil && !slices.Contains(p.info.Permissions, "send") && one.Allow == nil {
				p.info.Permissions = append(p.info.Permissions, "send")
			}
		}
		packs = append(packs, p)
	}
	var out []*loadedPack
	seen := map[*loadedPack]bool{}
	var add func(p *loadedPack)
	add = func(p *loadedPack) {
		if seen[p] {
			return
		}
		seen[p] = true
		for _, n := range p.f.manifest.Requires {
			for _, d := range packs {
				if d.info.ID == n.ID {
					add(d)
				}
			}
		}
		out = append(out, p)
	}
	for _, p := range packs {
		add(p)
	}
	return out, nil
}

func declaredLook(f found) (string, error) {
	set, err := readProfile(f.dir, f.manifest.Profiles[gmcpplus.Profile].File)
	if err != nil {
		return "", err
	}
	if set.GMCP.Look == nil {
		return "", nil
	}
	return set.GMCP.Look.ID, nil
}

// link fills in Info.Linked.
func link(world string, packs []*loadedPack) {
	for _, p := range packs {
		ns := perm.Namespace(p.info.ID)
		for _, n := range p.f.manifest.Requires {
			other := perm.Namespace(n.ID)
			i := slices.IndexFunc(packs, func(d *loadedPack) bool { return d.info.ID == n.ID })
			if i < 0 || n.ID == p.info.ID || other != ns {
				continue
			}
			d := packs[i]
			switch {
			case p.f.links != nil && d.f.links != nil: // both installed: gmcpkg said
				if !slices.ContainsFunc(p.f.links, func(l gmcpkg.Link) bool { return l.ID == n.ID && l.Linked }) {
					continue
				}
			case p.f.installed || d.f.installed:
				continue // a signed release and a folder never link
			case !gmcpkg.InRange(d.info.Version, n.Version):
				continue
			}
			switch d.f.manifest.Kind {
			case "world":
				p.info.Linked = append(p.info.Linked, n.ID)
			case "library":
				p.reads = append(p.reads, n.ID)
			}
		}
	}
}

func (h *Host) pack(id string) *loadedPack {
	for _, p := range h.packs {
		if p.info.ID == id {
			return p
		}
	}
	return nil
}

// act notes whose function runs, so that what it sends is reported as its own.
func (h *Host) act(id string) (done func()) {
	was := h.acting
	h.acting = id
	return func() { h.acting = was }
}

func (h *Host) links(_, pkg string) []string {
	if p := h.pack(pkg); p != nil {
		return p.info.Linked
	}
	return nil
}

func (h *Host) selectLook(_, pkg string, on bool) {
	p := h.pack(pkg)
	if p == nil || !p.look() {
		return
	}
	if !on {
		h.stop(p, false)
		h.report(ReportLog, pkg, "info", "look package stopped")
		return
	}
	if p.running {
		return
	}
	if err := h.start(p); err != nil {
		h.report(ReportLog, pkg, "error", err.Error())
		return
	}
	h.report(ReportLog, pkg, "info", "look package started")
}

func (h *Host) exporter(p *loadedPack) (mpkg.LinkedExporter, bool) {
	if p == nil || !p.running {
		return nil, false
	}
	switch p.info.Lang {
	case "lua":
		if rt, ok := h.lua.Lookup(h.world); ok {
			return luaExports{rt}, true
		}
	case "js":
		if h.js != nil {
			e, ok := h.js.PackageTarget(h.world).(mpkg.LinkedExporter)
			return e, ok
		}
	}
	return nil, false
}

func (h *Host) callLinked(world, pkg, dependency, fn string, args []any) (any, error) {
	if !slices.Contains(h.links(world, pkg), dependency) {
		return nil, fmt.Errorf("%s is not linked to %s", pkg, dependency)
	}
	e, ok := h.exporter(h.pack(dependency))
	if !ok || fn == "start" {
		return nil, mpkg.ErrNoExport
	}
	args, err := mpkg.CopyData(args)
	if err != nil {
		return nil, err
	}
	defer h.act(dependency)()
	return e.CallLinkedExport(world, dependency, fn, args)
}

// headlessLinked is what a package's code reaches of those it is linked to.
type headlessLinked struct {
	h *Host
	p *loadedPack
}

func (l headlessLinked) check(id string) (*loadedPack, error) {
	if !slices.Contains(l.p.info.Linked, id) {
		return nil, fmt.Errorf("%s is not linked to %s", l.p.info.ID, id)
	}
	return l.h.pack(id), nil
}

func (l headlessLinked) Exports(id string) ([]string, error) {
	d, err := l.check(id)
	if err != nil {
		return nil, err
	}
	e, ok := l.h.exporter(d)
	if !ok {
		return nil, fmt.Errorf("%s: %w", id, mpkg.ErrNotRunning)
	}
	return e.ExportNames(l.h.world, id)
}

func (l headlessLinked) Call(id, name string, args []any) (any, error) {
	v, err := l.h.callLinked(l.h.world, l.p.info.ID, id, name, args)
	if errors.Is(err, mpkg.ErrNoExport) || errors.Is(err, gplus.ErrNoFunction) {
		return nil, fmt.Errorf("%s.%s: %w", id, name, mpkg.ErrNoExport)
	}
	return v, err
}

// Dirs are the folders of the packages this one is linked to: a 3D view may name their models.
func (l headlessLinked) Dirs() []string {
	var out []string
	for _, id := range append(slices.Clone(l.p.info.Linked), l.p.reads...) {
		if d := l.h.pack(id); d != nil {
			out = append(out, d.f.dir)
		}
	}
	return out
}

// LibraryDir is the folder of a library of files this package requires (wm.LibraryFiles).
func (l headlessLinked) LibraryDir(id string) (string, bool) {
	if !slices.Contains(l.p.reads, id) {
		return "", false
	}
	d := l.h.pack(id)
	if d == nil {
		return "", false
	}
	return d.f.dir, true
}

func (l headlessLinked) Module(id, path string) ([]byte, error) {
	d, err := l.check(id)
	if err != nil {
		return nil, err
	}
	if l.p.info.Lang == "" {
		return nil, errors.New("a package without code loads none")
	}
	return wm.ReadPackageFile(d.f.dir, path+"."+l.p.info.Lang, wm.MaxPackageRead)
}

func readProfile(dir, profile string) (gmcpplus.Set, error) {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return gmcpplus.Set{}, err
	}
	defer root.Close()
	set, _, err := gmcpplus.Read(root.FS(), profile)
	return set, err
}

// luaExports adapts a world's Lua runtime to mpkg.LinkedExporter.
type luaExports struct{ rt *lua.Runtime }

func (l luaExports) ExportNames(_, id string) ([]string, error) {
	names, err := l.rt.ExportNames("pkg:" + id)
	if errors.Is(err, lua.ErrClosed) {
		return nil, mpkg.ErrNotRunning
	}
	return names, err
}

func (l luaExports) CallLinkedExport(world, id, name string, args []any) (any, error) {
	v, err := l.rt.CallLinked("pkg:"+id, world, name, args)
	if errors.Is(err, lua.ErrNoExport) {
		return nil, mpkg.ErrNoExport
	}
	return v, err
}
