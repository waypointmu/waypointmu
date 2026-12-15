// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Running linked packages (gmcpkg part III 7.8, GMCP+ SPEC.3 3.2.25). gmcpkg says whether two
// are linked; here a dependent's code reaches its dependency's, and a look package's entry runs
// only while its look is in use. Nothing here hands over permissions, settings or storage: a call
// runs in the dependency's own sandbox, and a loaded module in the caller's.

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gmcpkg/gmcpplus"
)

// Linked is what a package's code reaches of the packages it is linked to; lang/lua and lang/js
// take it with a package (their PackageInfo.Linked).
type Linked interface {
	// Exports names the functions of a linked dependency's running entry ("@<id>").
	Exports(id string) ([]string, error)
	// Call calls one, in the dependency's sandbox, with copies of data in and out.
	Call(id, name string, args []any) (any, error)
	// Module is "@<id>/<path>": a module of the dependency, to run in the caller's sandbox.
	Module(id, path string) ([]byte, error)
}

// LinkedExporter is a Target that gives a package's exports to the packages linked to it.
type LinkedExporter interface {
	// ExportNames names them, without start; ErrNotRunning while the entry has not started.
	ExportNames(world, id string) ([]string, error)
	// CallLinkedExport calls one; ErrNoExport for any other name.
	CallLinkedExport(world, id, name string, args []any) (any, error)
}

// linkCache holds what gmcpkg said, until what is installed changes.
type linkCache struct {
	gen     uint64
	links   map[string][]gmcpkg.Link
	look    map[string]bool
	secrets map[string]bool // whether a package declares a secret setting
	// presented is what Presented answered for a world: loading a package verifies it and
	// everything it needs, which in a browser is thousands of file operations.
	presented map[string][]gmcpkg.Loaded
}

func (m *Manager) cache() *linkCache {
	m.stdRecords() // reads the state again if it changed
	m.std.mu.Lock()
	gen := m.std.gen
	m.std.mu.Unlock()
	if m.links.links == nil || m.links.gen != gen {
		m.links = linkCache{gen: gen, links: map[string][]gmcpkg.Link{}, look: map[string]bool{}, secrets: map[string]bool{}, presented: map[string][]gmcpkg.Loaded{}}
	}
	return &m.links
}

func (m *Manager) stdLinks(world, id string) []gmcpkg.Link {
	if len(m.stdRecords()) == 0 {
		return nil
	}
	c, k := m.cache(), stdRunKey(world, id)
	if l, ok := c.links[k]; ok {
		return l
	}
	g, err := m.Std()
	if err != nil {
		return nil
	}
	l, err := g.Links(world, id)
	if err != nil {
		return nil // not installed, or damaged: nothing is shared
	}
	c.links[k] = l
	return l
}

// linkedTo reports whether dependent is linked to dependency now.
func (m *Manager) linkedTo(world, dependent, dependency string) bool {
	return slices.ContainsFunc(m.stdLinks(world, dependent), func(l gmcpkg.Link) bool { return l.ID == dependency && l.Linked })
}

// LinkedDeps lists the world packages id is linked to in a world now, in the order it requires
// them. It checks the link again; the presentation asks when it loads a package.
func (m *Manager) LinkedDeps(world, id string) []string {
	delete(m.cache().links, stdRunKey(world, id))
	return m.linkedDeps(world, id)
}

// ReadLinkedDeps lists the packages of other publishers that id may only read in a world now:
// the bases that list its kind as buildable (gmcpkg Link.ReadOnly).
func (m *Manager) ReadLinkedDeps(world, id string) []string {
	var out []string
	for _, l := range m.stdLinks(world, id) {
		if !l.ReadOnly {
			continue
		}
		if r, ok := m.stdGet(world, l.ID); ok && (r.Kind == "world" || r.Kind == "library") {
			out = append(out, l.ID)
		}
	}
	return out
}

func (m *Manager) linkedDeps(world, id string) []string {
	var out []string
	for _, l := range m.stdLinks(world, id) {
		if !l.Linked {
			continue
		}
		if r, ok := m.stdGet(world, l.ID); ok && r.Kind == "world" {
			out = append(out, l.ID)
		}
	}
	return out
}

// LinkWarnings are gmcpkg's words for the player about what id requires of its own namespace
// and is not linked to.
func (m *Manager) LinkWarnings(world, id string) []string {
	var out []string
	for _, l := range m.stdLinks(world, id) {
		if l.Warning != "" {
			out = append(out, l.Warning)
		}
	}
	return out
}

// isLook reports a look package with code: a world package with a <look> that is linked to a
// GMCP+ package. Its entry runs only while its look is selected.
func (m *Manager) isLook(world, id string) bool {
	r, ok := m.stdGet(world, id)
	if !ok || r.Kind != "world" || r.Entry == nil || world == "" {
		return false
	}
	c, k := m.cache(), stdRunKey(world, id)
	if v, ok := c.look[k]; ok {
		return v
	}
	v := m.declaresLook(world, id) && slices.ContainsFunc(m.linkedDeps(world, id), func(dep string) bool {
		_, gplus := m.gmcpProfile(world, dep)
		return gplus
	})
	c.look[k] = v
	return v
}

