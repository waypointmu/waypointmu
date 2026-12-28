// SPDX-License-Identifier: GPL-3.0-or-later

package tf

// relayconnect.go: /connect's relay options, shared by both clients (docs/design/05-forwarding.md,
// "Connecting on a relay"). A relay is another engine this client is attached to (a paired
// `wpmu --headless`, or any wpmu with the squatter on); a world opened there runs there and shows
// here. TinyFugue's own options (-l, -q, -x, -f, -b) keep their meaning; two are added:
//
//	/connect -r [relay] host port     open the connection on a relay
//	/connect -r [relay] world
//	/connect -L host port             open it on this computer, whatever the default is
//
// After -r, the next word is the relay when it is the name of a paired relay (a relay wins over a
// host or world of the same name); otherwise no relay was named and the relay used last is taken,
// else the default relay ("Open new worlds on", %connect_via), else the only paired relay. -r --
// and a quoted word force the host or world reading. A plain /connect follows the default: on this
// computer unless the default names a relay.

import (
	"errors"
	"fmt"
	"net/netip"
	"strconv"
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/net/route"
)

// RelayWorld is what /connect opens on a relay: a world this client defines (its address is
// sent), a world only the relay knows (Ref), or an address.
type RelayWorld struct {
	Name    string // the world's name here ("" for an address)
	Ref     string // a world the relay defines (no world of that name here)
	Host    string
	Port    int
	TLS     bool
	NoLogin bool // -l
	Bg      bool // -b
}

// Relays is what /connect needs to know about the relays this client is attached to.
type Relays interface {
	// Names lists the paired relays' names.
	Names() []string
	// Default is the relay a plain /connect opens worlds on ("" = this computer).
	Default() string
	// Last is the relay the last relay connection went through ("" = none yet).
	Last() string
	// Open starts the connection on the named relay (one of Names). It must not wait for the
	// network: an error it returns is reported at once, a later failure is the client's to show.
	// On success the client records relay as the last one used.
	Open(relay string, w RelayWorld) error
}

// WorldRoutes is an optional addition to Relays: a Relays that also implements it knows which saved
// worlds are set to run through a relay (the world's own "Connect via"), so a plain /connect or /world
// of such a world opens it there, as picking it in the World manager does. RouteOf answers for a world
// by name: the relay's name, and the relay's own world when the saved world is a shortcut to one.
type WorldRoutes interface {
	RouteOf(world string) (relay, relayWorld string, ok bool)
}

// relayOpts is a /connect command line read for its relay options.
type relayOpts struct {
	tfOpts  string // TinyFugue's own option letters, in order (lqxfb)
	relay   bool   // -r given
	named   string // the relay -r named ("" = none)
	forced  bool   // -r --, or a quoted word: the next word is a host or a world
	local   bool   // -L
	args    []string
	quoted0 bool // the first positional word was quoted
}

var errRelayUsage = errors.New("usage: /connect [-lqxfb] [-r [relay] | -L] [world | host port]")

// parseRelayConnect splits /connect's arguments. Words may be quoted with " or '.
func parseRelayConnect(args string) (relayOpts, error) {
	var o relayOpts
	ws, quoted := splitWords(args)
	i := 0
	for ; i < len(ws); i++ {
		w := ws[i]
		if quoted[i] || !strings.HasPrefix(w, "-") || w == "-" {
			break
		}
		if w == "--" {
			i++
			break
		}
		for j := 1; j < len(w); j++ {
			switch c := w[j]; c {
			case 'l', 'q', 'x', 'f', 'b':
				o.tfOpts += string(c)
			case 'L':
				o.local = true
			case 'r':
				o.relay = true
				if v := w[j+1:]; v != "" { // -rName: named, attached as TinyFugue's option values are
					o.named = v
					j = len(w)
					continue
				}
				if i+1 < len(ws) && ws[i+1] == "--" && !quoted[i+1] {
					o.forced = true
					i++
				}
			default:
				return o, fmt.Errorf("/connect: invalid option -%c (%w)", c, errRelayUsage)
			}
		}
		if o.forced {
			i++
			break
		}
	}
	if o.relay && o.local {
		return o, errors.New("/connect: -r and -L contradict each other")
	}
	o.args = ws[i:]
	o.quoted0 = i < len(ws) && quoted[i]
	return o, nil
}

