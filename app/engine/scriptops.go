// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	wline "github.com/waypointmu/waypointmu/line"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/tfe"
)

// scriptops.go: what a TF script waits for (/await): capture() and op_http(). The script engine
// has checked the caller's permissions; the answer is posted back to the loop.

// StartOp implements lang/tf OpClient. It does not block.
func (e *Engine) StartOp(r tfe.OpRequest) error {
	switch r.Kind {
	case "capture":
		return e.scriptCapture(r)
	case "http":
		return e.scriptHTTP(r)
	}
	return fmt.Errorf("%s: %w", r.Kind, tfe.ErrNotSupported)
}

// CancelOp implements lang/tf OpClient. The engine discards a late answer, so only a request
// still on the wire is stopped.
func (e *Engine) CancelOp(id int) {
	if stop := e.opCancel[id]; stop != nil {
		delete(e.opCancel, id)
		stop()
	}
}

// endOp gives the script its answer.
func (e *Engine) endOp(id int, reason string, result any) {
	e.post(func() {
		delete(e.opCancel, id)
		e.in.CompleteOp(id, reason, result)
	})
}

// opOptions reads an operation's options, a map given as JSON; a key not named is refused.
func opOptions(text string, known ...string) (map[string]any, error) {
	if strings.TrimSpace(text) == "" {
		return nil, nil
	}
	var m map[string]any
	if err := json.Unmarshal([]byte(text), &m); err != nil {
		return nil, fmt.Errorf("options %q: %w", text, tfe.ErrNotSupported)
	}
next:
	for k := range m {
		for _, n := range known {
			if k == n {
				continue next
			}
		}
		return nil, fmt.Errorf("option %s: %w", k, tfe.ErrNotSupported)
	}
	return m, nil
}

func (e *Engine) scriptCapture(r tfe.OpRequest) error {
	m, err := opOptions(r.Options, "accept", "reject")
	if err != nil {
		return err
	}
	o := wsess.CaptureOptions{Timeout: r.Timeout}
	o.Accept, _ = m["accept"].(string)
	o.Reject, _ = m["reject"].(string)
	world := r.World
	if world == "" && e.fg != nil {
		world = e.fg.id()
	}
	e.capture(world, r.Commands, o, func(ls []wline.Line, err error) {
		switch {
		case errors.Is(err, wsess.ErrCaptureTimeout):
			e.endOp(r.ID, "timeout", nil)
		case errors.Is(err, wsess.ErrCaptureEnded):
			e.endOp(r.ID, "disconnected", nil)
		case err != nil:
			e.endOp(r.ID, "error", err.Error())
		default:
			out := []any{}
			for _, t := range wsess.CaptureTexts(ls) {
				out = append(out, t)
			}
			e.endOp(r.ID, "", out)
		}
	})
	return nil
}
