// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"encoding/json"
	"slices"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/ui"
)

// Extension identity: the key in hello.ext and welcome.ext.
const (
	Name    = "head"
	Version = 1
)

// Features of ext.head v1. A message of a feature that was not agreed is never sent, and is
// refused when received.
const (
	FeatDisplay = "display" // head.display: the head's display record
	FeatModel   = "model"   // model.snapshot, model.patch, model.get: the widget trees
	FeatLayout  = "layout"  // head.layout: each world's window-manager arrangement for this head
	FeatStatus  = "status"  // head.event with keep: named state the engine shows (session state, status rows)
	FeatNotify  = "notify"  // head.event without keep: notices, the bell
	FeatKeys    = "keys"    // head.key
	FeatAct     = "act"     // head.act (widget activations) and head.cmd (window commands)
	FeatTelnet  = "telnet"  // telnet.echo
	FeatResync  = "resync"  // head.resync / head.resynced: a slow head is resynced, not dropped
	FeatView    = "view"    // head.view: the session the head looks at
	FeatLines   = "lines"   // head.lines: output an engine posts to its hub instead of serving SWP entries
)

// AllFeatures is every feature this package implements, in the order 05 lists them.
var AllFeatures = []string{FeatDisplay, FeatModel, FeatLayout, FeatStatus, FeatNotify, FeatKeys, FeatAct,
	FeatTelnet, FeatResync, FeatView, FeatLines, FeatWM, FeatMedia, FeatDevtools, FeatPkg, FeatSession, FeatScripts, FeatCapture, FeatWorlds, FeatWorldIDs, FeatGPlus, FeatLock}

// Message types.
const (
	// to the head
	TModelSnapshot = "model.snapshot"
	TModelPatch    = "model.patch"
	TLayout        = "head.layout"
	TEvent         = "head.event"
	TLines         = "head.lines"
	TResync        = "head.resync"
	// to the engine
	TDisplay    = "head.display"
	TView       = "head.view"
	TKey        = "head.key"
	TAct        = "head.act"
	TCmd        = "head.cmd"
	TTelnetEcho = "telnet.echo"
	TModelGet   = "model.get"
	TResynced   = "head.resynced"
)

// Offer is what a head announces in hello.ext.head.
type Offer struct {
	V        int      `json:"v"`
	MinV     int      `json:"minV,omitempty"`
	Features []string `json:"features"`
}

// Limits are the engine's forwarding limits, announced in welcome.
type Limits struct {
	OutboxMsgs  int `json:"outboxMsgs"`
	OutboxBytes int `json:"outboxBytes"`
	HookMs      int `json:"hookMs"`
	CueMaxAgeMs int `json:"cueMaxAgeMs"`
}

// DefaultLimits are the hub's defaults (05, "What is forwarded").
var DefaultLimits = Limits{OutboxMsgs: 1000, OutboxBytes: 4 << 20, HookMs: 2, CueMaxAgeMs: 2000}

// Welcome is the engine's answer in welcome.ext.head.
type Welcome struct {
	V        int      `json:"v"`
	ServerV  int      `json:"serverV"`
	ID       string   `json:"id"` // the head's id on the engine's hub
	Features []string `json:"features"`
	Limits   Limits   `json:"limits"`
}

// Hello is the hello.ext member a head sends (wire.ClientOptions.Ext).
func Hello(features ...string) map[string]any {
	if len(features) == 0 {
		features = AllFeatures
	}
	return map[string]any{Name: Offer{V: Version, Features: features}}
}

// Negotiate reads a head's offer (the raw hello.ext.head) against the features the engine serves:
// ok is false when the offer is absent, malformed or wants a version this side does not speak.
func Negotiate(raw json.RawMessage, served []string) (agreed []string, ok bool) {
	if len(raw) == 0 {
		return nil, false
	}
	var o Offer
	if json.Unmarshal(raw, &o) != nil || o.V < 1 || o.MinV > Version || len(o.Features) > 64 {
		return nil, false
	}
	agreed = []string{}
	for _, f := range served {
		if slices.Contains(o.Features, f) {
			agreed = append(agreed, f)
		}
	}
	return agreed, true
}

// ParseWelcome reads the engine's answer from welcome.ext (wire.Client.WelcomeExt).
func ParseWelcome(ext map[string]json.RawMessage) (Welcome, bool) {
	raw, ok := ext[Name]
	if !ok {
		return Welcome{}, false
	}
	var w Welcome
	if json.Unmarshal(raw, &w) != nil || w.V < 1 {
		return Welcome{}, false
	}
	return w, true
}

// ---- frames to the head ----

// ModelSnapshotMsg replaces the head's copy of the widget trees (ui.Snapshot).
type ModelSnapshotMsg struct {
	V     int               `json:"v"`
	T     string            `json:"t"`
	Trees []ui.TreeSnapshot `json:"trees"`
}

