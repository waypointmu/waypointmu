// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// What a terminal client uses beyond the application: paging, display settings, typed-line and
// history records, per-origin restrictions, temporary worlds and world ids.

package tfe

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gtfparser2/v2/engine"
	"github.com/waypointmu/gtfparser2/v2/perm"
)

// AnotherHost opens an additional socket to a world that has one (/connect -a).
type AnotherHost interface {
	ConnectAnother(world string, opts ConnectOptions) error
}

// SocketIDHost names single sockets of a world. The engine cannot address one yet
// (/dc name#N and /fg name#N), so these are not called.
type SocketIDHost interface {
	DisconnectSocket(id string) error
	ForegroundSocket(id string, quiet bool) error
	ForegroundSocketID() string
	CurrentSocketID() string
}

// ErrNotSupported is what a call returns that the engine cannot do yet.
var ErrNotSupported = errors.New("not supported yet by the script engine")

// WithoutEnvironment keeps the process environment out of script variables, as the engine
// does unless asked.
func WithoutEnvironment() Option { return func(*Interp) {} }

// ---- paging and display settings ----

// MoreState is one world's output paging, as the client has it.
type MoreState struct {
	Paused                    bool
	Back, New                 int
	BackFiltered, NewFiltered int
	Above                     int
	Active                    bool
}

func (in *Interp) MoreState(world string) MoreState { return in.more[in.moreKey(world)] }

func (in *Interp) moreKey(world string) string {
	if world == "" {
		world = in.world
	}
	return strings.ToLower(world)
}

// SetMoreState replaces a world's paging state.
func (in *Interp) SetMoreState(world string, m MoreState) {
	if m.BackFiltered == 0 && m.NewFiltered == 0 {
		m.BackFiltered, m.NewFiltered = m.Back, m.New
	}
	if in.more == nil {
		in.more = map[string]MoreState{}
	}
	in.more[in.moreKey(world)] = m
	in.notify("status", "@more")
}

// TermSettings is the display variables as plain values.
type TermSettings struct {
	Columns, Lines, WinLines                   int
	Visual, Insert, More, Wrap, Scroll         bool
	WrapSize, WrapSpace, WrapPunct, Isize      int
	StatusHeight                               int
	StatusAttr, StatusPad                      string
	Tabsize                                    int
	Wordpunct                                  string
	Virtscreen, Expnonvis, Beep, Kecho, Keypad bool
}

func (in *Interp) TermSettings() TermSettings {
	cols, lines, win := terminal{in}.ScreenSize()
	on := func(n string) bool { v := in.e.Var(n); return v == "on" || v == "1" }
	num := func(n string) int { v, _ := strconv.Atoi(in.e.Var(n)); return v }
	return TermSettings{
		Columns: cols, Lines: lines, WinLines: win,
		Visual: on("visual"), Insert: on("insert"), More: on("more"), Wrap: on("wrap"), Scroll: on("scroll"),
		WrapSize: num("wrapsize"), WrapSpace: num("wrapspace"), WrapPunct: num("wrappunct"), Isize: num("isize"),
		StatusHeight: num("status_height"), StatusAttr: in.e.Var("status_attr"), StatusPad: in.e.Var("status_pad"),
		Tabsize: num("tabsize"), Wordpunct: in.e.Var("wordpunct"),
		Virtscreen: on("virtscreen"), Expnonvis: on("expnonvis"), Beep: on("beep"), Kecho: on("kecho"),
		Keypad: on("keypad"),
	}
}

// ---- keys, history, lines ----

// PendingKeys is the held-back start of a possible key sequence.
func (in *Interp) PendingKeys() string { return in.keys }

// Run runs text as a macro body.
func (in *Interp) Run(script string) Value { return in.ExecFull(script) }

