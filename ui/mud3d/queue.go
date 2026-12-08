// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"container/heap"
	"sync"
)

// Priorities of drawing work. Among pictures being waited for, the largest ship goes first (it is
// the nearest, or the one looked at); a first quick look goes before any of them; and what nobody
// waits for yet (the next angle, preloading) goes when there is nothing else.
const (
	idle       = 0
	draftBoost = 1 << 20
)

type waiter struct {
	pri, seq int
	ready    chan struct{}
}

type waiters []*waiter

func (w waiters) Len() int { return len(w) }
func (w waiters) Less(i, j int) bool {
	return w[i].pri > w[j].pri || (w[i].pri == w[j].pri && w[i].seq < w[j].seq)
}
func (w waiters) Swap(i, j int) { w[i], w[j] = w[j], w[i] }
func (w *waiters) Push(x any)   { *w = append(*w, x.(*waiter)) }
func (w *waiters) Pop() any {
	old := *w
	n := len(old)
	x := old[n-1]
	*w = old[:n-1]
	return x
}

// queue admits a few pieces of work at a time, the most urgent first.
type queue struct {
	mu   sync.Mutex
	free int
	seq  int
	wait waiters
}

func (q *queue) enter(pri int) {
	q.mu.Lock()
	if q.free > 0 {
		q.free--
		q.mu.Unlock()
		return
	}
	q.seq++
	w := &waiter{pri: pri, seq: q.seq, ready: make(chan struct{})}
	heap.Push(&q.wait, w)
	q.mu.Unlock()
	<-w.ready
}

func (q *queue) leave() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if len(q.wait) > 0 {
		close(heap.Pop(&q.wait).(*waiter).ready)
		return
	}
	q.free++
}

func (q *queue) waiting() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return len(q.wait)
}
