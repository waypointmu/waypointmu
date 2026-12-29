// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"errors"
	"strconv"
	"strings"
	"unicode"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/ui"
)

// What the Wails bindings call. Each runs its work on the loop and waits for it; input from the
// window (typed lines, keys, clicks, resizes) goes through Head() instead.

// WorldSpec is a world to connect: a saved world or a quick connect.
type WorldSpec struct {
	ID        string // the saved world's id ("" for a quick connect)
	Name      string // "" makes host:port the name
	Host      string
	Port      int
	TLS       bool
	Character string
	Password  string
	Type      string // TF world type ("" = the default login)
	// DevHTTP marks a local development game: its packages may download over
	// plain http, and only when the host is a loopback address.
	DevHTTP bool
	// Mxp and Pueblo are the world's own protocol settings (auto, on, off; "" = the TF variable).
	Mxp, Pueblo string
	// LocalEcho is the world's own choice of whether what is typed in it is shown in its output:
	// "on" or "off"; "" follows %kecho (the Local echo preference, /kecho).
	LocalEcho string
	// LoginTemplate is how the character logs in: "" or TinyFugue's default ("connect {name}
	// {password}") use TF's login hook; any other template is sent line by line with {name} and
	// {password} substituted, LoginDelayMs apart.
	LoginTemplate string
	LoginDelayMs  int
	// GameType is the world's game type ("" = detect; see waypointmu session.GameKinds).
	GameType string
	// Charset is the world's encoding setting: "" or "auto" lets the connection find the charset
	// out (TELNET CHARSET, else the bytes the game sends); any other name is the player's override
	// (net.LookupCharset knows it), used from the start and preferred when the game negotiates.
	Charset string
	// Route is the world's endpoints and connection choice (route.go); nil: Host, Port and TLS only.
	Route *Route
	// TLSVerify is the world's certificate policy: strict (verify; the default), pin or insecure.
	TLSVerify string
	// Background connects without bringing the world to the front (TinyFugue's /connect -b): the
	// worlds connected at start. A connection the user asks for comes to the front.
	Background bool
	// Via is the connection choice for this world: "relay" (the hosted relay), "direct", or ""
	// for the saved world's own.
	Via string
}

// WorldName is the TF world name a spec gets: its name with characters TF macros cannot quote
// replaced, or host:port.
func WorldName(w WorldSpec) string {
	n := strings.TrimSpace(w.Name)
	if n == "" {
		n = w.Host + ":" + strconv.Itoa(w.Port)
	}
	n = strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) || r == '%' || r == '$' || r == '\\' || r == ';' || r == '"' || r == '\'' || r == '`' {
			return '_'
		}
		return r
	}, n)
	return n
}

// Connect defines the world in TF (as /addworld does) and connects it in the foreground (as
// /connect does), or with w.Background behind the world in front (/connect -b). A world already
// open is brought to the front instead (left where it is with w.Background).
func (e *Engine) Connect(w WorldSpec) (SessionInfo, error) {
	if w.Host == "" || w.Port <= 0 || w.Port > 65535 {
		return SessionInfo{}, errors.New("a world needs a host and a port")
	}
	name := WorldName(w)
	var info SessionInfo
	var err error
	_ = e.Do(func() {
		if s := e.sessions[name]; s != nil && !s.dead() {
			if !w.Background {
				e.foreground(s, false)
			}
			info = s.info()
			return
		}
		if !e.defineWorld(gtfparser.WorldInfo{Name: name, Type: w.Type, Host: w.Host, Port: strconv.Itoa(w.Port),
			Character: w.Character, Password: w.Password, SSL: w.TLS, Charset: w.Charset}) {
			err = errors.New("TinyFugue refused the world definition for " + name)
			return
		}
		e.pending[name] = w
		if w.Via != "" {
			if e.vias == nil {
				e.vias = map[string]string{}
			}
			e.vias[name] = w.Via
		} else {
			delete(e.vias, name)
		}
		e.setTLSMode(name, w.TLSVerify)
		if w.Route != nil {
			if e.routes == nil {
				e.routes = map[string]Route{}
			}
			e.routes[name] = *w.Route
		} else {
			delete(e.routes, name)
		}
		if w.DevHTTP {
			e.devHTTP[name] = true
		} else {
			delete(e.devHTTP, name)
		}
		if err = e.host.ConnectWith(name, gtfparser.ConnectOptions{Foreground: !w.Background, Background: w.Background, SSL: w.TLS}); err != nil {
			delete(e.pending, name)
			return
		}
		if s := e.sessions[name]; s != nil {
			info = s.info()
		} else {
			err = errors.New("the connection to " + name + " did not start")
		}
	})
	return info, err
}

// Sessions lists the sessions in creation order, and the foreground one.
func (e *Engine) Sessions() ([]SessionInfo, string) {
	var out []SessionInfo
	fg := ""
	_ = e.Do(func() {
		for _, s := range e.order {
			out = append(out, s.info())
		}
		fg = e.ForegroundWorld()
	})
	return out, fg
}

// Disconnect closes a session's connection (as /dc does).
func (e *Engine) Disconnect(id string) error {
	var err error
	_ = e.Do(func() {
		if e.sessions[id] == nil {
			err = errors.New("no session " + id)
			return
		}
		err = e.host.Disconnect(id)
	})
	return err
}

