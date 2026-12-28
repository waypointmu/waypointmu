// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"errors"
	"strings"

	"github.com/waypointmu/gtfparser"
)

// /reconnect is not a TinyFugue command (TF has none); it is the one both WaypointMU clients
// share. "/reconnect [world]" connects a world again at exactly the address it last connected to,
// which "/connect name" cannot do for a "(unnamedN)" world: TF forgets a temporary world when its
// connection closes. The connection goes through the client's normal connect path (ConnectWorld),
// so the LOGIN hook, the automatic login and the CONNECT hook run as they do for /connect.

// lastConn is what a world last connected with.
type lastConn struct {
	w gtfparser.WorldInfo
	o gtfparser.ConnectOptions
}

// remember records a successful connection of w (Host.ConnectWith).
func (h *Host) remember(w gtfparser.WorldInfo, o gtfparser.ConnectOptions) {
	if h.last == nil {
		h.last = map[string]lastConn{}
	}
	key := strings.ToLower(w.Name)
	h.last[key] = lastConn{w: w, o: o}
	for i, n := range h.recent {
		if n == key {
			h.recent = append(h.recent[:i], h.recent[i+1:]...)
			break
		}
	}
	h.recent = append(h.recent, key)
}

// UseTLS records that world's address turned out to want TLS: /reconnect and /connect use it from now on.
// A temporary world has no definition to change.
func (h *Host) UseTLS(world string) {
	key := strings.ToLower(world)
	if lc, ok := h.last[key]; ok {
		lc.w.SSL, lc.o.SSL = true, true
		h.last[key] = lc
	}
	if w, ok := h.in.World(world); ok && !w.Temp {
		w.SSL = true
		_, _ = h.in.PutWorld(w)
	}
}

// renamed moves what a world last connected with to its new name (the "renameworld" event), so
// /reconnect finds it under the name it goes by now.
func (h *Host) renamed(old, newName string) {
	ok, nk := strings.ToLower(old), strings.ToLower(newName)
	lc, has := h.last[ok]
	if !has {
		return
	}
	delete(h.last, ok)
	lc.w.Name = newName
	h.last[nk] = lc
	for i, n := range h.recent {
		if n == nk && nk != ok {
			h.recent = append(h.recent[:i], h.recent[i+1:]...)
			break
		}
	}
	for i, n := range h.recent {
		if n == ok {
			h.recent[i] = nk
		}
	}
}

// ErrStillConnected is Reconnect's error for a world whose connection is open (or opening).
type ErrStillConnected string

func (e ErrStillConnected) Error() string { return string(e) + " is still connected; /dc first" }

// ErrNothingToReconnect is Reconnect's error when no world, or no address for it, is known.
var ErrNothingToReconnect = errors.New("nothing to reconnect")

// ReconnectTarget is the world "/reconnect" with no argument means: the current world (the one
// whose text or event is being processed, else the foreground one), else the interpreter's
// current world, else the world connected most recently. "" when there is none.
func (h *Host) ReconnectTarget() string {
	if w := h.CurrentWorld(); w != "" {
		return w
	}
	if h.in != nil {
		if w := h.in.CurrentWorld(); w != "" {
			return w
		}
	}
	if n := len(h.recent); n > 0 {
		return h.last[h.recent[n-1]].w.Name
	}
	return ""
}

// live reports whether world has a connection that is open or still opening.
func (h *Host) live(world string) bool {
	if h.c.SessionOpen(world) {
		return true
	}
	for _, f := range h.c.SocketFacts() {
		if strings.EqualFold(f.World, world) && f.State < gtfparser.SockZombie && f.State != gtfparser.SockNew {
			return true
		}
	}
	return false
}

// Reconnect connects world again at the address it last connected to: what this host connected
// it with, else the address of its ended session, else (a world defined but never connected
// here) its definition. A temporary "(unnamedN)" world TF has forgotten is defined again first.
// The client's ConnectWorld does the rest, as for /connect: the same screen or tab, the login, the
// hooks.
func (h *Host) Reconnect(world string) error {
	if world == "" {
		return ErrNothingToReconnect
	}
	if h.live(world) {
		return ErrStillConnected(world)
	}
	defined, isDefined := h.in.World(world)
	var w gtfparser.WorldInfo
	o := gtfparser.ConnectOptions{}
	if lc, ok := h.last[strings.ToLower(world)]; ok {
		w, o = lc.w, lc.o
		if isDefined && !w.Temp {
			// the login and the rest follow the definition; the address stays the last one
			host, port, ssl := w.Host, w.Port, w.SSL
			w = defined
			w.Host, w.Port, w.SSL = host, port, ssl
		}
	} else if isDefined {
		w = defined
		for _, f := range h.c.SocketFacts() {
			if strings.EqualFold(f.World, world) && f.Host != "" {
				w.Host, w.Port, w.SSL = f.Host, f.Port, f.SSL
				o.NoLogin = f.NoLogin
				break
			}
		}
	} else {
		return ErrNoWorld(world)
	}
	if w.Host == "" || w.Port == "" {
		return errors.New(world + " has no address to connect to")
	}
	if !isDefined && !h.in.DefineWorld(w) {
		return errors.New("TinyFugue refused the world definition for " + world)
	}
	o.Quiet, o.Background, o.Foreground = false, false, true
	if w.SSL {
		o.SSL = true
	}
	if err := h.c.ConnectWorld(w, o); err != nil {
		if !isDefined {
			h.in.WorldClosed(w.Name)
		}
		return err
	}
	h.remember(w, o)
	return nil
}

// cmdReconnect is /reconnect [world].
func (h *Host) cmdReconnect(in *gtfparser.Interp, args string) gtfparser.Value {
	world := strings.TrimSpace(args)
	if world == "" {
		world = h.ReconnectTarget()
		if world == "" {
			in.Echo("% /reconnect: there is no world to reconnect (no world has been connected yet); use /connect")
			return gtfparser.Int(0)
		}
	}
	if err := h.Reconnect(world); err != nil {
		var still ErrStillConnected
		var none ErrNoWorld
		switch {
		case errors.As(err, &still):
			in.Echo("% " + err.Error())
		case errors.As(err, &none):
			in.Echo("% /reconnect: " + world + ": no such world, and it has not been connected; use /connect")
		default:
			in.Echo("% /reconnect: " + err.Error())
		}
		return gtfparser.Int(0)
	}
	return gtfparser.Int(1)
}
