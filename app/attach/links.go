// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// links.go: relay identity and the links from local worlds to a relay's records (waypointmu
// docs/design/35 section 5, 39, 40).
//
// Holder id. A relay that agrees feature "ids" announces a stable id in its welcome (Info.HolderID).
// The desktop's own "sq..." id stays as the local alias every window id is built from. The store
// keeps, for each sq id, the announced holder id and the pinned fingerprint, also after the relay
// is forgotten, so that pairing it again (or pairing the same relay twice) finds the old entry and
// reuses its sq id: the worlds, links and tabs that name it are its own again.
//
// Links. A local world may be linked to a record of a relay's book: holder (the relay's holder id,
// or its sq id until it announced one) plus the record id. A link is only ever made, changed or
// cleared by the person (or by the lazy conversion of an old shortcut at the next attach); a relay
// that is forgotten, or a record deleted there, marks the link broken and keeps it.
//
// Where it is kept. Doc 39 puts holder ids and links in client.json (config.Squatter.HolderID,
// config.World.Link). Both types belong to the waypointmu module's app/config, which this branch
// does not edit, so for now they live in client-links.json beside client.json, under the same
// keys (squatter sq id, world id). Moving them is a change of this file's load and save only.

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
)

// LinksFileName is the file beside client.json holding holder ids and links.
const LinksFileName = "client-links.json"

// Why a link is broken (Link.Broken).
const (
	BrokenForgotten = "relay forgotten"  // the relay was forgotten on this device
	BrokenDeleted   = "record deleted"   // the relay's book has no such record any more
	BrokenNotFound  = "record not found" // a shortcut's name did not resolve (conversion)
)

// Link is a local world's link to a relay record.
type Link struct {
	// Holder is the relay's holder id, or its sq id when it announced none (yet).
	Holder   string `json:"holder"`
	RecordID string `json:"recordId"`
	// Broken says why the link cannot be followed ("" when it can). A broken link is kept.
	Broken string `json:"broken,omitempty"`
	// Name is the shortcut name a conversion could not resolve (BrokenNotFound), tried again at the
	// next attach.
	Name string `json:"name,omitempty"`
}

