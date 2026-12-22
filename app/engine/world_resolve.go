package engine

import (
	"sort"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// worldRef is one world the engine can act on, found by any name it goes by. Exactly one of
// direct and attach is set.
type worldRef struct {
	key    string    // the canonical name: a direct session's id, or an attached world's key
	direct *session  // a world this engine connects itself
	attach *attWorld // a world a relay holds
}

// resolveWorld is the one place a world name becomes a world. The name may be: "" (the current
// world, else the front one); a relay world's key ("host:port @relay"); a relay tab ("@relay/session");
// a direct session's id; or the name of a defined world whose host and port a relay holds. ok is
// false when none of them is.
func (e *Engine) resolveWorld(name string) (worldRef, bool) {
	if name == "" {
		name = e.in.CurrentWorld()
	}
	if name == "" {
		if e.fg == nil {
			return worldRef{}, false
		}
		return worldRef{key: e.fg.id(), direct: e.fg}, true
	}
	if aw := e.attached(name); aw != nil {
		return worldRef{key: aw.key, attach: aw}, true
	}
	if aw := e.attachedByAddress(name); aw != nil {
		return worldRef{key: aw.key, attach: aw}, true
	}
	if s := e.sessions[name]; s != nil {
		return worldRef{key: s.id(), direct: s}, true
	}
	return worldRef{}, false
}

// attachedByAddress finds the relay world that holds the defined world name's host and port. Among
// several relays holding the same address it prefers an open one, then the first by key.
func (e *Engine) attachedByAddress(name string) *attWorld {
	if e.att.worlds == nil {
		return nil
	}
	host, port := "", ""
	if def, ok := e.in.World(name); ok {
		host, port = def.Host, def.Port
	} else if e.o.Worlds != nil { // the client's saved worlds, when the interpreter has not defined them yet
		for _, w := range e.o.Worlds() {
			if w.Name == name {
				host, port = w.Host, w.Port
				break
			}
		}
	}
	if host == "" || port == "" {
		return nil
	}
	keys := make([]string, 0, len(e.att.worlds))
	for k := range e.att.worlds {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var best *attWorld
	for _, k := range keys {
		h, p, _, ok := mpkg.ParseRelayWorld(k)
		if !ok || !strings.EqualFold(h, host) || strconv.Itoa(p) != port {
			continue
		}
		aw := e.att.worlds[k]
		if best == nil || (aw.open && !best.open) {
			best = aw
		}
	}
	return best
}
