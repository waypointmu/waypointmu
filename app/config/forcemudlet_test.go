// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "testing"

func TestValidForceMudlet(t *testing.T) {
	for v, ok := range map[string]bool{"": true, "all": true, "Geyser, DB": true, "mudlet-compat/abi": true, "Gey ser": false, "x;y": false} {
		if err := validForceMudlet(v); (err == nil) != ok {
			t.Errorf("%q: %v", v, err)
		}
	}
}
