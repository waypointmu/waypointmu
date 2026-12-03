package lua

import (
	"context"
	"runtime"
	"runtime/metrics"
	"sync/atomic"
	"time"
)

// budget is a context.Context handed to gopher-lua via SetContext. The VM
// polls ctx.Done() once per executed instruction on the main thread, so Done()
// doubles as the instruction counter. The wall-clock limit is the engine's watchdog
// (core.Watchdog), which trips this budget from its own goroutine on a hard overrun; that also
// covers coroutine threads, whose child contexts derive from this one.
//
// Not enforced (documented limits): a single long-running Go builtin
// (a pathological string pattern match, huge string.format width) is not
// interruptible until it returns; the instruction counter only ticks in Lua
// code. Wall-clock expiry still marks the call failed afterwards.
type budget struct {
	n       atomic.Int64
	max     int64
	heapMax int64
	heap0   uint64
	suspect uint64 // heap size from which the next check confirms with a collection
	done    chan struct{}
	closed  atomic.Bool             // done has been closed (close exactly once, from any goroutine)
	err     atomic.Pointer[errHold] // first trip reason; written by the loop or the watchdog goroutine
	sample  []metrics.Sample
}

// errHold boxes the trip error so it can be published with one atomic compare-and-swap.
// Loop-owned code holds no mutex (docs/design/02-concurrency.md, rule 1).
type errHold struct{ err error }

func newBudget(o Options) *budget {
	b := &budget{max: o.MaxInstructions, heapMax: o.MaxHeapGrowth, done: make(chan struct{})}
	if o.MaxHeapGrowth > 0 {
		b.sample = []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
		b.heap0 = b.heapBytes()
		b.suspect = b.heap0 + uint64(o.MaxHeapGrowth)
	}
	return b
}

// overHeap reports whether the call has grown the heap past its limit. The heap metric is the
// whole process's and counts garbage not yet collected, so a heap over the limit is confirmed
// with a collection first: only live growth trips the budget. Without that, a script that churns
// garbage (Mudlet 5.1.2's table.deepcopy of a 30,000-node chain) or another world allocating at
// the same time tripped a call that keeps little. After a collection that clears the call, the
// next confirmation waits for another limit's worth of growth, so a busy allocator pays for at
// most one collection per limit allocated.
func (b *budget) overHeap() bool {
	h := b.heapBytes()
	if h <= b.suspect {
		return false
	}
	runtime.GC()
	h = b.heapBytes()
	if h > b.heap0 && int64(h-b.heap0) > b.heapMax {
		return true
	}
	b.suspect = h + uint64(b.heapMax)
	return false
}

func (b *budget) heapBytes() uint64 {
	metrics.Read(b.sample)
	if b.sample[0].Value.Kind() == metrics.KindUint64 {
		return b.sample[0].Value.Uint64()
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
func (b *budget) stop() { b.closeDone() }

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
	} else if b.heapMax > 0 && n&0xFFFF == 0 {
		if b.overHeap() {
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
