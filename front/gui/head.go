// SPDX-License-Identifier: GPL-3.0-or-later

package gui

import (
	"errors"
	"fmt"
	"sync"

	"github.com/itsnotyoutoday/waypointmu/display"
	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Emitter sends one named event to the window. The WaypointMU Client implements it with Wails'
// runtime.EventsEmit; tests record. It is called on the hub's writer goroutine for this head, one
// call at a time and in order.
type Emitter interface {
	Emit(name string, data any)
}

// EmitFunc adapts a function to Emitter.
type EmitFunc func(name string, data any)

// Emit implements Emitter.
func (f EmitFunc) Emit(name string, data any) { f(name, data) }

// Event names the head emits. Assemblies add their own through Event payloads.
const (
	EvLines    = "lines"          // Lines: every line of one delivered batch, in order
	EvSnapshot = "model.snapshot" // ui.Snapshot: replaces the window's copy of the trees
	EvUpdate   = "model.update"   // ui.Update: one tree's ordered patches (seq checked here first)
	EvLayout   = "model.layout"   // Layout: a world's window-manager arrangement for this head
	EvDisplay  = "display"        // display.Caps: what the engine believes this head can show
)

// Options configure a Head.
type Options struct {
	ID   head.ID // default "gui"
	Emit Emitter // required
	// Input hands the window's input to the loop: the hub's Input (it never blocks). Required for
	// the input methods; nil drops input.
	Input func(head.Input)
	// OnResync is called (on the writer goroutine) when an update does not follow this head's copy
	// of its tree: the assembly asks the hub for a fresh snapshot (head.Hub.PostTo with the trees).
	OnResync func(tree string)
}

// Head is the WaypointMU Client's window as a head.Head on the engine's hub
// (docs/design/05-forwarding.md): it follows the model stream (a ui.Snapshot, then ui.Updates and
// Layout messages from the window manager) and the output (line.Line, Line, Lines), keeps its own
// copy of the trees, and turns every delivered batch into Wails events. Its input methods turn
// what the window does (a typed line, a key, a click on a widget, a resize) into head.Input for the
// loop.
//
// Deliver runs on the hub's writer goroutine and the input methods on the Wails binding
// goroutines; a mutex orders them (front/gui is not loop-owned, like front/tui).
type Head struct {
	o       Options
	mu      sync.Mutex
	snap    ui.Snapshot
	layouts map[string]Layout // session -> its window manager's arrangement for this head
	caps    display.Caps
	closed  bool
	reason  string
}

// NewHead returns a GUI head.
func NewHead(o Options) *Head {
	if o.ID == "" {
		o.ID = "gui"
	}
	return &Head{o: o, layouts: map[string]Layout{}}
}

// ID implements head.Head.
func (h *Head) ID() head.ID { return h.o.ID }

// Kind implements head.Head.
func (h *Head) Kind() head.Kind { return head.GUI }

// Close implements head.Head.
func (h *Head) Close(reason string) {
	h.mu.Lock()
	h.closed, h.reason = true, reason
	h.mu.Unlock()
}

// Closed reports whether the hub dropped the head, and why.
func (h *Head) Closed() (bool, string) {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.closed, h.reason
}

// ErrClosed is what Deliver returns after Close.
var ErrClosed = errors.New("gui: head closed")

// Deliver implements head.Head. Payloads it understands:
//
//   - line.Line, *line.Line, Line, Lines: output, emitted together as one EvLines event
//   - ui.Snapshot, *ui.Snapshot: replaces the head's copy, emitted as EvSnapshot
//   - ui.Update: applied to the copy and emitted as EvUpdate; one out of sequence is not emitted and
//     OnResync asks for a snapshot
//   - Layout: emitted as EvLayout
//   - display.Caps: emitted as EvDisplay
//   - Event: emitted under its own name
//
// Others are ignored.
func (h *Head) Deliver(batch []head.Message) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.closed {
		return ErrClosed
	}
	var lines Lines
	flush := func() {
		if len(lines) > 0 {
			h.o.Emit.Emit(EvLines, lines)
			lines = nil
		}
	}
	for _, m := range batch {
		switch p := m.Payload.(type) {
		case line.Line:
			lines = append(lines, LineFrom(p, ""))
		case *line.Line:
			if p != nil {
				lines = append(lines, LineFrom(*p, ""))
			}
		case Line:
			lines = append(lines, p)
		case Lines:
			lines = append(lines, p...)
		case ui.Snapshot:
			flush()
			h.snapshot(p)
		case *ui.Snapshot:
			if p != nil {
				flush()
				h.snapshot(*p)
			}
		case ui.Update:
			flush()
			if err := h.update(p); err != nil {
				return err
			}
		case Layout:
			flush()
			h.layouts[p.Session] = p
			h.o.Emit.Emit(EvLayout, p)
		case display.Caps:
			flush()
			h.caps = p
			h.o.Emit.Emit(EvDisplay, p)
		case Event:
			flush()
			h.o.Emit.Emit(p.Name, p.Data)
		}
	}
	flush()
	return nil
}

func (h *Head) snapshot(s ui.Snapshot) {
	h.snap = s.Clone()
	h.o.Emit.Emit(EvSnapshot, h.snap.Clone())
}

func (h *Head) update(u ui.Update) error {
	s, err := h.snap.Apply(u)
	if err != nil {
		if errors.Is(err, ui.ErrSeq) {
			if h.o.OnResync != nil {
				h.o.OnResync(u.Tree)
			}
			return nil
		}
		return fmt.Errorf("gui: %w", err)
	}
	h.snap = s
	h.o.Emit.Emit(EvUpdate, u)
	return nil
}

// Model returns a copy of what the window should show now: the trees and each world's layout. A
// window that (re)loads asks for it instead of waiting for the next snapshot.
func (h *Head) Model() (ui.Snapshot, []Layout) {
	h.mu.Lock()
	defer h.mu.Unlock()
	ls := make([]Layout, 0, len(h.layouts))
	for _, l := range h.layouts {
		ls = append(ls, l)
	}
	return h.snap.Clone(), ls
}

// ---- input: called from the window (Wails binding goroutines) ----

func (h *Head) input(in head.Input) {
	if h.o.Input == nil {
		return
	}
	in.Head = h.o.ID
	h.o.Input(in)
}

// SendLine is a line the player typed in session ("" is the console: no world).
func (h *Head) SendLine(session, text string) {
	h.input(head.Input{Session: session, Kind: head.Line, Text: text})
}

// Key is a key the window did not handle itself, in TF's /bind notation (e.g. "^[[A", "^X").
func (h *Head) Key(session, key string) {
	h.input(head.Input{Session: session, Kind: head.Key, Key: key})
}

// Activate is a click (or Enter, Space) on a widget of a tree.
func (h *Head) Activate(session string, a Activation) {
	h.input(head.Input{Session: session, Kind: head.Click, Data: a})
}

// Resize reports the output area's size in character cells (the game is told through NAWS when
// this head is the session's primary head).
func (h *Head) Resize(session string, cols, rows int, reader bool) {
	caps := display.GUICaps(cols, rows, reader)
	h.input(head.Input{Session: session, Kind: head.Resize, Caps: &caps})
}

// Focus says which session the window shows ("" for the console).
func (h *Head) Focus(session string) {
	h.input(head.Input{Session: session, Kind: head.Focus})
}

// Command is a request that is not typed input (connect a world, close a session...).
func (h *Head) Command(session string, c Command) {
	h.input(head.Input{Session: session, Kind: head.WorkspaceCmd, Data: c})
}

var _ head.Head = (*Head)(nil)
