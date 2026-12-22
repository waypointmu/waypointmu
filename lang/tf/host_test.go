// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gtfparser"
)

// fake records the primitive calls the host makes.
type fake struct {
	calls    []string
	sessions map[string]bool // world -> open
	fg       string
	facts    []SocketFacts
	suspend  bool
}

func (f *fake) rec(s string) { f.calls = append(f.calls, s) }

func (f *fake) PrintAttr(t Target, s gtfparser.AttrString) bool {
	f.rec("print " + t.World + fgMark(t) + ": " + s.Text)
	return false
}
func fgMark(t Target) string {
	if t.Fg {
		return "(fg)"
	}
	return ""
}
func (f *fake) PrintText(t Target, attrs, text string) {
	f.rec("text " + t.World + fgMark(t) + ": " + text)
}
func (f *fake) WorldOutput(w string, s gtfparser.AttrString) { f.rec("world " + w + ": " + s.Text) }
func (f *fake) DisplayGameLine(w, l string)                  { f.rec("game " + w + ": " + l) }
func (f *fake) Alert(t string)                               { f.rec("alert " + t) }
func (f *fake) MarkAlert(w string)                           { f.rec("markalert " + w) }
func (f *fake) CaptureFailed()                               { f.rec("capturefailed") }
func (f *fake) ScheduleRender()                              { f.rec("render") }
func (f *fake) Help(t string)                                { f.rec("help " + t) }
func (f *fake) HasSession(w string) bool                     { _, ok := f.sessions[w]; return ok }
func (f *fake) SessionOpen(w string) bool                    { return f.sessions[w] }
func (f *fake) IsForeground(w string) bool                   { return f.HasSession(w) && w == f.fg }
func (f *fake) ForegroundWorld() string                      { return f.fg }
func (f *fake) XWorld() string                               { return "" }
func (f *fake) Send(w, t string) bool                        { f.rec("send " + w + ": " + t); return true }
func (f *fake) ConnectWorld(w gtfparser.WorldInfo, o gtfparser.ConnectOptions) error {
	f.rec("connect " + w.Name + " " + w.Host + " " + w.Port + map[bool]string{true: " ssl"}[o.SSL])
	if f.sessions == nil {
		f.sessions = map[string]bool{}
	}
	f.sessions[w.Name] = true
	f.fg = w.Name
	return nil
}
func (f *fake) FlushPartial(w string)          { f.rec("flush " + w) }
func (f *fake) Zombie(w, r string)             { f.rec("zombie " + w + " " + r) }
func (f *fake) SetForeground(w string, q bool) { f.rec("fg " + w) }
func (f *fake) SocketFacts() []SocketFacts     { return f.facts }
func (f *fake) SetPrompt(w, t string)          {}
func (f *fake) RequestEcho(w string, on bool) {
	f.rec("echo " + w + " " + map[bool]string{true: "on", false: "off"}[on])
}
func (f *fake) WorldEvent(e gtfparser.Event) {
	f.rec("worldevent " + e.Kind)
	if e.Kind == "renameworld" { // a client moves its session to the new name
		if open, ok := f.sessions[e.Args[0]]; ok {
			delete(f.sessions, e.Args[0])
			f.sessions[e.Args[1]] = open
		}
		if f.fg == e.Args[0] {
			f.fg = e.Args[1]
		}
	}
}
func (f *fake) Started() time.Time   { return time.Unix(100, 0) }
func (f *fake) TermSize() (int, int) { return 80, 24 }
func (f *fake) WinLines() int        { return 22 }
func (f *fake) Paused(string) bool   { return false }
func (f *fake) Held(string) int      { return 0 }
func (f *fake) ScrollMore(n int) int { return n }
func (f *fake) Refilter(string) int  { return 0 }
func (f *fake) Beep()                { f.rec("beep") }
func (f *fake) Suspend() bool        { f.rec("suspend"); return f.suspend }
func (f *fake) DoKey(op string)      { f.rec("dokey " + op) }

func newHost(t *testing.T, f *fake) *Host {
	t.Helper()
	h := NewHost(f)
	h.Attach(gtfparser.New(h, gtfparser.WithoutEnvironment()))
	f.calls = nil
	return h
}

func TestSocketsFollowTF(t *testing.T) {
	f := &fake{facts: []SocketFacts{
		{World: "a", Host: "h", Port: "1", Addr: "10.0.0.1 4201", State: gtfparser.SockConnected, Held: 2, Unseen: 3, LastRecv: time.Unix(5, 0)},
		{World: "b", Host: "h2", Port: "2", Addr: "10.0.0.2 23", State: gtfparser.SockZombie, NoLogin: true, Foreground: true, Unseen: 1},
	}}
	got := newHost(t, f).Sockets()
	want := []gtfparser.SocketInfo{
		{World: "a", Host: "h", Port: "1", Addr: "10.0.0.1", State: gtfparser.SockConnected, Login: true, NewLines: 5, Active: true, LastRecv: time.Unix(5, 0)},
		{World: "b", Host: "(null)", Port: "(null)", Addr: "10.0.0.2", State: gtfparser.SockZombie, NewLines: 1},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("Sockets:\n got %+v\nwant %+v", got, want)
	}
}