// RecordInput records a line the person typed, unless echo is off (a password).
func (in *Interp) RecordInput(line string) {
	if line == "" || !in.LocalEcho("") {
		return
	}
	in.e.RecordHistory(engine.HistoryID{Kind: engine.HistoryInput}, engine.HistoryLine{Text: line, Time: time.Now()})
}

// RecordWorldLineAttr is RecordWorldLine with display attributes.
func (in *Interp) RecordWorldLineAttr(world, line, attrs string) {
	in.RecordWorldLineAt(world, line, attrs, nil, time.Now())
}

// LimitedFor reports a line that a world's /limit hides.
func (in *Interp) LimitedFor(world, line, attrs string) bool {
	f := in.LimitFilter(world)
	return f != nil && f(line, attrs)
}

// Spans is the line in runs of one attribute each.
func (r *LineResult) Spans(in *Interp) []Span { return r.Line.Spans(in.AttrCtx()) }

// LibHome is %TFLIBDIR's folder.
func (in *Interp) LibHome() string { return in.libHome }

// ---- running and restricting ----

// Interrupt asks the running script to stop. Any goroutine may call it.
func (in *Interp) Interrupt() { in.e.Interrupt() }

func (in *Interp) WorldAutomationPaused(world string) bool {
	if world == "" {
		world = in.world
	}
	_, on := in.e.AutomationPaused(world)
	return on
}

func (in *Interp) SetWorldAutomationPaused(world string, on bool) {
	if world == "" {
		world = in.world
	}
	defer in.enter()()
	in.e.PauseAutomation(world, on)
}

// OriginRestriction is the restriction level set for an origin.
func (in *Interp) OriginRestriction(origin string) int { return in.origins[origin] }

// SetOriginRestriction restricts what an origin's code may do, now and when what it defined
// runs later. It only raises: a lower level is refused (false), see LiftOriginRestriction.
func (in *Interp) SetOriginRestriction(origin string, level int) bool {
	old, known := in.origins[origin]
	if origin == "" || level < RestrictNone || level > RestrictWorld || level < old {
		return false
	}
	if !known && in.origins == nil {
		in.origins = map[string]int{}
	}
	in.origins[origin] = level
	in.e.Policy().RestrictOrigin(origin, level)
	return true
}

// LiftOriginRestriction lowers an origin's restriction. It is for the owner's own action only:
// never call it on a script's word (a variable a script can set).
func (in *Interp) LiftOriginRestriction(origin string, level int) bool {
	old, known := in.origins[origin]
	if !known || level < RestrictNone || level >= old {
		return false
	}
	in.origins[origin] = level
	in.e.LiftRestriction(origin, level)
	return true
}

// source is whose authority a script run now has: a restricted origin's inside DoAs, else the player's
// (the console channel, user lane). It is never left unnamed: a text of no named channel is untrusted
// once the program has made a lane rule (gtfparser2 LANE-03).
func (in *Interp) source() engine.Source {
	if _, ok := in.origins[in.owner]; ok {
		return engine.Source{Channel: perm.Console, Origin: in.owner}
	}
	return engine.Source{Channel: perm.Console}
}

// ---- state ----

// SaveState and LoadState carry the interpreter across a restart: the engine's state (variables,
// definitions, histories, processes) and the world table, which is this package's. It holds
// passwords. Connections are not state.
type savedState struct {
	Magic   string               `json:"magic"`
	Format  int                  `json:"format"`
	Engine  []byte               `json:"engine"`
	Worlds  []*World             `json:"worlds"`
	Unnamed int                  `json:"unnamed,omitempty"`
	More    map[string]MoreState `json:"more,omitempty"`
	Origins map[string]int       `json:"origins,omitempty"`
	Limits  map[string]bool      `json:"limits,omitempty"`
	LimitBy map[string]string    `json:"limitArgs,omitempty"`
	IDs     bool                 `json:"worldIDs,omitempty"`
	EchoOff map[string]bool      `json:"echoOff,omitempty"` // sockets in password mode
	Input   string               `json:"input,omitempty"`   // the unentered line
	Cursor  int                  `json:"cursor,omitempty"`
}

