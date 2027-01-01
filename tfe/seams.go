// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import (
	"errors"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"runtime"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/lang"
)

// seams is the engine's view of the application.
type seams struct{ in *Interp }

var (
	_ engine.Display     = seams{}
	_ engine.Network     = seams{}
	_ engine.Views       = seams{}
	_ engine.WorldStore  = seams{}
	_ engine.Connections = seams{}
	_ engine.SocketHost  = seams{}
	_ engine.ControlHost = seams{}
	_ engine.ClientHost  = seams{}
	_ engine.Shell       = seams{}
	_ engine.LogHost     = seams{}
)

// Where TF shows a hook's message. The engine names the event but not the place.
var (
	alertEvents = map[string]bool{"ACTIVITY": true, "BGTRIG": true, "MAIL": true}
	worldEvents = map[string]bool{"BAMF": true, "CONFAIL": true, "CONNECT": true, "DISCONNECT": true, "ICONFAIL": true, "PENDING": true, "WORLD": true}
	crossSocket = map[string]bool{"ACTIVITY": true, "BAMF": true, "BGTRIG": true, "CONFAIL": true, "CONNECT": true, "DISCONNECT": true, "ICONFAIL": true, "PENDING": true}
)

// styled holds the client's display form of a line, filled in after the engine recorded it.
type styled struct {
	world, text string
	own         bool // the caller records the line
	noHistory   bool // what the triggers said, of an own line
	v           any
}

func unwrap(v any) any {
	if s, ok := v.(*styled); ok {
		return s.v
	}
	return v
}

// line is text with attributes, as the screens take it.
func (in *Interp) line(text, attrs string, spans []engine.HistorySpan) AttrString {
	s := AttrString{Text: text, Attr: in.attr(attrs)}
	if len(spans) == 0 {
		return s
	}
	s.Chars = make([]Attr, len(text)+1)
	for _, sp := range spans {
		a := in.attr(sp.Attrs)
		for i := max(sp.Start, 0); i < min(sp.End, len(text)); i++ {
			s.Chars[i] |= a
		}
	}
	return s
}

// Output is everything the engine says.
func (s seams) Output(o engine.Output) {
	in := s.in
	// The engine keeps what it shows in the histories: the client must not record it again.
	in.showing++
	defer func() { in.showing-- }()
	world := ""
	if o.Context.Kind == engine.KindWorld {
		world = o.Context.Name
	}
	switch o.Kind {
	case engine.Trace:
		return
	}
	if in.dropLine != "" && o.Text == in.dropLine {
		in.dropLine = ""
		return
	}
	switch o.Kind {
	case engine.Error:
		// A client has worlds that are not in this table (a relay's): their lines are not strange.
		if strings.HasPrefix(o.Text, "% A line arrived for the unknown world ") {
			return
		}
	case engine.Notice:
		s.notice(o, world)
		return
	case engine.Prompt:
		if in.holdPrompts {
			in.heldPrompts = append(in.heldPrompts, o)
			return
		}
		if h, ok := in.Host.(PromptHost); ok {
			h.SetPrompt(world, o.Text)
		}
		return
	case engine.WorldLine:
		// a line held by the debugger is drawn by the client, as every game line is
		if in.paused() {
			return
		}
		if in.skipLine {
			in.skipLine = false
			return
		}
		if h, ok := in.Host.(LineHost); ok && !o.Gag {
			h.DisplayLine(world, o.Text)
			return
		}
	}
	if o.Gag {
		return
	}
	// Output of a world the client is not working on is addressed to it; the rest goes where
	// the client's own current screen is.
	elsewhere := ""
	if h, ok := in.Host.(WorldInfoHost); ok && world != "" && !strings.EqualFold(world, h.CurrentWorld()) {
		elsewhere = world
	}
	if h, ok := in.Host.(EchoHost); ok && elsewhere != "" && len(o.Spans) == 0 && !o.Recalled {
		h.EchoTo(EchoOpts{World: elsewhere, Attrs: o.Attrs}, o.Text)
		return
	}
	if o.Kind == engine.Error {
		in.warn(strings.TrimPrefix(o.Text, "% "))
		return
	}
	if o.Recalled {
		if h, ok := in.Host.(RecallHost); ok {
			// the engine hands prefix and line as one: the client draws its own form of
			// the line, so what /recall put before it is cut off again
			prefix, text := "", o.Text
			if l, ok := o.Styled.(*styled); ok && strings.HasSuffix(text, l.text) {
				prefix, text = text[:len(text)-len(l.text)], l.text
			}
			h.EchoRecalled(prefix, HistLine{Text: text, Attrs: o.Attrs, Styled: unwrap(o.Styled)})
			return
		}
	}
	if h, ok := in.Host.(AttrEchoHost); ok && (o.Attrs != "" || len(o.Spans) > 0) {
		h.EchoAttr(in.line(o.Text, o.Attrs, o.Spans))
		return
	}
	in.Host.Echo(o.Text)
}