// Dismiss forgets an ended session (the window closed its tab); an open one is disconnected first.
func (e *Engine) Dismiss(id string) error {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil {
			return
		}
		if !s.dead() {
			if err = e.host.Disconnect(id); err != nil {
				return
			}
		}
		e.forgetWorldHistory(s.id()) // closing the tab empties what the packages kept of it
		e.forget(s)
	})
	return err
}

// Foreground brings a session to the front ("" for the console).
func (e *Engine) Foreground(id string) {
	_ = e.Do(func() {
		e.focus(id)
		e.menuFocus(id) // also when coming back from an attached tab, which left e.fg as it was (menus.go)
	})
}

// Scrollback returns up to limit lines of a session older than beforeSeq (0 = the newest).
func (e *Engine) Scrollback(id string, beforeSeq uint64, limit int) []gui.Line {
	var out []gui.Line
	_ = e.Do(func() {
		if limit <= 0 {
			limit = 2000
		}
		if id == "" {
			out = e.console.before(beforeSeq, limit)
			return
		}
		if s := e.sessions[id]; s != nil {
			out = s.out.before(beforeSeq, limit)
		}
	})
	return out
}

// ConsoleLines returns the console's lines newer than afterSeq.
func (e *Engine) ConsoleLines(afterSeq uint64) []gui.Line {
	var out []gui.Line
	_ = e.Do(func() { out = e.console.after(afterSeq) })
	return out
}

// Ack records what the window has shown of a session.
func (e *Engine) Ack(id string, seq uint64) {
	_ = e.Do(func() {
		if s := e.sessions[id]; s != nil && seq > s.acked {
			s.acked = seq
			if s == e.fg && s.unread > 0 {
				s.unread = 0
				e.publish(s)
			}
		}
	})
}

// SendGMCP sends a GMCP message on a session's connection.
func (e *Engine) SendGMCP(id, pkg, data string) error {
	var err error
	_ = e.Do(func() {
		s := e.sessions[id]
		if s == nil {
			err = errors.New("no session " + id)
			return
		}
		var v any
		if strings.TrimSpace(data) != "" {
			v = data
		}
		err = s.sendProto("gmcp", pkg, v)
	})
	return err
}

// Model is what the window draws besides text: the widget trees and each world's arrangement.
func (e *Engine) Model() (ui.Snapshot, []gui.Layout) {
	return e.gh.Model()
}

// KeyBindings lists the key sequences TF scripts have bound (/bind), so the window passes those
// keys to Head().Key instead of handling them itself.
func (e *Engine) KeyBindings() []string {
	var out []string
	_ = e.Do(func() {
		for _, b := range e.in.Bindings() {
			out = append(out, b.Seq)
		}
	})
	return out
}

// Exec runs a line of TinyFugue in a world ("" = no world) as a script would (for tests and the
// window's menus).
func (e *Engine) Exec(world, code string) {
	_ = e.Do(func() { _ = e.runTF(world, code) })
}

// ExecTyped runs a line the player typed in tab (a session, an attached world's tab "@<relay>/<id>",
// or "" Home) as a command of this computer: its output, and what it reports when the work it
// started finishes, shows in that tab. The WaypointMU Client runs an attached tab's client-level
// commands (/lib, /connect, /help...) with it (remote.RouteTyped). It runs as a line typed at TF's
// prompt (history, %kecho, %sub), so a macro it names sees wpmu_typed() true: /addworld and
// /listworlds typed there open this window's World manager (cairn-worlds.tf, worldcmds.go).
func (e *Engine) ExecTyped(tab, code string) { e.execTyped(tab, code, false) }

// ExecPlayer is ExecTyped for a line that is the player's own (PlayerSend).
func (e *Engine) ExecPlayer(tab, code string) { e.execTyped(tab, code, true) }

func (e *Engine) execTyped(tab, code string, byPlayer bool) {
	_ = e.Do(func() {
		if s := e.sessions[tab]; s != nil && s == e.fg {
			e.syncWorld(s)
		}
		e.typedIn(tab, func() {
			e.in.Input().Set(code, len(code))
			e.keyboard(mine(code, byPlayer), func() { e.in.SubmitInput() })
		})
	})
}

// Var reads a TinyFugue variable.
func (e *Engine) Var(name string) string {
	var v string
	_ = e.Do(func() { v = e.in.Var(name) })
	return v
}

// KeyResult is the input line after a bound key ran.
type KeyResult struct {
	Handled bool   `json:"handled"`
	Text    string `json:"text"`
	Cursor  int    `json:"cursor"` // a byte offset
}

// Key runs the macro bound to seq (TF's /bind, /dokey) with the window's input line as TF's input
// buffer, and returns the line as the macro left it. A key nothing is bound to is not handled.
func (e *Engine) Key(id, seq, text string, cursor int) KeyResult {
	var r KeyResult
	_ = e.Do(func() {
		if _, ok := e.in.FindKey(seq); !ok {
			r = KeyResult{Text: text, Cursor: cursor}
			return
		}
		e.focus(id)
		cursor = min(max(cursor, 0), len(text))
		e.in.Input().Set(text, cursor)
		e.in.KeyPressed(seq)
		e.in.FlushKeys()
		r = KeyResult{Handled: true, Text: e.in.Input().Text(), Cursor: e.in.Input().Cursor()}
	})
	return r
}
