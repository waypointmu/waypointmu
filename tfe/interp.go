// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tfe

import (
	"errors"
	"fmt"
	"os"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/lang"
	"github.com/waypointmu/gtfparser2/v2/perm"
)

// Interp is one script engine and what the application keeps with it. One goroutine owns it.
type Interp struct {
	recalling   recallState
	scriptLines map[string]bool // entered lines that a script put in the input line
	after       []func()        // host calls waiting for the running script to end
	holdPrompts bool            // a PROMPT event is running: what it says of the prompt waits
	heldPrompts []engine.Output
	dropLine    string // one line of the engine's output not to show (seams.Disconnect)
	reported    string // that line while the host reports the close itself: not to record twice
	reportedIn  string // the world whose history the engine records it in
	more        map[string]MoreState
	origins     map[string]int // restriction levels set by SetOriginRestriction
	worldIDs    bool
	showing     int // the engine is handing the client a line it has recorded
	inKey       bool
	scripted    bool // the input line holds text a script put there
	newLimit    *limit
	limitArgs   map[string]string
	watching    bool
	Host        Host
	Policy      Policy            // the application's veto; may be nil
	Warn        func(text string) // diagnostics; nil: they are shown with Host.Echo
	Quit        bool              // /quit ran

	e    *engine.Engine
	fs   FS
	home string

	libDirs []string
	libHome string

	busy    int    // calls into the engine under way
	onPause func() // queue.go
	queued  bool   // work was submitted from inside a run
	world   string // TF's current world, as SetWorld left it
	capture func(line string)

	worlds  []*World
	rev     uint64
	unnamed int

	input    InputBuffer
	keys     string // the start of a key sequence
	keyTime  time.Time
	echoOff  map[string]bool
	platform *Platform
	limits   map[string]bool

	pending  *styled // the line last processed, waiting for its display form
	skipLine bool    // the engine's own output of a processed line, which the client draws itself

	owner  string              // the package whose files are being loaded
	owned  map[string][]string // package -> the files it loaded
	macros []*Macro            // nil: to be read again
	logs   []openLog
}

// Option configures New.
type Option func(*Interp)

// WithFS gives scripts the application's file system instead of the disk.
func WithFS(f FS) Option { return func(in *Interp) { in.fs = f } }

// WithHome sets what "~" means while %HOME is unset.
func WithHome(dir string) Option { return func(in *Interp) { in.home = dir } }

// WithIdentity names the application.
func WithIdentity(id Identity) Option {
	return func(in *Interp) { defer func() { in.SetIdentity(id) }() }
}

// Platform is what the application says about where it runs (gtfparser2 SEAM-APP-72, 77).
type Platform = engine.Platform

// WithPlatform declares the platform. It is said at construction, so before any library loads:
// an application with its own input box sets OwnEditor, one without a keyboard NoKeyboard too.
func WithPlatform(p Platform) Option { return func(in *Interp) { in.platform = &p } }

type platformHost struct{ p Platform }

func (h platformHost) Platform() Platform { return h.p }

