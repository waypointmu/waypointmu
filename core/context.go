// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

// Execution contexts (docs/design/24-execution-contexts.md, sections 1 and 2): every script runs
// in a context, never on the main loop directly. A context has an id, a kind, a rank, a loop, a
// Source for its posts and a MainPort, the only way its bindings reach main.
//
// Phase P2 builds the boundary with every context still on the main loop's goroutine
// (ContextsInline): a context's work runs synchronously where it is called, as before, so
// behaviour is identical; what changes is that each call is accounted to its context, waits are
// checked against the ranks and the port refuses what a context may not name. Phase P3 gives
// contexts their own goroutines (ContextsThreads, not built yet).

// ContextKind is what a context runs (24 section 3.2).
type ContextKind string

// Context kinds.
const (
	KindTF        ContextKind = "tf"        // the one global TF interpreter
	KindExtension ContextKind = "extension" // one global Lua or JS extension
	KindUser      ContextKind = "user"      // the user's own global scripts
	KindWorld     ContextKind = "world"     // one world's packages, Lua state and JS realms
)

// Rank orders contexts for synchronous waits (24 section 2.4): a context may wait, with a
// deadline, only on a context of a higher rank. Main is not a context and never waits.
type Rank int

// Ranks.
const (
	RankTF        Rank = 0
	RankExtension Rank = 1 // global extensions and the user's global scripts
	RankWorld     Rank = 2 // a world context never waits on anyone
)

// Rank is the kind's rank.
func (k ContextKind) Rank() Rank {
	switch k {
	case KindTF:
		return RankTF
	case KindWorld:
		return RankWorld
	}
	return RankExtension
}

// ContextID is a context's id: "tf", "user", "ext:<package id>" or "world:<name>" (the ids of the
// debug protocol, 24 section 3.2).
func ContextID(kind ContextKind, name string) string {
	switch kind {
	case KindTF:
		return "tf"
	case KindUser:
		return "user"
	case KindExtension:
		return "ext:" + name
	}
	return "world:" + name
}

// ParseContextID splits a context id into its kind and name ("" kind for an id it does not know).
func ParseContextID(id string) (ContextKind, string) {
	switch {
	case id == "tf":
		return KindTF, ""
	case id == "user":
		return KindUser, ""
	case strings.HasPrefix(id, "ext:"):
		return KindExtension, id[4:]
	case strings.HasPrefix(id, "world:"):
		return KindWorld, id[6:]
	}
	return "", id
}

// Errors of the context boundary.
var (
	// ErrContextWait: a wait the ranks forbid (main waiting on a context, a context waiting on
	// main or on a context of the same or a lower rank).
	ErrContextWait = errors.New("core: a context may not wait here (24 section 2.4)")
	// ErrQueryTimeout: a synchronous query did not finish before its deadline.
	ErrQueryTimeout = errors.New("core: context query timed out")
	// ErrRequestTimeout: main did not answer a port request before its deadline.
	ErrRequestTimeout = errors.New("core: request to main timed out")
	// ErrContextClosed: the context was closed.
	ErrContextClosed = errors.New("core: context closed")
	// ErrOtherWorld: a world context named another world (24 section 2.4; 25 section 3.5). A
	// world context reaches its own world only.
	ErrOtherWorld = errors.New("core: a world context reaches only its own world")
	// ErrExcludedWorld: a package named a world the user excluded it from (25 sections 1.1, 7.4).
	ErrExcludedWorld = errors.New("core: the package is excluded from that world")
	// ErrThreadsNotBuilt: ContextsThreads is phase P3.
	ErrThreadsNotBuilt = errors.New("core: contexts on their own goroutines are not built yet (24 phase P3)")
)

// ContextsMode is how contexts run.
type ContextsMode int

const (
	// ContextsInline: every context shares the main loop's goroutine (contexts=inline, P2).
	ContextsInline ContextsMode = iota
	// ContextsThreads: each context on its own goroutine and loop (contexts=threads, P3).
	ContextsThreads
)

