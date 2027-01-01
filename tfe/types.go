// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package tfe is the application's side of the gtfparser2 script engine: it plugs the engine's
// seams into the client's host, and keeps what the client needs that the engine leaves to its
// host (the world table, attribute values, the input line, the key and macro lists).
//
// The seams speak to the host through the small interfaces below, which lang/tf.Host implements.
// What the engine cannot do yet says so where it is used; docs/gtfparser2-wiring.md lists it.
//
// Script cannot attach a debugger or change who may: nothing here registers a command, function
// or variable for that.
package tfe

import (
	"errors"
	"io"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
)

// Script values and hook events are the engine's own.
type (
	Value      = engine.Value
	HookEvent  = engine.HookEvent
	HookResult = engine.HookResult
)

// Value constructors.
var (
	Str  = engine.Str
	Int  = engine.Int
	Bool = engine.Bool
)

// CmdFunc is a command the application adds; FuncFunc an expression function.
type (
	CmdFunc  func(in *Interp, args string) Value
	FuncFunc func(in *Interp, args []Value) (Value, error)
)

// ---- the host ----

// Host is what every host provides.
type Host interface {
	Echo(text string)
	Send(world, text string) bool
}

// Optional parts of a Host. A command whose part is missing is not supported.
type (
	EchoHost     interface{ EchoTo(o EchoOpts, text string) }
	AttrEchoHost interface{ EchoAttr(AttrString) }
	RecallHost   interface {
		EchoRecalled(prefix string, l HistLine)
	}
	HookDisplayHost interface{ HookMessage(HookMessage) }
	WorldHost       interface {
		Connect(world string) error
		Disconnect(world string) error
		Foreground(world string) error
		ForegroundWorld() string
		Connected(world string) bool
	}
	ConnectHost interface {
		ConnectWith(world string, opts ConnectOptions) error
	}
	FgHost interface {
		ForegroundQuiet(world string, quiet bool) error
	}
	SocketHost interface{ Sockets() []SocketInfo }
	IdleHost   interface{ LastKeyboard() time.Time }
	TermHost   interface{ Size() (cols, lines int) }
	WindowHost interface{ WinLines() int }
	KeyHost    interface{ KeyCode(name string) string }
	MoreHost   interface {
		MorePaused(world string) bool
		MoreSize(flags, world string) int
		MoreScroll(n int) int
	}
	LineHost   interface{ DisplayLine(world, line string) }
	PromptHost interface{ SetPrompt(world, text string) }
	LimitHost  interface{ Redraw(world string) int }
	Notifier   interface{ Notify(Event) }
	HelpHost   interface{ Help(topic string) }
	// WorldInfoHost is kept for hosts that answer it; the engine has its own context.
	WorldInfoHost interface {
		CurrentWorld() string
		WorldType(world string) string
		WorldExists(world string) bool
	}
	RebootHost  interface{ Reboot(force bool) error }
	ControlHost interface {
		Controller(world string) (id string, mine, ok bool)
	}
)

// EchoOpts are /echo's options.
type EchoOpts struct {
	World  string
	Attrs  string
	Markup bool
}

// Event is a change the client may have to act on: "beep", "localecho", "status", "suspend",
// "dokey", "world" (add, update or remove; name) and "renameworld" (old, new).
type Event struct {
	Kind string
	Args []string
}

// HookClass is where a hook message belongs.
type HookClass int

const (
	HookLocal HookClass = iota
	HookWorld
	HookAlert
)

// HookMessage is an event's default message.
type HookMessage struct {
	Event string
	Class HookClass
	XSock bool // an alert to clear when World is brought to the front
	World string
	Text  AttrString // with AttrGag when a hook suppressed it
}

// HistLine is a line of a history.
type HistLine struct {
	Text   string
	Time   time.Time
	Attrs  string
	Styled any
}

// History selectors.
const (
	HistInput  = "input"
	HistLocal  = "local"
	HistGlobal = "global"
	HistWorld  = "world"
)

// ---- connections ----

// SockState is the state of a connection, in TF's order.
type SockState int

const (
	SockNew SockState = iota
	SockResolving
	SockResolved
	SockConnecting
	SockConnected
	SockOpen
	SockZombie
	SockDead
)

// SocketInfo describes one connection.
type SocketInfo struct {
	World              string
	Host, Port         string
	Addr               string
	State              SockState
	SSL, Login, Active bool
	NewLines, OldLines int
	LastRecv, LastSend time.Time
	// For a client with several sockets per world.
	WorldID, ID, Label string
	Ordinal            int
}

// sessionName is what the engine knows the socket by: the world's name, or "name#2" and on.
func (f SocketInfo) sessionName() string {
	if f.Ordinal > 1 && !strings.Contains(f.World, "#") {
		return f.World + "#" + strconv.Itoa(f.Ordinal)
	}
	return f.World
}

