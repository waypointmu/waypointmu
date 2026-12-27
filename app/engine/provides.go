// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// provides.go: a package is a set of widgets with preferences over other widgets. It lists them in
// its manifest under attributes.provides (docs/guide/writing/package-defaults.md):
//
//	"attributes": {"provides": [{"role": "chat", "window": "mf-comms", "title": "Comms",
//	  "handles": ["comm.channel"], "insteadOf": ["c/waypointmu/waypoint-chat"]}]}
// What the player is shown of each widget is in attributes["waypointmu-client"].widgets: a list of
// attributes.widget descriptors, each with the window it is (declaredPanels merges the two).
//
// (The top-level "provides" member is the standard's, for libraries.) The core widgets declare their
// role in the same shape (coreProvides, or their own manifest). One package owns a role in a world:
// the player's choice, else the world package, else the core package, else the package that alone
// offers it. No package is ever switched off.

import (
	"encoding/json"
	"fmt"
	"io"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/ui/pkglayout"
	"github.com/waypointmu/waypointmu/widgetset"
)

const corePrefix = "c/waypointmu/"

type provide struct {
	Role   string `json:"role"`
	Window string `json:"window"`
	Title  string `json:"title,omitempty"` // or "name", as attributes.widget has it
	// what the Widget Manager shows of it, checked as attributes.widget's are
	Name        string `json:"name,omitempty"`
	Icon        string `json:"icon,omitempty"`
	Region      string `json:"region,omitempty"`
	Description string `json:"description,omitempty"`
	ID          string `json:"id,omitempty"`
	From        struct {
		Plugin string `json:"plugin,omitempty"` // the part of the package it came from
	} `json:"source,omitzero"`
	Handles   []string `json:"handles,omitempty"`   // the game messages it shows
	InsteadOf []string `json:"insteadOf,omitempty"` // package ids it is preferred over
	source    string   // "platform": the package uses the client's widget here
}

// coreProvides is what the client's own widgets provide.
var coreProvides = map[string]provide{
	corePrefix + "waypoint-chat":   {Role: "chat", Window: "win:waypoint-chat", Title: "Chat", Handles: []string{"Comm.Channel.Text"}},
	corePrefix + "waypoint-room":   {Role: "room", Window: "win:waypoint-room", Title: "Room", Handles: []string{"Room.Info"}},
	corePrefix + "waypoint-mapper": {Role: "map", Window: "win:map", Title: "Map", Handles: []string{"Room.Info", "Room.Map"}},
	corePrefix + "waypoint-vitals": {Role: "vitals", Window: "win:waypoint-vitals", Title: "Vitals", Handles: []string{"Char.Vitals"}},
}

// roleDecl is one running package and what it declares.
type roleDecl struct {
	ID       string
	Kind     string // the manifest's: "world" for a world package
	Provides []byte // the manifest's attributes.provides
	Takeover []byte // the takeover.json of a package made before provides
	Record   gmcpkg.Installed
}

