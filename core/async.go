// SPDX-License-Identifier: GPL-3.0-or-later

package core

import (
	"context"
	"sync"
)

// Kind picks a worker pool, so a slow download never delays a store query.
type Kind int

const (
	KindNetwork Kind = iota // HTTP downloads, DNS and dial, package fetching and hashing
	KindStore               // store queries over the cap, file reads and writes, log rotation
	numKinds
)

// Async runs work on a network worker and then posts done(result, err) back to the loop.
// work must not touch loop-owned state; done may. After Close the job is dropped.
func Async[T any](l *Loop, src Source, work func(ctx context.Context) (T, error), done func(T, error)) {
	AsyncKind(l, KindNetwork, src, work, done)
}

// AsyncKind is Async on the pool for kind.
func AsyncKind[T any](l *Loop, kind Kind, src Source, work func(ctx context.Context) (T, error), done func(T, error)) {
	if l.workers == nil { // InlineWorkers: run on the loop's next step
		l.Post(src, func() {
			v, err := work(context.Background())
			done(v, err)
		})
		return
	}
	l.workers.submit(kind, func(ctx context.Context) {
		v, err := work(ctx)
		l.Post(src, func() { done(v, err) })
	})
}

// Detached is Async on a goroutine of its own, for work that may wait a long time on a network peer
// (a download, a dial): it takes no pool worker, so a peer that stalls holds up no other work. work's
// context ends when the loop closes, and Close waits for work to return.
func Detached[T any](l *Loop, src Source, work func(ctx context.Context) (T, error), done func(T, error)) {
	w := l.workers
	if w == nil {
		AsyncKind(l, KindNetwork, src, work, done)
		return
	}
	// the pool lock orders this against close: nothing is added once close has begun to wait
	p := w.pools[KindNetwork]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	w.wg.Add(1)
	go func() {
		defer w.wg.Done()
		v, err := work(w.ctx)
		l.Post(src, func() { done(v, err) })
	}()
}

type workerPools struct {
	ctx    context.Context
	cancel context.CancelFunc
	pools  [numKinds]*pool
	wg     sync.WaitGroup
}

type pool struct {
	mu     sync.Mutex
	cond   *sync.Cond
	jobs   []func(context.Context)
	closed bool
}

func newWorkerPools(n int) *workerPools {
	ctx, cancel := context.WithCancel(context.Background())
	w := &workerPools{ctx: ctx, cancel: cancel}
	for k := range w.pools {
		p := &pool{}
		p.cond = sync.NewCond(&p.mu)
		w.pools[k] = p
		for range n {
			w.wg.Add(1)
			go w.work(p)
		}
	}
	return w
}

func (w *workerPools) submit(k Kind, job func(context.Context)) {
	p := w.pools[k]
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.closed {
		return
	}
	p.jobs = append(p.jobs, job) // unbounded: submitting never blocks the loop
	p.cond.Signal()
}

func (w *workerPools) work(p *pool) {
	defer w.wg.Done()
	for {
		p.mu.Lock()
		for len(p.jobs) == 0 && !p.closed {
			p.cond.Wait()
		}
		if p.closed {
			p.mu.Unlock()
			return
		}
		job := p.jobs[0]
		p.jobs = p.jobs[1:]
		p.mu.Unlock()
		job(w.ctx)
	}
}

// close cancels running jobs' context, drops queued jobs and waits for every worker to return.
func (w *workerPools) close() {
	w.cancel()
	for _, p := range w.pools {
		p.mu.Lock()
		p.closed = true
		p.jobs = nil
		p.cond.Broadcast()
		p.mu.Unlock()
	}
	w.wg.Wait()
}
