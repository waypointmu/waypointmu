// SPDX-License-Identifier: GPL-3.0-or-later

package tui

import (
	"errors"
	"fmt"
	"io"
	"sync"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Head is the local terminal as a head.Head: it follows the model stream (a ui.Snapshot, then
// ui.Updates, plus Layout messages from the window manager), keeps its own copy, and redraws on
// every delivered batch. Deliver runs on the hub's writer goroutine and HandleInput on the
// terminal reader's goroutine; a mutex orders them (front/tui is not loop-owned).
type Head struct {
	id       head.ID
	mu       sync.Mutex
	r        *Renderer
	snap     ui.Snapshot
	layout   Layout
	haveLay  bool
	supports func(string) bool
	closed   bool
	// OnActivate receives what input activated (routed by the caller to the engine).
	OnActivate func([]Activation)
	// OnResync is called when an update is out of sequence: the caller asks the hub for a snapshot.
	OnResync func(tree string)
}

// NewHead returns a terminal head writing to out.
func NewHead(id head.ID, out io.Writer, caps display.Caps, supports func(string) bool) *Head {
	return &Head{id: id, r: NewRenderer(out, caps), supports: supports}
}

// ID implements head.Head.
func (h *Head) ID() head.ID { return h.id }

// Kind implements head.Head.
func (h *Head) Kind() head.Kind { return head.TUI }

// Close implements head.Head.
func (h *Head) Close(string) {
	h.mu.Lock()
	h.closed = true
	h.mu.Unlock()
}

// Deliver implements head.Head. Payloads it understands: ui.Snapshot (replaces its copy),
// ui.Update (applied in order; out of sequence asks for a resync), Layout (the window manager's
// arrangement) and display.Caps (resize or re-probe). Others are ignored.
func (h *Head) Deliver(batch []head.Message) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return errors.New("tui: head closed")
	}
	dirty := false
	for _, m := range batch {
		switch p := m.Payload.(type) {
		case ui.Snapshot:
			h.snap, dirty = p.Clone(), true
		case *ui.Snapshot:
			h.snap, dirty = p.Clone(), true
		case ui.Update:
			s, err := h.snap.Apply(p)
			if err != nil {
				if errors.Is(err, ui.ErrSeq) && h.OnResync != nil {
					h.OnResync(p.Tree)
					continue
				}
				return fmt.Errorf("tui: %w", err)
			}
			h.snap, dirty = s, true
		case Layout:
			h.layout, h.haveLay, dirty = p, true, true
		case display.Caps:
			h.r.SetCaps(p)
			dirty = true
		}
	}
	if !dirty || !h.haveLay {
		return nil
	}
	return h.redraw()
}

func (h *Head) redraw() error {
	sc, err := BuildScene(h.snap, h.layout, h.supports)
	if err != nil {
		return err
	}
	return h.r.Render(sc)
}

// HandleInput feeds one decoded input event and passes activations to OnActivate.
func (h *Head) HandleInput(ev Event) error {
	h.mu.Lock()
	acts, err := h.r.Handle(ev)
	cb := h.OnActivate
	h.mu.Unlock()
	if cb != nil && len(acts) > 0 {
		cb(acts)
	}
	return err
}
