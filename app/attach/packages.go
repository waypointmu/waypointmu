// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// packages.go: packages of an attached world. They are this computer's (waypointmu docs/design/25
// 5.3, owner 2026-12-04): the rendering client hosts a relayed world's packages and scripts, so
// the Package Manager, the Mudlet repository browser, a dropped file and /package act on this
// computer's library (internal/engine library.go), never on the relay. A relay may still run
// packages of its own for a world (installed there, by its owner, for unattended work): a window
// only reads those, over ext.head pkg's list (waypointmu front/remote pkg.go), and shows them as
// "Runs on <relay>: manage it there", with "Install on this computer" (a local install from the
// package's source). No operation here changes packages on a relay.

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/pkg/mpkg"

	"github.com/waypointmu/waypointmu/app/engine"
)

// pkgWait bounds a package request.
const pkgWait = 30 * time.Minute

// ConsentBase is where the ids of an attached engine's install questions start, so the window
// tells them from the local engine's (which count from 1).
const ConsentBase = 1 << 30

// Where says where a world's packages are installed and run (frontend contract: PackageWhere):
// always this computer; for an attached world also the relay it comes from.
type Where struct {
	Remote    bool   `json:"remote"`            // an attached world (a relay's)
	Host      string `json:"host,omitempty"`    // the relay's name ("Nexus-tailscale")
	Session   string `json:"session,omitempty"` // the world's name as the window shows it
	Supported bool   `json:"supported"`         // the relay can list what it runs for the world
	Text      string `json:"text"`              // "installs on this computer for world X"
}

type pkgConsents struct {
	mu   sync.Mutex
	next int
	open map[int]pkgQuestion
}

type pkgQuestion struct {
	c   *conn
	ask int
	q   engine.PkgConsent
}

// PackageWorld is the package world of a window session: the engine's relay-world key
// "host:port @relay" (waypointmu mpkg.RelayWorld), so its packages are distinct from a direct
// connection to the same game and keep their key across reconnects. ok is false when id is not an
// attached session or its game address is not known.
func (s *Service) PackageWorld(id string) (string, bool) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return "", false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	r := c.sess[rid]
	if r == nil || r.info.Host == "" || r.info.Port <= 0 {
		return "", false
	}
	return mpkg.RelayWorld(r.info.Host, r.info.Port, c.q.Name), true
}

// WindowFor is the window session whose package world is key ("" when none is attached now).
func (s *Service) WindowFor(key string) string {
	for _, si := range s.Sessions() {
		if k, ok := s.PackageWorld(si.ID); ok && k == key {
			return si.ID
		}
	}
	return ""
}

// WhereFor says where a window session's packages live.
func (s *Service) WhereFor(id string) Where {
	c, rid, err := s.connOf(id)
	if err != nil {
		return Where{Text: "installs on this computer"}
	}
	c.mu.Lock()
	host, name := c.q.Name, rid
	if r := c.sess[rid]; r != nil && r.info.Name != "" {
		name = r.info.Name
	}
	c.mu.Unlock()
	return Where{Remote: true, Host: host, Session: name, Supported: c.link.Has(remote.FeatPkg),
		Text: "Installs on this computer for world " + name}
}

// pkgCall runs one read-only package request on the relay holding a window session.
func (s *Service) pkgCall(id string, req remote.PkgReq) (remote.PkgRes, *conn, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return remote.PkgRes{}, nil, err
	}
	req.Session = rid
	ctx, cancel := context.WithTimeout(s.ctx, pkgWait)
	defer cancel()
	res, err := c.link.Package(ctx, req)
	if err != nil {
		return res, c, fmt.Errorf("%s: %w", c.q.Name, err)
	}
	return res, c, nil
}

// pkgInfo is an engine's record as the window shows it.
func pkgInfo(r remote.PkgRecord) engine.PkgInfo {
	p := engine.PkgInfo{Name: r.Name, Title: r.Title(), Kind: r.Kind, Version: r.Version, Origin: r.Origin, Source: r.Source,
		Path: r.Path, Linked: r.Linked, Enabled: r.Enabled, SHA256: r.SHA256, Signer: r.Signer, Author: firstLine(r.Info["author"]),
		Description: r.Info["description"], Grants: append([]string{}, r.Grants...), Running: map[string]int{}, Info: r.Info}
	if !r.Installed.IsZero() {
		p.Installed = r.Installed.UnixMilli()
	}
	for k, v := range r.Running {
		if v > 0 {
			p.Running[k] = v
		}
	}
	if r.Origin == mpkg.OriginRepo {
		p.Page = mpkg.SiteURL(r.Name)
	}
	return p
}

