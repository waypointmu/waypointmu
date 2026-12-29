// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// history_batch.go: what a game sent while nobody was looking, given to packages that ask
// (wpmu.history.on) as one batch per world (docs/design/42-history-load.md). A direct or hosted
// relay world's batch is delivered when its replay ends; a world a squatter holds has no mark for
// the end of its replay, so the batch goes when nothing old has arrived for a moment, or before
// the first live message.

import (
	"encoding/json"
	"slices"
	"time"

	"github.com/waypointmu/waypointmu/abi"
)

const (
	batchMost  = 5000 // lines, and messages, of one batch: the newest are kept
	batchQuiet = 250 * time.Millisecond
)

// historyBatch is one world's batch being collected.
type historyBatch struct {
	lines, gmcp []any
	gap         bool
	truncated   bool
	timer       *time.Timer // a squatter's world (attKeepOld)
}

func jsonValue(raw string) any {
	var v any
	if json.Unmarshal([]byte(raw), &v) != nil {
		return raw
	}
	return v
}

func (e *Engine) batch(world string) *historyBatch {
	b := e.histBatch[world]
	if b == nil {
		if e.histBatch == nil {
			e.histBatch = map[string]*historyBatch{}
		}
		b = &historyBatch{}
		e.histBatch[world] = b
	}
	return b
}

// add appends v, keeping the newest batchMost (trimmed in chunks).
func (b *historyBatch) add(to *[]any, v any) {
	*to = append(*to, v)
	if len(*to) >= batchMost+batchMost/4 {
		*to = append([]any(nil), (*to)[len(*to)-batchMost:]...)
		b.truncated = true
	}
}

func (e *Engine) historyGap(world string) { e.batch(world).gap = true }

func (e *Engine) keepHistoryLine(world, text string) {
	b := e.batch(world)
	b.add(&b.lines, map[string]any{"text": text})
}

func (e *Engine) keepHistoryGMCP(world, name, raw string) {
	b := e.batch(world)
	var data any
	if raw != "" {
		data = jsonValue(raw)
	}
	b.add(&b.gmcp, map[string]any{"package": name, "data": data})
}

func (e *Engine) dropHistory(world string) {
	if b := e.histBatch[world]; b != nil && b.timer != nil {
		b.timer.Stop()
	}
	delete(e.histBatch, world)
}

// deliverHistory raises the world's batch, if there is one.
func (e *Engine) deliverHistory(world string) {
	b := e.histBatch[world]
	if b == nil {
		return
	}
	e.dropHistory(world)
	var bus *eventBus
	if e.sc != nil {
		bus = e.sc.bus
	}
	if bus != nil { // a batch nobody took is part of this one
		if p := bus.Kept(world, abi.HistoryEvent); p != nil {
			if taken, _ := p["taken"].(map[string]bool); len(taken) == 0 {
				lines, _ := p["lines"].([]any)
				msgs, _ := p["gmcp"].([]any)
				b.lines, b.gmcp = append(slices.Clip(lines), b.lines...), append(slices.Clip(msgs), b.gmcp...)
				b.gap = b.gap || p["gap"] == true
				b.truncated = b.truncated || p["truncated"] == true
			}
		}
	}
	for _, l := range []*[]any{&b.lines, &b.gmcp} {
		if len(*l) > batchMost {
			*l, b.truncated = (*l)[len(*l)-batchMost:], true
		}
	}
	if bus == nil || len(b.lines) == 0 && len(b.gmcp) == 0 && !b.gap {
		return
	}
	// kept for a package that subscribes later; "taken" says who has had it (abi history.on)
	p := map[string]any{
		"world": world, "gap": b.gap, "truncated": b.truncated, "lines": b.lines, "gmcp": b.gmcp,
		"taken": map[string]bool{},
	}
	bus.Raise(world, abi.HistoryEvent, p)
	bus.Keep(world, abi.HistoryEvent, p)
}

// forgetHistory drops what is held of a world's replays (the world is gone, or the account).
func (e *Engine) forgetHistory(world string) {
	e.dropHistory(world)
	if e.sc != nil && e.sc.bus != nil {
		e.sc.bus.Keep(world, abi.HistoryEvent, nil)
	}
}

// lateEvent gives a kept event to a new subscriber, as old news: nothing it sends goes out.
func (e *Engine) lateEvent(deliver func()) {
	time.AfterFunc(0, func() {
		e.post(func() {
			was := e.replaying
			e.replaying = true
			defer func() { e.replaying = was }()
			deliver()
		})
	})
}

// attSettle arms the delivery of a squatter world's batch, anew with each old item.
func (e *Engine) attSettle(world string) {
	b := e.batch(world)
	if b.timer != nil {
		b.timer.Reset(batchQuiet)
		return
	}
	b.timer = time.AfterFunc(batchQuiet, func() {
		e.post(func() {
			if e.histBatch[world] == b {
				e.attHistory(world)
			}
		})
	})
}

// attHistory delivers a squatter world's batch before anything live: nothing sent from the
// listener goes out.
func (e *Engine) attHistory(world string) {
	if b := e.histBatch[world]; b == nil || b.timer == nil {
		return
	}
	e.att.replay = true
	defer func() { e.att.replay = false }()
	e.deliverHistory(world)
}

func (e *Engine) attKeepOld(world, name string, data json.RawMessage) {
	e.keepHistoryGMCP(world, name, string(data))
	e.attSettle(world)
}
