// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package certpin

import (
	"net"
	"sort"
	"strings"
)

// A certificate a person accepted is remembered by host and port, as ssh remembers a host key: many
// games share a host, and a world's name says nothing about the server it reaches.

// Address is the key an accepted certificate is remembered under: host:port, the host in lower case.
func Address(host, port string) string {
	host = strings.ToLower(strings.TrimSuffix(strings.Trim(strings.TrimSpace(host), "[]"), "."))
	return net.JoinHostPort(host, strings.TrimSpace(port))
}

// AddressCheck is the check of a connection to host: the system's roots, or the certificate a person accepted for
// this address (accepted is its fingerprint). A game that later gets a trusted certificate, or renews one, is not
// refused for differing from the accepted one.
func AddressCheck(host, accepted string) Check {
	c := Check{Mode: ModeVerify, Host: host}
	if accepted != "" {
		c.Mode, c.Pinned, c.ElseVerify = ModePin, accepted, true
	}
	return c
}

// carryOver files the pins an older version kept by world name under their address too (the newest
// wins when two worlds had one address). The world entries stay: another program sharing the file
// may still read them. Nothing is written until the store is next saved.
func (s *Store) carryOver() {
	found := map[string]Pin{}
	for k, p := range s.pins {
		if p.Host == "" || p.Port == "" {
			continue
		}
		a := Address(p.Host, p.Port)
		if _, have := s.pins[a]; have || a == k {
			continue
		}
		if old, ok := found[a]; !ok || p.Added.After(old.Added) {
			found[a] = p
		}
	}
	for a, p := range found {
		s.pins[a] = p
	}
}

// Pinned returns the certificate accepted for host:port.
func (s *Store) Pinned(host, port string) (Pin, bool) { return s.Get(Address(host, port)) }

// Fingerprint is Pinned's fingerprint, "" when none was accepted.
func (s *Store) Fingerprint(host, port string) string {
	p, _ := s.Pinned(host, port)
	return p.Fingerprint
}

// at reports whether the entry under k is for the address a. Call with the lock held.
func (s *Store) at(k, a string) bool {
	p := s.pins[k]
	return k == a || p.Host != "" && p.Port != "" && Address(p.Host, p.Port) == a
}

// Trust remembers fp as the certificate of host:port (the person accepted it) and saves the store.
func (s *Store) Trust(host, port, fp string) error {
	a := Address(host, port)
	p := Pin{Fingerprint: Normalize(fp), Host: host, Port: port}
	s.mu.Lock()
	for k, old := range s.pins {
		if k != a && s.at(k, a) {
			old.Fingerprint = p.Fingerprint
			s.pins[k] = old
		}
	}
	s.mu.Unlock()
	return s.Set(a, p)
}

// Forget drops what was accepted for host:port and saves the store; it reports whether anything was.
func (s *Store) Forget(host, port string) (bool, error) {
	a := Address(host, port)
	s.mu.Lock()
	defer s.mu.Unlock()
	had := false
	for k := range s.pins {
		if s.at(k, a) {
			delete(s.pins, k)
			had = true
		}
	}
	if !had {
		return false, nil
	}
	return true, s.saveLocked()
}

// Accepted lists the accepted certificates by address, sorted.
func (s *Store) Accepted() []Pin {
	s.mu.Lock()
	defer s.mu.Unlock()
	var keys []string
	for k, p := range s.pins {
		if p.Host != "" && p.Port != "" && Address(p.Host, p.Port) == k {
			keys = append(keys, k)
		} else if h, port, err := net.SplitHostPort(k); err == nil && p.Host == "" && Address(h, port) == k {
			keys = append(keys, k)
		}
	}
	sort.Strings(keys)
	out := make([]Pin, 0, len(keys))
	for _, k := range keys {
		p := s.pins[k]
		if p.Host == "" {
			p.Host, p.Port, _ = net.SplitHostPort(k)
		}
		out = append(out, p)
	}
	return out
}
