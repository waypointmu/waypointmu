// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs

package js

import (
	"context"
	"errors"
	"strings"
	"sync"
	"time"

	quickjs "github.com/go-quickjs/go-quickjs"
)

// Available reports whether this build runs JavaScript.
const Available = true

// gqEngine runs packages on go-quickjs (github.com/go-quickjs/go-quickjs): QuickJS-NG's language in
// pure Go, no cgo, and it builds for js/wasm. It has no bytecode format, so the engine reports no
// bytecode support and the on-disk cache is skipped (see engine.bytecode); compiling from source is
// a few milliseconds for a whole package.
type gqEngine struct{}

func defaultEngine() engine { return gqEngine{} }

func (gqEngine) newVM() (vm, error) { return &gqVM{}, nil }

func (gqEngine) bytecode() bool { return false }

// setCodeStore installs cs as go-quickjs's code store, which is process-wide: the module loader
// consults it after its in-memory cache and before compiling, and writes what it compiled
// (docs/compiled-format.md in the fork). It replaces any earlier store.
func (gqEngine) setCodeStore(cs CodeStore) { quickjs.SetCodeStore(cs) }

func (gqEngine) fingerprint() Fingerprint {
	return Fingerprint{
		Engine:        "github.com/go-quickjs/go-quickjs",
		EngineVersion: moduleVersion("github.com/go-quickjs/go-quickjs"),
		CVersion:      "quickjs-ng",
		BCVersion:     "none",
		Build:         "std",
	}
}

// errOutOfMemory is reported when a runtime hit its memory limit.
var errOutOfMemory = errors.New("out of memory")

// gqVM adapts a go-quickjs Runtime. The runtime is made lazily, at the first operation that needs
// it: go-quickjs takes its memory limit when the runtime is made, while lang/js installs the host
// functions and the prelude before it sets the limit. Until then Host and Eval are queued and
// replayed in order.
type gqVM struct {
	rt     *quickjs.Runtime
	limit  int64
	queued []func(*quickjs.Runtime) error
	qerr   error // the first error of a replayed setup step, reported by the first real operation
	closed bool

	loadNorm func(base, name string) (string, error)
	loadSrc  func(name string) (string, error)

	mu     sync.Mutex
	cancel context.CancelFunc // the running operation's, nil when idle
	depth  int
	cur    context.Context

	// The hard deadline of the current call, polled by the engine itself (SetDeadline). It is a
	// budget of running time: dlLeft is what remains, dlLast the clock at the last poll.
	dl     time.Time
	dlNow  func() time.Time
	dlHit  bool
	dlLeft time.Duration
	dlLast time.Time
}

// maxPollGap is the most one gap between two polls of the deadline counts as running time. The
// engine polls every few thousand instructions, so a script that runs is polled within
// milliseconds; a longer gap is the clock running while the script did not: a browser tab or worker
// frozen or throttled (js/wasm keeps the wall clock moving), the engine parked at a garbage-
// collection wait, the host busy elsewhere. Such a gap counts as this much and no more, so a
// runaway loop (polled all the time) is still stopped at its hard limit of running time, while a
// call of a few milliseconds is not killed for a stall it did not cause.
const maxPollGap = 100 * time.Millisecond

// pollDeadline says operations under a deadline get a polling context: the hard limit is counted in
// time the script ran, not wall-clock time, on every platform. On single-threaded js/wasm a timer
// goroutine cannot run while a script spins; on native builds a wall-clock timer at the limit killed
// innocent handlers whenever the process was descheduled or the machine stalled in a call (the
// "call interrupted at its hard limit" errors of waypoint-chat, -quickbar and -room). Native builds
// keep the watchdog's timer only as a backstop at a multiple of the limit (runtime.go call), which
// also covers a script blocked in a host function.
var pollDeadline = true

// pollCtx is a cancelable context that notices its deadline by reading the clock whenever the
// engine asks Done, and then closes itself.
type pollCtx struct {
	context.Context
	cancel context.CancelFunc
	vm     *gqVM
	now    func() time.Time
}

