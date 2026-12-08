package lua

import (
	"context"
	"runtime"
	"runtime/metrics"
	"sync/atomic"
	"time"
)

// heapCheckMask sets how often (every heapCheckMask+1 instructions) the heap is sampled. Growth made
// after the last sample of a call is not seen, so a shorter interval tightens how far a cap can be
// overshot, at the cost of more metric reads.
const heapCheckMask = 0xFFF

// heapLook also has the heap sampled this often in a call that takes long: a few instructions can
// each take seconds (s = s .. s), and thousands of them never come.
const heapLook = 10 * time.Millisecond

// budget is a context.Context handed to gopher-lua via SetContext. The VM
// polls ctx.Done() once per executed instruction, so Done() doubles as the
// instruction counter. A coroutine a script makes runs under the context of the
// thread resuming it (gopher-lua), so its instructions and heap growth count
// against the running call's budget, whichever call or package made it. The
// wall-clock limit is the engine's watchdog (core.Watchdog), which trips this
// budget from its own goroutine on a hard overrun.
//
// Not enforced (documented limits): a single long-running Go builtin
// (a pathological string pattern match, huge string.format width) is not
// interruptible until it returns; the instruction counter only ticks in Lua
// code. Wall-clock expiry still marks the call failed afterwards.
type budget struct {
	n       atomic.Int64
	max     int64
	heapMax int64
	heap0   uint64 // heap at the call's start (raw; see newBudget)
	suspect uint64 // raw heap size from which the next check confirms with a collection
	done    chan struct{}
	closed  atomic.Bool             // done has been closed (close exactly once, from any goroutine)
	err     atomic.Pointer[errHold] // first trip reason; written by the loop or the watchdog goroutine
	sample  []metrics.Sample
	timer   *time.Timer // sets look every heapLook while the heap is limited
	look    atomic.Bool
}

// errHold boxes the trip error so it can be published with one atomic compare-and-swap.
// Loop-owned code holds no mutex (docs/design/02-concurrency.md, rule 1).
type errHold struct{ err error }

func newBudget(o Options) *budget {
	b := &budget{max: o.MaxInstructions, heapMax: o.MaxHeapGrowth, done: make(chan struct{})}
	if o.MaxHeapGrowth > 0 {
		// [0] raw heap objects, garbage included (the trigger); [1] live heap as of the last collection
		b.sample = []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}, {Name: "/gc/heap/live:bytes"}}
		b.heap0 = b.rawBytes()
		b.suspect = b.heap0 + uint64(o.MaxHeapGrowth)
		b.timer = time.AfterFunc(heapLook, func() { b.look.Store(true) })
	}
	return b
}

// overHeap reports whether the call has grown the heap past its limit. The metrics are the whole
// process's. Garbage is not growth: a raw heap over the trigger is confirmed with a collection, and
// only the live heap after it counts, so a script that churns garbage (Mudlet 5.1.2's
// table.deepcopy of a 30,000-node chain) or another world allocating at the same time does not trip
// the call.
//
// The baseline is the raw heap when the call starts, so garbage already waiting then is not counted:
// a call's growth is under-counted by that garbage. After a confirmation that clears the call, the
// next one waits for a quarter of the limit more allocation, so a busy allocator pays for one
// collection per quarter limit allocated. The price is that a call may keep up to a quarter limit
// more than its cap before it is stopped.
func (b *budget) overHeap() bool {
	if raw := b.rawBytes(); raw <= b.suspect {
		return false
	}
	runtime.GC()
	live := b.liveBytes()
	if live > b.heap0 && int64(live-b.heap0) > b.heapMax {
		return true
	}
	b.suspect = live + uint64(b.heapMax/4)
	return false
}

// rawBytes is the heap in objects, garbage included.
func (b *budget) rawBytes() uint64 { return b.sampleAt(0) }

// liveBytes is the heap as of the last collection (after overHeap's collection, the live heap).
func (b *budget) liveBytes() uint64 { return b.sampleAt(1) }

func (b *budget) sampleAt(i int) uint64 {
	metrics.Read(b.sample)
	if b.sample[i].Value.Kind() == metrics.KindUint64 {
		return b.sample[i].Value.Uint64()
	}
	return 0
}

func (b *budget) trip(err error) {
	b.err.CompareAndSwap(nil, &errHold{err}) // the first reason wins
	b.closeDone()
}

// tripped returns the budget error, if the call was aborted.
func (b *budget) tripped() error {
	if h := b.err.Load(); h != nil {
		return h.err
	}
	return nil
}

// stop releases any goroutines watching Done().
func (b *budget) stop() {
	if b.timer != nil {
		b.timer.Stop()
	}
	b.closeDone()
}

func (b *budget) closeDone() {
	if b.closed.CompareAndSwap(false, true) {
		close(b.done)
	}
}

// Deadline implements context.Context. There is none here: the watchdog enforces wall time.
func (b *budget) Deadline() (time.Time, bool) { return time.Time{}, false }

// Done implements context.Context and is the instruction counter.
func (b *budget) Done() <-chan struct{} {
	n := b.n.Add(1)
	if b.max > 0 && n > b.max {
		b.trip(ErrBudget)
	} else if b.heapMax > 0 {
		due := b.look.Load() && b.look.CompareAndSwap(true, false)
		if due {
			b.timer.Reset(heapLook)
		}
		if (due || n&heapCheckMask == 0) && b.overHeap() {
			b.trip(ErrMemory)
		}
	}
	return b.done
}

// Err implements context.Context.
func (b *budget) Err() error {
	if err := b.tripped(); err != nil {
		return err
	}
	select {
	case <-b.done:
		return context.Canceled
	default:
		return nil
	}
}

// Value implements context.Context.
func (b *budget) Value(any) any { return nil }
