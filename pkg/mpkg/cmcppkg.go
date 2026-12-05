// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/ledger"
)

// CMCP 0.2 is a package the user installs (docs/design/25 4.5, owner 2026-12-04). It is never
// offered because a game offers CMCP, and until it is installed AND active for a world the client
// does not negotiate CMCP 0.2 with that world: it does not hold the gate ("Cobra 2" in
// Core.Supports), so the game sees a plain client. Its activation is the every-world activation
// of the extension switches (an "all worlds" rule, with excluded and included worlds); unlike the
// other extensions it is off until the user activates it (ActivatedByUser). Users who had it
// installed before keep it where it ran (MigrateCmcpPackage), and a world whose game looks like a
// CMCP game gets a one-time hint (CmcpHint, HintOnce).

// CmcpPackage is the CMCP 0.2 client package (waypointmu-libs cmcp-0.2).
const CmcpPackage = "cmcp-0.2"

// userActivated are the extensions that run only where the user activated them: no record means
// off (the other extensions are on unless switched off).
var userActivated = map[string]bool{CmcpPackage: true}

// ActivatedByUser reports whether extension id is off until the user activates it.
func ActivatedByUser(id string) bool { return userActivated[strings.ToLower(id)] }

// CmcpActive reports whether the client may negotiate CMCP 0.2 with world: cmcp-0.2 is installed
// (the client says so: it knows where its libraries are) and active there.
func CmcpActive(dataDir, world string, installed bool) bool {
	return installed && LoadExtSwitches(dataDir).Enabled(world, CmcpPackage)
}

// cmcpMigratedFile marks that MigrateCmcpPackage ran for a data folder.
func cmcpMigratedFile(dataDir string) string {
	return filepath.Join(dataDir, "packages", "cmcp-0.2.migrated")
}

// MigrateCmcpPackage keeps CMCP 0.2 where it ran before it became a package (25 4.5): when
// cmcp-0.2 is installed and has no activation yet (it ran by default), its default becomes an
// "all worlds" activation, keeping the worlds it was switched off in (they are already recorded
// as exclusions). It runs once per data folder, at the client's start, before anything asks
// CmcpActive; installed is the client's own answer. It reports whether it made the activation.
// Without cmcp-0.2 installed nothing is made: CMCP stays off until the user installs it.
func MigrateCmcpPackage(dataDir string, installed bool) (bool, error) {
	if dataDir == "" {
		return false, nil
	}
	mark := cmcpMigratedFile(dataDir)
	if _, err := os.Stat(mark); err == nil {
		return false, nil
	}
	_ = MigrateExtensions(dataDir) // extensions.json first, so its switches are the record
	unlock, err := ledger.LockFile(mark)
	if err != nil {
		return false, err
	}
	defer unlock()
	if _, err := os.Stat(mark); err == nil {
		return false, nil // the other client did it
	}
	made := false
	if installed {
		err = OpenActivations(dataDir).Mutate(func(f *activationsFile) error {
			if f.find(EveryWorld, CmcpPackage) != nil {
				return nil // switched before: the user's own choice stands
			}
			a := f.put(EveryWorld, CmcpPackage)
			a.State = StateActive
			a.Activated = time.Now().UTC()
			made = true
			return nil
		})
		if err != nil {
			return false, err
		}
	}
	if err := os.WriteFile(mark, []byte(time.Now().UTC().Format(time.RFC3339)+"\n"), 0o644); err != nil {
		return made, err
	}
	return made, nil
}

// GameMayOfferCmcp reports whether a world's game type suggests its game speaks CMCP (a game
// never reveals it to a client that has not declared it, CMCP 0.2 3.1, so the game type is what
// the client has: CobraMUSH, the server CMCP comes from).
func GameMayOfferCmcp(gameType string) bool {
	return strings.EqualFold(strings.TrimSpace(gameType), "cobramush")
}

// CmcpHint is the one line a world without cmcp-0.2 active gets, once (HintOnce).
func CmcpHint(world string, installed bool) string {
	if installed {
		return "% " + world + " may support CMCP (graphical screens), and cmcp-0.2 is not active here: /package -e " + CmcpPackage + " turns it on for this world."
	}
	return "% " + world + " may support CMCP (graphical screens). /package install " + CmcpPackage + " enables it; until then the game is shown as text."
}

// hintsFile is <data>/packages/hints.json: the one-time hints given, per hint per world.
func hintsFile(dataDir string) string { return filepath.Join(dataDir, "packages", "hints.json") }

// HintOnce reports whether hint (say CmcpPackage) is due for world, and records it as given, so
// it is true once per world and data folder (both clients share it).
func HintOnce(dataDir, hint, world string) bool {
	if dataDir == "" || world == "" {
		return false
	}
	p := hintsFile(dataDir)
	unlock, err := ledger.LockFile(p)
	if err != nil {
		return false
	}
	defer unlock()
	given := map[string][]string{}
	if b, err := os.ReadFile(p); err == nil {
		_ = json.Unmarshal(b, &given)
	}
	k := SafeWorld(world)
	if hasKey(given[hint], k) {
		return false
	}
	given[hint] = addKey(given[hint], k)
	if err := writeJSON(p, given); err != nil {
		return false
	}
	return true
}

// renameHints moves a world's given hints (hints.json) to its new SafeWorld key.
func renameHints(dataDir, old, nw string) error {
	p := hintsFile(dataDir)
	if _, err := os.Stat(p); err != nil {
		return nil
	}
	unlock, err := ledger.LockFile(p)
	if err != nil {
		return err
	}
	defer unlock()
	given := map[string][]string{}
	b, err := os.ReadFile(p)
	if err != nil {
		return err
	}
	if json.Unmarshal(b, &given) != nil {
		return nil
	}
	changed := false
	for h, l := range given {
		if hasKey(l, old) {
			given[h], changed = renameKey(l, old, nw), true
		}
	}
	if !changed {
		return nil
	}
	return writeJSON(p, given)
}
