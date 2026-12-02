package lua

import (
	"context"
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
	}
	return b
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
		if h := b.heapBytes(); h > b.heap0 && int64(h-b.heap0) > b.heapMax {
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