// gmcpProfile is the folder and profile file of an installed GMCP+ package.
func (m *Manager) gmcpProfile(world, id string) ([2]string, bool) {
	g, err := m.Std()
	if err != nil {
		return [2]string{}, false
	}
	l, err := g.Load(world, id)
	if err != nil || !IsGMCPPlus(l.Manifest) {
		return [2]string{}, false
	}
	return [2]string{l.Dir, l.Manifest.Profiles[gmcpplus.Profile].File}, true
}

func (m *Manager) declaresLook(world, id string) bool {
	p, ok := m.gmcpProfile(world, id)
	if !ok {
		return false
	}
	g, err := readProfile(p[0], p[1])
	return err == nil && g.Look != nil
}

// SelectLook is the presentation saying a look package became the one in use in a world, or
// stopped being it. On: its entry starts afresh. Off: it stops, keeping its storage.
func (m *Manager) SelectLook(world, id string, on bool) error {
	k := stdRunKey(world, id)
	if !on {
		delete(m.selected, k)
		if m.isLook(world, id) {
			m.stdStop(world, id, false)
		}
		return nil
	}
	if m.selected == nil {
		m.selected = map[string]bool{}
	}
	m.selected[k] = true
	r, ok := m.stdGet(world, id)
	if !ok || r.Entry == nil {
		return nil
	}
	g, err := m.Std()
	if err != nil {
		return err
	}
	if l, err := g.Load(world, id); err != nil || !l.RunsCode {
		return nil // the player was told when it was installed; its screens work without code
	}
	return m.stdStart(world, id, nil)
}

// startDeps starts the packages id is linked to, which run before it. t is the Lua state of an
// attach under way, nil otherwise.
func (m *Manager) startDeps(world, id string, t Target) {
	for _, dep := range m.linkedDeps(world, id) {
		r, ok := m.stdGet(world, dep)
		if !ok || r.Entry == nil || m.stdIsLoaded(world, dep) {
			continue
		}
		if a := r.Worlds[world]; r.Disabled || a.Active != nil && !*a.Active || stdOffForLimits(a) {
			continue
		}
		if err := m.stdStart(world, dep, t); err != nil {
			m.logf(world, "%% package %s: %v", dep, err) // the dependent's calls to it fail
		}
	}
}

// held reports that a package is not to be started now: a look package that is not selected, or a
// dependent whose dependency has not finished starting (it is started when that has).
func (m *Manager) held(world, id string, t Target) bool {
	m.startDeps(world, id, t) // a look package's dependency runs whether or not its look is chosen
	if m.isLook(world, id) && !m.selected[stdRunKey(world, id)] {
		return true
	}
	for _, dep := range m.linkedDeps(world, id) {
		if !m.stdIsLoaded(world, dep) {
			continue
		}
		if e, ok := m.exporter(world, dep); ok {
			if _, err := e.ExportNames(world, dep); errors.Is(err, ErrNotRunning) {
				if m.waiting == nil {
					m.waiting = map[string]bool{}
				}
				m.waiting[stdRunKey(world, id)] = true
				return true
			}
		}
	}
	return false
}