// ConnectOptions are the options of /connect.
type ConnectOptions struct {
	NoLogin, Quiet, SSL, Foreground, Background, Another bool
	// Session is the socket to open: the world's name, or "name#2" and on for /connect -a.
	Session string
}

// World is one entry of the world table.
type World struct {
	Name, Type, Host, Port, Character, Password string
	MFile, SrcHost, Charset                     string
	// DefaultedCharset is the charset given to a world that named none; while Charset still
	// equals it, it is not saved in world files.
	DefaultedCharset         string
	NoProxy, SSL, Echo, Temp bool
	Rev                      uint64 // changes with every change of the record
	ID, Link                 string
	Opts                     map[string]string // "game_type", "name" and -o keys
}

// WorldInfo is a copy of a World.
type WorldInfo = World

var (
	ErrWorldNotFound = errors.New("no such world")
	ErrWorldExists   = errors.New("a world with that name exists already")
	ErrWorldInvalid  = errors.New("invalid world")
	ErrWorldInUse    = errors.New("the world is in use")
)

// ---- files and permissions ----

// FS is a file system of the application's for scripts. Without one the engine uses the disk.
type FS interface {
	Open(name string) (io.ReadCloser, error)
	OpenFile(name string, appendMode bool) (io.WriteCloser, error)
	Stat(name string) (os.FileInfo, error)
}

// Op is a privileged operation a Policy may veto.
type Op int

const (
	OpShell Op = iota
	OpFileRead
	OpFileWrite
	OpDirChange
	OpNewWorld
)

// Policy is the application's veto, on top of the engine's own rules. The engine asks it for
// OpShell only; file access is confined by the FS.
type Policy interface {
	Allow(op Op, detail string) error
}

// Restriction levels of /restrict.
const (
	RestrictNone = iota
	RestrictShell
	RestrictFile
	RestrictWorld
)

// ---- matching, terminal and status ----

// LineInput is a received line.
type LineInput struct {
	// OwnRecord: the caller keeps what it shows in the histories itself (RecordWorldLine...), so
	// that a line it goes on to hide or rewrite is not kept as it came.
	OwnRecord bool
	Text      string
	Attr      Attr
	Line      *AttrString // replaces Text and Attr
	World     string
	Dry       bool // nothing runs: only what the line would look like
}

// LineResult says what to do with a line.
type LineResult struct {
	Original                                string
	Line                                    AttrString
	Gag, NoLog, NoHistory, NoActivity, Bell bool
	Substituted                             bool
	Count                                   int
}

// TermSettings are the terminal settings the client reads.
// StatusKind is what a status field shows.
type StatusKind int

const (
	StatusPad StatusKind = iota
	StatusLiteral
	StatusInternal
	StatusVar
)

// StatusField is one field of the status line.
type StatusField struct {
	Kind  StatusKind
	Name  string
	Width int
	Attrs string
}

// StatusSpan and StatusRow are a row of status fields with their values.
type StatusSpan struct {
	Col, Width           int // columns
	Text                 string
	ValueStart, ValueLen int // runes
	Attrs                string
	Field                StatusField
}

type StatusRow struct {
	Row   int
	Text  string // the whole row
	Attrs string // %status_attr, over the whole row
	Spans []StatusSpan
}

// Identity is the application, for /version and %version.
type Identity struct {
	Name, Version, Variant string
	Source                 string // "branch:commit"
	EngineVersion          string
	Engine                 string // "waypointmu 0.4.6"
	Year                   int    // of the copyright
	Holder                 string
}

// SplitBody splits a macro body into its statements at "%;" ("%%;" is literal).
func SplitBody(body string) []string {
	var out []string
	start := 0
	for i := 0; i+1 < len(body); i++ {
		if body[i] != '%' {
			continue
		}
		switch body[i+1] {
		case '%':
			for i+1 < len(body) && body[i+1] == '%' {
				i++
			}
			if i+1 < len(body) && body[i+1] == ';' {
				i++
			}
		case ';':
			out = append(out, trimStmt(body[start:i]))
			start = i + 2
			i++
		}
	}
	return append(out, trimStmt(body[start:]))
}

func trimStmt(s string) string {
	for len(s) > 0 && (s[0] == ' ' || s[0] == '\t' || s[0] == '\r' || s[0] == '\n') {
		s = s[1:]
	}
	return s
}

// MailHost is a Host that watches local mail files. It is told what scripts ask to have watched
// (%MAIL or %TFMAILPATH, looked at every %maildelay; no files: stop) and answers with ReportMail.
type MailHost interface {
	WatchMail(files []string, every time.Duration)
}
