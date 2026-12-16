// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_nojs && js

package js

import "github.com/waypointmu/waypointmu/perm"

// fetch_test.go (httptest clients) does not build on js/wasm; its denyNet is needed elsewhere.
type denyNet struct{}

func (denyNet) Decide(perm.Principal, perm.Capability) (perm.Decision, bool) { return perm.Deny, true }
func (denyNet) Remember(perm.Principal, perm.Capability, string) (bool, error) {
	return true, nil
}