// parsed is what the package provides; entries that say too little are left out.
func (d roleDecl) parsed() []provide {
	var out []provide
	var listed []json.RawMessage
	if len(d.Provides) > 0 && len(d.Provides) <= takeoverMaxBytes && json.Unmarshal(d.Provides, &listed) == nil {
		for _, raw := range listed {
			var p provide
			if json.Unmarshal(raw, &p) != nil {
				continue
			}
			if p.Name != "" {
				p.Title = p.Name
			}
			var w struct {
				When json.RawMessage `json:"when"`
			}
			_ = json.Unmarshal(raw, &w)
			named, err := json.Marshal(map[string]any{"name": p.Title, "icon": p.Icon, "region": p.Region, "when": w.When})
			if err != nil {
				continue
			}
			a, ok := widgetset.ParseAuthor(named)
			if !ok {
				continue
			}
			p.Title, p.Name, p.Icon, p.Region = a.Name, "", a.Icon, a.Region
			if len(p.Description) > 500 {
				p.Description = ""
			}
			p.Role = strings.ToLower(strings.TrimSpace(p.Role))
			p.Window = strings.TrimPrefix(strings.TrimSpace(p.Window), "win:")
			if p.Role == "" || len(p.Role) > 32 || p.Window == "" || len(p.Window) > 200 || len(out) >= takeoverMaxPanel {
				continue
			}
			p.Window = "win:" + p.Window
			if p.Title == "" {
				p.Title = p.Role
			}
			if len(p.Handles) > 64 {
				p.Handles = p.Handles[:64]
			}
			// naming the client's own window is using it
			if d.ID != corePrefix+"waypoint-"+p.Role && p.Window == builtinPanels[p.Role].window {
				p.source = "platform"
			}
			out = append(out, p)
		}
	} else if len(d.Takeover) > 0 {
		for _, p := range parseTakeover(d.Takeover) {
			q := provide{Role: p.Role, Window: p.Window, Title: p.Title}
			if p.Source == "platform" {
				q.source = p.Source
			}
			out = append(out, q)
		}
	} else if p, ok := coreProvides[d.ID]; ok {
		return []provide{p}
	}
	// a role the package takes from the client is not also its own to claim
	platform := map[string]bool{}
	for _, p := range out {
		platform[p.Role] = platform[p.Role] || p.source == "platform"
	}
	for i, p := range out {
		if platform[p.Role] && p.source != "platform" {
			out[i].Role = "other"
		}
	}
	return out
}

// roleDecls are the declarations of the packages that run in world, and of also (one still
// starting).
func (e *Engine) roleDecls(world, also string) []roleDecl {
	if e.roleSource != nil {
		return e.roleSource(world, also)
	}
	m := e.pkgManager()
	ids := m.Running(world)
	if also != "" && !slices.Contains(ids, also) {
		ids = append(ids, also)
	}
	var out []roleDecl
	for _, id := range ids {
		d := roleDecl{ID: id}
		if r, ok := m.PackageRecord(world, id); ok {
			d.Kind, d.Record = r.Kind, r
			d.Provides = declaredPanels(r.Attributes)
		}
		if dir, ok := m.PackageFiles(world, id); ok {
			d.Takeover = readDecl(filepath.Join(dir, takeoverName))
		}
		out = append(out, d)
	}
	return out
}

// declaredPanels is one list of what a manifest says of its widgets: the client's "widgets"
// descriptors, filled out from "provides", then what only "provides" names (the client's own map,
// say). nil when it says nothing.
func declaredPanels(attrs map[string]any) json.RawMessage {
	var out []map[string]any
	at := map[string]int{} // window -> its place in out
	add := func(list any) {
		l, _ := list.([]any)
		for _, v := range l {
			m, ok := v.(map[string]any)
			if !ok {
				continue
			}
			w, _ := m["window"].(string)
			w = strings.TrimPrefix(w, "win:")
			i, seen := at[w]
			if !seen {
				at[w] = len(out)
				out = append(out, maps.Clone(m))
				continue
			}
			for k, x := range m {
				if _, has := out[i][k]; !has {
					out[i][k] = x
				}
			}
		}
	}
	own, _ := attrs["waypointmu-client"].(map[string]any)
	add(own["widgets"])
	add(attrs["widgets"])
	add(attrs["provides"])
	if out == nil {
		return nil
	}
	b, err := json.Marshal(out)
	if err != nil {
		return nil
	}
	return b
}

// readDecl reads a small file; nil when there is none.
func readDecl(path string) []byte {
	f, err := os.Open(path)
	if err != nil {
		return nil
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, 4*takeoverMaxBytes))
	if err != nil {
		return nil
	}
	return b
}

type roleResult struct {
	winner  map[string]string   // role -> package; none while two wait for the player's pick
	offered map[string][]string // role -> the packages that offer it, in the order they run
	ids     []string
}

func (r roleResult) runs(id string) bool { return slices.Contains(r.ids, id) }

