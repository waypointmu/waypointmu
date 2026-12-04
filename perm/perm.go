// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/core"
)

type Kind int

const (
	User      Kind = iota // the person's own scripts and typed commands
	WorldPkg              // a package for one world (Mudlet or CMCP JS)
	Extension             // a client extension
	Game                  // the game itself (GMCP requests)
)

type Principal struct {
	Kind  Kind
	ID    string // package or extension id
	World string // for WorldPkg, Game, and the world an extension was opened on
	Hash  string // signer key ("ed25519:...") or, when unsigned, the package hash ("sha256:...")
	// Pushed marks a package the game delivered (a Client.GUI offer, origin "game") rather than one
	// the player installed: some capabilities are never granted to it (SpeechListen).
	Pushed bool
}

// Capability strings, as shown in prompts and manifests (03, "Capability strings").
type Capability string

const (
	FetchGamePacks Capability = "fetch:game-packs"
	WorldsAll      Capability = "worlds:all"
	UIClient       Capability = "ui:client"
	UIWorld        Capability = "ui:world"
	UIWorkspace    Capability = "ui:workspace"
	SessionCapture Capability = "session:capture"
	SessionSend    Capability = "session:send"
	GMCPSupports   Capability = "gmcp:supports"
	Store          Capability = "store"
	Process        Capability = "process"
	Notify         Capability = "notify"
	Media          Capability = "media"
	// SpeechListen opens the microphone for speech to text (docs/design/18, B2). The player's own
	// scripts have it; a world package asks; a game-delivered package is always denied.
	SpeechListen Capability = "speech:listen"
	// UICommands lets a script add named commands to the client's toolbar, menu and command
	// palette (addon commands). Who may is a setting per scope (CommandScope).
	UICommands Capability = "ui:commands"
	// UIFocus lets a script or extension take the keyboard focus for one of its panels (19 §3.1,
	// §5.3). An extension needs it in its manifest; who then may is a setting per scope, as for
	// UICommands (focus_user, focus_installed). Game packages never have it.
	UIFocus Capability = "ui:focus"
)

func FSRead(path string) Capability  { return Capability("fs:read:" + path) }
func FSWrite(path string) Capability { return Capability("fs:write:" + path) }
func Net(host string) Capability     { return Capability("net:" + strings.ToLower(host)) }
func GMCP(pkg string) Capability     { return Capability("gmcp:" + pkg) }

// sessionScoped capabilities are granted per world even for extensions.
func sessionScoped(c Capability) bool {
	s := string(c)
	return strings.HasPrefix(s, "session:") || strings.HasPrefix(s, "gmcp:")
}

// Covers reports whether a granted capability covers a wanted one: equal, or a gmcp package
// covering its sub-packages, or a file path covering what is under it (write covers read).
func Covers(granted, want Capability) bool {
	g, w := string(granted), string(want)
	if g == w {
		return true
	}
	switch {
	case strings.HasPrefix(g, "gmcp:") && strings.HasPrefix(w, "gmcp:") && g != string(GMCPSupports) && w != string(GMCPSupports):
		return strings.HasPrefix(w, g+".")
	case strings.HasPrefix(g, "fs:write:") && strings.HasPrefix(w, "fs:read:"):
		return under(strings.TrimPrefix(g, "fs:write:"), strings.TrimPrefix(w, "fs:read:"))
	case strings.HasPrefix(g, "fs:read:") && strings.HasPrefix(w, "fs:read:"):
		return under(strings.TrimPrefix(g, "fs:read:"), strings.TrimPrefix(w, "fs:read:"))
	case strings.HasPrefix(g, "fs:write:") && strings.HasPrefix(w, "fs:write:"):
		return under(strings.TrimPrefix(g, "fs:write:"), strings.TrimPrefix(w, "fs:write:"))
	}
	return false
}

func under(dir, p string) bool {
	dir = strings.TrimSuffix(dir, "/")
	return p == dir || strings.HasPrefix(p, dir+"/")
}

type Decision int

const (
	Allow Decision = iota
	Deny
	Ask
)

func (d Decision) String() string { return [...]string{"allow", "deny", "ask"}[d] }

// ParseDecision reads "allow", "deny" or "ask".
func ParseDecision(s string) (Decision, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "allow":
		return Allow, nil
	case "deny":
		return Deny, nil
	case "ask":
		return Ask, nil
	}
	return 0, fmt.Errorf("perm: %q: want allow, ask or deny", s)
}

// CommandScope is who adds an addon command (UICommands), for the per-scope setting:
// commands_user, commands_installed, commands_world (allow | ask | deny).
type CommandScope int

