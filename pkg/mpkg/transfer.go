// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// How the download and installation of a game's offered packages stands, for a progress bar and a
// status line (Options.Transfer), and calling it off. Nothing here carries an address: a signed link's
// query is what lets its holder fetch.

import (
	"context"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// The stages of a Transfer. Connecting, downloading, retrying and checking can be called off;
// waiting is for the player's answer to a question; installed, failed and cancelled are how it
// ended; idle says there is nothing to show any more.
const (
	TransferIdle        = ""
	TransferConnecting  = "connecting"
	TransferDownloading = "downloading"
	TransferRetrying    = "retrying"
	TransferChecking    = "checking"
	TransferWaiting     = "waiting"
	TransferInstalling  = "installing"
	TransferInstalled   = "installed"
	TransferFailed      = "failed"
	TransferCancelled   = "cancelled"
)

// Transfer is the state of one world's set of offered packages.
type Transfer struct {
	World string `json:"world"`
	Stage string `json:"stage"`
	// Name is the package being fetched, N its place (from 1) among the Of that are downloaded.
	Name string `json:"name,omitempty"`
	N    int    `json:"n,omitempty"`
	Of   int    `json:"of,omitempty"`
	// Done and Total are bytes of the whole set; Total is 0 when the game did not give every size.
	Done  int64 `json:"done"`
	Total int64 `json:"total"`
	// Message is one short line for a status bar.
	Message   string `json:"message,omitempty"`
	CanCancel bool   `json:"canCancel,omitempty"`
	CanRetry  bool   `json:"canRetry,omitempty"`
}

// Active reports that work is going on: a progress bar belongs on the screen.
func (t Transfer) Active() bool {
	switch t.Stage {
	case TransferConnecting, TransferDownloading, TransferRetrying, TransferChecking, TransferInstalling:
		return true
	}
	return false
}

var errCancelled = errors.New("the download was cancelled")

// transferEvery is how often, at most, the bytes of a download are reported.
const transferEvery = 100 * time.Millisecond

// job is one set being fetched and installed. Its state is shared by the loop and the goroutine
// that downloads.
type job struct {
	m      *Manager
	ctx    context.Context
	cancel context.CancelCauseFunc

	mu     sync.Mutex
	t      Transfer
	last   time.Time
	posted bool
	over   bool   // ended: nothing more is reported
	failed string // why the set, or a part of it, did not come or install
	done   bool   // something was installed
}

// newJob starts reporting for a world's offers; nil when none of them has to be downloaded.
func (m *Manager) newJob(world string, offers []gmcpkg.Offer) *job {
	n, total, known := 0, int64(0), true
	for _, o := range offers {
		if o.Data != nil || o.URL == "" {
			continue
		}
		n++
		total += int64(o.Size)
		known = known && o.Size > 0
	}
	if n == 0 {
		return nil
	}
	if !known {
		total = 0
	}
	j := &job{m: m, t: Transfer{World: world, Of: n, Total: total}}
	j.ctx, j.cancel = context.WithCancelCause(context.Background())
	if m.jobs == nil {
		m.jobs = map[string]*job{}
	}
	m.jobs[world] = j
	j.stage(TransferConnecting, "Connecting to the game's server…")
	j.flush()
	return j
}

// stage moves the job on and reports it. Safe from any goroutine, and with a nil job.
func (j *job) stage(stage, message string) {
	if j == nil {
		return
	}
	j.mu.Lock()
	j.t.Stage, j.t.Message = stage, message
	j.t.CanCancel = stage == TransferConnecting || stage == TransferDownloading || stage == TransferRetrying || stage == TransferChecking
	j.mu.Unlock()
	j.post(true)
}

// offer says which package is being fetched.
func (j *job) offer(o gmcpkg.Offer, n int) {
	j.mu.Lock()
	j.t.Name, j.t.N = strings.TrimSpace(path.Base(o.ID)+" "+o.Version), n
	j.mu.Unlock()
}

// bytes reports how much of the set has come.
func (j *job) bytes(done int64) {
	j.mu.Lock()
	if j.t.Total > 0 {
		done = min(done, j.t.Total)
	}
	j.t.Done = done
	now := time.Now()
	due := now.Sub(j.last) >= transferEvery
	if due {
		j.last = now
	}
	j.mu.Unlock()
	if due {
		j.post(false)
	}
}

// post has the loop report the job's state.
func (j *job) post(always bool) {
	j.mu.Lock()
	skip := j.over || j.posted && !always
	j.posted = true
	j.mu.Unlock()
	if skip || j.m.o.Loop == nil || j.m.o.Loop.OnLoop() {
		if !skip {
			j.flush()
		}
		return
	}
	j.m.o.Loop.Post(0, j.flush)
}

// flush reports the job's state. On the loop.
func (j *job) flush() {
	if j == nil {
		return
	}
	j.mu.Lock()
	t, over := j.t, j.over
	j.posted = false
	j.mu.Unlock()
	if !over {
		j.m.tell(t)
	}
}

func (m *Manager) record(world string, failed bool, format string, a ...any) {
	if m.o.Record != nil {
		m.o.Record(world, failed, fmt.Sprintf(format, a...))
	}
}

func (m *Manager) tell(t Transfer) {
	// a change of stage, not every step of a download
	if m.o.Record != nil && m.recorded[t.World] != t.Stage {
		if m.recorded == nil {
			m.recorded = map[string]string{}
		}
		m.recorded[t.World] = t.Stage
		bad := t.Stage == TransferFailed || t.Stage == TransferCancelled
		size := ""
		if t.Of > 0 {
			size = fmt.Sprintf(" (%d of %d, %d of %d bytes)", t.N, t.Of, t.Done, t.Total)
		}
		m.record(t.World, bad, "packages %s: %s%s", t.Stage, t.Message, size)
	}
	if m.o.Transfer != nil {
		m.o.Transfer(t)
	}
}

// fail notes why the set, or a part of it, did not come. The first reason is kept.
func (j *job) fail(why string) {
	if j == nil {
		return
	}
	j.mu.Lock()
	defer j.mu.Unlock()
	if j.failed == "" {
		j.failed = why
	}
}

func (j *job) installed() {
	if j != nil {
		j.mu.Lock()
		j.done = true
		j.mu.Unlock()
	}
}

func (j *job) context() context.Context {
	if j == nil {
		return context.Background()
	}
	return j.ctx
}

func (j *job) cancelled() bool { return j != nil && errors.Is(context.Cause(j.ctx), errCancelled) }

// end reports how the job went and marks the results that a retry would take up again. On the loop.
func (j *job) end(results []OfferResult) {
	if j == nil {
		return
	}
	j.mu.Lock()
	j.over = true
	t := Transfer{World: j.t.World}
	failed, done := j.failed, j.done
	j.mu.Unlock()
	cancelled := j.cancelled()
	j.cancel(nil)
	if j.m.jobs[t.World] == j {
		delete(j.m.jobs, t.World)
	}
	switch {
	case cancelled:
		t.Stage, t.Message, t.CanRetry = TransferCancelled, "Package download cancelled. /package retry starts it again.", true
	case failed != "":
		what := "Packages not installed: "
		if done { // the rest of the set is in
			what = "Not every package was installed: "
		}
		t.Stage, t.Message, t.CanRetry = TransferFailed, what+failed+".", true
	case done:
		t.Stage, t.Message = TransferInstalled, "Packages installed."
	}
	if t.CanRetry {
		for i := range results {
			results[i].Retry = results[i].State != OfferRunning
		}
	}
	if t.Stage == TransferFailed {
		if j.m.failedSets == nil {
			j.m.failedSets = map[string]Transfer{}
		}
		j.m.failedSets[t.World] = t
	}
	j.m.tell(t)
}

// SetRetry says how a world's failed or cancelled download is started again (the presentation
// layer, which holds what the game offered). retry reports whether there was one.
func (m *Manager) SetRetry(retry func(world string) bool) { m.retry = retry }

// RetryTransfer starts a world's failed or cancelled download again. On the loop.
func (m *Manager) RetryTransfer(world string) bool {
	return m.retry != nil && m.retry(world)
}

// TransferWorld is world when it has a download or a failure, else the only world that has: what a
// command typed elsewhere means. On the loop.
func (m *Manager) TransferWorld(world string) string {
	all := m.Transfers()
	if slices.ContainsFunc(all, func(t Transfer) bool { return t.World == world }) || len(all) != 1 {
		return world
	}
	return all[0].World
}

// Transfers is what is under way or failed, for a display that has just appeared. On the loop.
func (m *Manager) Transfers() []Transfer {
	var out []Transfer
	for _, j := range m.jobs {
		j.mu.Lock()
		out = append(out, j.t)
		j.mu.Unlock()
	}
	for w, t := range m.failedSets {
		if m.jobs[w] == nil {
			out = append(out, t)
		}
	}
	slices.SortFunc(out, func(a, b Transfer) int { return strings.Compare(a.World, b.World) })
	return out
}

// CancelTransfer calls off a world's download: its requests end, and nothing is installed. It
// reports whether there was one that could still be called off. On the loop.
func (m *Manager) CancelTransfer(world string) bool {
	j := m.jobs[world]
	if j == nil {
		return false
	}
	j.mu.Lock()
	can := j.t.CanCancel
	j.mu.Unlock()
	if can {
		j.cancel(errCancelled)
	}
	return can
}

// DismissTransfer takes a world's failure off the screen. On the loop.
func (m *Manager) DismissTransfer(world string) {
	if _, ok := m.failedSets[world]; ok && m.jobs[world] == nil {
		delete(m.failedSets, world)
		m.tell(Transfer{World: world})
	}
}