// New makes an engine wired to h. The environment is not imported.
func New(h Host, opts ...Option) *Interp {
	in := &Interp{Host: h, echoOff: map[string]bool{}, limits: map[string]bool{}, limitArgs: map[string]string{}, owned: map[string][]string{}}
	var later []Option
	for _, o := range opts {
		o(in)
		later = append(later, o)
	}
	s := engine.Seams{
		Display: seams{in}, Network: seams{in}, Views: seams{in}, Worlds: seams{in}, Connections: seams{in},
		Terminal: terminal{in}, Client: seams{in}, Shell: seams{in},
	}
	if h, ok := in.Host.(OpHost); ok {
		s.Operations = h
	}
	if in.fs != nil {
		s.Files = files{in}
		if _, ok := in.fs.(logNamer); ok {
			s.Logs, s.History = seams{in}, logHistory{in}
		}
	}
	if _, ok := h.(MailHost); ok {
		s.Mail = seams{in} // otherwise the seam is absent: scripts are told mail is not watched
	}
	if in.platform != nil {
		s.Platform = platformHost{*in.platform}
	}
	e, err := engine.Open(s)
	if err != nil {
		panic("tfe: " + err.Error()) // only a missing required seam, which is a programming error
	}
	in.e = e
	in.oldNames()
	if in.home == "" {
		in.home, _ = os.UserHomeDir()
	}
	l := e.Locations()
	l.Home = in.home
	e.SetLocations(l)
	// The engine presets %wrapsize to 79 and then reports 79 as the width a game is told.
	// Unset, the window's width rules until a script sets one.
	in.Exec("/@unset wrapsize")
	// OnVarChange hears of every special variable, watched or not by the engine itself.
	for _, g := range e.Globals() {
		if _, special := e.SpecialInfo(g.Name); special {
			e.WatchVar(g.Name)
		}
	}
	e.WatchVar("wrapsize")
	e.RegisterFunction("ismacro", in.isMacro)
	e.ObserveMacros(func(engine.MacroChange) { in.macros = nil })
	e.SetLineFilters(nil, func(l engine.Line, r *engine.LineResult) {
		in.skipLine = true
		// this runs before the line is recorded
		if s, ok := l.Styled.(*styled); ok && s.own {
			s.noHistory, r.NoHistory = r.NoHistory, true
		}
	})
	e.RegisterCommand(captureCommand, func(_ *engine.Engine, line string) Value {
		if in.capture != nil {
			in.capture(line)
		}
		return Int(1)
	})
	for _, o := range later { // those that need the engine
		o(in)
	}
	// A dead socket is listed but not open (the status line's "!"), which the engine's own
	// is_open() does not tell apart.
	in.RegisterFunction("is_open", func(_ *Interp, args []Value) (Value, error) {
		world := ""
		if len(args) > 0 {
			world = args[0].String()
		}
		return Bool(in.socketOpen(world)), nil
	})
	// The settings a client starts with, where the engine's own defaults are tf's bare ones: the
	// window scrolls, wraps at its own width, and the client's protocols are on.
	for _, d := range [][2]string{{"scroll", "on"}, {"wrapsize", "0"}, {"gmcp", "on"}, {"atcp", "on"}, {"msdp", "on"}, {"option102", "on"}} {
		if err := in.e.SetVar(d[0], d[1]); err != nil {
			in.Warnf("%s: %v", d[0], err)
		}
	}
	in.RegisterFunction("moresize", func(_ *Interp, args []Value) (Value, error) {
		flags, world := "", in.e.World()
		if len(args) > 0 {
			flags = args[0].String()
		}
		if len(args) > 1 {
			world = args[1].String()
		}
		return Int(int64(terminal{in}.MoreSize(flags, world))), nil
	})
	return in
}

// Engine is the engine itself.
func (in *Interp) Engine() *engine.Engine { return in.e }

// enter marks a call into the engine; the result ends it.
func (in *Interp) enter() func() {
	if in.busy == 0 {
		if w, ok := in.Host.(WorldHost); ok {
			if f := w.ForegroundWorld(); f != in.e.Front() {
				in.e.SetFront(f)
			}
		}
	}
	in.busy++
	return func() {
		in.busy--
		if in.busy == 0 && in.newLimit != nil {
			in.countLimit()
		}
		if in.busy == 0 && in.watching {
			// variable changes are reported when the run that made them ends
			in.busy++
			in.e.PollVars()
			in.busy--
		}
		if in.busy == 0 && in.queued {
			in.queued = false
			in.busy++
			in.e.Pump(engine.Slice{})
			in.busy--
		}
		for in.busy == 0 && len(in.after) > 0 {
			f := in.after[0]
			in.after = in.after[1:]
			f()
		}
	}
}

// front is the world the application shows, "" when it has none or cannot say.
func (in *Interp) front() string {
	if w, ok := in.Host.(WorldHost); ok {
		return w.ForegroundWorld()
	}
	return ""
}

