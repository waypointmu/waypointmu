// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// worldview.go: one structure for every world the engine shows, whether it connects the game
// itself (e.sessions) or a relay holds it (e.att.worlds). WorldView is what every ABI, the state
// tree and the remote-control tools read; world(ref) is the one resolver from any name a world goes
// by. The tab / session id of a relay world (Transport) is delivery only: never a name, never a key.
// See ~/mush/qa/world-parity-20261223.md section 5.

import (
	"crypto/sha256"
	"encoding/base32"
	"fmt"
	"sort"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// WorldView is what the engine knows of one world. Loop-owned, like the maps it reads.
type WorldView struct {
	// WorldID is the canonical primary key: the saved record's id ("w_..."), else "a_" plus a hash of
	// the address (a direct quick connect), else "r_" plus a hash of the relay's holder id and the
	// address (a relay world with no saved record). Never empty.
	WorldID string
	// Name is the world's own name: the saved world's, else the relay's SessionInfo.Name, else host:port.
	Name string
	// Relay is the holding relay's name ("" for a direct world).
	Relay string
	// Label is "Relay/Name" for a relay world, Name for a direct one; a short " (xxxx)" suffix is
	// added only when two worlds would show the same label.
	Label string
	// Transport is the session id (direct) or the tab "@relay/session" (attached): where a delivery
	// goes. It changes with every reopen; never use it as a name or a key.
	Transport string
	Kind      string // "direct" | "attached"
	Saved     bool   // a saved world record of this address exists on this computer
	SavedName string
	Host      string
	Port      int
	TLS       bool
	Game      string // "host:port" in lower case (abi.GameID)

	GameType, GameFamily, GameSource string
	GameKnown                        bool

	State     string // connecting | connected | ended
	Connected bool
	// Control says who the session's input comes from: "local" for a direct world, the relay session's
	// input mode ("tf", "remote", "both") when the relay says, else "relay".
	Control string

	// Key is the legacy key: a direct session's id, or "host:port @relay". Kept as an alias.
	Key string
	// HistoryKey and ActivationKey are what the history store and the package activation use today
	// (not yet the WorldID; steps 5 and 6 of the migration).
	HistoryKey, ActivationKey string
	// IDSource says how WorldID was derived: "saved", "address", "holder", "fingerprint" or "relay-name"
	// (the last three for a relay world with no saved record: what its holder part came from).
	IDSource string
	// StateKey is the key of the world in the state tree's worlds map: WorldID, with "@relay" added for
	// the second holder of one id.
	StateKey string

	direct *session
	att    *attWorld
}

// holderIdentity is what an AttachedLink may tell of the relay it is the link to: its announced
// stable id (remote.Info.HolderID) and the TLS fingerprint it is pinned to (remote.Info.Fingerprint).
type holderIdentity interface {
	HolderID() string
	Fingerprint() string
}

func hash12(parts ...string) string {
	sum := sha256.Sum256([]byte(strings.Join(parts, "|")))
	return strings.ToLower(base32.StdEncoding.WithPadding(base32.NoPadding).EncodeToString(sum[:]))[:12]
}

func addrID(host string, port int, tls bool) string {
	return fmt.Sprintf("%s:%d:%t", strings.ToLower(strings.TrimSuffix(strings.TrimSpace(host), ".")), port, tls)
}

// savedAt finds the saved world of an address on this computer: the lowest id among the records that
// name it (so two records at one address always pick the same one). ok is false when none does.
func (e *Engine) savedAt(host string, port int) (id, name string, ok bool) {
	if host == "" {
		return "", "", false
	}
	consider := func(rid, rname, rhost string, rport int) {
		if rid == "" || !strings.EqualFold(rhost, host) || rport != port {
			return
		}
		if !ok || rid < id {
			id, name, ok = rid, rname, true
		}
	}
	if e.o.Worlds != nil {
		for _, w := range e.o.Worlds() {
			p, _ := strconv.Atoi(w.Port)
			consider(w.ID, w.Name, w.Host, p)
		}
	}
	if e.worldRecs != nil {
		for _, w := range e.worldRecs.WorldRefs() {
			consider(w.ID, w.Name, w.Host, w.Port)
		}
	}
	return
}

func (e *Engine) savedNameOf(id string) string {
	if id == "" {
		return ""
	}
	if e.o.Worlds != nil {
		for _, w := range e.o.Worlds() {
			if w.ID == id {
				return w.Name
			}
		}
	}
	if e.worldRecs != nil {
		for _, w := range e.worldRecs.WorldRefs() {
			if w.ID == id {
				return w.Name
			}
		}
	}
	return ""
}

func (e *Engine) viewOfDirect(s *session) WorldView {
	v := WorldView{Name: s.world.Name, Transport: s.id(), Kind: "direct", Host: s.world.Host, Port: s.port(), TLS: s.world.SSL,
		State: s.uiState(), Connected: s.open(), Control: "local", Key: s.id(), ActivationKey: s.id(), direct: s}
	v.Game = abi.GameID(v.Host, v.Port)
	switch {
	case s.worldID != "":
		v.WorldID, v.IDSource, v.Saved = s.worldID, "saved", true
		v.SavedName = e.savedNameOf(s.worldID)
	default:
		if id, name, ok := e.savedAt(v.Host, v.Port); ok {
			v.WorldID, v.IDSource, v.Saved, v.SavedName = id, "saved", true, name
		} else {
			v.WorldID, v.IDSource = "a_"+hash12(addrID(v.Host, v.Port, v.TLS)), "address"
		}
	}
	v.Label = v.Name
	if s.gt != nil {
		r := s.gt.Result()
		v.GameType, v.GameFamily, v.GameSource, v.GameKnown = r.Type, r.Family, r.Source, r.Type != ""
	}
	v.HistoryKey = s.historyKey()
	return v
}

func (e *Engine) viewOfAttached(aw *attWorld) WorldView {
	host, port, relay, ok := mpkg.ParseRelayWorld(aw.key)
	if aw.info.Host != "" {
		host, port = aw.info.Host, aw.info.Port
	}
	if relay == "" || !ok && aw.relay != "" {
		relay = aw.relay
	}
	if aw.relay != "" {
		relay = aw.relay
	}
	v := WorldView{Relay: relay, Transport: aw.window, Kind: "attached", Host: host, Port: port, TLS: aw.info.TLS, Connected: aw.open,
		Key: aw.key, ActivationKey: aw.key, att: aw, Control: "relay"}
	v.Game = abi.GameID(host, port)
	v.State = "ended"
	if aw.open {
		v.State = "connected"
	}
	if aw.info.TF != nil && aw.info.TF.Input != "" {
		v.Control = aw.info.TF.Input
	}
	savedID, savedName, saved := e.savedAt(host, port)
	v.Saved, v.SavedName = saved, savedName
	switch {
	case aw.info.Name != "" && !saved:
		v.Name = aw.info.Name
	case saved:
		v.Name = savedName
	default:
		v.Name = v.Game
	}
	if v.Name == "" {
		v.Name = v.Game
	}
	v.Label = relay + "/" + v.Name
	if saved {
		v.WorldID, v.IDSource = savedID, "saved"
	} else {
		holder, src := relay, "relay-name"
		if h, ok := aw.link.(holderIdentity); ok {
			if id := h.HolderID(); id != "" {
				holder, src = id, "holder"
			} else if fp := h.Fingerprint(); fp != "" {
				holder, src = fp, "fingerprint"
			}
		}
		v.WorldID, v.IDSource = "r_"+hash12(holder, addrID(host, port, v.TLS)), src
	}
	g := e.attGame(aw)
	if g.Known {
		t := e.attachedGameType(aw)
		v.GameType, v.GameFamily, v.GameSource, v.GameKnown = g.Type, g.Family, t.Source, true
	}
	if h, p, _, ok := mpkg.ParseRelayWorld(aw.key); ok {
		if tgt := e.targetOf(HistoryRef{Name: aw.window, Host: h, Port: p}); tgt.key != "" {
			v.HistoryKey = tgt.key
		}
	}
	return v
}

// worlds is every world the engine shows, once: the direct sessions in the order they were opened,
// then the relay's worlds by key. Labels that would collide get a short suffix.
func (e *Engine) worlds() []WorldView {
	out := make([]WorldView, 0, len(e.order)+len(e.att.worlds))
	for _, s := range e.order {
		out = append(out, e.viewOfDirect(s))
	}
	keys := make([]string, 0, len(e.att.worlds))
	for k := range e.att.worlds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		out = append(out, e.viewOfAttached(e.att.worlds[k]))
	}
	labels, ids := map[string]int{}, map[string]bool{}
	for _, v := range out {
		labels[strings.ToLower(v.Label)]++
	}
	for i := range out {
		v := &out[i]
		if labels[strings.ToLower(v.Label)] > 1 {
			v.Label += " (" + v.WorldID[len(v.WorldID)-4:] + ")"
		}
		v.StateKey = v.WorldID
		if ids[v.StateKey] {
			v.StateKey = v.WorldID + "@" + v.Relay
		}
		ids[v.StateKey] = true
	}
	return out
}