// splitWords splits on blanks; a word in " or ' keeps its blanks and loses its quotes.
func splitWords(s string) (words []string, quoted []bool) {
	s = strings.TrimSpace(s)
	for s != "" {
		if q := s[0]; q == '"' || q == '\'' {
			if end := strings.IndexByte(s[1:], q); end >= 0 {
				words, quoted = append(words, s[1:1+end]), append(quoted, true)
				s = strings.TrimSpace(s[2+end:])
				continue
			}
		}
		w, rest, _ := strings.Cut(s, " ")
		words, quoted = append(words, w), append(quoted, false)
		s = strings.TrimSpace(rest)
	}
	return words, quoted
}

func relayNamed(names []string, w string) (string, bool) {
	for _, n := range names {
		if strings.EqualFold(n, w) {
			return n, true
		}
	}
	return "", false
}

// pickRelay is the relay -r means when it named none: the last used, the default, the only one.
func pickRelay(r Relays) (string, error) {
	names := r.Names()
	if len(names) == 0 {
		return "", errors.New("no relay is paired: pair one first (Relays in the WaypointMU Client, /attach in wpmu)")
	}
	for _, c := range []string{r.Last(), r.Default()} {
		if n, ok := relayNamed(names, c); ok {
			return n, nil
		}
	}
	if len(names) == 1 {
		return names[0], nil
	}
	return "", fmt.Errorf("which relay? name one: /connect -r <relay> ... (paired: %s)", strings.Join(names, ", "))
}

// WrapConnect adds the relay options to in's /connect (the builtin, which it wraps): the wrapped
// command still does everything TinyFugue's does when no relay is involved. It also takes a pasted
// address (pastedAddress). r nil: only that.
func WrapConnect(in *gtfparser.Interp, r Relays) {
	builtin, ok := in.Command("connect")
	if !ok {
		return
	}
	orig := func(in *gtfparser.Interp, args string) gtfparser.Value { return builtin(in, pastedAddress(args)) }
	if r == nil {
		in.RegisterCommand("connect", orig)
		return
	}
	in.RegisterCommand("connect", func(in *gtfparser.Interp, args string) gtfparser.Value {
		args = pastedAddress(args)
		o, err := parseRelayConnect(args)
		route, routeWorld, routed := "", "", false
		if wr, ok := r.(WorldRoutes); ok && err == nil && !o.relay && !o.local && len(o.args) == 1 {
			if rel, rw, ok := wr.RouteOf(o.args[0]); ok && rel != "" {
				route, routeWorld, routed = rel, rw, true
			}
		}
		if !o.relay && !o.local && !routed && (err != nil || r.Default() == "" || len(o.args) == 0) {
			return orig(in, args) // TinyFugue's /connect, its errors included
		}
		if err != nil {
			in.Warnf("%s", err.Error())
			return gtfparser.Int(0)
		}
		local := func() gtfparser.Value {
			line := strings.Join(quoteWords(o.args), " ")
			if o.tfOpts != "" {
				line = "-" + o.tfOpts + " " + line
			}
			return orig(in, line)
		}
		// a world saved to run on a relay goes there (its address is the relay's to reach, so a
		// loopback host is no reason to keep it here, unlike a world that merely follows the default)
		if o.local || (!o.relay && !routed && loopbackTarget(in, o.args)) {
			return local()
		}
		relay := ""
		switch {
		case o.relay && o.named != "":
			n, ok := relayNamed(r.Names(), o.named)
			if !ok {
				in.Warnf("/connect: no relay named %s (paired: %s)", o.named, orNone(r.Names()))
				return gtfparser.Int(0)
			}
			relay = n
		case o.relay:
			if !o.forced && !o.quoted0 && len(o.args) > 0 {
				if n, ok := relayNamed(r.Names(), o.args[0]); ok {
					relay, o.args = n, o.args[1:]
				}
			}
			if relay == "" {
				if relay, err = pickRelay(r); err != nil {
					in.Warnf("/connect -r: %s", err.Error())
					return gtfparser.Int(0)
				}
			}
		case routed:
			n, ok := relayNamed(r.Names(), route)
			if !ok {
				in.Warnf("/connect: world %s runs on relay %s, which is not paired (/connect -L opens it here)", o.args[0], route)
				return gtfparser.Int(0)
			}
			relay = n
		default:
			def := r.Default()
			n, ok := relayNamed(r.Names(), def)
			if !ok {
				in.Warnf("/connect: new worlds open on relay %s, which is not paired (/connect -L opens one here)", def)
				return gtfparser.Int(0)
			}
			relay = n
		}
		var w RelayWorld
		if routed && routeWorld != "" { // a shortcut to the relay's own world
			w = RelayWorld{Name: o.args[0], Ref: routeWorld, TLS: strings.Contains(o.tfOpts, "x"), NoLogin: strings.Contains(o.tfOpts, "l"), Bg: strings.Contains(o.tfOpts, "b")}
		} else if w, err = relayWorld(in, o); err != nil {
			in.Warnf("%s", err.Error())
			return gtfparser.Int(0)
		}
		if routed && w.Name == "" { // the saved world's name goes with it, so the client can tell which it is
			w.Name = o.args[0]
		}
		if err := r.Open(relay, w); err != nil {
			in.Warnf("/connect: %s: %s", relay, err.Error())
			return gtfparser.Int(0)
		}
		return gtfparser.Int(1)
	})
}