// ModelPatchMsg is one tree's ordered patches (ui.Update); seq is the tree's revision and must
// follow the head's copy, else the head asks model.get.
type ModelPatchMsg struct {
	V int    `json:"v"`
	T string `json:"t"`
	ui.Update
}

// LayoutMsg is one world's window-manager arrangement for this head (gui.Layout).
type LayoutMsg struct {
	V      int        `json:"v"`
	T      string     `json:"t"`
	Layout gui.Layout `json:"layout"`
}

// EventMsg is a named value the engine shows (gui.Event). Keep marks state (the newest per
// session and key wins); without it, it is a one-shot notice.
type EventMsg struct {
	V       int             `json:"v"`
	T       string          `json:"t"`
	Session string          `json:"session,omitempty"`
	Key     string          `json:"key,omitempty"`
	Keep    bool            `json:"keep,omitempty"`
	Name    string          `json:"name"`
	Data    json.RawMessage `json:"data,omitempty"`
}

// LinesMsg is output an engine posted to its hub (feature lines).
type LinesMsg struct {
	V     int       `json:"v"`
	T     string    `json:"t"`
	Lines gui.Lines `json:"lines"`
}

// ResyncMsg tells a head that overflowed that nothing more comes until it answers head.resynced
// and re-attaches its sessions from the last seq it holds.
type ResyncMsg struct {
	V      int    `json:"v"`
	T      string `json:"t"`
	Reason string `json:"reason"` // "overflow"
}

// ---- frames to the engine ----

// DisplayMsg is the head's display record (05, head.display).
type DisplayMsg struct {
	V            int    `json:"v"`
	T            string `json:"t"`
	Front        string `json:"front"`           // "gui" or "tui"
	Color        int    `json:"color,omitempty"` // 16, 256 or 24
	Cols         int    `json:"cols"`
	Rows         int    `json:"rows"`
	Unicode      bool   `json:"unicode,omitempty"`
	ScreenReader bool   `json:"screenreader,omitempty"`
	Sound        bool   `json:"sound,omitempty"` // it plays sound: media.cue reaches it
	Mouse        string `json:"mouse,omitempty"`
	Images       string `json:"images,omitempty"`
	Links        string `json:"links,omitempty"`
	Workspace    string `json:"workspace,omitempty"`
}

// ViewMsg names the session the head looks at ("" for none).
type ViewMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
}

// KeyMsg is a key the head did not handle itself, in TF's /bind notation.
type KeyMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	Key     string `json:"key"`
}

// ActMsg is a click (or Enter, Space) on a widget (gui.Activation).
type ActMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	gui.Activation
}

// CmdMsg is a window request that is not typed input (gui.Command).
type CmdMsg struct {
	V       int            `json:"v"`
	T       string         `json:"t"`
	Session string         `json:"session"`
	Name    string         `json:"name"`
	Args    map[string]any `json:"args,omitempty"`
}

// TelnetEchoMsg asks the game to stop (local true: DONT ECHO) or resume (DO ECHO) echoing.
type TelnetEchoMsg struct {
	V       int    `json:"v"`
	T       string `json:"t"`
	Session string `json:"session"`
	Local   bool   `json:"local"`
}

// ---- display records ----

// MaxCells bounds a head's reported size (05, "Whose size the game is told").
const MaxCells = 1000

func clampCells(n int) int { return max(10, min(n, MaxCells)) }

// DisplayOf is the record a head sends for caps.
func DisplayOf(c display.Caps) DisplayMsg {
	d := DisplayMsg{V: proto.Version, T: TDisplay, Front: string(c.Frontend), Cols: c.Cols, Rows: c.Rows,
		Unicode: c.UTF8, ScreenReader: c.Reader, Sound: c.Sound, Mouse: c.Mouse, Images: c.Images, Links: c.Links, Workspace: c.Workspace}
	switch c.Depth {
	case display.Depth24:
		d.Color = 24
	case display.Depth256:
		d.Color = 256
	case display.Depth16:
		d.Color = 16
	}
	return d
}

// Caps is what the engine believes a head can show from its record. Sizes are clamped; a front
// end other than gui is treated as a terminal.
func (d DisplayMsg) Caps() display.Caps {
	cols, rows := clampCells(d.Cols), clampCells(d.Rows)
	if d.Front == string(display.GUI) {
		c := display.GUICaps(cols, rows, d.ScreenReader)
		c.Sound = d.Sound
		return c
	}
	c := display.Caps{Frontend: display.TUI, Cols: cols, Rows: rows, UTF8: d.Unicode, Reader: d.ScreenReader, Sound: d.Sound,
		Depth: display.Depth16, Mouse: "off", Images: "none", Links: "none", Workspace: "none"}
	switch d.Color {
	case 24:
		c.Depth = display.Depth24
	case 256:
		c.Depth = display.Depth256
	}
	if d.Mouse == "sgr" || d.Mouse == "sgr-pixel" {
		c.Mouse = d.Mouse
	}
	if d.Links == "osc8" {
		c.Links = d.Links
	}
	return c
}
