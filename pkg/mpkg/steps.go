// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// The steps of a registry install, in the order they happen: resolving (looking the package and what it
// needs up), downloaded (one per package of the plan, itself and its dependencies; they are fetched and
// their signatures checked by then), asking (the permission question is up), installing (one per
// package), activating (switching it on in a world), then done or failed. A window shows them as a list.
const (
	StepResolving  = "resolving"
	StepDownloaded = "downloaded"
	StepAsking     = "asking"
	StepInstalling = "installing"
	StepActivating = "activating"
	StepDone       = "done"
	StepFailed     = "failed"
)

// StepEvent is one step of an install. Arg is what was asked for (the key a window follows).
type StepEvent struct {
	Arg        string `json:"arg"`
	Step       string `json:"step"`
	ID         string `json:"id,omitempty"`
	Title      string `json:"title,omitempty"`
	Version    string `json:"version,omitempty"`
	Dependency bool   `json:"dependency,omitempty"`
	Size       int64  `json:"size,omitempty"`
	Detail     string `json:"detail,omitempty"`
	Error      string `json:"error,omitempty"`
}

func (m *Manager) step(ev StepEvent) {
	if ev.Step == StepFailed || ev.Step == StepDone {
		m.record("", ev.Step == StepFailed, "install %s %s %s: %s %s", ev.Arg, ev.ID, ev.Version, ev.Step, ev.Error)
	}
	if m.o.Steps != nil {
		m.o.Steps(ev)
	}
}
