// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package certpin

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

// FileName is the pin store's file in the data folder.
const FileName = "tls-pins.json"

// Pin is one pinned certificate.
type Pin struct {
	Fingerprint string    `json:"fingerprint"` // SHA-256, AA:BB:...
	Host        string    `json:"host,omitempty"`
	Port        string    `json:"port,omitempty"`
	Added       time.Time `json:"added"`
}

type fileFormat struct {
	Version int            `json:"version"`
	Pins    map[string]Pin `json:"pins"` // keyed by host:port (Address); older entries by lower-case world name
}

// Store is the pin store: pinned fingerprints by world, saved to a JSON file, and (in
// memory only) the fingerprint each world's server last offered and was refused for, so
// that the certificate the user pins is the one they were shown. Safe for concurrent use.
type Store struct {
	mu      sync.Mutex
	path    string
	pins    map[string]Pin
	offered map[string]string
}

// Open reads the store at path (a missing file is an empty store). path "" is a store
// that is never saved.
func Open(path string) (*Store, error) {
	s := &Store{path: path, pins: map[string]Pin{}, offered: map[string]string{}}
	if path == "" {
		return s, nil
	}
	b, err := os.ReadFile(path)
	if errors.Is(err, fs.ErrNotExist) {
		return s, nil
	}
	if err != nil {
		return s, err
	}
	var f fileFormat
	if err := json.Unmarshal(b, &f); err != nil {
		return s, fmt.Errorf("%s: %w", path, err)
	}
	for k, p := range f.Pins {
		p.Fingerprint = Normalize(p.Fingerprint)
		s.pins[strings.ToLower(k)] = p
	}
	s.carryOver()
	return s, nil
}

func key(world string) string { return strings.ToLower(strings.TrimSpace(world)) }

// Get returns a world's pin.
func (s *Store) Get(world string) (Pin, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	p, ok := s.pins[key(world)]
	return p, ok
}

// Set pins fp for world and saves the store.
func (s *Store) Set(world string, p Pin) error {
	p.Fingerprint = Normalize(p.Fingerprint)
	if p.Added.IsZero() {
		p.Added = time.Now().UTC()
	}
	s.mu.Lock()
	s.pins[key(world)] = p
	delete(s.offered, key(world))
	err := s.saveLocked()
	s.mu.Unlock()
	return err
}

// Delete removes a world's pin (and any offered fingerprint) and saves the store; it
// reports whether there was a pin.
func (s *Store) Delete(world string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.offered, key(world))
	if _, ok := s.pins[key(world)]; !ok {
		return false, nil
	}
	delete(s.pins, key(world))
	return true, s.saveLocked()
}

// Offer remembers the fingerprint a world's server sent when it was refused.
func (s *Store) Offer(world, fp string) {
	s.mu.Lock()
	s.offered[key(world)] = Normalize(fp)
	s.mu.Unlock()
}

// Offered returns the fingerprint last refused for world.
func (s *Store) Offered(world string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fp, ok := s.offered[key(world)]
	return fp, ok
}

// PinOffered turns the refused fingerprint into the world's pin (the user chose to trust
// the certificate they were shown). It reports false if nothing was refused.
func (s *Store) PinOffered(world, host, port string) (bool, error) {
	fp, ok := s.Offered(world)
	if !ok {
		return false, nil
	}
	return true, s.Set(world, Pin{Fingerprint: fp, Host: host, Port: port})
}

// Worlds returns the pinned world keys, sorted.
func (s *Store) Worlds() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]string, 0, len(s.pins))
	for k := range s.pins {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

// Check builds the connection check for a world under mode. Under ModePin the check accepts
// only the pinned certificate; with nothing pinned it accepts the certificate the user
// was last shown (if one was refused) or, failing that, the first one, and pins it.
// Refusals are remembered with Offer.
func (s *Store) Check(mode Mode, world, host, port string) Check {
	c := Check{Mode: mode, Host: host}
	if mode != ModePin {
		return c
	}
	if p, ok := s.Get(world); ok {
		c.Pinned = p.Fingerprint
		return c
	}
	if fp, ok := s.Offered(world); ok {
		c.Pinned = fp
	}
	c.OnFirstUse = func(fp string) { _ = s.Set(world, Pin{Fingerprint: fp, Host: host, Port: port}) }
	return c
}

func (s *Store) saveLocked() error {
	if s.path == "" {
		return nil
	}
	f := fileFormat{Version: 1, Pins: s.pins}
	b, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o700); err != nil {
		return err
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, s.path)
}

// Rename moves a world's pin (and the fingerprint its server last offered) to the world's new
// name and saves the store when there was a pin.
func (s *Store) Rename(world, newName string) error {
	ok, nk := key(world), key(newName)
	if ok == nk {
		return nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if fp, has := s.offered[ok]; has {
		delete(s.offered, ok)
		s.offered[nk] = fp
	}
	p, has := s.pins[ok]
	if !has {
		return nil
	}
	delete(s.pins, ok)
	s.pins[nk] = p
	return s.saveLocked()
}
