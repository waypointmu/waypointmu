// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import "github.com/waypointmu/waypointmu/pkg/mpkg"

// packageState is one package of a world, with what runs of it.
type packageState struct {
	Name      string `json:"name"`
	Kind      string `json:"kind"`
	Version   string `json:"version,omitempty"`
	Trust     string `json:"trust,omitempty"`
	Scope     string `json:"scope,omitempty"`
	Signer    string `json:"signer,omitempty"`
	Origin    string `json:"origin,omitempty"`
	Enabled   bool   `json:"enabled"`
	Linked    bool   `json:"linked,omitempty"`
	Breached  bool   `json:"switchedOffForLimits,omitempty"`
	Running   bool   `json:"codeRunning"`
	Presented bool   `json:"presentedAsGmcpPlus"`
	FromGame  bool   `json:"fromGame,omitempty"`
	WhyNoCode string `json:"whyCodeDoesNotRun,omitempty"`
}

// packageStates lists a world's packages. It runs on the engine's loop.
func packageStates(m *mpkg.Manager, world string) []packageState {
	out := []packageState{}
	running := map[string]bool{}
	for _, id := range m.Running(world) {
		running[id] = true
	}
	at := map[string]int{}
	for _, r := range m.List(world) {
		at[r.Name] = len(out)
		out = append(out, packageState{Name: r.Name, Kind: r.Kind, Version: r.Version, Trust: r.Trust, Scope: r.Scope,
			Signer: r.Signer, Origin: r.Origin, Enabled: r.Enabled, Linked: r.Linked, Breached: r.Breached, Running: running[r.Name]})
	}
	for _, l := range m.Presented(world) {
		i, ok := at[l.Manifest.ID]
		if !ok {
			i = len(out)
			at[l.Manifest.ID] = i
			out = append(out, packageState{Name: l.Manifest.ID, Kind: l.Manifest.Kind, Version: l.Manifest.Version,
				Enabled: true, Running: running[l.Manifest.ID]})
		}
		out[i].Presented, out[i].FromGame, out[i].WhyNoCode = true, l.FromGame, l.Why
	}
	return out
}
