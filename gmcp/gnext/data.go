// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"github.com/waypointmu/waypointmu/gmcp/gnext/internal/mergepatch"
)

// doc is the held document of one subscribed package (SPEC.2 section 2.3.2).
type doc struct {
	val       any    // the merged document; immutable, as mergepatch.MergePatch returns fresh maps
	have      bool   // a snapshot has been applied
	last      uint64 // last applied q with integrity on
	integrity bool   // a q has been seen on this package
	desync    bool   // a gap was seen; patches are dropped until a snapshot
	pending   bool   // a resync is owed, held back by the one-per-second rule
	asked     bool   // a resync has been sent
	lastReq   time.Time
}

// Doc returns the held document of a package on a session, when a snapshot has arrived.
func (c *Client) Doc(session, pkg string) (any, bool) {
	s := c.sess[session]
	if s == nil {
		return nil, false
	}
	d := s.docs[pkg]
	if d == nil || !d.have {
		return nil, false
	}
	return d.val, true
}

// OnData calls fn with the document of pkg after each snapshot or patch applied to it. The returned
// func cancels the listener.
func (c *Client) OnData(session, pkg string, fn func(doc any)) (cancel func()) {
	s := c.get(session)
	id := c.addHook()
	s.data[pkg] = append(s.data[pkg], hook[any]{id: id, fn: fn})
	return func() { s.data[pkg] = removeHook(s.data[pkg], id) }
}

// dataMessage applies one data message of a subscribed package (SPEC.2 sections 2.3.2 and 2.3.2.1).
// A message for a package the session does not hold is dropped: the server must not send it.
func (c *Client) dataMessage(session string, s *session, pkg string, raw json.RawMessage) {
	if !s.isOpen(pkg) {
		return
	}
	var env struct {
		F json.RawMessage `json:"f"`
		P json.RawMessage `json:"p"`
		Q json.RawMessage `json:"q"`
	}
	if err := json.Unmarshal(raw, &env); err != nil {
		c.fail(session, fmt.Errorf("gnext: %s: %w", pkg, err))
		return
	}
	hasF, hasP := env.F != nil, env.P != nil
	if hasF == hasP {
		c.fail(session, fmt.Errorf("gnext: %s: a data message carries exactly one of f and p", pkg))
		return
	}
	var q uint64
	integrity := env.Q != nil
	if integrity {
		var err error
		if q, err = parseQ(env.Q); err != nil {
			c.fail(session, fmt.Errorf("gnext: %s: %w", pkg, err))
			return
		}
	}
	payload := env.P
	if hasF {
		payload = env.F
	}
	val, err := mergepatch.Decode(payload)
	if err != nil {
		c.fail(session, fmt.Errorf("gnext: %s: %w", pkg, err))
		return
	}

	d := s.docs[pkg]
	if d == nil {
		d = &doc{}
		s.docs[pkg] = d
	}
	if !integrity {
		c.applyPlain(session, s, pkg, d, hasF, val)
		return
	}
	c.applyIntegrity(session, s, pkg, d, q, hasF, val)
}

// applyPlain is the rule table of SPEC.2 section 2.3.2 for a client without integrity.
func (c *Client) applyPlain(session string, s *session, pkg string, d *doc, full bool, val any) {
	if full {
		c.store(session, s, pkg, d, val, 0)
		return
	}
	if !d.have || d.desync {
		c.requestResync(session, s, pkg, d)
		return
	}
	c.store(session, s, pkg, d, mergepatch.MergePatch(d.val, val), d.last)
}

// applyIntegrity is the rule table of SPEC.2 section 2.3.2.1 for a q-counted stream.
func (c *Client) applyIntegrity(session string, s *session, pkg string, d *doc, q uint64, full bool, val any) {
	d.integrity = true
	epoch, seq := q>>32, q&maxSeq
	if epoch > maxEpoch || seq == 0 {
		c.fail(session, fmt.Errorf("gnext: %s: q %d has epoch %d and seq %d out of range", pkg, q, epoch, seq))
		return
	}
	if full {
		if q <= d.last {
			return // old
		}
		c.store(session, s, pkg, d, val, q)
		return
	}
	if !d.have || d.desync {
		c.requestResync(session, s, pkg, d)
		return
	}
	switch {
	case q == d.last+1:
		c.store(session, s, pkg, d, mergepatch.MergePatch(d.val, val), q)
	case q <= d.last:
		return // duplicate or old
	default:
		d.desync = true // a gap: the patches between are lost
		c.requestResync(session, s, pkg, d)
	}
}

// store holds a new document, clears any desync and tells the data listeners. q is the counter of
// the message (0 without integrity), kept for resync and for the command epoch.
func (c *Client) store(session string, s *session, pkg string, d *doc, val any, q uint64) {
	d.val, d.have, d.desync = val, true, false
	if q != 0 {
		d.last = q
		s.epoch, s.haveEpoch = q>>32, true
	}
	for _, h := range s.data[pkg] {
		h.fn(val)
	}
}

// requestResync sends GNext.Resync, or holds it when the package was asked for less than a second
// ago (SPEC.2 section 2.3.2: at most one per package per second). Tick sends the held one.
func (c *Client) requestResync(session string, s *session, pkg string, d *doc) {
	now := c.o.Clock.Now()
	if d.asked && now.Sub(d.lastReq) < ResyncInterval {
		d.pending = true
		return
	}
	c.sendResync(session, s, pkg, d)
}

func (c *Client) sendResync(session string, s *session, pkg string, d *doc) {
	body := map[string]any{"pkg": pkg}
	if d.integrity && d.have {
		body["have"] = d.last
	}
	d.asked, d.pending, d.lastReq = true, false, c.o.Clock.Now()
	if err := c.sendJSON(session, s, "GNext.Resync", body); err != nil && !errors.Is(err, ErrTooLarge) {
		c.fail(session, fmt.Errorf("gnext: resync %s: %w", pkg, err))
	}
}

// parseQ reads the counter. It must be an integer from 0 to 2^53 - 1 (SPEC.2 section 2.3.2.1).
func parseQ(raw json.RawMessage) (uint64, error) {
	v, err := strconv.ParseUint(string(raw), 10, 64)
	if err != nil || v > maxSafeInt {
		return 0, fmt.Errorf("q %s is not an integer from 0 to 2^53-1", raw)
	}
	return v, nil
}