const stateMagic = "tfe-state"

// SaveState writes the state. engine.ErrStateBusy: a script is running or suspended.
func (in *Interp) SaveState(w io.Writer) error {
	var b bytes.Buffer
	if err := in.e.SaveState(&b); err != nil {
		return err
	}
	return json.NewEncoder(w).Encode(savedState{Magic: stateMagic, Format: 1, Engine: b.Bytes(), Worlds: in.worlds,
		Unnamed: in.unnamed, More: in.more, Origins: in.origins, Limits: in.limits, LimitBy: in.limitArgs, IDs: in.worldIDs, EchoOff: in.echoOff,
		Input: in.savedInput(), Cursor: in.input.pos})
}

// LoadState restores it into an engine already set up. A failed load changes nothing.
func (in *Interp) LoadState(r io.Reader) error {
	var s savedState
	if err := json.NewDecoder(r).Decode(&s); err != nil {
		return fmt.Errorf("%w: %v", engine.ErrStateCorrupt, err)
	}
	if s.Magic != stateMagic || s.Format != 1 {
		return fmt.Errorf("%w: not a state of this version", engine.ErrStateIncompatible)
	}
	// the engine reports what it restores, so the worlds go in first
	old := in.worlds
	in.worlds = s.Worlds
	if err := in.e.LoadState(bytes.NewReader(s.Engine)); err != nil {
		in.worlds = old
		return err
	}
	in.rev++
	in.unnamed, in.more, in.origins, in.worldIDs = s.Unnamed, s.More, s.Origins, s.IDs
	in.input.Set(s.Input, s.Cursor)
	if s.EchoOff != nil {
		in.echoOff = s.EchoOff
	}
	if s.Limits != nil {
		in.limits = s.Limits
	}
	if s.LimitBy != nil {
		in.limitArgs = s.LimitBy
	}
	// restrictions are the policy's, which is not state: what a restricted origin defined stays so
	for origin, level := range in.origins {
		in.e.Policy().RestrictOrigin(origin, level)
	}
	in.macros = nil
	return nil
}

// ---- worlds ----

// WorldIDsEnabled reports whether every world is given a stable id.
func (in *Interp) WorldIDsEnabled() bool { return in.worldIDs }

func (in *Interp) EnableWorldIDs(on bool) {
	in.worldIDs = on
	if !on {
		return
	}
	for i, w := range in.worlds {
		if w.ID == "" {
			c := *w
			c.ID = in.mintWorldID()
			in.worlds[i] = &c
		}
	}
}

func (in *Interp) mintWorldID() string {
	const alpha = "0123456789abcdefghijklmnopqrstuvwxyz"
	for {
		b := make([]byte, 12)
		if _, err := rand.Read(b); err != nil {
			panic(err)
		}
		for i := range b {
			b[i] = alpha[int(b[i])%len(alpha)]
		}
		id := "w_" + string(b)
		if !slices.ContainsFunc(in.worlds, func(w *World) bool { return w.ID == id }) {
			return id
		}
	}
}

// AllocTempWorld is the world named want at this address, or a new temporary one with a name
// of its own made from want.
func (in *Interp) AllocTempWorld(host, port, want string, ssl bool) (WorldInfo, error) {
	if host == "" || port == "" {
		return WorldInfo{}, ErrWorldInvalid
	}
	want = strings.Map(func(r rune) rune {
		if r == ' ' || r == '\t' || r == '\r' || r == '\n' {
			return '-'
		}
		return r
	}, want)
	want = strings.TrimLeft(want, "(")
	if strings.EqualFold(want, "default") {
		want = ""
	}
	same := func(w *World) bool { return strings.EqualFold(w.Host, host) && w.Port == port && w.SSL == ssl }
	for i := 1; want != ""; i++ {
		name := want
		if i > 1 {
			name += "-" + strconv.Itoa(i)
		}
		j := in.find(name)
		if j < 0 {
			want = name
			break
		}
		if same(in.worlds[j]) {
			return *in.worlds[j], nil
		}
	}
	for want == "" {
		in.unnamed++
		if name := "(unnamed" + strconv.Itoa(in.unnamed) + ")"; in.find(name) < 0 {
			want = name
		}
	}
	w, _ := in.put(World{Name: want, Host: host, Port: port, SSL: ssl, Temp: true})
	return w, nil
}

