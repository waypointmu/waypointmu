// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"

	"github.com/waypointmu/gtfparser"
	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/diaglog"
)

// The diagnostics log (waypointmu docs/design/20-bug-reports.md, "The diagnostics log"): the app
// opens gui-YYYYMMDD.log (Options.Diag); the engine hands it the Console's script errors, follows
// %diaglog, notes its connections and keeps the worlds' passwords out of it. /diaglog looks at it.

// DiagFront is the client's name in the log's file names and in state.json.
const DiagFront = "gui"

// Diag is the diagnostics log (nil: none).
func (e *Engine) Diag() *diaglog.Log { return e.o.Diag }

// diagInstall runs in New, while New is the only goroutine touching the interpreter.
func (e *Engine) diagInstall() {
	l := e.o.Diag
	e.in.RegisterCommand("diaglog", e.cmdDiaglog)
	if l == nil {
		return
	}
	e.dt.SetLogSink(func(en devtools.LogEntry) {
		var stack []string
		for _, f := range en.Stack {
			stack = append(stack, f.String())
		}
		l.Script(en.Level, en.Source, en.Owner, en.Session, en.Text, stack)
	})
	diaglog.Bind(e.in, l, func(s string) { e.echo("% " + s) })
	l.Watch(e.loop.Watchdog())
}

// SetDiagLevel records the level for this client (state.json, Preferences > General >
// Diagnostics) and sets %diaglog for the session, so it holds even over a startup file's /set.
func (e *Engine) SetDiagLevel(lv diaglog.Level) error {
	if err := diaglog.RecordLevel(e.data, DiagFront, lv); err != nil {
		return err
	}
	return e.Do(func() {
		e.in.SetVar(diaglog.Var, lv.String())
		e.in.PollVars()
	})
}

func (e *Engine) diagConnected(s *session) {
	if l := e.o.Diag; l.Keeps(diaglog.Info) {
		tls := ""
		if s.world.SSL {
			tls = " (tls)"
		}
		l.Infof("conn", s.world.Name, "connected to %s %s%s%s", s.world.Host, s.world.Port, viaAddr(s.world.Host, s.addr), tls)
	}
}

func (e *Engine) diagEnded(s *session) {
	l := e.o.Diag
	if l == nil {
		return
	}
	l.Summary()
	why := s.endReason
	if s.endDetail != "" {
		why += ": " + s.endDetail
	}
	switch s.endReason {
	case "connect_failed":
		l.Warnf("conn", s.world.Name, "could not connect to %s %s: %s", s.world.Host, s.world.Port, s.endDetail)
	case "send_queue_full":
		l.Warnf("conn", s.world.Name, "connection closed: %s", why)
	case "", "closed":
		l.Infof("conn", s.world.Name, "connection closed")
	default:
		l.Infof("conn", s.world.Name, "connection closed: %s", why)
	}
}

// diagSecret keeps a world's password out of the log, whatever text surrounds it.
func (e *Engine) diagSecret(pw string) {
	if pw = strings.TrimSpace(pw); pw != "" {
		e.o.Diag.AddSecret(pw)
	}
}

// /diaglog [status|open|clear|tail [N]|level [<level>]]
func (e *Engine) cmdDiaglog(_ *gtfparser.Interp, args string) gtfparser.Value {
	l := e.o.Diag
	if l == nil {
		e.echo("% diaglog: this client was started without a diagnostics log")
		return gtfparser.Int(0)
	}
	ok := diaglog.Command(l, args, diaglog.Host{
		Echo: e.echo,
		Open: e.o.OpenFolder,
		SetLevel: func(lv diaglog.Level) error {
			if err := diaglog.RecordLevel(e.data, DiagFront, lv); err != nil {
				return err
			}
			e.in.SetVar(diaglog.Var, lv.String()) // on the loop already
			return nil
		},
	})
	if ok {
		return gtfparser.Int(1)
	}
	return gtfparser.Int(0)
}