const (
	ScopeUser      CommandScope = iota // the user's own scripts (default allow)
	ScopeInstalled                     // packages and extensions the user installed (default ask)
	ScopeWorld                         // packages a world or game delivered, CMCP ones included (default ask)
)

func (s CommandScope) String() string { return [...]string{"user", "installed", "world"}[s] }

// Setting is the scope's setting name (/set, /worldset, Preferences > Scripting).
func (s CommandScope) Setting() string { return "commands_" + s.String() }

// ScopeOf is the command scope of a principal: the user's own scripts, a package the game or
// world delivered (Principal.Pushed, and the game itself), or one the user installed.
func ScopeOf(p Principal) CommandScope {
	switch {
	case p.Kind == User:
		return ScopeUser
	case p.Kind == Game || p.Pushed:
		return ScopeWorld
	}
	return ScopeInstalled
}

// Default is the scope's decision when its setting is not set.
func (s CommandScope) Default() Decision {
	if s == ScopeUser {
		return Allow
	}
	return Ask
}

// CommandDecision is the decision for adding a command: the scope's policy, and for Ask an
// earlier answer (a remembered or once grant, or a deny this session) when there is one. A
// Deny policy wins over grants; Allow needs none.
func (m *Manager) CommandDecision(p Principal, scope CommandScope, policy Decision) Decision {
	return m.scopedDecision(p, UICommands, policy)
}

// RequestCommands decides for p as CommandDecision does, asking through the Asker on Ask (done
// runs on the loop).
func (m *Manager) RequestCommands(p Principal, scope CommandScope, policy Decision, why string, done func(granted bool)) {
	m.requestScoped(p, UICommands, m.CommandDecision(p, scope, policy), why, done)
}

// FocusSetting is the scope's ui:focus setting name: focus_user or focus_installed. The world
// scope has none: a package the game delivered never takes the focus.
func (s CommandScope) FocusSetting() string { return "focus_" + s.String() }

// FocusDefault is the scope's ui:focus decision when its setting is not set: the user's own
// scripts allow, installed extensions ask, the world scope never.
func (s CommandScope) FocusDefault() Decision {
	switch s {
	case ScopeUser:
		return Allow
	case ScopeInstalled:
		return Ask
	}
	return Deny
}

// FocusDecision is the decision for taking the keyboard focus (UIFocus, 19 §3.1). The game, a
// package it delivered and anything else in the world scope never may; an extension or package
// only when its manifest declares ui:focus (declared); then the scope's policy decides as for
// addon commands, Ask taking an earlier answer when there is one.
func (m *Manager) FocusDecision(p Principal, policy Decision, declared bool) Decision {
	switch {
	case ScopeOf(p) == ScopeWorld:
		return Deny
	case p.Kind != User && (!declared || m.ScriptsOff(p.World)):
		return Deny
	}
	return m.scopedDecision(p, UIFocus, policy)
}

// RequestFocus decides as FocusDecision does, asking through the Asker on Ask (done runs on the
// loop).
func (m *Manager) RequestFocus(p Principal, policy Decision, declared bool, why string, done func(granted bool)) {
	m.requestScoped(p, UIFocus, m.FocusDecision(p, policy, declared), why, done)
}

// scopedDecision is a per-scope policy's decision for c: Allow and Deny stand; Ask takes an
// earlier answer for p (a remembered or once grant, or a deny this session) when there is one.
// The user's own scripts are not remembered per package, so they are asked every session.
func (m *Manager) scopedDecision(p Principal, c Capability, policy Decision) Decision {
	switch policy {
	case Allow, Deny:
		return policy
	}
	if p.Kind == User {
		return Ask
	}
	k := m.keyFor(p, c)
	if slices.Contains(m.denied[k], c) {
		return Deny
	}
	for _, g := range m.grants[k] {
		if Covers(g.Cap, c) {
			return Allow
		}
	}
	return Ask
}

// requestScoped carries out decision d for c, asking through the Asker on Ask and remembering
// the answer as Request does (the user's own scripts are answered for this call only).
func (m *Manager) requestScoped(p Principal, c Capability, d Decision, why string, done func(granted bool)) {
	switch d {
	case Allow:
		done(true)
		return
	case Deny:
		done(false)
		return
	}
	if m.o.Asker == nil {
		done(false)
		return
	}
	m.o.Asker.Ask(Question{Principal: p, Cap: c, Why: why}, func(a Answer) {
		if p.Kind == User {
			done(a != DenyAnswer)
			return
		}
		switch a {
		case AllowOnce:
			_ = m.Grant(p, c, false)
			done(true)
		case AllowAlways:
			_ = m.Grant(p, c, true)
			done(true)
		default:
			k := m.keyFor(p, c)
			m.denied[k] = append(m.denied[k], c)
			done(false)
		}
	})
}

