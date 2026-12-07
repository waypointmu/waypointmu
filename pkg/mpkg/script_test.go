// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/waypointmu/waypointmu/pkg"
)

// installSettingsWPK puts a script package that declares settings in the library and activates
// it in each world: what the library's settings, rename and listing behaviour is tested with.
func installSettingsWPK(t *testing.T, m *Manager, id, settings string, worlds ...string) error {
	t.Helper()
	specs, err := pkg.ParseSettings(json.RawMessage(settings))
	if err != nil {
		return err
	}
	if _, ok := m.lib.Entry(id); !ok {
		if _, err := m.lib.Add(NewCopy{ID: id, Kind: KindWPK, Scope: ScopeWorld, Scopes: []string{ScopeWorld}, Trust: TrustUser,
			Version: LibVersion{Version: "1.0.0", SHA256: "ab", Lang: "lua", Entry: "init.lua", Settings: specs},
			Fill: func(d string) error {
				if err := os.MkdirAll(d, 0o755); err != nil {
					return err
				}
				return os.WriteFile(filepath.Join(d, "init.lua"), []byte("x = 1"), 0o644)
			}}); err != nil {
			return err
		}
	}
	for _, w := range worlds {
		done, _, gotErr := finish(t)
		m.Activate(w, id, ActivateOptions{}, done)
		if *gotErr != nil {
			return *gotErr
		}
	}
	return nil
}