func (c *pollCtx) Done() <-chan struct{} {
	v := c.vm
	v.mu.Lock()
	if v.dlNow != nil {
		now := c.now()
		gap := now.Sub(v.dlLast)
		v.dlLast = now
		if gap > maxPollGap {
			gap = maxPollGap
		}
		if gap > 0 {
			v.dlLeft -= gap
		}
		if v.dlLeft <= 0 {
			if c.Context.Err() == nil {
				v.dlHit = true
			}
			defer c.cancel()
		}
	}
	v.mu.Unlock()
	return c.Context.Done()
}

func (c *pollCtx) Err() error {
	c.Done()
	return c.Context.Err()
}

// PollsDeadline reports that the engine measures the deadline itself, in running time (pollCtx),
// so the watchdog's wall-clock timer is not also armed for the hard limit.
func (v *gqVM) PollsDeadline() bool { return pollDeadline }

// SetDeadline implements deadlineVM.
func (v *gqVM) SetDeadline(dl time.Time, now func() time.Time) {
	v.mu.Lock()
	v.dl, v.dlNow, v.dlHit = dl, now, false
	v.dlLast = now()
	v.dlLeft = dl.Sub(v.dlLast)
	v.mu.Unlock()
}

// EndDeadline implements deadlineVM.
func (v *gqVM) EndDeadline() bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	hit := v.dlHit
	v.dl, v.dlNow, v.dlHit = time.Time{}, nil, false
	return hit
}

func (v *gqVM) SetMemoryLimit(n int64) {
	if n > 0 {
		v.limit = n
	}
	v.materialize() // the limit is final from here
}

// materialize makes the runtime and replays the queued setup.
func (v *gqVM) materialize() {
	if v.rt != nil || v.closed {
		return
	}
	// eval and Function stay on, as in the old engine: entryTail's get and Inspect use a direct eval.
	// quickjs.WithoutCodeGeneration() would be stricter, but needs those two reworked first.
	opts := engineOptions()
	if v.limit > 0 {
		opts = append(opts, quickjs.WithMemoryLimit(v.limit))
	}
	v.rt = quickjs.New(opts...)
	v.rt.SetModuleLoader(v.load)
	for _, f := range v.queued {
		if err := f(v.rt); err != nil && v.qerr == nil {
			v.qerr = err
		}
	}
	v.queued = nil
}

// load is go-quickjs's module loader over lang/js's normalize/load pair.
func (v *gqVM) load(specifier, referrer string) (string, string, error) {
	if v.loadNorm == nil {
		return "", "", errors.New("js: no module loader")
	}
	name, err := v.loadNorm(referrer, specifier)
	if err != nil {
		return "", "", err
	}
	src, err := v.loadSrc(name)
	if err != nil {
		return "", "", err
	}
	return src, name, nil
}

func (v *gqVM) Interrupt() {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.cancel != nil {
		v.cancel()
		return
	}
	// Nothing running: the watchdog's deadline fired between two operations of a call; the call's
	// own check (Watchdog.End) still reports it, and the next operation is not cut short.
}

// begin starts an operation under a context Interrupt cancels. Nested operations (a host function
// that calls back in) share the outer one.
func (v *gqVM) begin() (context.Context, func()) {
	v.materialize()
	v.mu.Lock()
	defer v.mu.Unlock()
	v.depth++
	if v.cancel != nil {
		return v.ctx(), func() { v.mu.Lock(); v.depth--; v.mu.Unlock() }
	}
	ctx, cancel := context.WithCancel(context.Background())
	v.cancel = cancel
	v.cur = ctx
	if pollDeadline && v.dlNow != nil {
		ctx = &pollCtx{Context: ctx, cancel: cancel, vm: v, now: v.dlNow}
		v.cur = ctx
	}
	return ctx, func() {
		v.mu.Lock()
		v.depth--
		if v.depth == 0 {
			v.cancel = nil
			v.cur = nil
		}
		v.mu.Unlock()
		cancel()
	}
}

func (v *gqVM) ctx() context.Context { return v.cur }

