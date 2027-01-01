// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// The world table. The engine leaves it to its host.

package tfe

import (
	"maps"
	"slices"
	"strings"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

func (in *Interp) find(name string) int {
	return slices.IndexFunc(in.worlds, func(w *World) bool { return strings.EqualFold(w.Name, name) })
}

// Worlds are copies of the worlds, the default one first.
func (in *Interp) Worlds() []WorldInfo {
	var out []WorldInfo
	for _, w := range in.worlds {
		if strings.EqualFold(w.Name, "default") {
			out = append([]WorldInfo{*w}, out...)
		} else {
			out = append(out, *w)
		}
	}
	return out
}

func (in *Interp) World(name string) (WorldInfo, bool) {
	if i := in.find(name); i >= 0 && name != "" {
		return *in.worlds[i], true
	}
	return WorldInfo{}, false
}

func validName(n string) bool {
	return n != "" && !strings.ContainsAny(n, " \t\r\n") && !strings.EqualFold(n, "default") && !strings.HasPrefix(n, "(")
}

// put stores a record and tells the host.
func (in *Interp) put(w World) (WorldInfo, bool) {
	if w.Charset == "" {
		if w.Charset = in.e.Var("default_charset"); w.Charset == "" {
			w.Charset = "UTF-8"
		}
		w.DefaultedCharset = w.Charset
	}
	in.rev++
	w.Rev = in.rev
	i := in.find(w.Name)
	if in.worldIDs && w.ID == "" && i < 0 {
		w.ID = in.mintWorldID()
	}
	op := "add"
	if i >= 0 {
		op = "update"
		if w.ID == "" {
			w.ID = in.worlds[i].ID
		}
		in.worlds[i] = &w
	} else {
		in.worlds = append(in.worlds, &w)
	}
	in.notify("world", op, w.Name)
	return w, i >= 0
}

func (in *Interp) notify(kind string, args ...string) {
	if n, ok := in.Host.(Notifier); ok {
		n.Notify(Event{Kind: kind, Args: args})
	}
}

// PutWorld defines or replaces a world, for the application.
func (in *Interp) PutWorld(w WorldInfo) (WorldInfo, error) {
	if !validName(w.Name) && !strings.EqualFold(w.Name, "default") && in.find(w.Name) < 0 {
		return WorldInfo{}, ErrWorldInvalid
	}
	if (w.Host == "") != (w.Port == "") {
		return WorldInfo{}, ErrWorldInvalid
	}
	if old, ok := in.World(w.Name); ok {
		keepDefaulted(&w, old)
	}
	out, _ := in.put(w)
	return out, nil
}

// DefineWorld is addworld(): empty fields leave an existing world's values alone.
func (in *Interp) DefineWorld(w WorldInfo) bool {
	if w.Name == "" || strings.ContainsAny(w.Name, " \t\r\n") {
		in.warn("illegal world name: " + w.Name)
		return false
	}
	if old, ok := in.World(w.Name); ok {
		for _, f := range []struct {
			to   *string
			from string
		}{{&w.Type, old.Type}, {&w.Host, old.Host}, {&w.Port, old.Port}, {&w.Character, old.Character},
			{&w.Password, old.Password}, {&w.MFile, old.MFile}, {&w.SrcHost, old.SrcHost}, {&w.Charset, old.Charset},
			{&w.Link, old.Link}} {
			if *f.to == "" {
				*f.to = f.from
			}
		}
		if w.Opts == nil {
			w.Opts = old.Opts
		}
		keepDefaulted(&w, old)
	}
	in.put(w)
	return true
}

// keepDefaulted keeps a charset known as only defaulted when the application hands a record back
// without saying so (it rebuilt it from its own fields).
func keepDefaulted(w *World, old WorldInfo) {
	if w.DefaultedCharset == "" && w.Charset == old.Charset {
		w.DefaultedCharset = old.DefaultedCharset
	}
}

func (in *Interp) inUse(name string) bool {
	// Any socket that is still up or on its way, not only the first of the world.
	if h, ok := in.Host.(SocketHost); ok {
		for _, f := range h.Sockets() {
			if strings.EqualFold(f.World, name) && f.State < SockZombie {
				return true
			}
		}
	}
	h, ok := in.Host.(WorldHost)
	return ok && h.Connected(name)
}

// DeleteWorld removes a world that is not connected.
func (in *Interp) DeleteWorld(name string) error {
	i := in.find(name)
	switch {
	case strings.EqualFold(name, "default"):
		return ErrWorldInvalid
	case i < 0:
		return ErrWorldNotFound
	case in.inUse(name):
		return ErrWorldInUse
	}
	in.drop(i)
	return nil
}

func (in *Interp) drop(i int) {
	name := in.worlds[i].Name
	in.worlds = slices.Delete(in.worlds, i, i+1)
	in.e.WorldRemoved(name)
	in.notify("world", "remove", name)
}

// WorldClosed forgets a temporary world whose connection has ended.
func (in *Interp) WorldClosed(name string) {
	if i := in.find(name); i >= 0 && in.worlds[i].Temp {
		in.drop(i)
	}
}

// RenameWorld renames a world, also while it is connected.
func (in *Interp) RenameWorld(old, name string) (WorldInfo, error) {
	i := in.find(old)
	switch {
	case i < 0:
		return WorldInfo{}, ErrWorldNotFound
	case !validName(name):
		return WorldInfo{}, ErrWorldInvalid
	}
	if j := in.find(name); j >= 0 && j != i {
		return WorldInfo{}, ErrWorldExists
	}
	w := *in.worlds[i]
	was := w.Name
	in.rev++
	w.Name, w.Rev = name, in.rev
	in.worlds[i] = &w
	if strings.EqualFold(in.world, was) {
		in.world = name
	}
	in.e.WorldRenamed(was, name)
	in.notify("renameworld", was, name)
	return w, nil
}

// WorldDefinitions are the lines /saveworld writes: each world's line, after the ";;; -" lines
// that say what it has no argument for (id, charset, options).
func (in *Interp) WorldDefinitions() []string { return in.e.WorldDefinitions() }

// WorldFile is what a bare /saveworld writes: the body of the WORLDFILE macro.
func (in *Interp) WorldFile() (string, bool) {
	d, ok := in.e.Definition("WORLDFILE")
	p := strings.TrimSpace(d.Body)
	if !ok || p == "" {
		return "", false
	}
	if p == "~" || strings.HasPrefix(p, "~/") {
		p = in.home + p[1:]
	}
	return p, true
}

// readWorldIDs gives the worlds of a just loaded file the ids of its ";;; -i<id>" lines, each
// before its world.
func (in *Interp) readWorldIDs(path string) {
	b, err := in.readFile(path)
	if err != nil || !strings.Contains(string(b), ";;; -i") {
		return
	}
	id := ""
	for l := range strings.SplitSeq(string(b), "\n") {
		l = strings.TrimSpace(l)
		if s, ok := strings.CutPrefix(l, ";;; -i"); ok {
			id = strings.TrimSpace(s)
			continue
		}
		s, ok := strings.CutPrefix(l, `/test addworld("`)
		if !ok {
			continue
		}
		name, _, _ := strings.Cut(s, `"`)
		if i := in.find(name); i >= 0 && id != "" {
			w := *in.worlds[i]
			w.ID = id
			in.worlds[i] = &w
		}
		id = ""
	}
}

// ---- engine.WorldStore ----

func def(w *World) engine.WorldDef {
	d := engine.WorldDef{Name: w.Name, Type: w.Type, Character: w.Character, Password: w.Password, Host: w.Host,
		Port: w.Port, File: w.MFile, SrcHost: w.SrcHost, NoProxy: w.NoProxy, TLS: w.SSL, Echo: w.Echo,
		Temporary: w.Temp, ID: w.ID, Link: w.Link, Charset: w.Charset, DefaultedCharset: w.DefaultedCharset, Game: w.Opts["game_type"],
		DisplayName: w.Opts["name"], Options: maps.Clone(w.Opts)}
	delete(d.Options, "game_type")
	delete(d.Options, "name")
	return d
}

func record(d engine.WorldDef) World {
	w := World{Name: d.Name, Type: d.Type, Character: d.Character, Password: d.Password, Host: d.Host,
		Port: d.Port, MFile: d.File, SrcHost: d.SrcHost, NoProxy: d.NoProxy, SSL: d.TLS, Echo: d.Echo,
		Temp: d.Temporary, ID: d.ID, Link: d.Link, Charset: d.Charset, DefaultedCharset: d.DefaultedCharset, Opts: maps.Clone(d.Options)}
	for k, v := range map[string]string{"game_type": d.Game, "name": d.DisplayName} {
		if v != "" {
			if w.Opts == nil {
				w.Opts = map[string]string{}
			}
			w.Opts[k] = v
		}
	}
	return w
}

func (s seams) HasWorld(name string) bool { return s.in.find(name) >= 0 }

func (s seams) WorldType(name string) string {
	w, _ := s.in.World(name)
	return w.Type
}

func (s seams) WorldList() []engine.WorldDef {
	var out []engine.WorldDef
	for _, w := range s.in.worlds {
		out = append(out, def(w))
	}
	return out
}

func (s seams) AddWorld(d engine.WorldDef) (redefined bool, err error) {
	s.in.inContext(func() { _, redefined = s.in.put(record(d)) })
	return redefined, nil
}

func (s seams) RemoveWorld(name string) (err error) {
	s.in.inContext(func() { err = s.in.DeleteWorld(name) })
	return err
}

func (s seams) RenameWorld(old, name string) (err error) {
	s.in.inContext(func() { _, err = s.in.RenameWorld(old, name) })
	return err
}