type PushPolicy int

const (
	PushNever PushPolicy = iota
	PushAsk
	PushAutomatic
)

func (p PushPolicy) String() string { return [...]string{"never", "ask", "automatic"}[p] }

// ParsePushPolicy reads "never", "ask" or "automatic".
func ParsePushPolicy(s string) (PushPolicy, error) {
	switch strings.ToLower(strings.TrimSpace(s)) {
	case "never":
		return PushNever, nil
	case "ask":
		return PushAsk, nil
	case "automatic", "auto":
		return PushAutomatic, nil
	}
	return 0, fmt.Errorf("perm: push policy %q: want never, ask or automatic", s)
}

type Grant struct {
	World    string // "" for an extension's capabilities that are not per world
	Subject  string // package or extension id
	Key      string // signer key or hash
	Cap      Capability
	Since    time.Time
	Remember bool
}

// Answer is the person's reply to a prompt.
type Answer int

const (
	AllowOnce   Answer = iota // this session only
	AllowAlways               // remembered (in this world for per-world capabilities)
	DenyAnswer                // remembered for this session only, so a package cannot nag
)

// Question is what an Asker shows: world, package, signer or "unsigned", and the capability.
type Question struct {
	Principal Principal
	Cap       Capability
	Why       string
}

// Asker shows a prompt; answer must be called on the loop (once).
type Asker interface {
	Ask(q Question, answer func(Answer))
}

type Options struct {
	Clock core.Clock // core.RealClock{} by default
	Asker Asker      // nil: every Ask is answered Deny
}

type key struct{ world, subject, key string }

// Manager is loop-owned.
type Manager struct {
	o          Options
	grants     map[key][]Grant      // remembered and once grants
	denied     map[key][]Capability // denied this session
	manifests  map[key][]Capability // approved extension manifests (world "")
	pushWorld  map[string]PushPolicy
	pushGlobal PushPolicy
	offWorld   map[string]bool
	offAll     bool
}

func NewManager(o Options) *Manager {
	if o.Clock == nil {
		o.Clock = core.RealClock{}
	}
	return &Manager{
		o: o, grants: map[key][]Grant{}, denied: map[key][]Capability{}, manifests: map[key][]Capability{},
		pushWorld: map[string]PushPolicy{}, offWorld: map[string]bool{},
	}
}

func (m *Manager) keyFor(p Principal, c Capability) key {
	w := p.World
	if p.Kind == Extension && !sessionScoped(c) {
		w = ""
	}
	return key{w, p.ID, p.Hash}
}

// implicit lists what a world package gets without asking.
func implicit(c Capability) bool {
	switch c {
	case UIWorld, Store, Media, FetchGamePacks, SessionSend:
		return true
	}
	return strings.HasPrefix(string(c), "gmcp:") && c != GMCPSupports
}

// Check decides without asking.
func (m *Manager) Check(p Principal, c Capability) Decision {
	if p.Kind == User {
		return Allow
	}
	if m.ScriptsOff(p.World) {
		return Deny
	}
	switch p.Kind {
	case Game:
		if strings.HasPrefix(string(c), "gmcp:") && c != GMCPSupports {
			return Allow
		}
		return Deny
	case WorldPkg:
		if c == Process {
			return Deny // never granted to a world package (06)
		}
		if c == SpeechListen && p.Pushed {
			return Deny // a game-delivered package never listens (18, B2)
		}
		if implicit(c) {
			return Allow
		}
	case Extension:
		for _, mc := range m.manifests[key{"", p.ID, p.Hash}] {
			if Covers(mc, c) {
				return Allow
			}
		}
	}
	k := m.keyFor(p, c)
	if slices.Contains(m.denied[k], c) {
		return Deny
	}
	for _, g := range m.grants[k] {
		if Covers(g.Cap, c) {
			return Allow
		}
	}
	return Ask
}

// Request decides, asking through the Asker when the policy says Ask. done runs on the loop.
func (m *Manager) Request(p Principal, c Capability, why string, done func(granted bool)) {
	switch m.Check(p, c) {
	case Allow:
		done(true)
		return
	case Deny:
		done(false)
		return
	}
	if m.o.Asker == nil {
		done(false)
		return
	}
	m.o.Asker.Ask(Question{Principal: p, Cap: c, Why: why}, func(a Answer) {
		switch a {
		case AllowOnce:
			m.Grant(p, c, false)
			done(true)
		case AllowAlways:
			m.Grant(p, c, true)
			done(true)
		default:
			k := m.keyFor(p, c)
			m.denied[k] = append(m.denied[k], c)
			done(false)
		}
	})
}