func (s seams) notice(o engine.Output, world string) {
	in := s.in
	m := HookMessage{Event: o.Event, World: world, Text: in.line(o.Text, o.Attrs, o.Spans), XSock: crossSocket[o.Event] && world != ""}
	switch {
	case worldEvents[o.Event] && world != "":
		m.Class = HookWorld
	case alertEvents[o.Event]:
		m.Class = HookAlert
	}
	if o.Gag {
		m.Text.Attr |= AttrGag
	}
	if h, ok := in.Host.(HookDisplayHost); ok {
		h.HookMessage(m)
	} else if !o.Gag {
		in.Host.Echo(o.Text)
	}
}

// Send is engine.Network.
func (s seams) Send(c engine.Context, line string) error {
	if !s.in.Host.Send(c.Name, line) {
		return engine.ErrNotConnected
	}
	return nil
}

// Focus is /fg.
func (s seams) Focus(c engine.Context) error {
	if h, ok := s.in.Host.(FgHost); ok {
		return h.ForegroundQuiet(c.Name, false)
	}
	if h, ok := s.in.Host.(WorldHost); ok {
		return h.Foreground(c.Name)
	}
	return engine.ErrUnsupported
}

// Connect is /connect.
func (s seams) Connect(r engine.ConnectRequest) error {
	in := s.in
	name := r.World.Name
	if name == "" && r.Additional && r.World.Host != "" {
		// /connect -a host port is another socket of the world at that address, not a new one.
		for _, w := range in.Worlds() {
			if strings.EqualFold(w.Host, r.World.Host) && w.Port == r.World.Port {
				name, r.World.Name = w.Name, w.Name
				break
			}
		}
	}
	if name == "" {
		in.unnamed++
		r.World.Name, r.World.Temporary = "(unnamed"+itoa(in.unnamed)+")", true
		name = r.World.Name
	}
	if in.find(name) < 0 {
		if _, err := s.AddWorld(r.World); err != nil {
			return err
		}
	}
	o := ConnectOptions{NoLogin: r.NoLogin, Quiet: r.Quiet, SSL: r.TLS || r.World.TLS, Background: r.Background, Another: r.Additional}
	if r.Additional && r.Session != "" && !strings.EqualFold(r.Session, name) {
		o.Session = r.Session
	}
	if h, ok := in.Host.(AnotherHost); ok && o.Another {
		return h.ConnectAnother(name, o)
	}
	if h, ok := in.Host.(ConnectHost); ok {
		return h.ConnectWith(name, o)
	}
	if h, ok := in.Host.(WorldHost); ok {
		return h.Connect(name)
	}
	return engine.ErrUnsupported
}