// inContext runs fn, a call of the engine's into the application, with the current world
// that of the running script.
func (in *Interp) inContext(fn func()) {
	old, front := in.world, in.front()
	in.world = in.e.World()
	in.busy++
	defer func() {
		in.busy--
		// /fg during the call moved the front, and the current world with it
		if now := in.front(); now != front {
			old = now
		}
		in.world = old
	}()
	fn()
}

// ---- running script ----

// run runs a line, not typed by anyone, in the current world.
func (in *Interp) run(line string) (v Value) {
	if o, ran := in.queue(engine.Work{Input: &engine.Input{Text: line, World: in.world}, Source: in.source()}); ran {
		return o.Value
	}
	defer in.enter()()
	if in.world == "" {
		return in.e.Exec(line, in.source())
	}
	v, err := in.e.ExecIn(in.world, line, in.source())
	if err == nil {
		return v
	}
	if !errors.Is(err, engine.ErrNoWorld) {
		in.Warnf("%v", err)
		return Int(0)
	}
	// A world the client has and the table does not (a relay's): queued for it.
	if _, err := in.e.Submit(engine.Work{Input: &engine.Input{Text: line, World: in.world}, Source: in.source()}); err != nil {
		in.Warnf("%v", err)
		return Int(0)
	}
	in.queued = true
	return Int(1)
}

// Exec runs "/command" or sends text, in the current world.
func (in *Interp) Exec(line string) Value { return in.run(line) }

// ExecFull runs text as a macro body, expanding it.
func (in *Interp) ExecFull(text string) Value { return in.run("/eval " + keepDollars(text)) }

// keepDollars writes "$$" for a "$" before a quote or a closing bracket: the engine takes what
// follows for a macro's name ("^hi$" in a line of Lua), where it is text.
func keepDollars(s string) string {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		b.WriteByte(s[i])
		if s[i] != '$' {
			continue
		}
		n := i
		for n < len(s) && s[n] == '$' {
			n++
		}
		if n == i+1 && n < len(s) && strings.IndexByte("\"'),", s[n]) >= 0 {
			b.WriteByte('$')
		}
		b.WriteString(s[i+1 : n])
		i = n - 1
	}
	return b.String()
}

// EvalExpr evaluates an expression.
func (in *Interp) EvalExpr(expr string) (Value, error) {
	defer in.enter()()
	if in.world != "" {
		if v, err := in.e.EvalIn(in.world, expr, in.source()); !errors.Is(err, engine.ErrNoWorld) {
			return v, err
		}
	}
	return in.e.Eval(expr, in.source())
}

// LoadFile runs a script file.
func (in *Interp) LoadFile(path string) error { return in.loadFile(path, in.source()) }

