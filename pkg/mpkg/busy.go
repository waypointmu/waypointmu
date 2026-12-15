// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import "strconv"

// BusyEvent is one step of work the player waits for, in the shape a client's busy indicator
// takes: Phase is "begin", "update" or "end", and ID names the piece of work from begin to end.
type BusyEvent struct {
	ID    string `json:"id"`
	Phase string `json:"phase"`
	Label string `json:"label,omitempty"`
	N     int    `json:"n,omitempty"`
	Count int    `json:"count,omitempty"`
}

// loading reports the loading of count packages: step before each one, end after the last. With
// none, or no one to tell, nothing is said.
func (m *Manager) loading(world string, count int) (step, end func()) {
	if m.o.Busy == nil || count == 0 {
		return func() {}, func() {}
	}
	m.busyNext++
	ev := BusyEvent{ID: "packages-" + strconv.Itoa(m.busyNext), Phase: "begin", Label: "Loading packages", Count: count}
	m.o.Busy(world, ev)
	ev.Phase = "update"
	step = func() {
		ev.N++
		m.o.Busy(world, ev)
	}
	return step, func() { m.o.Busy(world, BusyEvent{ID: ev.ID, Phase: "end"}) }
}
