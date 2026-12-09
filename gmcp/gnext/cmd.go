// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"time"
)

// Reply is a GNext.Cmd.Reply (SPEC.2 section 2.4.1).
type Reply struct {
	ID      uint32          `json:"id"`
	OK      bool            `json:"ok"`
	Err     string          `json:"err,omitempty"`
	Hint    string          `json:"hint,omitempty"`
	HintCmd string          `json:"hint_cmd,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
}

// CmdOpts are the optional fields of GNext.Cmd.
type CmdOpts struct {
	// Epoch is the epoch the client believes is current. Nil sends the epoch of the last integrity
	// message applied on the session, if there has been one.
	Epoch *uint64
	// Timeout is how long the client waits for the Reply; zero is the client's CmdTimeout (30 s by
	// default). It is sent as "timeout" in whole seconds when it is not the default (SPEC.2 2.4.1).
	Timeout time.Duration
}

// MaxCmdArgs is the largest JSON text of the args of a GNext.Cmd (SPEC.2 section 2.4.1).
const MaxCmdArgs = 4096

type pendingCmd struct {
	done     func(Reply, error)
	deadline time.Time
}

// cmdName is the verb rule of SPEC.2 section 2.4.1.
var cmdName = regexp.MustCompile(`^[a-z][a-z0-9]*(\.[a-z][a-z0-9_]*)+$`)

// Command sends GNext.Cmd and calls done with the reply that carries the same id, or with ErrTimeout
// after the command timeout, or ErrSessionReset if the session ends first. A reply with OK false
// carries its code in Reply.Err (for example stale_epoch or not_available) and is not an error here.
// There is no catalogue to check the verb against (ADR 0014): a verb that is not shaped as one is
// refused locally with CodeUnknownCmd, and any other is the game's to answer. It returns the
// command id.
func (c *Client) Command(session, cmd string, args map[string]any, opts CmdOpts, done func(Reply, error)) (uint32, error) {
	s, err := c.live(session)
	if err != nil {
		return 0, err
	}
	if s.welcome == nil {
		return 0, ErrNotWelcomed
	}
	if done == nil {
		return 0, errors.New("gnext: Command needs a done function")
	}
	if !cmdName.MatchString(cmd) {
		return 0, fmt.Errorf("%w: %q is not a verb", CodeUnknownCmd, cmd)
	}
	if c.ServerLacks(session, PartCmd) {
		return 0, ErrServerLacks
	}
	if args == nil {
		args = map[string]any{}
	}
	if b, err := json.Marshal(args); err == nil && len(b) > MaxCmdArgs {
		return 0, ErrArgsTooBig
	}
	wait := opts.Timeout
	if wait <= 0 {
		wait = c.o.CmdTimeout
	}
	id := c.allocID(s)
	body := map[string]any{"id": id, "cmd": cmd, "args": args}
	if wait != DefaultCmdTimeout {
		body["timeout"] = int((wait + time.Second - 1) / time.Second)
	}
	switch {
	case opts.Epoch != nil:
		body["epoch"] = *opts.Epoch
	case s.haveEpoch:
		body["epoch"] = s.epoch
	}
	if err := c.sendJSON(session, s, "GNext.Cmd", body); err != nil {
		return 0, err
	}
	s.cmds[id] = &pendingCmd{done: done, deadline: c.o.Clock.Now().Add(wait)}
	return id, nil
}

// allocID returns an id from 1 to 4 294 967 295 that no outstanding command uses.
func (c *Client) allocID(s *session) uint32 {
	for {
		s.nextID++
		if s.nextID == 0 {
			s.nextID = 1
		}
		if _, busy := s.cmds[s.nextID]; !busy {
			return s.nextID
		}
	}
}

// onReply completes the command with the reply's id. A reply to an unknown or expired id is ignored.
func (c *Client) onReply(session string, s *session, data json.RawMessage) {
	var r Reply
	if err := json.Unmarshal(data, &r); err != nil {
		c.fail(session, fmt.Errorf("gnext: GNext.Cmd.Reply: %w", err))
		return
	}
	p := s.cmds[r.ID]
	if p == nil {
		return
	}
	delete(s.cmds, r.ID)
	p.done(r, nil)
}