// Grant records a grant; remember=false lasts for this session only.
func (m *Manager) Grant(p Principal, c Capability, remember bool) error {
	if p.Kind == User || p.Kind == Game {
		return fmt.Errorf("perm: %v needs no grants", p.Kind)
	}
	if c == Process && p.Kind == WorldPkg {
		return fmt.Errorf("perm: process is never granted to a world package")
	}
	if c == SpeechListen && p.Kind == WorldPkg && p.Pushed {
		return fmt.Errorf("perm: speech:listen is never granted to a package the game delivered")
	}
	k := m.keyFor(p, c)
	m.denied[k] = removeCap(m.denied[k], c)
	for i, g := range m.grants[k] {
		if g.Cap == c {
			m.grants[k][i].Remember = m.grants[k][i].Remember || remember
			return nil
		}
	}
	m.grants[k] = append(m.grants[k], Grant{World: k.world, Subject: p.ID, Key: p.Hash, Cap: c, Since: m.o.Clock.Now(), Remember: remember})
	return nil
}

// Revoke removes a grant; the next call needing it asks again.
func (m *Manager) Revoke(p Principal, c Capability) error {
	k := m.keyFor(p, c)
	gs := m.grants[k]
	for i, g := range gs {
		if g.Cap == c {
			m.grants[k] = append(gs[:i:i], gs[i+1:]...)
			return nil
		}
	}
	return fmt.Errorf("perm: no grant %s for %s", c, p.ID)
}

// Grants lists p's grants in its world and its world-independent ones, sorted by capability.
func (m *Manager) Grants(p Principal) []Grant {
	var out []Grant
	out = append(out, m.grants[key{p.World, p.ID, p.Hash}]...)
	if p.World != "" {
		out = append(out, m.grants[key{"", p.ID, p.Hash}]...)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Cap < out[j].Cap })
	return out
}

// SetManifest records an extension's approved manifest permissions.
func (m *Manager) SetManifest(p Principal, caps []Capability) {
	m.manifests[key{"", p.ID, p.Hash}] = append([]Capability(nil), caps...)
}

// MudletPush is the Client.GUI policy for a world: its override, else the global default
// (PushNever unless changed).
func (m *Manager) MudletPush(world string) PushPolicy {
	if p, ok := m.pushWorld[world]; ok {
		return p
	}
	return m.pushGlobal
}

// SetMudletPush sets a world's override ("" sets the global default).
func (m *Manager) SetMudletPush(world string, p PushPolicy) error {
	if p < PushNever || p > PushAutomatic {
		return fmt.Errorf("perm: bad push policy %d", p)
	}
	if world == "" {
		m.pushGlobal = p
	} else {
		m.pushWorld[world] = p
	}
	return nil
}

// ClearMudletPush removes a world's override.
func (m *Manager) ClearMudletPush(world string) { delete(m.pushWorld, world) }

// SetScriptsOff is the kill switch (/scripts off|on [-w world]); world "" is global.
func (m *Manager) SetScriptsOff(world string, off bool) {
	if world == "" {
		m.offAll = off
		return
	}
	if off {
		m.offWorld[world] = true
	} else {
		delete(m.offWorld, world)
	}
}

// ScriptsOff reports whether packages and extensions are stopped for world.
func (m *Manager) ScriptsOff(world string) bool { return m.offAll || m.offWorld[world] }

// Remembered returns every remembered grant, for saving.
func (m *Manager) Remembered() []Grant {
	var out []Grant
	for _, gs := range m.grants {
		for _, g := range gs {
			if g.Remember {
				out = append(out, g)
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.World != b.World {
			return a.World < b.World
		}
		if a.Subject != b.Subject {
			return a.Subject < b.Subject
		}
		return a.Cap < b.Cap
	})
	return out
}

// Load adds remembered grants (from a file).
func (m *Manager) Load(gs []Grant) {
	for _, g := range gs {
		k := key{g.World, g.Subject, g.Key}
		g.Remember = true
		m.grants[k] = append(m.grants[k], g)
	}
}

func removeCap(cs []Capability, c Capability) []Capability {
	out := cs[:0]
	for _, x := range cs {
		if x != c {
			out = append(out, x)
		}
	}
	return out
}
