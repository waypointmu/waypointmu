// SPDX-License-Identifier: GPL-3.0-or-later

package head

import (
	"errors"
	"fmt"
	"sort"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/display"
)

// ID names a head.
type ID string

// Kind is the kind of head.
type Kind string

const (
	GUI    Kind = "gui"
	TUI    Kind = "tui"
	Remote Kind = "remote"
)

// Role is what a head may do (05, "Security").
type Role int

const (
	Viewer Role = iota
	Operator
	Admin
	Local
)

// Class decides how a message is retained and what happens to it when a head's outbox is full
// (05, "Six classes").
type Class int

const (
	Entry     Class = iota // lines, gmcp, msdp: full outbox -> resync from the ring
	Model                  // widget tree: coalesced to the newest per session
	State                  // session state, status rows: newest value per key
	Cue                    // media cues: dropped when over the cap or older than 2 s
	Ephemeral              // typing, presence, head-only echo: oldest dropped first
	Reply                  // answers to the head's own requests: never dropped, bypass the cap
)

// Message is one forwarded item.
type Message struct {
	Class   Class
	Session string
	Key     string // State: the key values coalesce on
	Seq     uint64 // Entry
	Rev     uint64 // Model and State
	Size    int    // approximate bytes, for the outbox byte cap (0: not counted)
	At      time.Time
	Payload any
}

// InputKind is what a head sends back.
type InputKind int

const (
	Line InputKind = iota
	Key
	Click
	Resize
	Caps
	Focus
	WorkspaceCmd
	Telnet // Data is a bool: true asks the game to stop echoing (DONT ECHO, /localecho on)
	Window // Data is a WindowOp: the head's own layout and focus (ext.head wm)
)

// WindowOp is a head's window-management input for one world (Input.Session): Kind "place" (the
// user moved a panel: Op dock, float, tab, untab, hide, show, reset, depth, cycle, accept),
// "focus" (Window focused; "" or "world" is the world) or "nav" (a /winnav step: Op next, prev,
// left, right, up, down, goto, world, attention). It changes only that head's layout and focus
// (wm.WM.HeadOp).
type WindowOp struct {
	Kind   string `json:"kind"`
	Window string `json:"window,omitempty"`
	Op     string `json:"op,omitempty"`
	Arg    string `json:"arg,omitempty"`
}

// Input is what heads post back.
type Input struct {
	Head    ID
	Session string
	Kind    InputKind
	Text    string
	Key     string
	Caps    *display.Caps
	Data    any
}

// Info describes a head to the engine and to hooks.
type Info struct {
	ID      ID
	Kind    Kind
	Device  string // device id for remote heads
	Name    string
	Role    Role
	Remote  bool
	View    string // the session the head is looking at
	Display display.Caps
}

// Head is a display: the local terminal, the GUI window or a remote client. Deliver runs on the
// head's own writer goroutine, never on the loop; an error means the head is gone and it is
// dropped silently. Close is called once, from the loop, when the hub drops the head.
//
// The Hub owns each head's outbox and writer goroutine and the head only delivers, which keeps
// every head's drop rules in one place (docs/design/03-go-client-api.md, head).
type Head interface {
	ID() ID
	Kind() Kind
	Deliver(batch []Message) error
	Close(reason string)
}

// Verdict is what a filter decides for one head.
type Verdict int

const (
	Keep    Verdict = iota // forward unchanged (the default)
	Replace                // forward the hook's modified copy
	Skip                   // not shown to this head
)

// Hooks are registered by language bindings. Every method runs on the loop with a budget
// (HookBudget, 2 ms): an overrun, an error or a panic switches the hook off for that head and
// forwarding continues.
type Hooks interface {
	Attached(h Info)
	Detached(h Info, reason string)
	DisplayChanged(h Info)
	FilterEntry(h Info, m *Message) Verdict
	FilterModel(h Info, m *Message) Verdict
	Input(h Info, in *Input) Verdict
}

// Options configure a Hub.
type Options struct {
	QueueCap     int           // messages per head outbox (default 1000)
	QueueBytes   int           // bytes per head outbox, counting Message.Size (default 4 MiB)
	BlockTimeout time.Duration // a Deliver blocked this long closes the head (default 10 s)
	CueMaxAge    time.Duration // cues older than this are dropped (default 2 s)
	HookBudget   time.Duration // per hook call (default 2 ms)
	// Snapshot returns what a head needs to be whole: on attach and after a resync. It runs on
	// the loop.
	Snapshot func(h Info) []Message
	// OnInput receives each head's input after the hooks, on the loop.
	OnInput func(h Info, in Input)
	// OnDetach reports a head the hub dropped (gone, blocked, detached), on the loop.
	OnDetach func(h Info, reason string)
}

