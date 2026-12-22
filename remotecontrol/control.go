// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

// Control is a client's one switch for its server. Two things move it: the launch options, and the
// player's /remote command, which a client runs only for a line typed at the keyboard and only
// after its own confirmation. Nothing is remembered: the next start is off again.
type Control struct {
	cfg Config

	mu  sync.Mutex
	srv *Server
}

// NewControl starts the server cfg.Options ask for, if any.
func NewControl(cfg Config) *Control {
	c := &Control{cfg: cfg}
	c.srv = Start(cfg)
	return c
}

// Set turns the server off, or on for inspecting, or on for inspecting and acting.
func (c *Control) Set(inspect, act bool) State {
	if c == nil {
		return State{Calls: []Call{}}
	}
	c.mu.Lock()
	c.srv.Close()
	cfg := c.cfg
	cfg.Inspect, cfg.Act = inspect || act, act
	c.srv = Start(cfg)
	c.mu.Unlock()
	st := c.State()
	if c.cfg.Changed != nil {
		c.cfg.Changed()
	}
	return st
}

// State is what to show. Off, it still says the port and the command that adds the server.
func (c *Control) State() State {
	if c == nil {
		return State{Calls: []Call{}}
	}
	c.mu.Lock()
	srv := c.srv
	c.mu.Unlock()
	if srv != nil {
		return srv.State()
	}
	off := &Server{cfg: c.cfg, port: c.cfg.Port, closed: true}
	if off.port == 0 {
		off.port = c.cfg.DefaultPort
	}
	st := off.State()
	st.Asked = false
	return st
}

// Close stops the server.
func (c *Control) Close() {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.srv.Close()
}

// CommandUsage is /remote's help line.
const CommandUsage = "% /remote [inspect | act | off]: let a tool on this computer (Claude Code) look into this client, or also act in it, until it quits"

// ParseCommand reads /remote's argument: "" (show), "inspect", "act" or "off".
func ParseCommand(args string) (string, error) {
	switch v := strings.ToLower(strings.TrimSpace(args)); v {
	case "", "inspect", "act", "off":
		return v, nil
	}
	return "", errors.New(CommandUsage)
}

// Question is what a client's confirmation asks before /remote switches the server on.
func Question(verb string, port int) (title, text string) {
	where := fmt.Sprintf("through 127.0.0.1:%d, if it holds the token", port)
	who := "A program on this computer holding the token"
	if port == 0 {
		where, who = "through a socket only your own account can open", "A program of yours"
	}
	if verb == "act" {
		return "Allow remote control: FULL CONTROL (inspect and act)?",
			fmt.Sprintf("%s can read your worlds' text and screens, send lines to your games, operate this client and run Lua, JavaScript and TinyFugue code in your worlds with every capability, %s, until you quit or type /remote off. Only allow it on your own computer.", who, where)
	}
	return "Allow remote inspection?",
		fmt.Sprintf("%s can read your worlds' text, screens and traffic (passwords are removed), %s, until you quit or type /remote off.", who, where)
}

// Describe is the state as /remote prints it.
func Describe(st State) []string {
	switch {
	case st.Error != "":
		return []string{"% Remote control could not start: " + st.Error}
	case !st.On:
		where := fmt.Sprintf("port %d", st.Port)
		if st.Port == 0 {
			where = "a private socket"
		}
		return []string{fmt.Sprintf("%% Remote control is off (%s). /remote inspect or /remote act turns it on until you quit.", where),
			"% To add it to Claude Code (once): " + st.Command}
	}
	mode := "inspect only"
	if st.Act {
		mode = "FULL CONTROL: inspect and act, code runs with every capability"
	}
	return []string{fmt.Sprintf("%% Remote control is ON (%s) at %s. /remote off turns it off.", mode, st.Address),
		"% To add it to Claude Code (once): " + st.Command}
}

// AddTool registers a front end's own tool with the common rules: it is logged, an act tool is
// refused without act, a panic is an error and error texts are cleaned.
func AddTool[In any](s *Server, srv *mcp.Server, name, desc string, act bool, h ToolFunc[In]) {
	add(s, srv, name, desc, act, h)
}