// LoadProgramFile runs a startup file that is part of the program itself, each command on the builtin
// channel (system lane), the only way host text may make lane rules. It is not loaded as a file: the
// program's copy lies where the player's account can write, which the ownership checks would rank as
// the player's (gtfparser2 LANE-20, LANE-26). A file it loads in turn is ranked by those checks.
func (in *Interp) LoadProgramFile(path string) error {
	read := os.ReadFile
	if in.fs != nil {
		read = files{in}.ReadFile
	}
	data, err := read(path)
	if err != nil {
		return err
	}
	line := ""
	for _, raw := range strings.Split(string(data), "\n") {
		part := strings.TrimSpace(strings.TrimSuffix(raw, "\r"))
		if part == "" || strings.HasPrefix(part, ";") {
			continue
		}
		if strings.HasSuffix(part, `\`) && !strings.HasSuffix(part, `%\`) {
			line += strings.TrimSuffix(part, `\`)
			continue
		}
		in.ExecProgram("mobile.rc", line+part)
		line = ""
	}
	return nil
}

// ExecProgram runs one command of the program's own on the builtin channel (system lane), as
// LoadProgramFile does each line of a file. name is what messages call its source. Never give it
// text that a user, a game or a file the user can write supplied.
func (in *Interp) ExecProgram(name, line string) {
	defer in.enter()()
	in.e.Exec(line, engine.Source{Channel: perm.Builtin, Path: name})
}

func (in *Interp) loadFile(path string, src engine.Source) error {
	defer in.enter()()
	err := in.e.LoadFile(path, src)
	if err == nil {
		if in.owner != "" && !slices.Contains(in.owned[in.owner], path) {
			in.owned[in.owner] = append(in.owned[in.owner], path)
		}
		in.readWorldIDs(path)
	}
	return err
}

// DoAs runs fn, remembering that the files it loads are owner's.
func (in *Interp) DoAs(owner string, fn func()) {
	old := in.owner
	in.owner = owner
	defer func() { in.owner = old }()
	fn()
}

// UnloadOwner removes what the files loaded for owner created.
func (in *Interp) UnloadOwner(owner string) {
	defer in.enter()()
	for _, f := range in.owned[owner] {
		if _, err := in.e.Unload(f, engine.Source{Channel: perm.Typed, Typed: true}); err != nil {
			in.Warnf("unload %s: %v", f, err)
		}
	}
	delete(in.owned, owner)
}

// CurrentOrigin is "" for what the player typed, else "script". The engine does not say which
// package is running.
func (in *Interp) CurrentOrigin() string {
	if _, ok := in.origins[in.owner]; ok {
		return in.owner
	}
	if in.e.TypedByPlayer() {
		return ""
	}
	return "script"
}

// ---- timers ----

func (in *Interp) NextDue() (time.Time, bool) { return in.e.NextDue() }

func (in *Interp) RunDue() {
	if _, ran := in.queue(engine.Work{Due: true}); ran {
		return
	}
	defer in.enter()()
	in.e.RunDue()
}

// ---- hooks ----

func (in *Interp) EnableHookEvents(names ...string) error { return in.e.EnableHookEvents(names...) }

// FireHookEvent raises an event. World is the current world when it names none.
func (in *Interp) FireHookEvent(ev HookEvent) *HookResult {
	if ev.World == "" {
		ev.World = in.world
	}
	if strings.EqualFold(ev.Name, "PROMPT") {
		r := &HookResult{}
		text := strings.Join(ev.Args, " ")
		in.holdPrompts, in.heldPrompts = true, nil
		o, ran := in.queue(engine.Work{Prompt: &engine.Line{World: ev.World, Text: text}})
		if !ran {
			done := in.enter()
			o.Handled = in.e.ProcessPrompt(ev.World, text)
			done()
		}
		if o.Handled {
			r.Count = 1
		}
		// A line no hook took is the client's to set, on the socket it came from (the engine
		// names only the world). Prompts a hook set are passed on.
		held := in.heldPrompts
		in.holdPrompts, in.heldPrompts = false, nil
		if o.Handled {
			for _, out := range held {
				seams{in}.Output(out)
			}
		}
		return r
	}
	if m := hookReason(ev); m != "" {
		ev.Message, ev.HasMsg = m, true
	}
	if o, ran := in.queue(engine.Work{Hook: &ev}); ran {
		if o.Hook == nil {
			return &HookResult{}
		}
		return o.Hook
	}
	defer in.enter()()
	return in.e.FireHook(ev)
}

// hookReason is the default message of an event that says why, where the engine's leaves it out.
func hookReason(ev HookEvent) string {
	if ev.HasMsg || ev.NoMessage || len(ev.Args) == 0 {
		return ""
	}
	if strings.EqualFold(ev.Name, "PENDING") {
		// The name alone is the address lookup; with an address, the attempt.
		if len(ev.Args) == 1 {
			return "% Hostname lookup for " + ev.Args[0] + " in progress."
		}
		return "% Trying to connect to " + ev.Args[0] + ": " + strings.Join(ev.Args[1:], " ") + "."
	}
	if len(ev.Args) < 2 {
		return ""
	}
	why := strings.Join(ev.Args[1:], " ")
	switch strings.ToUpper(ev.Name) {
	case "CONFAIL":
		return "% Connection to " + ev.Args[0] + " failed: " + why
	case "ICONFAIL":
		return "% Intermediate connection to " + ev.Args[0] + " failed: " + why
	case "DISCONNECT":
		return "% Connection to " + ev.Args[0] + " closed: " + why + "."
	case "CONNECT":
		return "% Connected to " + ev.Args[0] + " using cipher " + ev.Args[1] + "."
	}
	return ""
}

// FireHookArgs raises an event with its arguments.
func (in *Interp) FireHookArgs(name string, args ...string) *HookResult {
	return in.FireHookEvent(HookEvent{Name: name, Args: args})
}

// FireHook raises an event whose arguments are one text.
func (in *Interp) FireHook(name, args string) {
	var a []string
	if args != "" {
		a = strings.Split(args, " ")
	}
	in.FireHookArgs(name, a...)
}

// ---- commands and functions ----

func (in *Interp) RegisterCommand(name string, f CmdFunc) {
	in.e.RegisterCommand(name, func(_ *engine.Engine, args string) (v Value) {
		in.inContext(func() { v = f(in, args) })
		return v
	})
}

func (in *Interp) RegisterFunction(name string, f FuncFunc) {
	in.e.RegisterFunction(name, func(_ *engine.Engine, args []Value) (v Value, err error) {
		in.inContext(func() { v, err = f(in, args) })
		return v, err
	})
}

// Command is the present /name, to be wrapped.
func (in *Interp) Command(name string) (CmdFunc, bool) {
	f, ok := in.e.Command(name)
	if !ok {
		return nil, false
	}
	return func(_ *Interp, args string) Value { return f(in.e, args) }, true
}

// CommandNames lists the built-in and added commands.
func (in *Interp) CommandNames() []string {
	var out []string
	for _, b := range in.e.Builtins() {
		if !b.Function {
			out = append(out, b.Name)
		}
	}
	return out
}

// ---- variables ----

func (in *Interp) Var(name string) string { return in.e.Var(name) }

func (in *Interp) SetVar(name, value string) {
	defer in.enter()()
	if err := in.e.SetVar(name, value); err != nil {
		in.Warnf("%s: %v", name, err)
	}
}

// Globals are the set global variables.
func (in *Interp) Globals() map[string]string {
	out := map[string]string{}
	for _, g := range in.e.Globals() {
		out[g.Name] = g.Value
	}
	return out
}

// IsEnvVar is false: the environment is not imported.
func (in *Interp) IsEnvVar(string) bool { return false }

func (in *Interp) OnVarChange(fn func(name, old, new string)) {
	in.watching = fn != nil
	in.e.OnVarChange(fn)
}
func (in *Interp) WatchVar(name string) { in.e.WatchVar(name) }
func (in *Interp) WatchAllVars(on bool) { in.e.WatchAllVars(on) }
func (in *Interp) PollVars()            { in.e.PollVars() }

// SetIdentity tells the engine what /version and %version say.
func (in *Interp) SetIdentity(id Identity) {
	if in.e == nil {
		return
	}
	i := engine.Identity{Name: id.Name, Version: id.Version, Variant: id.Variant, EngineVersion: id.EngineVersion,
		Year: id.Year, Holder: id.Holder}
	i.Branch, i.Commit, _ = strings.Cut(id.Source, ":")
	i.Engine, _, _ = strings.Cut(id.Engine, " ")
	in.e.SetIdentity(i)
}

// SetFeature sets what features() reports for the client.
func (in *Interp) SetFeature(name string, on bool) { in.e.SetFeature(name, on) }

// SetLibDirs sets where relative /load names are searched; home is %TFLIBDIR.
func (in *Interp) SetLibDirs(dirs []string, home string) {
	in.libDirs, in.libHome = slices.Clone(dirs), home
	l := in.e.Locations()
	l.LibDirs, l.InstalledLibDir = in.libDirs, home
	in.e.SetLocations(l)
}

// AddLibDirs adds folders searched after the ones already set.
func (in *Interp) AddLibDirs(dirs ...string) {
	in.SetLibDirs(append(in.LibDirs(), dirs...), in.libHome)
}

func (in *Interp) LibDirs() []string { return slices.Clone(in.e.Locations().LibDirs) }

// OpensThroughFS says every script file goes through the FS given to New.
func (in *Interp) OpensThroughFS() bool { return true }

// Restriction is the /restrict level.
func (in *Interp) Restriction() int { return int(in.e.Policy().Restriction(nil)) }

// ---- the current world ----

// SetWorld makes name TF's current world: where Exec and hooks run.
func (in *Interp) SetWorld(name string) { in.world = name }

func (in *Interp) CurrentWorld() string { return in.world }

// ---- output ----

// Echo shows text of the application's own, as a script's echo() does: displayed, kept in the
// histories and written by /log.
func (in *Interp) Echo(text string) {
	defer in.enter()()
	if err := in.e.Echo(engine.Line{Text: text}); err != nil {
		in.Host.Echo(text)
	}
}

// Warnf is a warning of the application's.
func (in *Interp) Warnf(format string, a ...any) {
	defer in.enter()()
	text := fmt.Sprintf(format, a...)
	if err := in.e.Warn("", text); err != nil {
		in.warn(text)
	}
}

func (in *Interp) warn(text string) {
	if in.Warn != nil {
		in.Warn(text)
		return
	}
	in.Host.Echo("% " + text)
}

// StatusRows is the status line's rows for a screen width columns wide, one span a field, as
// the engine draws them.
func (in *Interp) StatusRows(width int) []StatusRow {
	var out []StatusRow
	for row := 0; row < 32; row++ {
		fs := in.e.StatusFields(row)
		if fs == nil {
			break
		}
		text, _ := in.e.StatusRow(row, width, nil)
		out = append(out, StatusRow{Row: row, Text: text, Attrs: in.e.Var("status_attr"), Spans: statusSpans([]rune(text), fs, in.e.Var("status_pad"))})
	}
	return out
}

// statusSpans cuts a drawn row into its fields: each has its width in columns, and the one with
// none takes what the others leave.
func statusSpans(text []rune, fs []engine.StatusField, padding string) []StatusSpan {
	pad := " "
	if r := []rune(padding); len(r) > 0 {
		pad = string(r[0])
	}
	widths := make([]int, len(fs))
	rest, flex := len(text), -1
	for i, f := range fs {
		w := f.Width
		if w < 0 {
			w = -w
		}
		if w == 0 {
			if f.Literal {
				w = len([]rune(f.Name))
			} else {
				flex = i
				continue
			}
		}
		widths[i] = w
		rest -= w
	}
	if flex >= 0 {
		widths[flex] = max(rest, 0)
	}
	var out []StatusSpan
	at := 0
	for i, f := range fs {
		sf := StatusField{Name: f.Name, Width: f.Width, Attrs: f.Attrs}
		switch {
		case f.Literal:
			sf.Kind = StatusLiteral
		case f.Name == "":
			sf.Kind = StatusPad
		case strings.HasPrefix(f.Name, "@"):
			sf.Kind, sf.Name = StatusInternal, f.Name[1:]
		default:
			sf.Kind = StatusVar
		}
		end := min(at+widths[i], len(text))
		part := string(text[at:end])
		unled := strings.TrimLeft(part, pad)
		lead := utf8.RuneCountInString(part) - utf8.RuneCountInString(unled)
		out = append(out, StatusSpan{Col: at, Width: end - at, Text: part, ValueStart: lead, ValueLen: utf8.RuneCountInString(strings.TrimRight(unled, pad)), Attrs: f.Attrs, Field: sf})
		at = end
	}
	return out
}

// ---- attributes ----

// AttrCtx is what "h", "E", "W" and "I" mean, from the variables.
func (in *Interp) AttrCtx() AttrCtx {
	var c AttrCtx
	var z AttrCtx
	for _, v := range []struct {
		name string
		to   *Attr
	}{{"hiliteattr", &c.Hilite}, {"error_attr", &c.Error}, {"warning_attr", &c.Warning}, {"info_attr", &c.Info}} {
		if s := in.e.Var(v.name); s != "" {
			if a, _, err := z.Parse(s, 0); err == nil {
				*v.to = a
			}
		}
	}
	return c
}

// ParseAttrs reads an attribute list.
func (in *Interp) ParseAttrs(s string) (Attr, error) {
	a, _, err := in.AttrCtx().Parse(s, 0)
	return a, err
}

func (in *Interp) attr(s string) Attr {
	if s == "" {
		return 0
	}
	a, _ := in.ParseAttrs(s)
	return a
}

// ---- prompts, echo and size ----

// SetPrompt tells the client of a world's prompt.
func (in *Interp) SetPrompt(world, text string) {
	if world == "" {
		world = in.world
	}
	if h, ok := in.Host.(PromptHost); ok {
		h.SetPrompt(world, text)
	}
}

// PromptWait is %prompt_wait.
func (in *Interp) PromptWait() time.Duration {
	f, err := strconv.ParseFloat(in.e.Var("prompt_wait"), 64)
	if err != nil {
		return 250 * time.Millisecond
	}
	return time.Duration(max(f, 0) * float64(time.Second))
}

// LocalEcho says whether typed text is echoed for a world (off while a password is asked).
func (in *Interp) LocalEcho(world string) bool {
	if world == "" {
		world = in.world
	}
	return !in.echoOff[strings.ToLower(world)]
}

func (in *Interp) SetLocalEcho(world string, on bool) {
	if world == "" {
		world = in.world
	}
	in.echoOff[strings.ToLower(world)] = !on
	defer in.enter()()
	in.e.SetLocalEcho(on)
}

// NAWSWidth is the width to tell a game for a window cols wide.
func (in *Interp) NAWSWidth(cols int) int { return in.e.ReportWidth(cols) }

// readFile reads through the file system scripts see.
func (in *Interp) readFile(path string) ([]byte, error) {
	if in.fs != nil {
		return files{in}.ReadFile(path)
	}
	if path == "~" || strings.HasPrefix(path, "~/") {
		path = in.home + path[1:]
	}
	return os.ReadFile(path)
}

// Typed says the running code was typed by the player.
func (in *Interp) Typed() bool { return in.e.TypedByPlayer() }

// SpecialVarInfo is a special variable's type ("str", "int", "pos", "enum", "attr", "time") and
// the words of an enum.
func (in *Interp) SpecialVarInfo(name string) (kind string, words []string, ok bool) {
	s, ok := in.e.SpecialInfo(name)
	if !ok {
		return "", nil, false
	}
	switch s.Kind {
	case lang.SpecialString:
		kind = "str"
	case lang.SpecialInt:
		kind = "int"
	case lang.SpecialPositive:
		kind = "pos"
	case lang.SpecialEnum:
		kind = "enum"
	case lang.SpecialAttr:
		kind = "attr"
	default:
		kind = "time"
	}
	return kind, s.Words, true
}

// socketOpen reports whether world (the engine's current one when empty) has a socket that is
// still up or on its way.
func (in *Interp) socketOpen(world string) bool {
	if world == "" {
		world = in.e.World()
	}
	if world == "" {
		return false
	}
	h, ok := in.Host.(SocketHost)
	if !ok {
		for _, s := range in.e.Sockets() {
			if strings.EqualFold(s.World, world) {
				return true
			}
		}
		return false
	}
	for _, f := range h.Sockets() {
		if strings.EqualFold(f.sessionName(), world) {
			return f.State < SockZombie
		}
	}
	return false
}