// resume starts what waited for a dependency in a world.
func (m *Manager) resume(world string) {
	var ids []string
	for k := range m.waiting {
		if w, id, _ := strings.Cut(k, "\x00"); w == world {
			delete(m.waiting, k)
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	for _, id := range ids {
		if err := m.stdStart(world, id, nil); err != nil {
			m.logf(world, "%% package %s: %v", id, err)
		}
	}
}

func (m *Manager) exporter(world, id string) (LinkedExporter, bool) {
	var t Target
	switch m.stdLoaded[stdRunKey(world, id)] {
	case "lua":
		t = m.target(world)
	case "js":
		t = m.jsTarget(world)
	}
	e, ok := t.(LinkedExporter)
	return e, ok
}

// CallLinked calls a function the running entry of dependency exports, for dependent, which must
// be linked to it. It runs as the dependency. ErrNoExport when it has none or its code does not
// run, ErrNotRunning while it is still starting.
func (m *Manager) CallLinked(world, dependent, dependency, name string, args []any) (any, error) {
	if !m.linkedTo(world, dependent, dependency) {
		return nil, &gmcpkg.NotLinkedError{Dependent: dependent, ID: dependency, Reason: gmcpkg.LinkNotDeclared}
	}
	if name == "start" {
		return nil, ErrNoExport
	}
	e, ok := m.exporter(world, dependency)
	if !ok {
		return nil, ErrNoExport
	}
	args, err := CopyData(args)
	if err != nil {
		return nil, err
	}
	v, err := e.CallLinkedExport(world, dependency, name, args)
	if err != nil {
		return nil, err
	}
	if m.HoldsSecret(world, dependency, v) {
		return nil, fmt.Errorf("%s: %s returned the value of a secret setting, which is not passed on", dependency, name)
	}
	return v, nil
}

// CopyData is a copy of values that cross between packages: JSON data and nothing else.
func CopyData(args []any) ([]any, error) {
	b, err := json.Marshal(args)
	if err != nil {
		return nil, fmt.Errorf("only data passes between packages: %w", err)
	}
	if len(b) > maxLinkedData {
		return nil, errors.New("too much data to pass between packages")
	}
	out := []any{}
	if len(args) == 0 {
		return out, nil
	}
	return out, json.Unmarshal(b, &out)
}

// maxLinkedData bounds what one call passes: a screen's data, which published documents (256
// KiB each) are part of.
const maxLinkedData = 4 << 20

// HoldsSecret reports whether a value contains the value of a secret setting of the package: it
// is not to be published or returned to another one.
func (m *Manager) HoldsSecret(world, id string, v any) bool {
	if _, ok := m.stdGet(world, id); !ok {
		return false
	}
	c, k := m.cache(), stdRunKey(world, id)
	if has, known := c.secrets[k]; known && !has {
		return false
	}
	g, err := m.Std()
	if err != nil {
		return false
	}
	settings, err := g.Settings(world, id)
	if err != nil {
		return false
	}
	var secrets []string
	declares := false
	for _, s := range settings {
		if !s.Secret {
			continue
		}
		declares = true
		x, err := g.SettingFor(world, id, s.Key)
		// a short value would match by chance
		if t, ok := x.(string); err == nil && ok && len(t) >= 4 {
			secrets = append(secrets, t)
		}
	}
	c.secrets[k] = declares
	return len(secrets) > 0 && contains(v, secrets, 0)
}

func contains(v any, secrets []string, depth int) bool {
	if depth > 32 {
		return false
	}
	switch x := v.(type) {
	case string:
		return slices.ContainsFunc(secrets, func(s string) bool { return strings.Contains(x, s) })
	case []any:
		return slices.ContainsFunc(x, func(e any) bool { return contains(e, secrets, depth+1) })
	case map[string]any:
		for k, e := range x {
			if contains(k, secrets, depth+1) || contains(e, secrets, depth+1) {
				return true
			}
		}
	}
	return false
}

// stdLinked is Linked for an installed package in a world.
type stdLinked struct {
	m         *Manager
	world, id string
}

func (l stdLinked) code(dependency string) (*gmcpkg.LinkedCode, error) {
	g, err := l.m.Std()
	if err != nil {
		return nil, err
	}
	return g.LinkedCode(l.world, l.id, dependency)
}

// Exports implements Linked.
func (l stdLinked) Exports(id string) ([]string, error) {
	if !l.m.linkedTo(l.world, l.id, id) {
		_, err := l.code(id) // says why
		if err == nil {
			err = &gmcpkg.NotLinkedError{Dependent: l.id, ID: id, Reason: gmcpkg.LinkNotDeclared}
		}
		return nil, err
	}
	e, ok := l.m.exporter(l.world, id)
	if !ok {
		return nil, fmt.Errorf("%s: %w", id, ErrNotRunning)
	}
	return e.ExportNames(l.world, id)
}

// Call implements Linked.
func (l stdLinked) Call(id, name string, args []any) (any, error) {
	v, err := l.m.CallLinked(l.world, l.id, id, name, args)
	if err != nil {
		return nil, fmt.Errorf("%s.%s: %w", id, name, err)
	}
	return v, nil
}

// Dirs are the folders of the packages this one is linked to (and of those it may only read): a 3D view may name
// their models.
func (l stdLinked) Dirs() []string {
	var out []string
	ids := append(l.m.LinkedDeps(l.world, l.id), l.m.ReadLinkedDeps(l.world, l.id)...)
	// a library of its own publisher that it requires: files only (art, models), nothing to call
	for _, link := range l.m.stdLinks(l.world, l.id) {
		if r, ok := l.m.stdGet(l.world, link.ID); ok && link.Linked && r.Kind == "library" {
			ids = append(ids, link.ID)
		}
	}
	for _, id := range ids {
		if r, ok := l.m.stdGet(l.world, id); ok {
			if d := l.m.stdFiles(r); d != "" {
				out = append(out, d)
			}
		}
	}
	return out
}

// LibraryDir is the folder of a library this package requires and is linked to, whose files its code
// may read as "@<id>/<path>" (wm.LibraryFiles). It asks gmcpkg's links each time they change.
func (l stdLinked) LibraryDir(id string) (string, bool) {
	for _, link := range l.m.stdLinks(l.world, l.id) {
		if link.ID != id || !link.Linked && !link.ReadOnly {
			continue
		}
		if r, ok := l.m.stdGet(l.world, id); ok && r.Kind == "library" {
			if d := l.m.stdFiles(r); d != "" {
				return d, true
			}
		}
	}
	return "", false
}

// Module implements Linked.
func (l stdLinked) Module(id, path string) ([]byte, error) {
	c, err := l.code(id)
	if err != nil {
		return nil, err
	}
	_, src, err := c.Module(path)
	return src, err
}
