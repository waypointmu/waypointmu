// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"fmt"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/tfe"
)

// Host is the single gtfparser host: it answers the interpreter's host interfaces, keeps the
// decisions TinyFugue makes (which screen a hook message goes to, what /dc prints, how the socket
// list reads, what a Notify event asks for) and reaches the display and connections through
// Client. Built from gtf's internal/client/hosts.go, the TF reference (ruling R1).
type Host struct {
	c  Client
	in *tfe.Interp

	last   map[string]lastConn // lower-cased world name -> what it last connected with (/reconnect)
	recent []string            // those names, the most recently connected last

	controlHook bool // the CONTROL hook event is enabled (control.go)
}

var (
	_ tfe.Host            = (*Host)(nil)
	_ tfe.EchoHost        = (*Host)(nil)
	_ tfe.WorldHost       = (*Host)(nil)
	_ tfe.ConnectHost     = (*Host)(nil)
	_ tfe.FgHost          = (*Host)(nil)
	_ tfe.SocketHost      = (*Host)(nil)
	_ tfe.IdleHost        = (*Host)(nil)
	_ tfe.TermHost        = (*Host)(nil)
	_ tfe.KeyHost         = (*Host)(nil)
	_ tfe.Notifier        = (*Host)(nil)
	_ tfe.HelpHost        = (*Host)(nil)
	_ tfe.MoreHost        = (*Host)(nil)
	_ tfe.WindowHost      = (*Host)(nil)
	_ tfe.LineHost        = (*Host)(nil)
	_ tfe.PromptHost      = (*Host)(nil)
	_ tfe.LimitHost       = (*Host)(nil)
	_ tfe.AttrEchoHost    = (*Host)(nil)
	_ tfe.RecallHost      = (*Host)(nil)
	_ tfe.HookDisplayHost = (*Host)(nil)
	_ tfe.WorldInfoHost   = (*Host)(nil)
)

// NewHost makes the host for c. Pass it to tfe.New, then call Attach with the interpreter.
func NewHost(c Client) *Host { return &Host{c: c} }

// Attach gives the host the interpreter it serves and installs the commands both WaypointMU
// clients add to TinyFugue's (/reconnect).
func (h *Host) Attach(in *tfe.Interp) {
	h.in = in
	in.RegisterCommand("reconnect", h.cmdReconnect)
	h.attachPackages(in)
	h.attachProtocol(in)
}

// Interp is the interpreter the host serves.
func (h *Host) Interp() *tfe.Interp { return h.in }

// ---- echo and hook messages ----

// Echo implements tfe.Host: text for the user.
func (h *Host) Echo(text string) { h.c.PrintText(Target{}, "", text) }

// EchoRecalled implements tfe.RecallHost (/recall's lines): a client that shows them in their
// display form does, else the text.
func (h *Host) EchoRecalled(prefix string, l tfe.HistLine) {
	if r, ok := h.c.(RecalledOutput); ok {
		r.PrintRecalled(Target{}, prefix, l)
		return
	}
	h.c.PrintText(Target{}, "", prefix+l.Text)
}

// EchoTo implements tfe.EchoHost (/echo -w -a -p).
func (h *Host) EchoTo(o tfe.EchoOpts, text string) {
	t := Target{World: o.World}
	if o.Markup {
		var base tfe.Attr
		if o.Attrs != "" {
			base, _ = h.in.ParseAttrs(o.Attrs)
		}
		for ln := range strings.SplitSeq(strings.TrimRight(text, "\n"), "\n") {
			as, _ := AttrCtx(h.in).DecodeAttr(tfe.AttrString{Text: ln}, base, 0)
			if !h.c.PrintAttr(t, as) {
				h.in.RecordLocalLine(as.Text)
			}
		}
		h.c.ScheduleRender()
		return
	}
	h.c.PrintText(t, o.Attrs, text)
}

// EchoAttr implements tfe.AttrEchoHost: attributed text from the engine.
func (h *Host) EchoAttr(s tfe.AttrString) { h.echoLocal(Target{}, s) }

// echoLocal prints a line of the client's own on t's screen and records it as local output.
func (h *Host) echoLocal(t Target, s tfe.AttrString) {
	if h.c.PrintAttr(t, s) {
		return
	}
	h.in.RecordLocalLine(s.Text)
	h.c.ScheduleRender()
}

// HookMessage implements tfe.HookDisplayHost: tf's default messages for hook events
// (connected, closed, activity, ...), placed by class. A message about a world is output in that
// world (as if the server had sent it); when that world is not the foreground one it is also an
// alert, so it shows on the status line. A message a hook macro gagged (-ag) is not shown.
func (h *Host) HookMessage(m tfe.HookMessage) {
	switch m.Event {
	case "NOMACRO", "LOADFAIL", "CONFAIL", "ICONFAIL": // failures of a captured remote command
		h.c.CaptureFailed()
	}
	if m.Text.Attr&tfe.AttrGag != 0 {
		return // a hook macro gagged the message (tf: /def -ag -hEVENT), as tf-lib and cairn-tf do while they load
	}
	switch m.Class {
	case tfe.HookWorld:
		if !h.c.HasSession(m.World) {
			h.echoLocal(Target{Fg: true}, m.Text)
			break
		}
		h.worldOutput(m.World, m.Text)
		if !h.c.IsForeground(m.World) {
			h.alertOrEcho(m.Text)
		}
	case tfe.HookAlert:
		h.alertOrEcho(m.Text)
	default:
		h.echoLocal(Target{Fg: true}, m.Text)
	}
	if m.XSock && h.c.HasSession(m.World) {
		h.c.MarkAlert(m.World)
	}
}