// loopbackTarget reports whether /connect's arguments name an address of this computer. The default
// relay does not apply to one: on the relay it would mean the relay's own machine. -r still sends it there.
func loopbackTarget(in *gtfparser.Interp, args []string) bool {
	host := ""
	switch len(args) {
	case 1:
		if d, ok := in.World(args[0]); ok {
			host = d.Host
		}
	case 2:
		host = args[0]
	}
	return Loopback(host)
}

// Loopback reports whether host names this computer itself.
func Loopback(host string) bool {
	h := strings.TrimSuffix(strings.ToLower(strings.Trim(strings.TrimSpace(host), "[]")), ".")
	if h == "localhost" || strings.HasSuffix(h, ".localhost") {
		return true
	}
	ip, err := netip.ParseAddr(h)
	return err == nil && ip.Unmap().IsLoopback()
}

func relayWorld(in *gtfparser.Interp, o relayOpts) (RelayWorld, error) {
	w := RelayWorld{TLS: strings.Contains(o.tfOpts, "x"), NoLogin: strings.Contains(o.tfOpts, "l"), Bg: strings.Contains(o.tfOpts, "b")}
	switch len(o.args) {
	case 1:
		if d, ok := in.World(o.args[0]); ok && d.Host != "" {
			p, err := strconv.Atoi(d.Port)
			if err != nil || p <= 0 || p > 65535 {
				return w, fmt.Errorf("/connect: world %s has no numeric port to send to a relay", d.Name)
			}
			w.Name, w.Host, w.Port, w.TLS = d.Name, d.Host, p, w.TLS || d.SSL
			return w, nil
		}
		w.Ref = o.args[0] // a world the relay defines
		return w, nil
	case 2:
		p, err := strconv.Atoi(o.args[1])
		if err != nil || p <= 0 || p > 65535 {
			return w, fmt.Errorf("/connect: %s is not a port", o.args[1])
		}
		w.Host, w.Port = o.args[0], p
		return w, nil
	}
	return w, errors.New("/connect -r: name a world, or a host and a port")
}

func quoteWords(ws []string) []string {
	out := make([]string, len(ws))
	for i, w := range ws {
		if strings.ContainsAny(w, " \t") {
			w = `"` + w + `"`
		}
		out[i] = w
	}
	return out
}

func orNone(ns []string) string {
	if len(ns) == 0 {
		return "none"
	}
	return strings.Join(ns, ", ")
}

// pastedAddress rewrites a pasted address at the end of /connect's words (route.Address: telnet://,
// telnets://, ws://, wss://, http://, https://) as the host and port TinyFugue reads, with -x for
// TLS. A WebSocket address stays whole as the host, which is how it is dialled. Anything else is
// returned as it is.
func pastedAddress(args string) string {
	words := strings.Fields(args)
	if len(words) == 0 {
		return args
	}
	e, ok, err := route.Address(words[len(words)-1])
	if !ok || err != nil {
		return args
	}
	words = words[:len(words)-1]
	host := e.Host
	switch e.Kind {
	case route.KindTLS:
		words = append(words, "-x")
	case route.KindWS, route.KindWSS:
		host = e.URL
	}
	return strings.Join(append(words, host, strconv.Itoa(e.Port)), " ")
}