func firstLine(s string) string {
	s, _, _ = strings.Cut(strings.TrimSpace(s), "\n")
	return strings.TrimSpace(s)
}

// RelayPackages lists the packages the relay itself runs for an attached world (read-only: they
// are managed on the relay; 25 5.3).
func (s *Service) RelayPackages(id string) ([]engine.PkgInfo, error) {
	if w := s.WhereFor(id); !w.Supported {
		return []engine.PkgInfo{}, nil
	}
	res, _, err := s.pkgCall(id, remote.PkgReq{Op: remote.PkgList})
	if err != nil {
		return nil, err
	}
	out := make([]engine.PkgInfo, 0, len(res.Packages))
	for _, r := range res.Packages {
		out = append(out, pkgInfo(r))
	}
	sort.Slice(out, func(i, j int) bool { return strings.ToLower(out[i].Name) < strings.ToLower(out[j].Name) })
	return out, nil
}

// LocalSource is how a package a relay runs is installed on this computer instead: from Mudlet's
// repository by name, from its https address, or from the WaypointMU registry. A package the relay
// got from a file (or a game, a script, a linked folder) has no source this computer can reach.
func LocalSource(p engine.PkgInfo) (arg, origin string, err error) {
	switch {
	case p.Origin == mpkg.OriginRepo:
		return p.Name, mpkg.OriginRepo, nil
	case p.Origin == mpkg.OriginURL && strings.HasPrefix(p.Source, "https://"):
		return p.Source, mpkg.OriginURL, nil
	case p.Origin == mpkg.OriginRegistry:
		return nzs(p.Source, p.Name), mpkg.OriginRegistry, nil
	}
	return "", "", fmt.Errorf("%s came to the relay from %s (%s): install it on this computer from that file or folder", p.Name, nzs(p.Origin, "somewhere"), p.Source)
}

func nzs(s, d string) string {
	if strings.TrimSpace(s) == "" {
		return d
	}
	return s
}

// ---- install questions from the engines ----

// asked shows an engine's install question in the window.
func (s *Service) asked(c *conn, a remote.PkgAsk) {
	s.pc.mu.Lock()
	if s.pc.open == nil {
		s.pc.open = map[int]pkgQuestion{}
	}
	s.pc.next++
	id := ConsentBase + s.pc.next
	q := engine.PkgConsent{ID: id, World: c.pre.id(a.Session), Title: a.Title, Warn: a.Warn, Lines: append([]string{}, a.Lines...),
		Kind: a.Kind, Name: a.Name, Source: a.Source, SHA256: a.SHA256, Size: a.Size, Offer: a.Offer, Host: c.q.Name, HostWorld: a.World}
	s.pc.open[id] = pkgQuestion{c: c, ask: a.Ask, q: q}
	s.pc.mu.Unlock()
	s.emit("package.consent", q)
}

// PendingConsents are the engines' questions waiting for an answer.
func (s *Service) PendingConsents() []engine.PkgConsent {
	s.pc.mu.Lock()
	defer s.pc.mu.Unlock()
	out := []engine.PkgConsent{}
	for _, q := range s.pc.open {
		out = append(out, q.q)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// AnswerConsent answers an engine's install question.
func (s *Service) AnswerConsent(id int, yes bool) error {
	s.pc.mu.Lock()
	q, ok := s.pc.open[id]
	delete(s.pc.open, id)
	s.pc.mu.Unlock()
	if !ok {
		return errors.New("that question was already answered")
	}
	q.c.link.AnswerPackage(q.ask, yes)
	return nil
}

// forgetConsents drops a link's open questions (the engine declines them when the link goes).
func (s *Service) forgetConsents(c *conn) {
	s.pc.mu.Lock()
	defer s.pc.mu.Unlock()
	for id, q := range s.pc.open {
		if q.c == c {
			delete(s.pc.open, id)
			s.emit("package.consent.gone", map[string]int{"id": id})
		}
	}
}