// DescribeTempWorld gives a temporary world the tf type and the game type it lacks. What it has stays,
// and a world that is not temporary is left alone.
func (in *Interp) DescribeTempWorld(name, tfType, gameType string) {
	i := in.find(name)
	if i < 0 || !in.worlds[i].Temp {
		return
	}
	w := *in.worlds[i]
	w.Opts = maps.Clone(w.Opts)
	if w.Type == "" {
		w.Type = tfType
	}
	if gameType != "" && w.Opts["game_type"] == "" {
		if w.Opts == nil {
			w.Opts = map[string]string{}
		}
		w.Opts["game_type"] = gameType
	}
	in.put(w)
}

// RemoveWorld deletes a world that is not in use.
func (in *Interp) RemoveWorld(name string) bool { return name != "" && in.DeleteWorld(name) == nil }

// WorldClosedSocket is WorldClosed for a client with several sockets per world: the temporary
// world stays while another live socket (not closedID) uses it.
func (in *Interp) WorldClosedSocket(name, closedID string) {
	if h, ok := in.Host.(SocketHost); ok {
		for _, s := range h.Sockets() {
			if strings.EqualFold(s.World, name) && s.State < SockZombie && (closedID == "" || s.ID != closedID) {
				return
			}
		}
	}
	in.WorldClosed(name)
}

// SocketEvent tells the client's observers about a connection: op is "add", "state" or "remove".
func (in *Interp) SocketEvent(op string, s SocketInfo) {
	id := s.WorldID
	if w, ok := in.World(s.World); ok && id == "" {
		id = w.ID
	}
	in.notify("socket", op, s.World, id, strconv.Itoa(int(s.State)))
}

// VerifyWorlds reports sockets that name no world.
func (in *Interp) VerifyWorlds() []string {
	var out []string
	if h, ok := in.Host.(SocketHost); ok {
		for _, s := range h.Sockets() {
			if s.World != "" && in.find(s.World) < 0 {
				out = append(out, "socket for world "+strconv.Quote(s.World)+" has no world record")
			}
		}
	}
	return out
}

// Eval is EvalExpr.
func (in *Interp) Eval(expr string) (Value, error) { return in.EvalExpr(expr) }

// Clear empties the input line.
func (b *InputBuffer) Clear() { b.Set("", 0) }

// OpRequest is work a script waits for: capture() and op_http().
type OpRequest = engine.OpRequest

// OpHost performs it. StartOp does not block; CompleteOp ends it.
type OpHost interface {
	StartOp(OpRequest) error
	CancelOp(id int)
}

// CompleteOp gives a script the answer of an operation. reason is "" for success, else
// timeout, cancelled, disconnected, refused or error.
func (in *Interp) CompleteOp(id int, reason string, result any) bool {
	defer in.enter()()
	return in.e.CompleteOpData(id, reason, result)
}

// AfterRun calls f now, or, inside a running script, as soon as that run has ended: for a
// client command that needs the interpreter at rest, such as one that saves its state.
func (in *Interp) AfterRun(f func()) {
	if in.busy == 0 {
		f()
		return
	}
	in.after = append(in.after, f)
}

// savedInput is the unentered line as state keeps it: nothing while a password is being typed.
func (in *Interp) savedInput() string {
	if !in.LocalEcho("") {
		return ""
	}
	return in.input.text
}