// prefer picks the world a shared id or address means: a connected direct one, else an open
// attached one, else the first.
func preferWorld(vs []WorldView) (WorldView, bool) {
	if len(vs) == 0 {
		return WorldView{}, false
	}
	best := vs[0]
	rank := func(v WorldView) int {
		r := 0
		if v.Connected {
			r += 2
		}
		if v.direct != nil {
			r++
		}
		return r
	}
	for _, v := range vs[1:] {
		if rank(v) > rank(best) {
			best = v
		}
	}
	return best, true
}

// world is the one resolver. ref may be: "" (the world the interpreter acts for); the canonical
// WorldID; the label "Relay/Name"; a relay world's legacy key ("host:port @relay"); a relay tab, the
// current one or any an earlier session had; a direct session's id; the world's plain name when
// exactly one world has it; "host:port" (the game: a connected direct world, else an open relay one);
// or the name of a saved world a relay holds the address of. All of them give the same view.
func (e *Engine) world(ref string) (WorldView, bool) { return e.lookupWorld(ref, false) }

// lookupWorld is world; addrFirst puts a saved world's name by address before a direct session's id
// (resolveWorld's order; activationKey's is the other).
func (e *Engine) lookupWorld(ref string, addrFirst bool) (WorldView, bool) {
	s, aw := e.findNative(ref, addrFirst)
	if s != nil || aw != nil {
		for _, v := range e.worlds() {
			if (s != nil && v.direct == s) || (aw != nil && v.att == aw) {
				return v, true
			}
		}
		return WorldView{}, false
	}
	if ref == "" {
		return WorldView{}, false
	}
	vs := e.worlds()
	var hit []WorldView
	pick := func(match func(WorldView) bool) (WorldView, bool) {
		hit = hit[:0]
		for _, v := range vs {
			if match(v) {
				hit = append(hit, v)
			}
		}
		return preferWorld(hit)
	}
	if v, ok := pick(func(v WorldView) bool { return v.WorldID == ref || v.StateKey == ref }); ok {
		return v, true
	}
	if v, ok := pick(func(v WorldView) bool { return strings.EqualFold(v.Label, ref) }); ok && len(hit) == 1 {
		return v, true
	}
	if v, ok := pick(func(v WorldView) bool { return v.Game != "" && v.Game == strings.ToLower(ref) }); ok {
		return v, true
	}
	if v, ok := pick(func(v WorldView) bool { return strings.EqualFold(v.Name, ref) }); ok && len(hit) == 1 {
		return v, true
	}
	return WorldView{}, false
}

