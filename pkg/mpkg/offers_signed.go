// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// What a game signed itself is installed without asking (the player's setting, on by default in the app): every
// package of the plan is approved by the certificate of the very host:port connected to, needs nothing beyond the
// sandbox, and is nothing the player removed or declined. Anything else is asked about as before.

import (
	"fmt"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// declinedVersionRemoved stands for every version in the mark a removal leaves (stdDeclineKey).
const declinedVersionRemoved = "removed"

// autoSigned reports whether the game's signed packages install by themselves in this world. Never through a
// relay: the address the certificate names is then not one this computer connected to.
func (m *Manager) autoSigned(world string, connRelayed bool) bool {
	_, _, _, relayed := ParseRelayWorld(world)
	return !relayed && !connRelayed && m.o.AutoInstallSigned != nil && m.o.AutoInstallSigned(world)
}

const gameYesFile = "game-yes.json"

// gameYes is which key each game had when the player last said yes to its packages (AskFirst).
func (m *Manager) gameYes() (*originPins, error) {
	m.pinsMu.Lock()
	defer m.pinsMu.Unlock()
	if m.said == nil {
		p, err := openPins(m.o.DataDir, gameYesFile)
		if err != nil {
			return nil, err
		}
		m.said = p
	}
	return m.said, nil
}

// firstFromGame: the world asks the first time (AskFirst), these are packages the game signed, and the player
// has not said yes to this game under the key it has now.
func (m *Manager) firstFromGame(world, origin string, changes []gmcpkg.Change) bool {
	if m.o.AskFirst == nil || !m.o.AskFirst(world) || !slices.ContainsFunc(changes, func(c gmcpkg.Change) bool { return c.GameSigned }) {
		return false
	}
	keys, err := m.gameKeys()
	if err != nil {
		return true
	}
	said, err := m.gameYes()
	if err != nil {
		return true
	}
	key := keys.Pin(origin)
	return key == "" || said.Pin(origin) != key
}

// rememberYes notes the key of a game whose signed packages the player said yes to.
func (m *Manager) rememberYes(world, origin string, changes []gmcpkg.Change) {
	if !m.firstFromGame(world, origin, changes) {
		return
	}
	keys, err := m.gameKeys()
	if err == nil {
		var said *originPins
		if said, err = m.gameYes(); err == nil && keys.Pin(origin) != "" {
			err = said.SetPin(origin, keys.Pin(origin))
		}
	}
	if err != nil {
		m.logf(world, "%% %v", err)
	}
}

// whyAsk says why a game's offer still needs the player's yes; "" when it does not.
func (m *Manager) whyAsk(world, origin string, changes []gmcpkg.Change) string {
	inPlan := func(id string) bool {
		return slices.ContainsFunc(changes, func(c gmcpkg.Change) bool { return c.ID == id })
	}
	fromThisGame := func(id string) bool {
		if inPlan(id) {
			return true
		}
		r, ok := m.stdGet(world, id)
		return ok && r.Origin == "game:"+origin
	}
	for _, c := range changes {
		switch {
		case c.Action == gmcpkg.ActionRefused:
			return c.ID + " cannot be installed: " + c.Error
		case !c.GameSigned && c.Signer == "":
			return c.ID + " is not signed"
		case !c.GameSigned:
			return c.ID + " is not approved by a current certificate of this game"
		case c.Action != gmcpkg.ActionNew && c.Action != gmcpkg.ActionUpdate && c.Action != gmcpkg.ActionReinstall:
			return c.ID + " would replace a newer version"
		case c.FullAccess:
			return c.ID + " runs outside the sandbox"
		case c.Takeover != nil:
			return c.ID + " comes from someone else than the installed one"
		case c.KeyChanged:
			return c.ID + " is signed with another key than the installed one"
		case c.Converted != nil || c.CanTrustFile || c.ClientWide || c.CanClientWide:
			return c.ID + " asks for more than a game's package does"
		case m.playerSaidNo(world, origin, c.ID):
			return "you removed, switched off or declined " + c.ID + " before"
		}
		for _, ask := range c.Permissions {
			if !ask.Granted && ask.Name != "send" && ask.Name != "lines" {
				return c.ID + " asks to " + engineWording(ask.Name)
			}
		}
		for _, id := range slices.Concat(c.UsesCodeOf, c.ReadsDataOf) {
			if !fromThisGame(id) {
				return c.ID + " uses " + id + ", which is not from this game"
			}
		}
	}
	return ""
}

// playerSaidNo: the player took the package out of the world, switched it off, or said no to the game's offer of
// it (any version).
func (m *Manager) playerSaidNo(world, origin, id string) bool {
	if a := m.PackageActivation(world, id); a.Choice == "off" || a.Removed || a.Suspended {
		return true
	}
	prefix := stdDeclineKey(origin, gmcpkg.Offer{ID: id})
	return slices.ContainsFunc(m.index(world).Declined, func(k string) bool { return strings.HasPrefix(k, prefix) })
}

// rememberRemoval keeps a game's package the player uninstalled from coming back by itself.
func (m *Manager) rememberRemoval(world string, r gmcpkg.Installed) {
	origin, ok := strings.CutPrefix(r.Origin, "game:")
	if !ok || world == "" {
		return
	}
	rememberStdDeclines(m.index(world), origin, []gmcpkg.Offer{{ID: r.ID, Version: declinedVersionRemoved}})
	if err := m.save(world); err != nil {
		m.logf(world, "%% %v", err)
	}
}

// forgetStdDeclines drops the marks of packages the player has now said yes to.
func (m *Manager) forgetStdDeclines(world, origin string, changes []gmcpkg.Change) {
	ix := m.index(world)
	n := len(ix.Declined)
	for _, c := range changes {
		prefix := stdDeclineKey(origin, gmcpkg.Offer{ID: c.ID})
		ix.Declined = slices.DeleteFunc(ix.Declined, func(k string) bool { return strings.HasPrefix(k, prefix) })
	}
	if len(ix.Declined) != n {
		if err := m.save(world); err != nil {
			m.logf(world, "%% %v", err)
		}
	}
}

// installedLine names what the game's signature let in.
func installedLine(origin string, changes []gmcpkg.Change) string {
	var names []string
	for _, c := range changes {
		s := c.ID + " " + c.Version
		if c.Action == gmcpkg.ActionUpdate {
			s += " (updated from " + c.From + ")"
		}
		names = append(names, s)
	}
	return "% Installed from " + origin + ", signed by the game: " + strings.Join(names, ", ") + "."
}

// downloadLine says what is being fetched; the size is left out when the game did not give every one.
func downloadLine(origin string, offers []gmcpkg.Offer) string {
	total := 0
	for _, o := range offers {
		n := o.Size
		if n == 0 {
			n = len(o.Data)
		}
		if n == 0 {
			total = 0
			break
		}
		total += n
	}
	what := fmt.Sprintf("%d packages", len(offers))
	if len(offers) == 1 {
		what = offers[0].ID + " " + offers[0].Version
	}
	if total > 0 {
		what += fmt.Sprintf(" (%d KiB)", (total+1023)/1024)
	}
	return "% Downloading " + what + " from " + origin + "…"
}