// Default deadlines (24 section 7, decision 6).
const (
	DefaultQueryTimeout   = 50 * time.Millisecond
	DefaultCallTimeout    = 100 * time.Millisecond
	DefaultRequestTimeout = 5 * time.Second
)

// ContextSourceBase is the first Source number contexts post under; Sources below it are the
// engine's and the clients' own.
const ContextSourceBase Source = 1 << 30

// ContextsOptions configures Contexts. The zero value is inline with the default deadlines.
type ContextsOptions struct {
	Mode           ContextsMode
	QueryTimeout   time.Duration // a context query (Query without a deadline); default 50 ms
	CallTimeout    time.Duration // a synchronous cross-context call of an export (Call); default 100 ms
	RequestTimeout time.Duration // a port request to main; default 5 s
	// SameWorld reports whether a world named by a script is the context's own world (a world
	// id and its display name, say). Default: equal ignoring case.
	SameWorld func(own, named string) bool
	// Excluded reports whether owner (a package's runtime owner, "pkg:<id>") is excluded from
	// world by its client-wide or every-world activation (25 sections 1.1, 7.4): the port refuses
	// it every target naming that world (MainPort.CheckExcluded) and the runtimes do not deliver
	// that world's events to it. It may be called from any context's goroutine. Nil: none.
	Excluded func(owner, world string) bool
}

// Contexts is main's registry of execution contexts. Its methods may be called from any
// goroutine.
type Contexts struct {
	main *Loop
	o    ContextsOptions

	mu      sync.Mutex
	m       map[string]*Context
	nextSrc Source
	watch   []*watcher
}

// NewContexts returns an empty registry whose contexts run on main (ContextsInline). With
// ContextsThreads it fails with ErrThreadsNotBuilt.
func NewContexts(main *Loop, o ContextsOptions) (*Contexts, error) {
	if main == nil {
		return nil, errors.New("core: NewContexts needs the main loop")
	}
	if o.Mode != ContextsInline {
		return nil, ErrThreadsNotBuilt
	}
	if o.QueryTimeout <= 0 {
		o.QueryTimeout = DefaultQueryTimeout
	}
	if o.CallTimeout <= 0 {
		o.CallTimeout = DefaultCallTimeout
	}
	if o.RequestTimeout <= 0 {
		o.RequestTimeout = DefaultRequestTimeout
	}
	if o.SameWorld == nil {
		o.SameWorld = strings.EqualFold
	}
	return &Contexts{main: main, o: o, m: map[string]*Context{}, nextSrc: ContextSourceBase}, nil
}

// Main is the main loop.
func (cs *Contexts) Main() *Loop { return cs.main }

// Mode is how the contexts run.
func (cs *Contexts) Mode() ContextsMode { return cs.o.Mode }

// Options are the registry's options, defaults filled in.
func (cs *Contexts) Options() ContextsOptions { return cs.o }

// Open returns the context of kind and name, creating it on first use. Each Open is matched by a
// Release: a world's Lua state and its JS realms share one world context, which closes when the
// last of them releases it. name is the world for KindWorld, the package id for KindExtension,
// and ignored for KindTF and KindUser.
func (cs *Contexts) Open(kind ContextKind, name string) *Context {
	switch kind {
	case KindTF, KindUser:
		name = ""
	case KindExtension, KindWorld:
	default:
		kind = KindExtension
	}
	id := ContextID(kind, name)
	cs.mu.Lock()
	c := cs.m[id]
	created := c == nil
	if created {
		c = &Context{cs: cs, kind: kind, rank: kind.Rank(), loop: cs.main, src: cs.nextSrc,
			created: cs.main.Clock().Now()}
		c.names.Store(&contextNames{id: id, name: name})
		c.port = &MainPort{c: c}
		cs.nextSrc++
		cs.m[id] = c
	}
	c.refs++
	watch := cs.watch
	cs.mu.Unlock()
	if created {
		st := c.State()
		for _, w := range watch {
			w.fn(st, true)
		}
	}
	return c
}

