// SPDX-License-Identifier: GPL-3.0-or-later

package gmcp

import (
	"strconv"
	"strings"
)

// supports is an ordered set of Core.Supports entries ("Char 1"), each held by one or more owners
// (a language binding, an extension, the engine). An entry is advertised while any owner holds it.
type supports struct {
	order  []string
	owners map[string]map[string]bool
}

func (s *supports) add(owner, entry string) (isNew bool) {
	if s.owners == nil {
		s.owners = map[string]map[string]bool{}
	}
	o := s.owners[entry]
	if o == nil {
		o = map[string]bool{}
		s.owners[entry] = o
		s.order = append(s.order, entry)
		isNew = true
	}
	o[owner] = true
	return isNew
}

func (s *supports) remove(owner, entry string) (gone bool) {
	o := s.owners[entry]
	if o == nil || !o[owner] {
		return false
	}
	delete(o, owner)
	if len(o) > 0 {
		return false
	}
	delete(s.owners, entry)
	for i, e := range s.order {
		if e == entry {
			s.order = append(s.order[:i], s.order[i+1:]...)
			break
		}
	}
	return true
}

func (s *supports) has(entry string) bool { return s.owners[entry] != nil }

// RegisterSupports adds entries every session advertises, held by owner (e.g. "lua", "engine").
// Sessions already enabled are sent Core.Supports.Add for entries that are new to them.
func (s *State) RegisterSupports(owner string, entries ...string) {
	for _, e := range entries {
		if !s.global.add(owner, e) {
			continue
		}
		for id, x := range s.sessions {
			if x.enabled && !x.supports.has(e) {
				_ = s.send(id, "Core.Supports.Add", []string{e})
			}
		}
	}
}

// UnregisterSupports withdraws owner's hold on global entries; sessions are sent Core.Supports.Remove
// for entries no longer advertised.
func (s *State) UnregisterSupports(owner string, entries ...string) {
	for _, e := range entries {
		if !s.global.remove(owner, e) {
			continue
		}
		for id, x := range s.sessions {
			if x.enabled && !x.supports.has(e) {
				_ = s.send(id, "Core.Supports.Remove", []string{pkgName(e)})
			}
		}
	}
}

// AddSupports adds entries for one session, held by the session itself.
func (s *State) AddSupports(session string, entries ...string) error {
	return s.AddSupportsAs(session, "", entries...)
}

// RemoveSupports removes entries the session itself added.
func (s *State) RemoveSupports(session string, entries ...string) error {
	return s.RemoveSupportsAs(session, "", entries...)
}

// AddSupportsAs adds entries for one session held by owner. The built-in cmcp-0.2 extension calls
// AddSupportsAs(session, "cmcp-0.2", "Cobra 2") while it is enabled for that world, and
// RemoveSupportsAs when it is switched off, so the game sees the gate only then.
// When GMCP is on, entries new to the session are sent as one Core.Supports.Add.
func (s *State) AddSupportsAs(session, owner string, entries ...string) error {
	x := s.sess(session)
	var added []string
	for _, e := range entries {
		if strings.TrimSpace(e) == "" {
			return ErrBadName
		}
		// a name advertised already, at this version or a later one, is not news
		have, ok := s.advertised(x, pkgName(e))
		advertised := x.supports.has(e) || s.global.has(e) || ok && have >= version(e)
		x.supports.add(owner, e)
		if !advertised {
			added = append(added, e)
		}
	}
	if x.enabled && len(added) > 0 {
		return s.send(session, "Core.Supports.Add", added)
	}
	return nil
}

// RemoveSupportsAs withdraws owner's hold; entries no longer advertised are sent as one
// Core.Supports.Remove (package names without versions, as the GMCP convention has it).
func (s *State) RemoveSupportsAs(session, owner string, entries ...string) error {
	x := s.sess(session)
	var removed []string
	for _, e := range entries {
		if x.supports.remove(owner, e) && !s.global.has(e) {
			// Core.Supports.Remove takes a name, so one another entry still asks for stays
			if _, ok := s.advertised(x, pkgName(e)); !ok {
				removed = append(removed, pkgName(e))
			}
		}
	}
	if x.enabled && len(removed) > 0 {
		return s.send(session, "Core.Supports.Remove", removed)
	}
	return nil
}

// Supports lists what the session advertises: global entries first, then the session's, each name
// once, at its latest version.
func (s *State) Supports(session string) []string {
	out := []string{} // never nil: Core.Supports.Set takes a list, not null
	at := map[string]int{}
	add := func(e string) {
		i, ok := at[pkgName(e)]
		switch {
		case !ok:
			at[pkgName(e)] = len(out)
			out = append(out, e)
		case version(e) > version(out[i]):
			out[i] = e
		}
	}
	for _, e := range s.global.order {
		add(e)
	}
	if x := s.sessions[session]; x != nil {
		for _, e := range x.supports.order {
			add(e)
		}
	}
	return out
}

// advertised is the latest version of name that the session advertises.
func (s *State) advertised(x *sess, name string) (latest int, ok bool) {
	for _, list := range [][]string{s.global.order, x.supports.order} {
		for _, e := range list {
			if pkgName(e) == name {
				latest, ok = max(latest, version(e)), true
			}
		}
	}
	return latest, ok
}

func version(entry string) int {
	_, v, _ := strings.Cut(entry, " ")
	n, _ := strconv.Atoi(v)
	return n
}

func pkgName(entry string) string {
	if before, _, ok := strings.Cut(entry, " "); ok {
		return before
	}
	return entry
}