// findNative finds a world by the names the engine's maps know: a relay key or tab (current or
// earlier), a direct session's id, a saved world's name by address.
func (e *Engine) findNative(ref string, addrFirst bool) (*session, *attWorld) {
	if ref == "" {
		ref = e.in.CurrentWorld()
	}
	if ref == "" {
		return nil, nil
	}
	if aw := e.attached(ref); aw != nil {
		return nil, aw
	}
	if k, ok := e.att.tabs[ref]; ok && e.att.worlds[k] != nil {
		return nil, e.att.worlds[k]
	}
	if addrFirst && e.sessions[ref] == nil { // a direct session's own id is never taken over by a relay world of the same game
		if aw := e.attachedByAddress(ref); aw != nil {
			return nil, aw
		}
	}
	if s := e.sessions[ref]; s != nil {
		return s, nil
	}
	if !addrFirst {
		if aw := e.attachedByAddress(ref); aw != nil {
			return nil, aw
		}
	}
	return nil, nil
}

// sessionOf is the direct session a world argument names, by any ref form world accepts; nil when
// the ref names no world or a world a relay holds. The cheap native names are tried before the
// views are built.
func (e *Engine) sessionOf(ref string) *session {
	if s, aw := e.findNative(ref, false); s != nil || aw != nil {
		return s
	}
	if v, ok := e.world(ref); ok {
		return v.direct
	}
	return nil
}