// resolveRoles gives each role its one owner. "platform" entries and "other" claim nothing.
func resolveRoles(decls []roleDecl, chosen map[string]string) roleResult {
	res := roleResult{winner: map[string]string{}, offered: map[string][]string{}}
	rank := map[string]map[string]int{}
	insteadOf := map[string]map[string][]string{}
	for _, d := range decls {
		res.ids = append(res.ids, d.ID)
		for _, p := range d.parsed() {
			if p.source == "platform" || p.Role == "other" {
				continue
			}
			n := 0 // another package: it only adds, unless alone
			switch {
			case strings.HasPrefix(d.ID, corePrefix):
				n = 1 // whatever kind its manifest says it is
			case d.Kind == "world":
				n = 2
			}
			if rank[p.Role] == nil {
				rank[p.Role], insteadOf[p.Role] = map[string]int{}, map[string][]string{}
			}
			if _, seen := rank[p.Role][d.ID]; !seen {
				res.offered[p.Role] = append(res.offered[p.Role], d.ID)
			}
			rank[p.Role][d.ID] = n
			insteadOf[p.Role][d.ID] = append(insteadOf[p.Role][d.ID], p.InsteadOf...)
		}
	}
	for role, ids := range res.offered {
		if c := chosen[role]; slices.Contains(ids, c) {
			res.winner[role] = c
			continue
		}
		var best []string
		top := -1
		for _, id := range ids {
			n := rank[role][id]
			// naming a core widget raises a package that is not a world's above it
			if n == 0 && slices.ContainsFunc(insteadOf[role][id], func(o string) bool { return rank[role][o] == 1 }) {
				n = 2
			}
			if n > top {
				best, top = []string{id}, n
			} else if n == top {
				best = append(best, id)
			}
		}
		if len(best) > 1 { // one that names the others settles it
			named := slices.DeleteFunc(slices.Clone(best), func(id string) bool {
				return slices.ContainsFunc(best, func(o string) bool { return o != id && slices.Contains(insteadOf[role][o], id) })
			})
			if len(named) > 0 {
				best = named
			}
		}
		if len(best) == 1 {
			res.winner[role] = best[0]
		}
	}
	return res
}

// roleChoices is what the player picked in a world, and what was done once.
type roleChoices struct {
	Chosen map[string]string `json:"chosen,omitempty"`
	Told   map[string]bool   `json:"told,omitempty"`
	Opened map[string]bool   `json:"opened,omitempty"` // messages a core widget was opened for
}

func (e *Engine) roleChoicesPath(world string) string {
	return strings.TrimSuffix(e.layoutsPath(world), ".json") + ".roles"
}

func (e *Engine) loadRoleChoices(world string) roleChoices {
	c := roleChoices{}
	if e.data != "" {
		_ = json.Unmarshal(readDecl(e.roleChoicesPath(world)), &c)
	}
	if c.Chosen == nil {
		c.Chosen = map[string]string{}
	}
	if c.Told == nil {
		c.Told = map[string]bool{}
	}
	if c.Opened == nil {
		c.Opened = map[string]bool{}
	}
	return c
}

func (e *Engine) saveRoleChoices(world string, c roleChoices) error {
	if e.data == "" {
		return nil
	}
	b, err := json.Marshal(c)
	if err != nil {
		return err
	}
	path := e.roleChoicesPath(world)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	return os.WriteFile(path, b, 0o600)
}

// PackageScreen is one package running in a world, with the widgets it provides (none declared:
// the window lists the ones it opens).
type PackageScreen struct {
	Package     string              `json:"package"`
	Title       string              `json:"title,omitempty"`
	Version     string              `json:"version,omitempty"`
	Description string              `json:"description,omitempty"`
	Source      string              `json:"source,omitempty"`
	Permissions []gmcpkg.Permission `json:"permissions,omitempty"`
	Panels      []provide           `json:"panels"`
}

// RoleState is who owns a role here: Owner is empty while the player has to pick.
type RoleState struct {
	Role      string   `json:"role"`
	Owner     string   `json:"owner,omitempty"`
	Providers []string `json:"providers"`
}

