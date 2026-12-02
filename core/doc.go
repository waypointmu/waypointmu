// SPDX-License-Identifier: GPL-3.0-or-later

// Package core is the engine loop: one goroutine owns all engine state that scripts can see
// (docs/design/02-concurrency.md).
//
// Work reaches the loop through Post (never blocks), Do (waits; runs inline when already on the
// loop), Inbox (bounded batches from sources that can flood, such as socket readers), timers
// (After, Every) and Async (work on a worker pool, result posted back). Tests drive the loop
// without sleeps through a FakeClock, InlineWorkers, Step and RunUntilIdle.
//
// Choices the design leaves open, made here:
//
//   - The posted-work queue is one unbounded FIFO, so work from one Source runs in post order and
//     work from different sources in arrival order.
//   - OnLoop identifies the loop goroutine by its runtime goroutine number (parsed once per call
//     from runtime.Stack); Step and RunUntilIdle make the calling goroutine the loop for their
//     duration and must not be used while Run is running.
//   - Inbox.Put always keeps the value (game data is never dropped); its false result tells the
//     producer to stop reading until Ready fires.
//   - Async uses the network pool; AsyncKind picks a pool. After Close, Async drops the job and
//     its done callback never runs.
//   - The watchdog arms one clock timer per limit of each call (no dedicated goroutine); with a
//     FakeClock, overruns fire during Advance, on the Advance caller's goroutine.
//   - Call limits are values (CallLimits) owned by the caller; DefaultLimits holds the defaults
//     from the decisions record, and nothing in core applies them on its own.
package core