// Disconnect is /dc.
func (s seams) Disconnect(world string) (bool, error) {
	h, ok := s.in.Host.(WorldHost)
	if !ok {
		return false, engine.ErrUnsupported
	}
	// The engine records its own "closed" line although it is not shown: the host's copy of it
	// must not go into the same histories again.
	s.in.reported, s.in.reportedIn = "% Connection to "+world+" closed.", s.in.e.Context().Name
	err := h.Disconnect(world)
	line := s.in.reported
	s.in.reported, s.in.reportedIn = "", ""
	if err != nil {
		if _, known := s.in.World(world); !known && !strings.Contains(world, "#") {
			return false, nil // "Not connected to NAME", as for any world with no connection
		}
		return false, err
	}
	// The host reports the close itself (on the world's own screen, however it was closed), so
	// the line the engine prints for /dc is dropped.
	s.in.dropLine = line
	return true, nil
}

// Sockets is the socket list.
func (s seams) Sockets() ([]engine.Socket, bool) {
	h, ok := s.in.Host.(SocketHost)
	if !ok {
		return nil, false
	}
	front := ""
	if w, ok := s.in.Host.(WorldHost); ok {
		front = w.ForegroundWorld()
	}
	since := func(t time.Time) time.Duration {
		if t.IsZero() {
			return 0
		}
		return time.Since(t)
	}
	fgID := ""
	if w, ok := s.in.Host.(SocketIDHost); ok {
		fgID = w.ForegroundSocketID()
	}
	var out []engine.Socket
	for _, f := range h.Sockets() {
		state := engine.SocketState(0)
		switch f.State {
		case SockResolving, SockResolved:
			state = lang.SocketResolving
		case SockConnecting:
			state = lang.SocketConnecting
		case SockConnected, SockOpen:
			state = lang.SocketConnected
		}
		current := strings.EqualFold(f.World, front)
		if fgID != "" && f.ID != "" {
			current = f.ID == fgID
		}
		// the engine counts a socket with unseen lines in nactive() and "(Active:n)": only a background
		// world's are, not the lines the foreground one is holding at More
		unseen := 0
		if f.Active {
			unseen = f.NewLines
		}
		out = append(out, engine.Socket{Label: f.Label, World: f.sessionName(), Connected: f.State == SockConnected, TLS: f.SSL,
			State: state, Host: f.Host, Port: f.Port, Address: f.Addr, LoggedIn: f.Login,
			Current: current, Unseen: unseen, Idle: since(f.LastRecv),
			SendIdle: since(f.LastSend), Sent: !f.LastSend.IsZero()})
	}
	return out, true
}

// Control answers control() and control_mine().
func (s seams) Control(world string) (string, bool) {
	if h, ok := s.in.Host.(ControlHost); ok {
		if id, mine, known := h.Controller(world); known {
			return id, mine
		}
		return "", false
	}
	return "", true
}

// Client is /quit, /suspend, /help and the like.
func (s seams) Client(action, arg string) error {
	in := s.in
	n, _ := in.Host.(Notifier)
	switch action {
	case "quit":
		in.Quit = true
		return nil
	case "suspend":
		if n != nil {
			n.Notify(Event{Kind: "suspend"})
			return nil
		}
	case "help":
		if h, ok := in.Host.(HelpHost); ok {
			h.Help(arg)
			return nil
		}
	case "localecho":
		if n != nil {
			n.Notify(Event{Kind: "localecho", Args: []string{in.e.World(), arg}})
			return nil
		}
	case "reboot":
		if h, ok := in.Host.(RebootHost); ok {
			return h.Reboot(arg != "")
		}
	}
	return engine.ErrUnsupported
}

// Shell runs /sh and /quote !, unless the application's Policy refuses.
func (s seams) Shell(_ engine.Context, command, dir string, env []string) ([]string, int, error) {
	if p := s.in.Policy; p != nil {
		if err := p.Allow(OpShell, command); err != nil {
			return nil, 0, err
		}
	}
	switch runtime.GOOS {
	case "js", "ios":
		return nil, 0, engine.ErrUnsupported
	}
	c := shellCommand(command)
	c.Dir = dir
	if len(env) > 0 {
		c.Env = append(c.Environ(), env...)
	}
	out, err := c.CombinedOutput()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		err = nil
	}
	text := strings.TrimRight(strings.ReplaceAll(string(out), "\r\n", "\n"), "\n")
	var lines []string
	if text != "" {
		lines = strings.Split(text, "\n")
	}
	return lines, c.ProcessState.ExitCode(), err
}

