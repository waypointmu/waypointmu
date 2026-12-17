// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// relays.go: /connect on a relay, /devtools typed in the window, and the connection settings kept
// in state.json's gui section (waypointmu docs/design/05-forwarding.md, "Relays"). A relay is
// another engine this window is attached to (internal/attach); Options.Relays answers for them.

import (
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/ledger"
)

// ConnectSettings are where new worlds open: Via is "" (this computer) or a relay's id; LastRelay
// is the relay the last relay connection went through.
type ConnectSettings struct {
	Via       string `json:"via"`
	LastRelay string `json:"lastRelay,omitempty"`
}

// ConnectSettings reads them.
func (e *Engine) ConnectSettings() ConnectSettings {
	if e.data == "" {
		return ConnectSettings{}
	}
	led := ledger.Open(e.data)
	return ConnectSettings{Via: led.String(ledger.GUI, "connect", "via"), LastRelay: led.String(ledger.GUI, "connect", "last_relay")}
}

// SetConnectVia chooses where new worlds open ("" = this computer, or a relay's id).
func (e *Engine) SetConnectVia(via string) error {
	if e.data == "" {
		return nil
	}
	return ledger.Open(e.data).Set(ledger.GUI, []string{"connect", "via"}, strings.TrimSpace(via))
}

// SetLastRelay records the relay a connection just went through.
func (e *Engine) SetLastRelay(id string) error {
	if e.data == "" || id == "" {
		return nil
	}
	return ledger.Open(e.data).Set(ledger.GUI, []string{"connect", "last_relay"}, id)
}

// Note shows a line in the client's own output (the console, or the world being processed).
func (e *Engine) Note(text string) {
	e.post(func() { e.echo(text) })
}

// devtoolsPanels are /devtools' panel names, as the window's tabs name them.
var devtoolsPanels = map[string]string{"": "", "console": "console", "net": "net", "network": "net", "events": "events",
	"elements": "elements", "sources": "sources", "storage": "storage", "perf": "perf", "performance": "perf"}

// cmdDevtools is /devtools, as in wpmu: /devtools [-f] [panel] opens the docked panel (-f moves the
// focus in), /devtools close closes it, record and export work on the recording; eval and the
// debugger's verbs open the console or Sources, where they are typed. The window carries it out
// (the "devtools-cmd" event).
func (e *Engine) cmdDevtools(_ *gtfparser.Interp, args string) gtfparser.Value {
	args = strings.TrimSpace(args)
	focus := false
	if a, ok := strings.CutPrefix(args, "-f"); ok && (a == "" || a[0] == ' ') {
		focus, args = true, strings.TrimSpace(a)
	}
	verb, rest, _ := strings.Cut(args, " ")
	verb, rest = strings.ToLower(verb), strings.TrimSpace(rest)
	open := func(panel string) gtfparser.Value {
		e.emitOnce("", "devtools-cmd", map[string]any{"op": "open", "panel": panel, "focus": focus})
		return gtfparser.Int(1)
	}
	if p, ok := devtoolsPanels[verb]; ok {
		return open(p)
	}
	switch verb {
	case "close", "off":
		e.emitOnce("", "devtools-cmd", map[string]any{"op": "close"})
		return gtfparser.Int(1)
	case "toggle":
		e.emitOnce("", "devtools-cmd", map[string]any{"op": "toggle"})
		return gtfparser.Int(1)
	case "record":
		switch strings.ToLower(rest) {
		case "on":
			e.dt.SetRecording(true)
			e.echo("% devtools: recording, also while the tools are closed.")
		case "off":
			e.dt.SetRecording(false)
			e.echo("% devtools: recording only while the tools are open.")
		case "":
			state := "off"
			if e.dt.Recording() {
				state = "on"
			}
			e.echo("% devtools: record is " + state + ".")
		default:
			e.echo("% usage: /devtools record on|off")
			return gtfparser.Int(0)
		}
		return gtfparser.Int(1)
	case "eval":
		e.echo("% devtools: type it in the Developer Tools console, opened now.")
		return open("console")
	case "contexts", "scripts", "break", "breaks", "unbreak", "cont", "step", "next", "out", "pause", "stop", "trace", "log":
		e.echo("% devtools: the debugger is the Sources panel, opened now.")
		return open("sources")
	}
	e.echo("% usage: /devtools [-f] [console|net|events|elements|sources|storage|perf], /devtools close, /devtools record on|off")
	return gtfparser.Int(0)
}