func TestDisconnect(t *testing.T) {
	f := &fake{sessions: map[string]bool{"bg": true}, fg: "other"}
	h := newHost(t, f)
	var nw ErrNoWorld
	if err := h.Disconnect("nope"); !errors.As(err, &nw) || err.Error() != "No world nope" {
		t.Fatalf("Disconnect(nope) = %v", err)
	}
	if err := h.Disconnect("bg"); err != nil {
		t.Fatal(err)
	}
	want := "flush bg|world bg: % Connection to bg closed.|render|print (fg): % Connection to bg closed.|render|zombie bg client_quit"
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls:\n got %s\nwant %s", got, want)
	}
}

func TestHookMessageRouting(t *testing.T) {
	f := &fake{sessions: map[string]bool{"bg": true, "fg": true}, fg: "fg"}
	h := newHost(t, f)
	msg := gtfparser.AttrString{Text: "% x"}
	h.HookMessage(gtfparser.HookMessage{Event: "CONFAIL", Class: gtfparser.HookWorld, World: "bg", Text: msg, XSock: true})
	h.HookMessage(gtfparser.HookMessage{Event: "ACTIVITY", Class: gtfparser.HookWorld, World: "fg", Text: msg})
	h.HookMessage(gtfparser.HookMessage{Event: "CONNECT", Class: gtfparser.HookWorld, World: "gone", Text: msg})
	gagged := gtfparser.AttrString{Text: "% gagged", Attr: gtfparser.AttrGag} // /def -ag -hCONFLICT
	h.HookMessage(gtfparser.HookMessage{Event: "CONFLICT", Text: gagged})
	h.HookMessage(gtfparser.HookMessage{Event: "CONFAIL", Class: gtfparser.HookWorld, World: "bg", Text: gagged, XSock: true})
	want := strings.Join([]string{
		"capturefailed", "world bg: % x", "render", "print (fg): % x", "render", "markalert bg", // not foreground, no visual: also echoed
		"world fg: % x", "render", // the foreground world: output only
		"print (fg): % x", "render", // no session: on the foreground screen
		"capturefailed", // gagged: nothing shown, but a captured command's failure is still a failure
	}, "|")
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls:\n got %s\nwant %s", got, want)
	}
}

func TestNotify(t *testing.T) {
	f := &fake{}
	h := newHost(t, f)
	h.Notify(gtfparser.Event{Kind: "beep", Args: []string{"3"}})
	h.Notify(gtfparser.Event{Kind: "localecho", Args: []string{"w", "on"}})
	h.Notify(gtfparser.Event{Kind: "suspend"})
	h.Notify(gtfparser.Event{Kind: "dokey", Args: []string{"CLEAR"}})
	h.Notify(gtfparser.Event{Kind: "world"})
	want := "beep|beep|beep|render|echo w on|render|suspend|text : % /suspend: not supported by this terminal|dokey CLEAR|render|worldevent world"
	if got := strings.Join(f.calls, "|"); got != want {
		t.Fatalf("calls:\n got %s\nwant %s", got, want)
	}
}

func TestKeyCode(t *testing.T) {
	if KeyCode("F1") != "\x1bOP" || KeyCode("Up") != "\x1b[A" || KeyCode("nope") != "" {
		t.Fatal("KeyCode table changed")
	}
}

// A relay-held row is listed (with the relay in its name) and /fg and /dc on it are refused politely.
func TestRelayHeldSockets(t *testing.T) {
	f := &fake{facts: []SocketFacts{
		{World: "a", Host: "h", Port: "1", State: gtfparser.SockConnected},
		{World: "trek@home", Host: "trek.example", Port: "4201", State: gtfparser.SockConnected, Relay: "home"},
	}}
	h := newHost(t, f)
	got := h.Sockets()
	if len(got) != 2 || got[1].World != "trek@home" || got[1].Host != "trek.example" || got[1].Port != "4201" {
		t.Fatalf("Sockets = %+v", got)
	}
	var rh ErrRelayHeld
	if err := h.Disconnect("trek@home"); !errors.As(err, &rh) {
		t.Fatalf("Disconnect = %v", err)
	}
	if err := h.Foreground("TREK@home"); !errors.As(err, &rh) {
		t.Fatalf("Foreground = %v", err)
	}
	var nw ErrNoWorld
	if err := h.Disconnect("nope"); !errors.As(err, &nw) {
		t.Fatalf("Disconnect(nope) = %v", err)
	}
}