func (v *gqVM) fail(err error) error {
	if err == nil {
		return nil
	}
	if errors.Is(err, quickjs.ErrMemoryLimit) {
		return errOutOfMemory
	}
	return err
}

// setupErr returns (once) the error a replayed setup step had.
func (v *gqVM) setupErr() error {
	err := v.qerr
	v.qerr = nil
	return err
}

func (v *gqVM) Host(name string, fn func(args []any) (any, error)) error {
	f := func(rt *quickjs.Runtime) error {
		return rt.Set(name, func(args ...any) (any, error) {
			r, err := fn(args)
			if err != nil {
				return nil, err
			}
			return r, nil
		})
	}
	if v.rt == nil {
		v.queued = append(v.queued, f)
		return nil
	}
	return f(v.rt)
}

// Compile keeps the source: go-quickjs has no bytecode, so the "bytecode" is the module name and
// source, and the module is compiled (and cached by the engine) now so a package that cannot parse fails at load as before.
func (v *gqVM) Compile(src, name string) ([]byte, error) {
	v.materialize()
	if err := v.setupErr(); err != nil {
		return nil, err
	}
	// The root module must not share a name with a module an import resolves to: the entry is
	// imported by its own name from reExportRoot. A "<" name is treated as the entry's own by
	// normalize, so relative imports still resolve beside it.
	if !strings.HasPrefix(name, "<") {
		name = "<" + name + ">"
	}
	// Check the syntax and keep the compiled module under the very name RunModule evaluates it as,
	// so that evaluation is a cache hit and a first load compiles once.
	if err := v.rt.PrecompileModule(name, src); err != nil {
		return nil, v.fail(err)
	}
	return []byte(name + "\x00" + src), nil
}

func (v *gqVM) RunModule(bc []byte) error {
	name, src, ok := strings.Cut(string(bc), "\x00")
	if !ok {
		return errors.New("js: bad compiled module")
	}
	ctx, end := v.begin()
	defer end()
	if err := v.setupErr(); err != nil {
		return err
	}
	_, err := v.rt.EvalModuleContext(ctx, name, src)
	return v.fail(err)
}

func (v *gqVM) Eval(src string) error {
	if v.rt == nil {
		v.queued = append(v.queued, func(rt *quickjs.Runtime) error { _, err := rt.Eval(src); return err })
		return nil
	}
	ctx, end := v.begin()
	defer end()
	if err := v.setupErr(); err != nil {
		return err
	}
	_, err := v.rt.EvalContext(ctx, src)
	return v.fail(err)
}

func (v *gqVM) Call(fn string, args ...any) (any, error) {
	ctx, end := v.begin()
	defer end()
	if err := v.setupErr(); err != nil {
		return nil, err
	}
	f, err := v.rt.Get(fn)
	if err != nil {
		return nil, v.fail(err)
	}
	r, err := f.CallContext(ctx, args...)
	if err != nil {
		return nil, v.fail(err)
	}
	if r.IsNullish() {
		return nil, nil
	}
	var out any
	if err := r.Decode(&out); err != nil {
		return nil, err
	}
	return out, nil
}

// disableJobsSkip turns the Jobs shortcut off (tests compare the two behaviours).
var disableJobsSkip bool

func (v *gqVM) Jobs() error {
	v.materialize()
	if !disableJobsSkip && v.rt != nil && v.qerr == nil && v.depth == 0 && !v.rt.Busy() {
		return nil // no microtask, no posted function: the context and watcher of a drain would do nothing
	}
	ctx, end := v.begin()
	defer end()
	if err := v.setupErr(); err != nil {
		return err
	}
	return v.fail(v.rt.RunJobsContext(ctx))
}

func (v *gqVM) Loader(normalize func(base, name string) (string, error), load func(name string) (string, error)) {
	v.loadNorm, v.loadSrc = normalize, load
}

func (v *gqVM) Close() error {
	if v.closed {
		return errors.New("js: vm closed twice")
	}
	v.closed = true
	if v.rt == nil {
		return nil
	}
	err := v.rt.Close()
	v.rt = nil
	return err
}
