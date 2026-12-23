// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"context"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
	"github.com/waypointmu/waypointmu/gplus"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// World is one of the client's sessions.
type World struct {
	Name string `json:"name"` // what the other tools take
	// ID is the world's canonical id, Label "Relay/Name" for a world a relay holds (else the name),
	// Transport the session id or tab: the other tools take any of them as `world`.
	ID          string `json:"id,omitempty"`
	Label       string `json:"label,omitempty"`
	Transport   string `json:"transport,omitempty"`
	Host        string `json:"host,omitempty"`
	Port        int    `json:"port,omitempty"`
	TLS         bool   `json:"tls,omitempty"`
	State       string `json:"state"` // connecting, connected, ended
	Foreground  bool   `json:"foreground,omitempty"`
	EchoOff     bool   `json:"echoOff,omitempty"` // the game asks for a password
	Unread      int    `json:"unread,omitempty"`
	Relay       string `json:"relay,omitempty"` // held by another engine
	EndedReason string `json:"endedReason,omitempty"`
}

// Line is a line of a world's scrollback.
type Line struct {
	Seq  uint64 `json:"seq"`
	T    int64  `json:"t,omitempty"`
	Kind string `json:"kind,omitempty"`
	Text string `json:"text"`
}

// Shot is a picture of the client: a PNG, or for a terminal the screen as text with its colours.
type Shot struct {
	PNG  []byte
	Text string
	ANSI string
}

// GplusInfo is a world's GMCP+ presentation, as the host's loop sees it.
type GplusInfo struct {
	World *gplus.World
	GNext *gnext.Client // may be nil
	Model *gplus.Model  // what is drawn now; nil: build it
}

// Host is the client. Its methods are called from the server's goroutines, except Gplus and
// Packages, which are called only inside Do.
type Host interface {
	// Do runs fn on the engine's loop, waits for it and lets the client redraw.
	Do(fn func()) error
	Gplus(world string) (GplusInfo, error)
	Packages() *mpkg.Manager
	DevTools() *devtools.Hub

	Worlds() ([]World, error)
	// Scrollback returns up to limit lines older than before (0: the newest), oldest first.
	// world "" is the client's own console.
	Scrollback(world string, before uint64, limit int) ([]Line, error)
	// Secrets are the passwords the client knows.
	Secrets() []string
	// Screenshot pictures the client's own window or screen. clean says what a text would be
	// without secrets: whatever it changes must not appear in the picture.
	Screenshot(ctx context.Context, clean func(string) string) (Shot, error)

	// Send sends a line to a world's game, never running it as a client command.
	Send(world, line string) error
	Focus(world string) error
	Reconnect(world string) error
	Redraw() error
}

// FrontTools is a Host that has tools of its own, for what only its kind of front end has.
type FrontTools interface {
	FrontTools(s *Server, srv *mcp.Server)
}