// ---- the terminal ----

type terminal struct{ in *Interp }

var (
	_ engine.Screen       = terminal{}
	_ engine.Pager        = terminal{}
	_ engine.Beller       = terminal{}
	_ engine.Keyboard     = terminal{}
	_ engine.KeyIdler     = terminal{}
	_ engine.DokeyHost    = terminal{}
	_ engine.InputHost    = terminal{}
	_ engine.LimitHost    = terminal{}
	_ engine.StatusDrawer = terminal{}
)

func (t terminal) notify(kind string, args ...string) bool {
	n, ok := t.in.Host.(Notifier)
	if ok {
		n.Notify(Event{Kind: kind, Args: args})
	}
	return ok
}

func (t terminal) ScreenSize() (cols, lines, win int) {
	cols, lines = 80, 24
	if h, ok := t.in.Host.(TermHost); ok {
		cols, lines = h.Size()
	}
	win = lines
	if h, ok := t.in.Host.(WindowHost); ok {
		win = h.WinLines()
	}
	return cols, lines, win
}

func (t terminal) IsTerminal() bool { _, ok := t.in.Host.(TermHost); return ok }

func (t terminal) MorePaused(world string) bool {
	if h, ok := t.in.Host.(MoreHost); ok {
		return h.MorePaused(world)
	}
	return t.in.MoreState(world).Paused
}

// MoreSize is moresize(), which the engine answers 0: New registers this one.
func (t terminal) MoreSize(flags, world string) int {
	if h, ok := t.in.Host.(MoreHost); ok {
		return h.MoreSize(flags, world)
	}
	m := t.in.MoreState(world)
	if strings.Contains(flags, "n") {
		return m.NewFiltered
	}
	return m.BackFiltered
}

func (t terminal) MoreScroll(n int) int {
	if h, ok := t.in.Host.(MoreHost); ok {
		return h.MoreScroll(n)
	}
	return 0
}

func (t terminal) Bell() bool { return t.notify("beep") }

func (t terminal) Keycode(name string) string {
	if h, ok := t.in.Host.(KeyHost); ok {
		return h.KeyCode(name)
	}
	return ""
}

func (t terminal) KeyIdle() time.Duration {
	if h, ok := t.in.Host.(IdleHost); ok {
		return time.Since(h.LastKeyboard())
	}
	return 0
}

func (t terminal) Dokey(name string, n int) (int, bool) {
	switch name {
	case "NEWLINE":
		t.in.enterLine()
		return 1, true
	case "RECALLB", "RECALLF", "RECALLBEG", "RECALLEND", "SEARCHB", "SEARCHF":
		return t.in.recall(name, max(n, 1)), true
	case "REDRAW", "REFRESH", "CLEAR", "PAUSE", "FLUSH", "SELFLUSH":
		return 1, t.notify("dokey", name)
	}
	return 0, false
}

func (t terminal) InputLine() (string, int) { return t.in.input.text, t.in.input.pos }
func (t terminal) SetInputLine(text string, point int) {
	// A key that brings back a line the player typed earlier leaves it theirs.
	t.in.scripted = !(t.in.inKey && t.in.typedBefore(text))
	t.in.input.Set(text, point)
}

func (t terminal) Limit(op, args string) (bool, error) {
	h, ok := t.in.Host.(LimitHost)
	if !ok {
		return false, nil
	}
	world := t.in.e.World()
	key := strings.ToLower(world)
	switch op {
	case "active":
		return t.in.limits[key], nil
	case "limit", "relimit":
		t.in.limits[key] = true
		if op == "limit" {
			// the engine notes the filter after this returns: what it matches is counted then
			t.in.newLimit = &limit{world: world, args: args}
		}
	case "unlimit":
		t.in.limits[key] = false
	}
	if t.in.newLimit == nil {
		h.Redraw(world)
	}
	return true, nil
}

