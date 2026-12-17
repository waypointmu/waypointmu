// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/lang/tf/boot"
)

// Tests never reach the library registry or wait on a library question: every on-demand offer is
// answered "declined" unless a test sets its own answer (withLibOffers).
func init() { libOfferHook = func(string) string { return boot.OfferDeclined } }

// offers records the on-demand libraries offered during a test.
type offers struct {
	mu    sync.Mutex
	asked []string
}

func (o *offers) list() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	return strings.Join(o.asked, " ")
}

// withLibOffers answers on-demand offers with answer(id) for one test (set it before the engine
// starts) and records what was offered.
func withLibOffers(t interface{ Cleanup(func()) }, answer func(id string) string) *offers {
	o := &offers{}
	old := libOfferHook
	libOfferHook = func(id string) string {
		o.mu.Lock()
		o.asked = append(o.asked, id)
		o.mu.Unlock()
		return answer(id)
	}
	t.Cleanup(func() { libOfferHook = old })
	return o
}