// holderRec is what is known of a relay by its sq id.
type holderRec struct {
	HolderID    string `json:"holderId,omitempty"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Name        string `json:"name,omitempty"`
	Forgotten   bool   `json:"forgotten,omitempty"`
}

type linkFile struct {
	Version int                  `json:"version"`
	Holders map[string]holderRec `json:"holders"`
	Links   map[string]Link      `json:"links"` // by local world id
}

// linkStore is safe for concurrent use.
type linkStore struct {
	mu   sync.Mutex
	path string // "" keeps it in memory
	f    linkFile
	// sess ties a relay tab (the window's session id) to the local world it was opened as, for
	// the life of the tab. A persisted link, when the relay sent the session's record id, wins.
	sess map[string]string
}

func openLinks(path string) *linkStore {
	s := &linkStore{path: path, f: linkFile{Version: 1, Holders: map[string]holderRec{}, Links: map[string]Link{}}, sess: map[string]string{}}
	if path == "" {
		return s
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return s
	}
	var f linkFile
	if json.Unmarshal(b, &f) != nil {
		// a corrupt file is kept aside, never overwritten silently
		_ = os.Rename(path, path+".corrupt")
		return s
	}
	if f.Holders != nil {
		s.f.Holders = f.Holders
	}
	if f.Links != nil {
		s.f.Links = f.Links
	}
	return s
}

// save writes the file (s.mu held).
func (s *linkStore) save() error {
	if s.path == "" {
		return nil
	}
	b, err := json.MarshalIndent(s.f, "", "  ")
	if err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, b, 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Clean(s.path))
}

// holderKey is the holder part of a link for the relay sq: its announced id, else the sq id.
func (s *linkStore) holderKeyLocked(sq string) string {
	if h := s.f.Holders[sq].HolderID; h != "" {
		return h
	}
	return sq
}

func (s *linkStore) holderKey(sq string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.holderKeyLocked(sq)
}

// sqOfLocked is the sq id a link's holder names ("" when no relay is known by it).
func (s *linkStore) sqOfLocked(holder string) string {
	if _, ok := s.f.Holders[holder]; ok {
		return holder
	}
	var hit []string
	for sq, h := range s.f.Holders {
		if h.HolderID != "" && h.HolderID == holder {
			hit = append(hit, sq)
		}
	}
	sort.Strings(hit)
	if len(hit) > 0 {
		return hit[0]
	}
	return ""
}

func (s *linkStore) sqOf(holder string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sqOfLocked(holder)
}

// notePair records what a connect told of the relay sq. The link of a world that named the relay by
// its sq id is moved to the holder id once there is one. It reports whether anything changed.
func (s *linkStore) note(sq, holderID, fingerprint, name string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.f.Holders[sq]
	n := h
	if holderID != "" {
		n.HolderID = holderID
	}
	if fingerprint != "" {
		n.Fingerprint = fingerprint
	}
	if name != "" {
		n.Name = name
	}
	n.Forgotten = false
	changed := n != h
	s.f.Holders[sq] = n
	if n.HolderID != "" {
		for w, l := range s.f.Links {
			if l.Holder == sq {
				l.Holder = n.HolderID
				s.f.Links[w] = l
				changed = true
			}
		}
	}
	if changed {
		_ = s.save()
	}
	return changed
}

// match finds a relay known earlier (paired now, or forgotten) that is the one announcing holderID
// with fingerprint fp, other than skip. The holder id decides when both sides have one; else the
// fingerprint does.
func (s *linkStore) match(holderID, fp, skip string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ids := make([]string, 0, len(s.f.Holders))
	for sq := range s.f.Holders {
		ids = append(ids, sq)
	}
	sort.Strings(ids)
	for _, sq := range ids {
		h := s.f.Holders[sq]
		if sq == skip {
			continue
		}
		switch {
		case holderID != "" && h.HolderID != "":
			if h.HolderID == holderID {
				return sq, true
			}
		case fp != "" && h.Fingerprint == fp:
			return sq, true
		}
	}
	return "", false
}

// drop forgets everything held for a sq id that never became a relay (a pairing that was merged
// into an earlier entry), links to it moved to into.
func (s *linkStore) merge(from, into string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.f.Holders, from)
	for w, l := range s.f.Links {
		if l.Holder == from {
			l.Holder = s.holderKeyLocked(into)
			s.f.Links[w] = l
		}
	}
	_ = s.save()
}

// forget marks the relay sq forgotten and every link to it broken (kept).
func (s *linkStore) forget(sq string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h, ok := s.f.Holders[sq]
	if !ok {
		h = holderRec{}
	}
	h.Forgotten = true
	s.f.Holders[sq] = h
	key := s.holderKeyLocked(sq)
	for w, l := range s.f.Links {
		if (l.Holder == key || l.Holder == sq) && l.Broken == "" {
			l.Broken = BrokenForgotten
			s.f.Links[w] = l
		}
	}
	_ = s.save()
}

// revive undoes forget for the relay sq: its links that were broken only by that work again.
func (s *linkStore) revive(sq string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	h := s.f.Holders[sq]
	h.Forgotten = false
	s.f.Holders[sq] = h
	key := s.holderKeyLocked(sq)
	for w, l := range s.f.Links {
		if (l.Holder == key || l.Holder == sq) && l.Broken == BrokenForgotten {
			l.Broken = ""
			s.f.Links[w] = l
		}
	}
	_ = s.save()
}

func (s *linkStore) link(world string) (Link, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l, ok := s.f.Links[world]
	return l, ok
}

// setLink stores the link of a local world. holder is a holder id or an sq id; it is kept as the
// relay's holder id when there is one. Another world already linked to that record is refused
// (the plan's decision 3: at most one local world per relay record).
func (s *linkStore) setLink(world, holder, record string) error {
	if world == "" || holder == "" || record == "" {
		return errors.New("a link needs a world, a relay and a record")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	sq := s.sqOfLocked(holder)
	if sq == "" {
		return errors.New("no relay is known by that id")
	}
	key := s.holderKeyLocked(sq)
	for w, l := range s.f.Links {
		if w != world && l.RecordID == record && l.Broken == "" && (l.Holder == key || l.Holder == sq) {
			return errors.New("another local world is linked to that relay record already")
		}
	}
	s.f.Links[world] = Link{Holder: key, RecordID: record}
	return s.save()
}

// markUnresolved keeps a shortcut whose name the relay's book did not resolve as a broken link.
func (s *linkStore) markUnresolved(world, holder, name string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.f.Links[world] = Link{Holder: holder, Broken: BrokenNotFound, Name: name}
	_ = s.save()
}

func (s *linkStore) clearLink(world string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, ok := s.f.Links[world]; !ok {
		return false
	}
	delete(s.f.Links, world)
	for sid, w := range s.sess {
		if w == world {
			delete(s.sess, sid)
		}
	}
	_ = s.save()
	return true
}

// prune forgets links of worlds that are gone locally.
func (s *linkStore) prune(exists func(string) bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	n := 0
	for w := range s.f.Links {
		if !exists(w) {
			delete(s.f.Links, w)
			n++
		}
	}
	if n > 0 {
		_ = s.save()
	}
}

// checkBook compares the links to a relay with its book once it is read: a record that is gone is
// a broken link (kept), one that came back works again. Only a relay that serves record ids can say (the caller checks).
func (s *linkStore) checkBook(sq string, ids map[string]bool) (changed bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.holderKeyLocked(sq)
	for w, l := range s.f.Links {
		if (l.Holder != key && l.Holder != sq) || l.RecordID == "" {
			continue
		}
		switch {
		case !ids[l.RecordID] && l.Broken == "":
			l.Broken = BrokenDeleted
		case ids[l.RecordID] && l.Broken == BrokenDeleted:
			l.Broken = ""
		default:
			continue
		}
		s.f.Links[w] = l
		changed = true
	}
	if changed {
		_ = s.save()
	}
	return changed
}

// worldOfRecord is the local world linked to a relay's record.
func (s *linkStore) worldOfRecord(sq, record string) string {
	if record == "" {
		return ""
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	key := s.holderKeyLocked(sq)
	var hit []string
	for w, l := range s.f.Links {
		if l.RecordID == record && (l.Holder == key || l.Holder == sq) {
			hit = append(hit, w)
		}
	}
	sort.Strings(hit)
	if len(hit) > 0 {
		return hit[0]
	}
	return ""
}

func (s *linkStore) tie(session, world string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sess[session] = world
}

func (s *linkStore) tied(session string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.sess[session]
}

func (s *linkStore) untie(session string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.sess, session)
}

func (s *linkStore) allTied() map[string]string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make(map[string]string, len(s.sess))
	for k, v := range s.sess {
		out[k] = v
	}
	return out
}

// snapshot copies the links and holders for reading.
func (s *linkStore) snapshot() (map[string]Link, map[string]holderRec) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l := make(map[string]Link, len(s.f.Links))
	for k, v := range s.f.Links {
		l[k] = v
	}
	h := make(map[string]holderRec, len(s.f.Holders))
	for k, v := range s.f.Holders {
		h[k] = v
	}
	return l, h
}

// LinkInfo is a link as the window gets it (App.RelayLinks).
type LinkInfo struct {
	LocalWorldID string `json:"localWorldId"`
	Holder       string `json:"holder"`
	RecordID     string `json:"recordId"`
	// Relay is the sq id of the relay on this device ("" when no relay is known by the holder);
	// RelayName its name.
	Relay     string `json:"relay,omitempty"`
	RelayName string `json:"relayName,omitempty"`
	// State: "linked", "broken" (see Reason) or "broken-offline" (the relay cannot be reached now:
	// nothing is wrong with the link, and nothing was deleted).
	State  string `json:"state"`
	Reason string `json:"reason,omitempty"`
}

// Link states.
const (
	LinkLinked        = "linked"
	LinkBroken        = "broken"
	LinkBrokenOffline = "broken-offline"
)

// sameRecordName compares a shortcut's name with a record's, as the relay does.
func sameRecordName(a, b string) bool {
	return strings.EqualFold(strings.TrimSpace(a), strings.TrimSpace(b))
}
