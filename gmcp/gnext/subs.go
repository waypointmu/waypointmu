// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

// SubReq is one package to subscribe to (SPEC.2 section 2.3.1).
type SubReq struct {
	Pkg    string          // a TitleCase package name, such as "Char.Vitals"
	RateMS int             // minimum interval between updates; 0 leaves it to the server
	Args   json.RawMessage // package-defined; nil to omit
}

// SubEntry is one entry of GNext.Subscribed. A rejected request has OK false and Err set.
type SubEntry struct {
	Pkg    string          `json:"pkg"`
	RateMS int             `json:"rate_ms,omitempty"`
	Args   json.RawMessage `json:"args,omitempty"`
	Source string          `json:"source,omitempty"` // "client" or "server"
	OK     *bool           `json:"ok,omitempty"`
	Err    string          `json:"err,omitempty"`
}

// Rejected reports whether the server refused the entry.
func (e SubEntry) Rejected() bool { return e.OK != nil && !*e.OK }

// pkgPattern is the package name rule of SPEC.2 section 2.1.2: TitleCase, GNext the one exception.
var pkgPattern = regexp.MustCompile(`^(GNext|[A-Z][a-z0-9]*)(\.[A-Z][a-z0-9]*)*$`)

func validPkg(name string) bool { return len(name) <= 64 && pkgPattern.MatchString(name) }

// Subscribe asks for data packages on a session. Requests the client can refuse itself are refused
// here and nothing is sent: a bad name or rate, Player.Place (the server pushes it, ADR 0017), and a request
// that would take the session over the server's max_subs (CodeTooManySubs). The server's answer
// arrives later as GNext.Subscribed; the active set changes only then (SPEC.2 section 2.3.1).
func (c *Client) Subscribe(session string, reqs ...SubReq) error {
	s, err := c.live(session)
	if err != nil {
		return err
	}
	var ordinary, own []SubReq
	for _, r := range reqs {
		if Ordinary(r.Pkg) {
			ordinary = append(ordinary, r)
		} else {
			own = append(own, r)
		}
	}
	if len(ordinary) > 0 { // asked for with Core.Supports: no welcome, no GNext.Subscribe (ADR 0009)
		if err := c.askOrdinary(session, s, ordinary); err != nil {
			return err
		}
	}
	if len(own) == 0 {
		return nil
	}
	if s.welcome == nil {
		return ErrNotWelcomed
	}
	if c.ServerLacks(session, PartSubscribe) {
		return ErrServerLacks
	}
	return c.subscribe(session, s, own)
}

func (c *Client) subscribe(session string, s *session, reqs []SubReq) error {
	if len(reqs) == 0 {
		return nil
	}
	union := map[string]bool{}
	for p := range s.active {
		union[p] = true
	}
	for p := range s.pending {
		union[p] = true
	}
	for _, r := range reqs {
		if !validPkg(r.Pkg) {
			return fmt.Errorf("%w: %q", ErrBadPackage, r.Pkg)
		}
		if r.RateMS != 0 && (r.RateMS < MinRateMS || r.RateMS > MaxRateMS) {
			return fmt.Errorf("%w: %s asks %d", ErrBadRate, r.Pkg, r.RateMS)
		}
		if r.Args != nil && !json.Valid(r.Args) {
			return fmt.Errorf("%w: %s", ErrBadArgs, r.Pkg)
		}
		if r.Pkg == PlacePkg {
			return ErrNotSubscribable
		}
		union[r.Pkg] = true
	}
	if max := s.welcome.Limits.MaxSubs; max != nil && len(union) > *max {
		return fmt.Errorf("%w: %d subscriptions, the server allows %d", CodeTooManySubs, len(union), *max)
	}

	type wire struct {
		Pkg    string          `json:"pkg"`
		RateMS int             `json:"rate_ms,omitempty"`
		Args   json.RawMessage `json:"args,omitempty"`
	}
	body := struct {
		Subs []wire `json:"subs"`
	}{}
	for _, r := range reqs {
		body.Subs = append(body.Subs, wire{Pkg: r.Pkg, RateMS: r.RateMS, Args: r.Args})
	}

	// Claim every package first, so a reply that arrives at once is routed. A claim that fails
	// (another claim of this session covers the name) refuses the request.
	var fresh []string
	for _, r := range reqs {
		if _, ok := s.claims[r.Pkg]; ok {
			continue
		}
		if err := c.claim(session, s, r.Pkg); err != nil {
			for _, p := range fresh {
				s.unclaim(p)
			}
			return fmt.Errorf("%w: %s: %v", CodeNotSubscribable, r.Pkg, err)
		}
		fresh = append(fresh, r.Pkg)
	}
	if err := c.sendJSON(session, s, "GNext.Subscribe", body); err != nil {
		for _, p := range fresh {
			s.unclaim(p)
		}
		return err
	}
	for _, r := range reqs {
		s.pending[r.Pkg] = true
		s.wanted[r.Pkg] = r
	}
	return nil
}