// Hub is the forwarding layer the engine posts to. Loop-owned: call its methods on the loop,
// except Input, which a head's goroutine calls.
type Hub struct {
	l     *core.Loop
	o     Options
	src   core.Source
	heads map[ID]*attached
	order []ID
	hooks []*hookReg
	tick  core.TimerID
}

type hookReg struct {
	owner string
	hk    Hooks
	off   map[ID]bool // switched off for these heads
}

// NewHub returns a hub on loop l. src is the loop source its internal work posts with.
func NewHub(l *core.Loop, src core.Source, o Options) *Hub {
	if o.QueueCap <= 0 {
		o.QueueCap = 1000
	}
	if o.QueueBytes <= 0 {
		o.QueueBytes = 4 << 20
	}
	if o.BlockTimeout <= 0 {
		o.BlockTimeout = 10 * time.Second
	}
	if o.CueMaxAge <= 0 {
		o.CueMaxAge = 2 * time.Second
	}
	if o.HookBudget <= 0 {
		o.HookBudget = 2 * time.Millisecond
	}
	return &Hub{l: l, o: o, src: src, heads: map[ID]*attached{}}
}

// ErrAttached is returned by Attach for an id already attached.
var ErrAttached = errors.New("head: already attached")

// Attach adds a head and queues its snapshot. info.ID and info.Kind default to the head's.
func (h *Hub) Attach(hd Head, info Info) error {
	if info.ID == "" {
		info.ID = hd.ID()
	}
	if info.Kind == "" {
		info.Kind = hd.Kind()
	}
	if _, ok := h.heads[info.ID]; ok {
		return ErrAttached
	}
	a := newAttached(h, hd, info)
	h.heads[info.ID] = a
	h.order = append(h.order, info.ID)
	if h.o.Snapshot != nil {
		a.out.putAll(h.o.Snapshot(info))
	}
	h.ensureTick()
	h.eachHook(info.ID, func(r *hookReg) { r.hk.Attached(info) })
	return nil
}

// Detach removes a head; its writer stops after what it is delivering. Unknown ids are ignored.
func (h *Hub) Detach(id ID, reason string) {
	a, ok := h.heads[id]
	if !ok {
		return
	}
	delete(h.heads, id)
	for i, x := range h.order {
		if x == id {
			h.order = append(h.order[:i], h.order[i+1:]...)
			break
		}
	}
	a.stop()
	a.hd.Close(reason)
	h.eachHook(id, func(r *hookReg) { r.hk.Detached(a.info, reason) })
	for _, r := range h.hooks {
		delete(r.off, id)
	}
	if h.o.OnDetach != nil {
		h.o.OnDetach(a.info, reason)
	}
	if len(h.heads) == 0 && h.tick != 0 {
		h.l.Stop(h.tick)
		h.tick = 0
	}
}

// Post forwards m to every head that is not filtered out. It never blocks and never fails.
func (h *Hub) Post(m Message) {
	if m.At.IsZero() {
		m.At = h.l.Clock().Now()
	}
	for _, id := range h.order {
		a := h.heads[id]
		mm, keep := h.filter(a, m)
		if keep {
			a.out.put(mm)
		}
	}
}

// PostTo forwards m to one head only (head-only text, replies). Unknown ids are ignored.
func (h *Hub) PostTo(id ID, m Message) {
	a, ok := h.heads[id]
	if !ok {
		return
	}
	if m.At.IsZero() {
		m.At = h.l.Clock().Now()
	}
	a.out.put(m)
}

// SetDisplay records a head's display record and tells the hooks.
func (h *Hub) SetDisplay(id ID, caps display.Caps) {
	a, ok := h.heads[id]
	if !ok {
		return
	}
	a.info.Display = caps
	h.eachHook(id, func(r *hookReg) { r.hk.DisplayChanged(a.info) })
}

// SetView records the session a head is looking at.
func (h *Hub) SetView(id ID, session string) {
	if a, ok := h.heads[id]; ok {
		a.info.View = session
	}
}

// Resync makes a head whole again (a remote head that overflowed and was told head.resync, or one
// that asked for it): what is queued for it is discarded and its snapshot queued. Unknown ids are
// ignored.
func (h *Hub) Resync(id ID) {
	a, ok := h.heads[id]
	if !ok {
		return
	}
	a.out.take()
	if h.o.Snapshot != nil {
		a.out.putAll(h.o.Snapshot(a.info))
	}
	a.out.signal()
}