// packageScreens are the widgets provided in world and the roles with their owners. Loop only.
func (e *Engine) packageScreens(world string) ([]PackageScreen, []RoleState) {
	decls := e.roleDecls(world, "")
	res := resolveRoles(decls, e.loadRoleChoices(world).Chosen)
	var screens []PackageScreen
	for _, d := range decls {
		if strings.HasPrefix(d.ID, corePrefix) {
			continue // the Manager lists the client's own widgets itself
		}
		r := d.Record
		source := r.Source
		if r.Local {
			source = "a file on this computer"
		}
		list := d.parsed()
		if list == nil {
			list = []provide{}
		}
		screens = append(screens, PackageScreen{Package: d.ID, Title: r.Title, Version: r.Version, Description: r.Description,
			Source: source, Permissions: r.Permissions, Panels: list})
	}
	var roles []RoleState
	for role, ids := range res.offered {
		roles = append(roles, RoleState{Role: role, Owner: res.winner[role], Providers: ids})
	}
	slices.SortFunc(roles, func(a, b RoleState) int { return strings.Compare(a.Role, b.Role) })
	e.tellUnpicked(world, roles)
	return screens, roles
}

// tellUnpicked says once that two packages offer a role and how to pick.
func (e *Engine) tellUnpicked(world string, roles []RoleState) {
	c := e.loadRoleChoices(world)
	for _, r := range roles {
		if r.Owner != "" || len(r.Providers) < 2 || c.Told[r.Role] {
			continue
		}
		c.Told[r.Role] = true
		if e.saveRoleChoices(world, c) == nil {
			e.worldNote(world, fmt.Sprintf("%% %s is offered by %s: pick one in the Widget Manager, or /widget use %s PACKAGE.", r.Role, strings.Join(r.Providers, " and "), r.Role))
		}
	}
}

// chooseRole is the player's pick of who owns a role in world: its windows open where the others'
// were, and the others close. Loop only.
func (e *Engine) chooseRole(world, role, pkg string) error {
	decls := e.roleDecls(world, "")
	if !slices.Contains(resolveRoles(decls, nil).offered[role], pkg) {
		return fmt.Errorf("%s does not offer %s here", pkg, role)
	}
	c := e.loadRoleChoices(world)
	c.Chosen[role] = pkg
	if err := e.saveRoleChoices(world, c); err != nil {
		return err
	}
	var to, from []string
	for _, d := range decls {
		for _, p := range d.parsed() {
			if p.Role != role || p.source == "platform" {
				continue
			}
			if d.ID == pkg {
				to = append(to, p.Window)
			} else {
				from = append(from, p.Window)
			}
		}
	}
	current := []byte(e.widgetsOf(world))
	if len(current) == 0 {
		current = []byte(`{"v":1,"mode":"snap","root":{"kind":"text"},"floats":{},"closed":[],"collapsed":[],"input":"full"}`)
	}
	next, ok := swapWindows(current, from, to)
	if !ok {
		return nil
	}
	return e.writeWidgets(world, next)
}

// swapWindows closes the windows from and opens the windows to, the first of them in the place of
// the first closed one that had a place.
func swapWindows(layout []byte, from, to []string) (json.RawMessage, bool) {
	var l map[string]any
	if len(to) == 0 || json.Unmarshal(layout, &l) != nil {
		return nil, false
	}
	var regions []map[string]any
	var walk func(v any)
	walk = func(v any) {
		n, ok := v.(map[string]any)
		if !ok {
			return
		}
		if n["kind"] == "region" {
			regions = append(regions, n)
		}
		kids, _ := n["kids"].([]any)
		for _, k := range kids {
			walk(k)
		}
	}
	walk(l["root"])
	placed := slices.ContainsFunc(regions, func(n map[string]any) bool {
		tabs, _ := n["tabs"].([]any)
		return slices.Contains(tabs, any(to[0]))
	})
	for _, n := range regions {
		tabs, _ := n["tabs"].([]any)
		for i, t := range tabs {
			if id, _ := t.(string); !placed && slices.Contains(from, id) {
				tabs[i], placed = to[0], true
				n["active"] = to[0]
			}
		}
	}
	closed := []any{}
	list, _ := l["closed"].([]any)
	for _, c := range list {
		if id, _ := c.(string); !slices.Contains(to, id) {
			closed = append(closed, id)
		}
	}
	for _, id := range from {
		if !slices.Contains(closed, any(id)) {
			closed = append(closed, id)
		}
	}
	l["closed"] = closed
	out, err := json.Marshal(l)
	return out, err == nil
}

