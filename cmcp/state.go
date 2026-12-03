// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"encoding/json"
	"sort"

	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
)

// View is the protocol state a script reads through wpmu.cmcp.state() (api 1). It is a copy:
// scripts never hold the core's own objects, so nothing they do changes protocol state.
type View struct {
	Edition    string `json:"edition"` // "0.2" (0.3 later); "" before negotiation
	State      string `json:"state"`   // declared | ready | closed | ... (the session state)
	TextClient bool   `json:"text_client"`
	Generation int    `json:"generation"` // a new generation after a scope reset: presentation state restarts

	Server *ServerView `json:"server,omitempty"`
	Kind   string      `json:"kind"` // the render class announced: cell | gpu | headless

	Alert    string `json:"alert"`
	Title    string `json:"title"`
	Readonly bool   `json:"readonly"`

	Scopes   map[string]ScopeView `json:"scopes"`
	Contexts []ContextView        `json:"contexts"` // the stack, bottom first
	Active   string               `json:"active"`   // the active context's key ("" none)
	Layout   string               `json:"layout"`   // the active context's effective layout
	Screen   ScreenView           `json:"screen"`
	Screens  []ScreenOption       `json:"screens"` // the screen menu of the active context
	Local    string               `json:"local_screen"`
	Commands []string             `json:"commands"` // verbs offered now

	Types   map[string]json.RawMessage `json:"types"`   // the definition's context types
	Layouts []msg.PackRef              `json:"layouts"` // the definition's layout packs
	Packs   []string                   `json:"packs"`   // verified layout packs held, by id
	Subs    []string                   `json:"subs"`    // packages subscribed now

	Ambience bool       `json:"ambience"`
	Level    int        `json:"level"` // the effective level of the active context (1 text, 2 widgets, 3 full)
	Notice   *NoticeRef `json:"notice,omitempty"`
}

// ServerView is the game's Cobra.Server.
type ServerView struct {
	Server string `json:"server"`
	Game   string `json:"game"`
	Build  string `json:"build,omitempty"`
}

// ScopeView is a scope and its current owner.
type ScopeView struct {
	Title string          `json:"title,omitempty"`
	Owner *msg.ScopeOwner `json:"owner"`
}

// ContextView is one context of the stack.
type ContextView struct {
	msg.ContextEntryV2
	Priority        int    `json:"priority"`
	Active          bool   `json:"active"`
	EffectiveLayout string `json:"effective_layout"`
	AmbientOn       bool   `json:"ambient_on"`
	Surface         string `json:"surface"`
}

// ScreenView is the screen the active context shows.
type ScreenView struct {
	ID       string `json:"id"`
	Resolved string `json:"resolved"`
	PackID   string `json:"pack_id,omitempty"`
	Fallback bool   `json:"fallback"`
}

// ScreenOption is one entry of the screen menu.
type ScreenOption struct {
	ID        string `json:"id"`
	Title     string `json:"title"`
	Available bool   `json:"available"`
	Active    bool   `json:"active"`
}

// NoticeRef is the notice shown now.
type NoticeRef struct {
	ID    string `json:"id"`
	Kind  string `json:"kind"`
	Text  string `json:"text"`
	State string `json:"state,omitempty"`
	Done  int64  `json:"done,omitempty"`
	Total int64  `json:"total,omitempty"`
}

// View returns the state scripts read.
func (s *Session) View() View {
	u := s.UI()
	v := View{State: string(u.State), TextClient: u.TextClient, Generation: u.Generation, Alert: u.Alert, Title: u.Title,
		Readonly: u.Readonly, Scopes: map[string]ScopeView{}, Contexts: []ContextView{}, Commands: append([]string{}, u.Commands...),
		Types: map[string]json.RawMessage{}, Layouts: []msg.PackRef{}, Packs: []string{}, Subs: []string{}, Screens: []ScreenOption{},
		Ambience: u.Ambience, Level: u.EffectiveLevel, Local: u.LocalScreen, Kind: "headless"}
	if u.V2 {
		v.Edition = "0.2"
	}
	if r := s.o.Config.Render; r != nil && r.Kind != "" {
		v.Kind = r.Kind
	}
	if u.Server != nil {
		v.Server = &ServerView{Server: u.Server.Server, Game: u.Server.Game, Build: u.Server.Build}
	}
	for n, sc := range u.Scopes {
		v.Scopes[n] = ScopeView{Title: sc.Title, Owner: sc.Owner}
	}
	for _, e := range u.Stack2 {
		v.Contexts = append(v.Contexts, ContextView{ContextEntryV2: e.ContextEntryV2, Priority: e.Priority, Active: e.Active,
			EffectiveLayout: e.EffectiveLayout, AmbientOn: e.Ambient, Surface: e.Surface})
		if e.Active {
			v.Active, v.Layout = e.Key, e.EffectiveLayout
		}
	}
	v.Screen = ScreenView{ID: u.Screen.ID, Resolved: u.Screen.Resolved, PackID: u.Screen.PackID, Fallback: u.Screen.Fallback}
	for _, o := range u.Screens {
		v.Screens = append(v.Screens, ScreenOption{ID: o.ID, Title: o.Title, Available: o.Available, Active: o.Active})
	}
	if d := u.Definition; d != nil {
		for n, t := range d.ContextTypes {
			b, _ := json.Marshal(t)
			v.Types[n] = b
		}
		for _, l := range d.Layouts {
			v.Layouts = append(v.Layouts, msg.PackRef{ID: l.ID, Kind: "layout", Version: l.Version, SHA256: l.SHA256})
		}
	}
	for id := range s.packs {
		v.Packs = append(v.Packs, id)
	}
	sort.Strings(v.Packs)
	for _, sub := range u.Subs {
		v.Subs = append(v.Subs, sub.Pkg)
	}
	sort.Strings(v.Subs)
	if n := u.Notice; n != nil {
		r := &NoticeRef{ID: n.ID, Kind: n.Kind, Text: n.Text, State: n.State}
		if n.Progress != nil {
			r.Done, r.Total = n.Progress.Done, n.Progress.Total
		}
		v.Notice = r
	}
	return v
}

// Catalogue is the command catalogue in the server's order (wpmu.cmcp.commands()).
func (s *Session) Catalogue() []msg.CommandSpec {
	u := s.UI()
	out := make([]msg.CommandSpec, 0, len(u.Catalogue))
	if u.Welcome != nil {
		seen := map[string]bool{}
		for _, c := range u.Welcome.Commands {
			if spec, ok := u.Catalogue[c.Name]; ok && !seen[c.Name] {
				seen[c.Name] = true
				out = append(out, spec)
			}
		}
		if len(out) == len(u.Catalogue) {
			return out
		}
	}
	names := make([]string, 0, len(u.Catalogue))
	for n := range u.Catalogue {
		names = append(names, n)
	}
	sort.Strings(names)
	out = out[:0]
	for _, n := range names {
		out = append(out, u.Catalogue[n])
	}
	return out
}

// Doc is a data package's current document (nil when none): what wpmu.cmcp.data(pkg) returns.
func (s *Session) Doc(pkg string) any { return s.UI().Docs[pkg] }

// Definition is the definition in force as JSON (nil when none).
func (s *Session) Definition() json.RawMessage {
	d := s.UI().Definition
	if d == nil {
		return nil
	}
	b, _ := json.Marshal(d)
	return b
}

var _ = sdk.StateReady