// Info returns one head's description.
func (h *Hub) Info(id ID) (Info, bool) {
	a, ok := h.heads[id]
	if !ok {
		return Info{}, false
	}
	return a.info, true
}

// List describes the attached heads in attach order.
func (h *Hub) List() []Info {
	out := make([]Info, 0, len(h.order))
	for _, id := range h.order {
		out = append(out, h.heads[id].info)
	}
	return out
}

// Primary is the head whose size the game is told for session: the first local head viewing it,
// else the first head viewing it, else the first local head.
func (h *Hub) Primary(session string) (ID, bool) {
	var firstView, firstLocal ID
	for _, id := range h.order {
		in := h.heads[id].info
		if in.View == session {
			if !in.Remote {
				return id, true
			}
			if firstView == "" {
				firstView = id
			}
		}
		if !in.Remote && firstLocal == "" {
			firstLocal = id
		}
	}
	if firstView != "" {
		return firstView, true
	}
	return firstLocal, firstLocal != ""
}

// Input is how a head's goroutine hands input to the loop. It never blocks.
func (h *Hub) Input(in Input) {
	h.l.Post(h.src, func() {
		a, ok := h.heads[in.Head]
		if !ok {
			return
		}
		skip := false
		h.eachHook(in.Head, func(r *hookReg) {
			if !skip && h.call(r, in.Head, func() Verdict { return r.hk.Input(a.info, &in) }) == Skip {
				skip = true
			}
		})
		if !skip && h.o.OnInput != nil {
			h.o.OnInput(a.info, in)
		}
	})
}

// AddHooks registers hooks; remove unregisters them.
func (h *Hub) AddHooks(owner string, hk Hooks) (remove func()) {
	r := &hookReg{owner: owner, hk: hk, off: map[ID]bool{}}
	h.hooks = append(h.hooks, r)
	return func() {
		for i, x := range h.hooks {
			if x == r {
				h.hooks = append(h.hooks[:i], h.hooks[i+1:]...)
				return
			}
		}
	}
}

// HookOff reports whether owner's hooks were switched off for head id.
func (h *Hub) HookOff(owner string, id ID) bool {
	for _, r := range h.hooks {
		if r.owner == owner {
			return r.off[id]
		}
	}
	return false
}

// Close detaches every head.
func (h *Hub) Close() {
	for len(h.order) > 0 {
		h.Detach(h.order[0], "closed")
	}
}

func (h *Hub) eachHook(id ID, f func(r *hookReg)) {
	for _, r := range h.hooks {
		if r.off[id] {
			continue
		}
		h.call(r, id, func() Verdict { f(r); return Keep })
	}
}

// call runs one hook under its budget; an overrun or panic switches the hook off for the head.
func (h *Hub) call(r *hookReg, id ID, f func() Verdict) (v Verdict) {
	start := h.l.Clock().Now()
	defer func() {
		if p := recover(); p != nil {
			r.off[id] = true
			v = Keep
			return
		}
		if h.l.Clock().Now().Sub(start) > h.o.HookBudget {
			r.off[id] = true
		}
	}()
	return f()
}

func (h *Hub) filter(a *attached, m Message) (Message, bool) {
	for _, r := range h.hooks {
		if r.off[a.info.ID] {
			continue
		}
		cp := m
		var v Verdict
		switch m.Class {
		case Entry:
			v = h.call(r, a.info.ID, func() Verdict { return r.hk.FilterEntry(a.info, &cp) })
		case Model:
			v = h.call(r, a.info.ID, func() Verdict { return r.hk.FilterModel(a.info, &cp) })
		default:
			continue
		}
		switch v {
		case Skip:
			return m, false
		case Replace:
			m = cp
		}
	}
	return m, true
}

// ensureTick starts the once-a-second check for heads blocked in Deliver.
func (h *Hub) ensureTick() {
	if h.tick != 0 {
		return
	}
	h.tick = h.l.Every(time.Second, func() {
		now := h.l.Clock().Now()
		for _, id := range append([]ID(nil), h.order...) {
			a := h.heads[id]
			if since, busy := a.busySince(); busy && now.Sub(since) >= h.o.BlockTimeout {
				h.Detach(id, fmt.Sprintf("blocked for %s", h.o.BlockTimeout))
			}
		}
	})
}

// sortedIDs is for tests and diagnostics.
func (h *Hub) sortedIDs() []string {
	s := make([]string, 0, len(h.heads))
	for id := range h.heads {
		s = append(s, string(id))
	}
	sort.Strings(s)
	return s
}