// handles says whether a list of message names has name. Comm.Channel.Text is not comm.channel:
// games differ in which they send.
func handles(list []string, name string) bool {
	return slices.ContainsFunc(list, func(h string) bool { return strings.EqualFold(h, name) })
}

// providesMessage opens a core widget another took the place of, the first time the game sends a
// message the core one shows and the preferred one does not say it does. Loop only.
func (e *Engine) providesMessage(world, name string) {
	if e.data == "" {
		return
	}
	// only a message some core widget shows is looked at further
	var cores []string
	for pkg, p := range coreProvides {
		if handles(p.Handles, name) {
			cores = append(cores, pkg)
		}
	}
	if len(cores) == 0 {
		return
	}
	world = e.attKey(world)
	c := e.loadRoleChoices(world)
	key := strings.ToLower(name)
	if c.Opened[key] {
		return
	}
	decls := e.roleDecls(world, "")
	res := resolveRoles(decls, c.Chosen)
	for _, core := range cores {
		p := coreProvides[core]
		owner := res.winner[p.Role]
		// a role the player picked is theirs: nothing reopens against it
		if owner == "" || owner == core || c.Chosen[p.Role] != "" || !res.runs(core) {
			continue
		}
		var theirs []string
		for _, d := range decls {
			for _, q := range d.parsed() {
				if d.ID == owner && q.Role == p.Role {
					theirs = append(theirs, q.Handles...)
				}
			}
		}
		// one that lists nothing is taken to show all of its part
		if len(theirs) == 0 || handles(theirs, name) {
			continue
		}
		if back, ok := pkglayout.Reopen([]byte(e.widgetsOf(world)), []string{p.Window}); ok {
			c.Opened[key] = true
			if e.saveRoleChoices(world, c) == nil {
				_ = e.writeWidgets(world, back)
			}
		}
	}
}

// listProvided prints the widgets packages provide in world (/widget list, the terminal's Widget
// Manager) and says how many lines it took.
func (e *Engine) listProvided(world string) int {
	world = e.attKey(world)
	screens, roles := e.packageScreens(world)
	lines := 0
	for _, s := range screens {
		if len(s.Panels) == 0 {
			continue
		}
		e.echo("% " + s.Package + " provides:")
		lines++
		for _, p := range s.Panels {
			if p.source == "platform" {
				continue // the client's own, listed above
			}
			note := ""
			for _, r := range roles {
				switch {
				case r.Role != p.Role:
				case r.Owner == "":
					note = "; " + r.Role + ": not picked yet"
				case r.Owner != s.Package:
					note = "; " + r.Role + " is " + r.Owner + "'s here"
				case len(r.Providers) > 1:
					note = "; " + r.Role + ", instead of " + strings.Join(slices.DeleteFunc(slices.Clone(r.Providers), func(id string) bool { return id == s.Package }), ", ")
				}
			}
			e.echo(fmt.Sprintf("%%   %s (%s)%s", p.Title, strings.TrimPrefix(p.Window, "win:"), note))
			lines++
		}
	}
	return lines
}

// useCommand is /widget use ROLE PACKAGE ("ours" for the client's own).
func (e *Engine) useCommand(world string, args []string, typed func() bool) int {
	if len(args) != 2 {
		e.echo("% /widget use ROLE PACKAGE   (ours: the client's own). /widget list shows the roles.")
		return 1
	}
	if !typed() {
		e.echo("% /widget use: only you can pick which widgets you see")
		return 1
	}
	role, pkg := strings.ToLower(args[0]), args[1]
	if strings.EqualFold(pkg, "ours") {
		pkg = builtinPanels[role].pkg
	}
	if err := e.chooseRole(e.attKey(world), role, pkg); err != nil {
		e.echo("% /widget use: " + err.Error())
		return 1
	}
	e.echo("% " + role + " here is " + pkg + "'s.")
	return 1
}
