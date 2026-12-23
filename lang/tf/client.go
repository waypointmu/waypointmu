// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"time"

	"github.com/waypointmu/gtfparser"
)

// Client is what the TF host needs from the program that embeds it (wpmu today). It is a set of
// display and session primitives keyed by world name; every decision about what TinyFugue means
// stays in Host. All methods are called on the engine loop.
type Client interface {
	Output
	Sessions
	Terminal
}

// Target names the screen a line goes to: the open session of World when there is one, else the
// foreground screen when Fg is set, else the screen of the interpreter's current context.
type Target struct {
	World string
	Fg    bool
}

// RecalledOutput is an optional part of Output: a client that shows /recall's lines in their display
// form (the colours they had) and in its normal output style.
type RecalledOutput interface {
	PrintRecalled(t Target, prefix string, l gtfparser.HistLine)
}

// Output puts text on screens.
type Output interface {
	// PrintAttr adds one attributed line to t's screen. It reports true when the client took the
	// line for something else (a remote command capturing output) and nothing was displayed.
	PrintAttr(t Target, s gtfparser.AttrString) bool
	// PrintText adds text carrying a TF attribute list (/echo -a), one line per newline.
	PrintText(t Target, attrs, text string)
	// WorldOutput shows s as a line of world's output (tf's world_output: history, log, screen,
	// background activity). The world has an open or zombie session.
	WorldOutput(world string, s gtfparser.AttrString)
	// DisplayGameLine shows a line as if world had sent it (fake_recv after triggers).
	DisplayGameLine(world, line string)
	// Alert places text on the status row (tf's alert()).
	Alert(text string)
	// MarkAlert records that world raised the alert shown last.
	MarkAlert(world string)
	// CaptureFailed marks the output being captured for a remote command as a failure; the client
	// ignores it when nothing is being captured.
	CaptureFailed()
	// ScheduleRender asks for a redraw after the current piece of work.
	ScheduleRender()
	// Help shows a help topic.
	Help(topic string)
}

// Sessions reach connections.
type Sessions interface {
	HasSession(world string) bool   // a session exists for world (open, connecting or zombie)
	SessionOpen(world string) bool  // the session for world is connected
	IsForeground(world string) bool // the session for world is the foreground one
	ForegroundWorld() string        // "" when no world is in the foreground
	XWorld() string                 // the world whose text or event is being processed, or ""
	// Send sends a line. world "" means the interpreter's current world, else the foreground
	// session. It reports false when there is no such open session or sending failed.
	Send(world, text string) bool
	ConnectWorld(w gtfparser.WorldInfo, o gtfparser.ConnectOptions) error
	FlushPartial(world string)
	Zombie(world, reason string)
	SetForeground(world string, quiet bool) // "" selects no world
	SocketFacts() []SocketFacts             // oldest first
	SetPrompt(world, text string)
	RequestEcho(world string, on bool) // TELNET ECHO request; world resolves as for Send
	WorldEvent(e gtfparser.Event)      // a world record changed ("world", "renameworld")
}

// Terminal is the screen and keyboard.
type Terminal interface {
	Started() time.Time
	TermSize() (cols, lines int)
	WinLines() int
	Paused(world string) bool // "" = the main screen
	Held(world string) int
	ScrollMore(n int) int      // scroll the main screen by n lines; returns how far it moved
	Refilter(world string) int // a /limit filter changed; returns the lines now shown
	Beep()
	Suspend() bool   // false when the terminal cannot suspend
	DoKey(op string) // REDRAW, REFRESH, CLEAR, PAUSE, FLUSH, SELFLUSH
}

// SocketFacts is what the client knows about one connection; Host turns it into TF's socket list.
type SocketFacts struct {
	World, Host, Port string
	Addr              string // the connected address as "ip port", "" until known
	State             gtfparser.SockState
	SSL, NoLogin      bool
	Held, Unseen      int
	Foreground        bool
	LastRecv          time.Time
	LastSend          time.Time
	// Relay is set for a world a relay holds (shown as an attached tab): the relay's name. Such a
	// socket is listed, but /fg and /dc on it are refused (its tab is the way to it).
	Relay string
}
