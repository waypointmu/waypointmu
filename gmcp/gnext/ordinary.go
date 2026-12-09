// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext/internal/mergepatch"
)

// Packages of other specifications (SPEC.2 section 2.1.5, ADR 0009) are ordinary GMCP: the client
// asks for one with Core.Supports and never with GNext.Subscribe, and the game sends its whole
// document as the message body, never a patch. Subscribe takes such a name all the same, so that a
// caller needs no second path: the name is held in Core.Supports (or told to a relay, which holds
// it) and the messages of the package reach the same document and listeners as a subscribed one.

// ordinaryRoots are the first segments of the packages of other specifications that SPEC.2 section
// 2.1.5 recognises: Char, Room, Comm, Group, Config, Client, and the mudstandards proposals.
var ordinaryRoots = []string{"Char", "Room", "Comm", "Group", "Config", "Client", "Mudstd", "Loci", "MSDP"}

// Ordinary reports whether a package name belongs to another specification than GMCP+: one that is
// asked for with Core.Supports. The names GMCP+ and the game's own namespaces define
// (Player.Place, Space.Shields, ...) are subscribed with GNext.Subscribe.
func Ordinary(pkg string) bool {
	root, _, _ := strings.Cut(pkg, ".")
	return slices.ContainsFunc(ordinaryRoots, func(r string) bool { return strings.EqualFold(r, root) })
}

// dataOwner holds the Core.Supports entries of ordinary packages, apart from listened names.
const dataOwner = "gnext.data"

// askOrdinary starts reading ordinary packages on a session. Nothing is sent to the game but
// Core.Supports; there is no reply, so the packages are active at once.
func (c *Client) askOrdinary(session string, s *session, reqs []SubReq) error {
	for _, r := range reqs {
		if !validPkg(r.Pkg) || gmcp.NeverListened(r.Pkg) {
			return fmt.Errorf("%w: %q", ErrBadPackage, r.Pkg)
		}
		if r.Args != nil && !json.Valid(r.Args) {
			return fmt.Errorf("%w: %s", ErrBadArgs, r.Pkg)
		}
	}
	for _, r := range reqs {
		s.ordinary[strings.ToLower(r.Pkg)] = r.Pkg
		s.wanted[r.Pkg] = r
	}
	return c.syncListen(session, s)
}

// dropOrdinary stops reading ordinary packages and forgets their documents.
func (c *Client) dropOrdinary(session string, s *session, pkgs []string) error {
	for _, p := range pkgs {
		delete(s.ordinary, strings.ToLower(p))
		delete(s.wanted, p)
		delete(s.docs, p)
	}
	return c.syncListen(session, s)
}

// ordinaryMessage takes one message of an ordinary package: the body is the whole document.
func (c *Client) ordinaryMessage(session string, s *session, pkg string, body json.RawMessage) {
	name, ok := s.ordinary[strings.ToLower(pkg)]
	if !ok {
		return
	}
	val, err := mergepatch.Decode(body)
	if err != nil {
		c.fail(session, fmt.Errorf("gnext: %s: %w", name, err))
		return
	}
	d := s.docs[name]
	if d == nil {
		d = &doc{}
		s.docs[name] = d
	}
	c.store(session, s, name, d, val, 0)
}