// alertOrEcho shows t as an alert, or as a line when there is no status line.
func (h *Host) alertOrEcho(t tfe.AttrString) {
	if !h.in.TermSettings().Visual {
		h.echoLocal(Target{Fg: true}, t)
		return
	}
	h.c.Alert(t.Text)
}

func (h *Host) worldOutput(world string, t tfe.AttrString) {
	h.c.WorldOutput(world, t)
	h.c.ScheduleRender()
}

// ---- WorldInfoHost (for /def -w and -T and hook world context) ----

// CurrentWorld is the world whose text or event is being processed.
func (h *Host) CurrentWorld() string {
	if x := h.c.XWorld(); x != "" {
		return x
	}
	return h.c.ForegroundWorld()
}

// WorldType returns a world's type.
func (h *Host) WorldType(world string) string {
	if w, ok := h.in.World(world); ok {
		return w.Type
	}
	return ""
}

// WorldExists reports whether a world is defined.
func (h *Host) WorldExists(world string) bool { _, ok := h.in.World(world); return ok }

// ---- sending, connections, foreground ----

// Send implements tfe.Host: send a line to a world.
func (h *Host) Send(world, text string) bool { return h.c.Send(world, text) }

// Connect implements tfe.WorldHost.
func (h *Host) Connect(world string) error { return h.ConnectWith(world, tfe.ConnectOptions{}) }

// ConnectWith implements tfe.ConnectHost.
func (h *Host) ConnectWith(world string, o tfe.ConnectOptions) error {
	w, ok := h.in.World(world)
	if !ok {
		return ErrNoWorld(world)
	}
	if o.Session != "" {
		// a further socket of the world is a session of its own, named for it
		w.Name = o.Session
		return h.c.ConnectWorld(w, o)
	}
	if err := h.c.ConnectWorld(w, o); err != nil {
		return err
	}
	h.remember(w, o)
	return nil
}

// ErrNoWorld is the error for a world name with no world or session.
type ErrNoWorld string

func (e ErrNoWorld) Error() string { return "No world " + string(e) }

// Disconnect implements tfe.WorldHost (/dc): tf reports the close in the world (and on the
// foreground screen when that is another world), and the socket becomes a zombie. No DISCONNECT
// hook runs.
func (h *Host) Disconnect(world string) error {
	if err := h.relayHeld(world); err != nil {
		return err
	}
	if !h.c.HasSession(world) {
		return ErrNoWorld(world)
	}
	h.c.FlushPartial(world)
	msg := tfe.AttrString{Text: "% Connection to " + world + " closed."}
	h.worldOutput(world, msg)
	if !h.c.IsForeground(world) {
		h.echoLocal(Target{Fg: true}, msg)
	}
	h.c.Zombie(world, "client_quit")
	return nil
}

// ErrRelayHeld is the error for /fg or /dc on a world a relay holds.
type ErrRelayHeld string

func (e ErrRelayHeld) Error() string {
	return string(e) + " is held by a relay: use its tab (@relay/session) to switch or close it"
}

// relayHeld is ErrRelayHeld when world names a relay-held socket row.
func (h *Host) relayHeld(world string) error {
	if world == "" || h.c.HasSession(world) {
		return nil
	}
	for _, f := range h.c.SocketFacts() {
		if f.Relay != "" && strings.EqualFold(f.World, world) {
			return ErrRelayHeld(f.World)
		}
	}
	return nil
}

// Foreground implements tfe.WorldHost.
func (h *Host) Foreground(world string) error { return h.ForegroundQuiet(world, false) }

// ForegroundQuiet implements tfe.FgHost.
func (h *Host) ForegroundQuiet(world string, quiet bool) error {
	if err := h.relayHeld(world); err != nil {
		return err
	}
	if world != "" && !h.c.HasSession(world) {
		return ErrNoWorld(world)
	}
	h.c.SetForeground(world, quiet)
	return nil
}

// ForegroundWorld implements tfe.WorldHost.
func (h *Host) ForegroundWorld() string { return h.c.ForegroundWorld() }

// Connected implements tfe.WorldHost.
func (h *Host) Connected(world string) bool { return h.c.SessionOpen(world) }