// Unsubscribe stops data packages. The server answers with GNext.Subscribed. Until then the client
// already drops their data and their document, so nothing stale is shown.
func (c *Client) Unsubscribe(session string, pkgs ...string) error {
	s, err := c.live(session)
	if err != nil {
		return err
	}
	var list, ordinary []string
	for _, p := range pkgs {
		if !validPkg(p) {
			return fmt.Errorf("%w: %q", ErrBadPackage, p)
		}
		if Ordinary(p) {
			if _, ok := s.ordinary[strings.ToLower(p)]; ok {
				ordinary = append(ordinary, s.ordinary[strings.ToLower(p)])
			}
			continue
		}
		if _, ok := s.active[p]; ok || s.pending[p] || s.wanted[p].Pkg != "" {
			list = append(list, p)
		}
	}
	if len(ordinary) > 0 {
		if err := c.dropOrdinary(session, s, ordinary); err != nil {
			return err
		}
	}
	if len(list) == 0 {
		return nil
	}
	if s.welcome == nil {
		return ErrNotWelcomed
	}
	if err := c.sendJSON(session, s, "GNext.Unsubscribe", map[string]any{"pkgs": list}); err != nil {
		return err
	}
	for _, p := range list {
		delete(s.active, p)
		delete(s.pending, p)
		delete(s.wanted, p)
		s.unclaim(p)
	}
	return nil
}

// Subscribed returns the active set the server last confirmed, sorted by package name.
func (c *Client) Subscribed(session string) []SubEntry {
	s := c.sess[session]
	if s == nil {
		return nil
	}
	out := make([]SubEntry, 0, len(s.active))
	for _, k := range sortedKeys(s.active) {
		out = append(out, s.active[k])
	}
	return out
}

// OnSubscribed calls fn with the full entry list of every GNext.Subscribed, rejected entries included.
// The returned func cancels the listener.
func (c *Client) OnSubscribed(session string, fn func([]SubEntry)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.subFns = append(s.subFns, hook[[]SubEntry]{id: id, fn: fn})
	return func() { s.subFns = removeHook(s.subFns, id) }
}

// onSubscribed replaces the active set with the server's complete set (SPEC.2 section 2.3.1). A
// rejected package is not wanted any more; a package the server no longer lists loses its claim
// and its document. A package the server lists but the client did not ask for (source "server")
// is claimed here, so its data reaches the client.
func (c *Client) onSubscribed(session string, s *session, data json.RawMessage) {
	var body struct {
		Subs []SubEntry `json:"subs"`
	}
	if err := json.Unmarshal(data, &body); err != nil {
		c.fail(session, fmt.Errorf("gnext: GNext.Subscribed: %w", err))
		return
	}
	active := map[string]SubEntry{}
	for _, e := range body.Subs {
		if !validPkg(e.Pkg) {
			c.fail(session, fmt.Errorf("gnext: GNext.Subscribed names a bad package %q", e.Pkg))
			continue
		}
		if e.Rejected() {
			delete(s.wanted, e.Pkg)
			continue
		}
		active[e.Pkg] = e
	}
	for pkg := range s.claims {
		// Player.Place is pushed, never subscribed, so it is never in the server's list (section 2.3.5)
		if _, ok := active[pkg]; !ok && pkg != PlacePkg {
			s.unclaim(pkg)
		}
	}
	for _, pkg := range sortedKeys(active) {
		if err := c.claim(session, s, pkg); err != nil {
			c.fail(session, fmt.Errorf("gnext: %s: %w", pkg, err))
		}
	}
	s.active = active
	s.pending = map[string]bool{}
	for _, fn := range s.subFns {
		fn.fn(body.Subs)
	}
}

// isOpen reports whether a package may carry data on this session: it is active, or requested and not
// yet answered (the snapshot may arrive before the reply).
func (s *session) isOpen(pkg string) bool {
	if pkg == PlacePkg { // pushed by the server, never subscribed (SPEC.2 section 2.3.5)
		return s.welcome != nil
	}
	_, ok := s.active[pkg]
	return ok || s.pending[pkg]
}
