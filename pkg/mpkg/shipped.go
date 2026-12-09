// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// shippedFile records, per package, the newest version InstallShipped has put in this data folder,
// so a user who removed a shipped package is not given it back at every start.
const shippedFile = "shipped.json"

// InstallShipped installs a signed package that came with the client (its archive embedded in the
// program), without a question and without the network. It is for packages that are part of the
// product, as much as the program itself: the install still checks the signature against the
// built-in root. It is part of the client, so it is fully trusted: the permissions it declares are granted
// (once per shipped version, so a user who later revokes one is not overruled at the next start).
//
// It installs when the package is not installed yet or an older version is, and then once per
// shipped version: a user who removes it keeps it removed until the program ships a newer one.
// A newer version already installed (from the repository, say) is never replaced. Later versions
// come from the repository by the usual update. Call it on the loop; done is called on it, with
// an empty message when there was nothing to do.
func (m *Manager) InstallShipped(archive []byte, done Done) {
	p, err := gmcpkg.Open(archive)
	if err != nil {
		done.call("", fmt.Errorf("a shipped package cannot be read: %w", err))
		return
	}
	id, ver := p.Manifest.ID, p.Manifest.Version
	seeded := m.readShipped()
	if v, ok := seeded[id]; ok && gmcpkg.InRange(v, ">="+ver) {
		done.call("", nil)
		return
	}
	if r, ok := m.stdGet("", id); ok && gmcpkg.InRange(r.Version, ">="+ver) {
		m.grantShipped(id, p.Manifest.Permissions)
		if m.officialRecord(r) {
			m.shippedClientWide(id, p.Manifest)
		}
		m.writeShipped(id, r.Version)
		done.call("", nil)
		return
	}
	dir := filepath.Join(m.o.DataDir, "cache", "shipped")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		done.call("", err)
		return
	}
	file := filepath.Join(dir, strings.ReplaceAll(id, "/", "-")+"-"+ver+".mudcpk")
	if err := os.WriteFile(file, archive, 0o600); err != nil {
		done.call("", err)
		return
	}
	run(m, func(ctx context.Context) ([]gmcpkg.Installed, error) {
		g, err := m.Std()
		if err != nil {
			return nil, err
		}
		return g.Seed(ctx, []string{file})
	}, func(got []gmcpkg.Installed, err error) {
		os.Remove(file)
		if err != nil {
			done.call("", fmt.Errorf("%s: %w", id, err))
			return
		}
		// What was running is the old copy: stop it, and run the new one where it ran. (A normal
		// install does the same: stdCommit.) Without this the user keeps the old version in memory
		// until the next start, and sees the old page.
		var was []string
		if len(got) > 0 {
			was = m.stdStopAll(id, false)
		}
		m.grantShipped(id, p.Manifest.Permissions)
		if r, ok := m.stdGet("", id); ok && m.officialRecord(r) {
			m.shippedClientWide(id, p.Manifest)
		}
		for _, w := range was {
			if err := m.stdStart(w, id, nil); err != nil {
				m.logf(w, "%% package %s: %v", id, err)
			}
		}
		m.writeShipped(id, ver)
		m.stdChanged()
		if len(got) == 0 {
			done.call("", nil)
			return
		}
		done.call("% "+id+" "+ver+" came with the client and is installed.", nil)
	})
}

// grantShipped allows every permission a shipped package declares, in every world.
func (m *Manager) grantShipped(id string, perms []gmcpkg.Permission) {
	g, err := m.Std()
	if err != nil {
		return
	}
	yes := true
	for _, pm := range perms {
		_ = g.SetGrant("", id, "*", pm.Name, &yes)
	}
	m.stdChanged()
}

// shippedClientWide runs a shipped client-level extension client-wide with no client-level
// question: it is part of the client (the caller has checked it is official). An earlier copy
// that ran per world (the object editor before it became an extension) moves up with it. It is
// only ever what the manifest says: a package not written for client-wide use is left as it is.
func (m *Manager) shippedClientWide(id string, man gmcpkg.Manifest) {
	if man.Kind != "extension" || !man.Allows("global") {
		return
	}
	g, err := m.Std()
	if err != nil {
		return
	}
	if err := g.SetClientWide(id, true); err != nil {
		m.logf("", "%% %s could not be set to run for the whole client: %v", id, err)
		return
	}
	m.stdChanged()
}

func (m *Manager) readShipped() map[string]string {
	out := map[string]string{}
	if b, err := os.ReadFile(filepath.Join(m.o.DataDir, shippedFile)); err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (m *Manager) writeShipped(id, ver string) {
	s := m.readShipped()
	s[id] = ver
	if b, err := json.MarshalIndent(s, "", " "); err == nil {
		_ = os.WriteFile(filepath.Join(m.o.DataDir, shippedFile), b, 0o644)
	}
}