// Sockets implements tfe.SocketHost: tf's socket list, oldest first (what "/fg" without an
// argument selects is the first).
func (h *Host) Sockets() []tfe.SocketInfo {
	facts := h.c.SocketFacts()
	out := make([]tfe.SocketInfo, 0, len(facts))
	for _, f := range facts {
		host, port := f.Host, f.Port
		ip := ""
		if i := strings.IndexByte(f.Addr, ' '); i > 0 {
			ip = f.Addr[:i]
		}
		if f.State >= tfe.SockZombie {
			// tf frees the dead socket's host and port strings but keeps its address
			host, port = "(null)", "(null)"
		}
		out = append(out, tfe.SocketInfo{
			World: f.World, Host: host, Port: port, Addr: ip, State: f.State,
			SSL: f.SSL, Login: !f.NoLogin, NewLines: f.Held + f.Unseen, OldLines: 0,
			Active: !f.Foreground && f.Unseen > 0, LastRecv: f.LastRecv, LastSend: f.LastSend,
		})
	}
	return out
}

// LastKeyboard implements tfe.IdleHost.
func (h *Host) LastKeyboard() time.Time {
	if t := h.in.LastKeyTime(); !t.IsZero() {
		return t
	}
	return h.c.Started()
}

// ---- terminal facts and paging ----

// Size implements tfe.TermHost (columns and lines of the screen).
func (h *Host) Size() (int, int) { return h.c.TermSize() }

// KeyCode implements tfe.KeyHost for xterm-compatible terminals.
func (h *Host) KeyCode(name string) string { return KeyCode(name) }

// WinLines implements tfe.WindowHost.
func (h *Host) WinLines() int { return h.c.WinLines() }

// MorePaused implements tfe.MoreHost.
func (h *Host) MorePaused(world string) bool { return h.c.Paused(world) }

// MoreSize implements tfe.MoreHost.
func (h *Host) MoreSize(flags, world string) int { return h.c.Held(world) }

// MoreScroll implements tfe.MoreHost (morescroll).
func (h *Host) MoreScroll(n int) int {
	d := h.c.ScrollMore(n)
	h.c.ScheduleRender()
	return d
}

// ---- lines, prompts, limits, help ----

// DisplayLine implements tfe.LineHost (fake_recv after triggers).
func (h *Host) DisplayLine(world, line string) {
	if !h.c.HasSession(world) {
		h.Echo(line)
		return
	}
	h.c.DisplayGameLine(world, line)
}

// SetPrompt implements tfe.PromptHost.
func (h *Host) SetPrompt(world, text string) { h.c.SetPrompt(world, text) }

// Redraw implements tfe.LimitHost: a /limit filter changed.
func (h *Host) Redraw(world string) int {
	n := h.c.Refilter(world)
	h.c.ScheduleRender()
	return n
}

// Help implements tfe.HelpHost.
func (h *Host) Help(topic string) { h.c.Help(topic) }

// ---- notifications ----

// Notify implements tfe.Notifier: the interpreter tells the client about state changes the
// display or terminal must act on.
func (h *Host) Notify(e tfe.Event) {
	switch e.Kind {
	case "world", "renameworld":
		if e.Kind == "renameworld" && len(e.Args) >= 2 {
			h.renamed(e.Args[0], e.Args[1])
		}
		h.c.WorldEvent(e)
		return
	case "beep":
		n := 1
		if len(e.Args) > 0 {
			n = atoi(e.Args[0], 1)
		}
		for i := 0; i < n; i++ {
			h.c.Beep()
		}
	case "localecho":
		// TELNET ECHO negotiation, as tf does it: the client asks the server, and the state
		// follows the server's answer.
		var world string
		if len(e.Args) > 0 {
			world = e.Args[0]
		}
		h.c.RequestEcho(world, len(e.Args) > 1 && e.Args[1] == "on")
	case "suspend":
		if !h.c.Suspend() {
			h.Echo("% /suspend: not supported by this terminal")
			return
		}
	case "dokey":
		if len(e.Args) == 0 {
			return
		}
		h.c.DoKey(e.Args[0])
	}
	h.c.ScheduleRender()
}

// atoi reads a decimal integer, or def when s is empty or not a number.
func atoi(s string, def int) int {
	n, neg := 0, false
	if s == "" {
		return def
	}
	for i, ch := range s {
		if i == 0 && ch == '-' {
			neg = true
			continue
		}
		if ch < '0' || ch > '9' {
			return def
		}
		n = n*10 + int(ch-'0')
	}
	if neg {
		return -n
	}
	return n
}

// OpClient is a Client that performs what a script waits for.
type OpClient interface {
	StartOp(tfe.OpRequest) error
	CancelOp(id int)
}

// StartOp implements tfe.OpHost.
func (h *Host) StartOp(r tfe.OpRequest) error {
	if c, ok := h.c.(OpClient); ok {
		return c.StartOp(r)
	}
	return fmt.Errorf("%s: %w", r.Kind, tfe.ErrNotSupported)
}

// CancelOp implements tfe.OpHost.
func (h *Host) CancelOp(id int) {
	if c, ok := h.c.(OpClient); ok {
		c.CancelOp(id)
	}
}