func (t terminal) StatusChanged(int) { t.notify("status") }

// ---- files ----

// files is the Files seam over the application's FS.
type files struct{ in *Interp }

func (f files) ReadFile(name string) ([]byte, error) {
	if st, err := f.in.fs.Stat(name); err == nil && st.IsDir() {
		return nil, &fs.PathError{Op: "read", Path: name, Err: syscall.EISDIR}
	}
	r, err := f.in.fs.Open(name)
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}

func (f files) OpenWrite(name string, appendTo bool) (io.WriteCloser, error) {
	return f.in.fs.OpenFile(name, appendTo)
}

// Getwd is where relative names start, for a file system that names it (phones: the player's folder).
func (f files) Getwd() (string, error) {
	if d, ok := f.in.fs.(interface{ Getwd() (string, error) }); ok {
		return d.Getwd()
	}
	return os.Getwd()
}

func (f files) ReadDir(name string) ([]string, error) {
	if d, ok := f.in.fs.(interface {
		ReadDir(string) ([]string, error)
	}); ok {
		return d.ReadDir(name)
	}
	return nil, errors.New("not supported by this client")
}

func (f files) CheckDir(name string) error {
	if d, ok := f.in.fs.(interface{ CheckDir(string) error }); ok {
		return d.CheckDir(name)
	}
	return errors.New("the folder cannot be changed on this device")
}

// ---- /log, for a file system that names logs itself ----

type logNamer interface{ LogName(name string) string }

type openLog struct{ selector, file string }

func (s seams) Logs() []string {
	var out []string
	for _, l := range s.in.logs {
		what := "global"
		switch {
		case l.selector == "-i":
			what = "input"
		case l.selector == "-l":
			what = "local"
		case strings.HasPrefix(l.selector, "-w"):
			what = "world " + l.selector[2:]
		}
		out = append(out, what+" output to "+l.file)
	}
	return out
}

func (s seams) Log(selector, target string) error {
	in := s.in
	if selector == "-g" {
		selector = ""
	}
	if selector == "-w" {
		selector += in.e.World()
	}
	if target == "" && selector == "" {
		in.logs = nil
		return nil
	}
	in.logs = slices.DeleteFunc(in.logs, func(l openLog) bool { return strings.EqualFold(l.selector, selector) })
	if target == "" {
		return nil
	}
	target = in.fs.(logNamer).LogName(target)
	if err := in.appendTo(target, ""); err != nil {
		return err
	}
	in.logs = append(in.logs, openLog{selector, target})
	return nil
}

func (in *Interp) appendTo(file, text string) error {
	w, err := in.fs.OpenFile(file, true)
	if err != nil {
		return err
	}
	_, err = io.WriteString(w, text)
	return errors.Join(err, w.Close())
}

type logHistory struct{ in *Interp }

func (h logHistory) Recorded(r engine.HistoryRecord) {
	in := h.in
	var done []string
	for _, l := range in.logs {
		var want bool
		switch {
		case l.selector == "":
			want = r.Global || r.World != ""
		case l.selector == "-i":
			want = r.Input
		case l.selector == "-l":
			want = r.Local
		case strings.HasPrefix(l.selector, "-w"):
			want = strings.EqualFold(r.World, l.selector[2:]) && !r.Input
		}
		if !want || slices.Contains(done, l.file) {
			continue
		}
		done = append(done, l.file)
		if err := in.appendTo(l.file, r.Line.Text+"\n"); err != nil {
			in.Host.Echo("% /log: " + err.Error())
		}
	}
}

// WatchMail passes on which mail files to watch, for a client that watches them (MailHost).
func (s seams) WatchMail(files []string, every time.Duration) {
	if h, ok := s.in.Host.(MailHost); ok {
		h.WatchMail(files, every)
	}
}

// ReportMail is the client's word on which of the watched files hold unread mail now.
func (in *Interp) ReportMail(files []string) {
	defer in.enter()()
	in.e.ReportMail(files)
}