// Release drops one Open of c; the last closes it (its posts are dropped from then on, and Get no
// longer finds it).
func (cs *Contexts) Release(c *Context) {
	if c == nil {
		return
	}
	cs.mu.Lock()
	if c.refs > 0 {
		c.refs--
	}
	last := c.refs == 0 && cs.m[c.ID()] == c
	if last {
		delete(cs.m, c.ID())
		c.closed.Store(true)
	}
	watch := cs.watch
	cs.mu.Unlock()
	if last {
		st := c.State()
		for _, w := range watch {
			w.fn(st, false)
		}
	}
}

// Get is the open context with id.
func (cs *Contexts) Get(id string) (*Context, bool) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	c, ok := cs.m[id]
	return c, ok
}

// World is the open context of world, if any.
func (cs *Contexts) World(world string) (*Context, bool) { return cs.Get(ContextID(KindWorld, world)) }

// List is every open context's state, by id.
func (cs *Contexts) List() []ContextState {
	cs.mu.Lock()
	all := make([]*Context, 0, len(cs.m))
	for _, c := range cs.m {
		all = append(all, c)
	}
	cs.mu.Unlock()
	out := make([]ContextState, 0, len(all))
	for _, c := range all {
		out = append(out, c.State())
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}

// Watch calls fn for every context opened (true) or closed (false) from now on, on the goroutine
// that opened or closed it. It returns a cancel func.
func (cs *Contexts) Watch(fn func(st ContextState, open bool)) (cancel func()) {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	w := &watcher{fn}
	cs.watch = append(append([]*watcher{}, cs.watch...), w)
	return func() {
		cs.mu.Lock()
		defer cs.mu.Unlock()
		kept := make([]*watcher, 0, len(cs.watch))
		for _, x := range cs.watch {
			if x != w {
				kept = append(kept, x)
			}
		}
		cs.watch = kept
	}
}

type watcher struct{ fn func(ContextState, bool) }

// Handle is main's handle on the context with id: main may post to it, never wait on it.
func (cs *Contexts) Handle(id string) (ContextHandle, bool) {
	c, ok := cs.Get(id)
	if !ok {
		return ContextHandle{}, false
	}
	return ContextHandle{to: c}, true
}

// Current is the context whose work is running on the main loop now (nil: main itself). Call it on
// the main loop.
func (cs *Contexts) Current() *Context { return cs.main.cur }

// Context is one execution context. Its identity is fixed; its accounting is read through State
// from any goroutine.
type Context struct {
	cs      *Contexts
	names   atomic.Pointer[contextNames] // id and name: a world context's change when it is renamed
	kind    ContextKind
	rank    Rank
	loop    *Loop
	src     Source
	port    *MainPort
	created time.Time
	refs    int // guarded by cs.mu

	closed atomic.Bool

	// accounting (24 section 2.8); depth and entered belong to the context's loop goroutine
	depth    int
	entered  time.Time
	running  atomic.Bool
	runs     atomic.Int64 // top-level entries
	busy     atomic.Int64 // nanoseconds spent running
	maxBusy  atomic.Int64 // the longest single entry
	posts    atomic.Int64 // posted items run
	queueAge atomic.Int64 // the longest a posted item waited, nanoseconds
}

// ID is the context's id ("world:Achaea").
func (c *Context) ID() string { return c.names.Load().id }

// contextNames are a context's id and name, replaced together.
type contextNames struct{ id, name string }

// RenameWorld renames world's context (the world was renamed while open): its id becomes
// "world:<newName>" and its World newName, so its port's checks follow the new name. It reports
// false when world has no open context or newName has one already.
func (cs *Contexts) RenameWorld(world, newName string) bool {
	oid, nid := ContextID(KindWorld, world), ContextID(KindWorld, newName)
	cs.mu.Lock()
	c := cs.m[oid]
	_, taken := cs.m[nid]
	if c == nil || (taken && nid != oid) {
		cs.mu.Unlock()
		return false
	}
	delete(cs.m, oid)
	c.names.Store(&contextNames{id: nid, name: newName})
	cs.m[nid] = c
	watch := cs.watch
	cs.mu.Unlock()
	old := c.State()
	old.ID, old.Name, old.World = oid, world, world
	for _, w := range watch {
		w.fn(old, false)
		w.fn(c.State(), true)
	}
	return true
}

// Kind is the context's kind.
func (c *Context) Kind() ContextKind { return c.kind }

// Name is the world (KindWorld) or package id (KindExtension); "" for TF and the user context.
func (c *Context) Name() string { return c.names.Load().name }

// World is the context's world ("" unless KindWorld).
func (c *Context) World() string {
	if c.kind == KindWorld {
		return c.Name()
	}
	return ""
}

// Rank is the context's rank.
func (c *Context) Rank() Rank { return c.rank }

// Loop is the loop the context runs on (main's, while contexts are inline).
func (c *Context) Loop() *Loop { return c.loop }

// Source is the Source the context posts under, so its posts keep their order.
func (c *Context) Source() Source { return c.src }

// Port is the context's MainPort.
func (c *Context) Port() *MainPort { return c.port }

// Closed reports whether the context was closed.
func (c *Context) Closed() bool { return c.closed.Load() }

// Inline reports whether the context shares main's goroutine.
func (c *Context) Inline() bool { return c.loop == c.cs.main }

// Enter marks the context as running on its loop until Exit is called on the answer; entries
// nest (a context's script reached again from inside itself, or a higher-rank context called
// synchronously). Bindings call it around every call into their interpreter:
//
//	defer c.Enter().Exit()
//
// Call it on the context's loop goroutine.
func (c *Context) Enter() ContextEntry {
	l := c.loop
	prev := l.cur
	if CtxCheck {
		checkEnter(prev, c)
	}
	l.cur = c
	c.depth++
	if c.depth == 1 {
		c.entered = l.clock.Now()
		c.running.Store(true)
	}
	return ContextEntry{c: c, prev: prev}
}

// ContextEntry is one Enter, ended by Exit.
type ContextEntry struct {
	c, prev *Context
}

// Exit ends the entry.
func (e ContextEntry) Exit() {
	c := e.c
	if c == nil {
		return
	}
	c.depth--
	if c.depth == 0 {
		d := int64(c.loop.clock.Now().Sub(c.entered))
		c.busy.Add(d)
		c.runs.Add(1)
		if d > c.maxBusy.Load() {
			c.maxBusy.Store(d)
		}
		c.running.Store(false)
	}
	c.loop.cur = e.prev
}

// Run runs fn in the context now, on the calling goroutine (which must be the context's loop):
// how main hands work to an inline context.
func (c *Context) Run(fn func()) {
	defer c.Enter().Exit()
	fn()
}

// Post queues fn to run in the context, in the order posted. It never blocks; after Close fn is
// dropped.
func (c *Context) Post(fn func()) {
	if c.closed.Load() {
		return
	}
	t0 := c.loop.clock.Now()
	c.loop.Post(c.src, func() {
		if c.closed.Load() {
			return
		}
		if age := int64(c.loop.clock.Now().Sub(t0)); age > c.queueAge.Load() {
			c.queueAge.Store(age)
		}
		c.posts.Add(1)
		c.Run(fn)
	})
}

// Dispatch runs fn in the context: inline contexts at once, on the caller's goroutine (behaviour
// as before the boundary), others posted. Use it on the main loop for work main hands to a
// context.
func (c *Context) Dispatch(fn func()) {
	if c.Inline() {
		c.Run(fn)
		return
	}
	c.Post(fn)
}

// Handle is this context's handle on target, for synchronous queries: only a context of a higher
// rank may be named (24 section 2.4).
func (c *Context) Handle(target *Context) (ContextHandle, error) {
	if target == nil {
		return ContextHandle{}, ErrContextClosed
	}
	if target.rank <= c.rank {
		return ContextHandle{}, fmt.Errorf("%w: %s (rank %d) may not wait on %s (rank %d)", ErrContextWait, c.ID(), c.rank, target.ID(), target.rank)
	}
	return ContextHandle{from: c, to: target}, nil
}

// ContextState is a frozen account of a context, safe to keep and pass anywhere.
type ContextState struct {
	ID       string
	Kind     ContextKind
	Name     string
	World    string
	Rank     Rank
	Inline   bool
	Running  bool          // inside a call now
	Closed   bool          //
	Runs     int64         // top-level entries
	Busy     time.Duration // total time running
	MaxRun   time.Duration // the longest single entry
	Posts    int64         // posted items run
	QueueAge time.Duration // the longest a posted item waited before it ran
	Created  time.Time
}

// State is the context's state now.
func (c *Context) State() ContextState {
	return ContextState{
		ID: c.ID(), Kind: c.kind, Name: c.Name(), World: c.World(), Rank: c.rank, Inline: c.Inline(),
		Running: c.running.Load(), Closed: c.closed.Load(), Runs: c.runs.Load(),
		Busy: time.Duration(c.busy.Load()), MaxRun: time.Duration(c.maxBusy.Load()), Posts: c.posts.Load(),
		QueueAge: time.Duration(c.queueAge.Load()), Created: c.created,
	}
}

// ContextHandle names a context for a caller: main (which may only post) or a context of a lower
// rank (which may also wait, with a deadline). The zero value names nothing.
type ContextHandle struct {
	from *Context // nil: main
	to   *Context
}

// Target is the context the handle names.
func (h ContextHandle) Target() *Context { return h.to }

// Post queues fn in the target context.
func (h ContextHandle) Post(fn func()) error {
	if h.to == nil || h.to.Closed() {
		return ErrContextClosed
	}
	h.to.Post(fn)
	return nil
}

// Query runs fn in the target context and waits for it, until ctx ends or, when ctx has no
// deadline, the query timeout (50 ms by default). Main may not wait (ErrContextWait). While the
// contexts are inline, fn runs at once on the caller's goroutine and the deadline is checked
// before it starts.
func (h ContextHandle) Query(ctx context.Context, fn func()) error {
	return h.wait(ctx, fn, h.timeout(false))
}

// Call is Query with the deadline of a synchronous call of an export (100 ms by default).
func (h ContextHandle) Call(ctx context.Context, fn func()) error {
	return h.wait(ctx, fn, h.timeout(true))
}

func (h ContextHandle) timeout(call bool) time.Duration {
	if h.to == nil {
		return DefaultQueryTimeout
	}
	if call {
		return h.to.cs.o.CallTimeout
	}
	return h.to.cs.o.QueryTimeout
}

func (h ContextHandle) wait(ctx context.Context, fn func(), d time.Duration) error {
	if h.to == nil || h.to.Closed() {
		return ErrContextClosed
	}
	if h.from == nil {
		return fmt.Errorf("%w: main never waits on a context (%s)", ErrContextWait, h.to.ID())
	}
	if h.to.rank <= h.from.rank {
		return fmt.Errorf("%w: %s may not wait on %s", ErrContextWait, h.from.ID(), h.to.ID())
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return queryErr(err)
	}
	if h.to.loop == h.from.loop {
		// one goroutine: run it now, as a call (the caller is inside its own context)
		h.to.Run(fn)
		return nil
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, d)
		defer cancel()
	}
	return queryErr(h.to.loop.Do(ctx, func() { h.to.Run(fn) }))
}

func queryErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return fmt.Errorf("%w: %w", ErrQueryTimeout, err)
	}
	return err
}
