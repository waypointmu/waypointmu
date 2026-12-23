// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"

	gmcpkg "github.com/waypointmu/gmcpkg"
)

// A shipped world package that declares attributes["waypointmu-client"].activeByDefault is on in every world
// that made no choice, whatever its stored record says: an account that installed it under the older
// "shipped world packages are available but off by default" policy has Default=false saved, and that
// is the age of the record, not a decision. The manifest's declaration is applied when the records
// are read (declaredDefault), so nothing saved is rewritten and a later release that changes the
// declaration takes effect at once. The player's own decisions stay: a world's explicit on/off is
// in its own activation, and turning the package off for every world is remembered (defaultOffFile)
// so it is never read as the old policy. An off made before that memory existed cannot be told
// from the old policy and is not recoverable.
const defaultOffFile = "default-off.json"

func (m *Manager) defaultOffPath() string { return filepath.Join(m.stdDir(), defaultOffFile) }

func (m *Manager) readDefaultOff() map[string]bool {
	out := map[string]bool{}
	if b, err := os.ReadFile(m.defaultOffPath()); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

// rememberDefaultOff records (or forgets) the player's choice to have a package off in every world
// that made no choice.
func (m *Manager) rememberDefaultOff(id string, off bool) {
	l := m.readDefaultOff()
	if l[id] == off {
		return
	}
	if off {
		l[id] = true
	} else {
		delete(l, id)
	}
	b, _ := json.Marshal(l)
	if err := os.MkdirAll(m.stdDir(), 0o755); err == nil {
		_ = os.WriteFile(m.defaultOffPath(), b, 0o644)
	}
}

// declaredDefault returns recs with the default of each shipped world package that declares
// activeByDefault set on, unless the player turned that default off.
func (m *Manager) declaredDefault(recs []gmcpkg.Installed) []gmcpkg.Installed {
	var off map[string]bool
	var out []gmcpkg.Installed
	for i, r := range recs {
		if r.Default || r.Kind != "world" || r.ClientWide || r.World != "" || r.Disabled || !ActiveByDefaultDeclared(r.Attributes) || !m.officialRecord(r) {
			continue
		}
		if off == nil {
			off = m.readDefaultOff()
		}
		if off[r.ID] {
			continue
		}
		if out == nil {
			out = append([]gmcpkg.Installed(nil), recs...)
		}
		out[i].Default = true
	}
	if out == nil {
		return recs
	}
	return out
}
