// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// relay.go: what the window does with a relay's world beyond showing it (waypointmu
// docs/design/05-forwarding.md, "Relays"): reconnecting an ended world there (ext.head session),
// notes in its tab, and the label of a world the relay holds without a name of its own.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/swp/proto"

	"github.com/waypointmu/waypointmu/app/engine"
)

// ErrRelayTooOld is Reconnect's error when the relay does not serve ext.head's session feature.
var ErrRelayTooOld = errors.New("relay too old")

// tooOld is ErrRelayTooOld with the words the window shows.
type tooOld string

func (e tooOld) Error() string      { return string(e) }
func (tooOld) Is(target error) bool { return target == ErrRelayTooOld }

// reconnectWait is how long ReconnectWorld waits to hear whether the relay's attempt connected.
const reconnectWait = 15 * time.Second

// ReconnectWorld asks the relay that holds an ended world to connect it again. The answer is the new
// session (often with a new id); the old tab is the window's to close. The relay answers before it
// has connected, so the outcome is waited for: an attempt that never connected is an error with the
// relay's reason, and is dismissed, so failed tries do not pile up there.
func (s *Service) ReconnectWorld(id string) (engine.SessionInfo, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return engine.SessionInfo{}, err
	}
	c.mu.Lock()
	name := c.q.Name
	c.mu.Unlock()
	switch c.link.Info().State {
	case remote.StateAttached, remote.StateDetached:
	default:
		return engine.SessionInfo{}, fmt.Errorf("%s is not connected: reconnect to the relay first (Relays)", name)
	}
	// the relay may hold a live session of this world already (an earlier reconnect, another
	// device, the relay's own /connect): attach to it, make a new one only when none is live
	if _, raw, ok := s.SessionRaw(id); ok {
		if in, held := s.FindHeld(c.q.ID, proto.World{Name: raw.Name, Host: raw.Host, Port: raw.Port}, id); held {
			return in, nil
		}
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	in, err := c.link.Reconnect(ctx, rid)
	if errors.Is(err, remote.ErrNoReconnect) {
		return engine.SessionInfo{}, tooOld(fmt.Sprintf("%s runs a wpmu too old to reconnect a world from this window: update wpmu there, or /connect the world again on %s itself", name, name))
	}
	if err != nil {
		return engine.SessionInfo{}, fmt.Errorf("%s: %w", name, err)
	}
	// the new session is the same tab: it keeps the local world the old one was tied to (a link to
	// the relay's record carries over by itself), so the tab key and localWorldId do not flicker
	if w := s.links.tied(id); w != "" {
		s.links.tie(c.pre.id(in.ID), w)
	}
	c.mu.Lock()
	known := c.sess[in.ID] != nil
	c.mu.Unlock()
	if !known {
		c.sessionState(in) // the link may have heard newer news of it already
	}
	for {
		c.mu.Lock()
		r := c.sess[in.ID]
		if r == nil {
			c.mu.Unlock()
			return engine.SessionInfo{}, fmt.Errorf("%s: the new connection is gone", name)
		}
		now := c.infoLocked(in.ID, r)
		c.mu.Unlock()
		if now.State == proto.StateEnded && now.EndReason == proto.EndConnectFailed {
			c.dismiss(in.ID)
			return engine.SessionInfo{}, errors.New(couldNot(name, now.Host, now.Port, now.EndDetail))
		}
		if now.State != proto.StateConnecting || ctx.Err() != nil || time.Since(start) > reconnectWait {
			return now, nil
		}
		select {
		case <-ctx.Done():
		case <-time.After(50 * time.Millisecond):
		}
	}
}

// couldNot says why a relay's attempt failed, and whose localhost it tried.
func couldNot(relay, host string, port int, detail string) string {
	why := fmt.Sprintf("%s could not connect to %s", relay, net.JoinHostPort(host, strconv.Itoa(port)))
	if detail != "" {
		why += " (" + detail + ")"
	}
	if ip := net.ParseIP(host); strings.EqualFold(host, "localhost") || (ip != nil && ip.IsLoopback()) {
		why += fmt.Sprintf(". %s there means %s itself, not this computer", host, relay)
	}
	return why
}

// Note shows a line in a relay world's tab (never sent, never kept).
func (s *Service) Note(id, text string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.note(rid, text)
	return nil
}

// unnamed is TinyFugue's name for a world /connect host port made.
var unnamed = regexp.MustCompile(`^\(unnamed\d*\)$`)

// RelayLabel is how the window names a relay's world: its own name, or host:port @relay for one
// without a name of its own.
func RelayLabel(name, host string, port int, relay string) string {
	if name != "" && !unnamed.MatchString(name) {
		return name
	}
	addr := host
	if port > 0 {
		addr = host + ":" + strconv.Itoa(port)
	}
	if strings.TrimSpace(addr) == "" {
		addr = name
	}
	return addr + " @" + relay
}

// OpenOn opens a world on the named relay (by id or name), as /connect -r and Quick connect on a
// relay do.
func (s *Service) OpenOn(relay string, w proto.World) (engine.SessionInfo, error) {
	for _, q := range s.List() {
		if q.ID == relay || strings.EqualFold(q.Name, relay) {
			return s.OpenWorld(q.ID, w)
		}
	}
	return engine.SessionInfo{}, fmt.Errorf("no relay %s is paired", relay)
}
