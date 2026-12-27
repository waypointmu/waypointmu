// SPDX-License-Identifier: GPL-3.0-or-later

package perm

import (
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

type Kind int

const (
	User      Kind = iota // the person's own scripts and typed commands
	WorldPkg              // a package for one world (Mudlet or JS)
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
	// Official marks a package of the client's own: signed for c/waypointmu/* by the built-in
	// root and in the client's shipped list, or a folder the developer linked (mpkg.Official).
	// Only it may hold the capabilities OfficialOnly names. The package manager sets it, never
	// a package.
	Official bool
}

// Capability strings, as shown in prompts and manifests (03, "Capability strings").
type Capability string

const (
	FetchGamePacks Capability = "fetch:game-packs"
	WorldsAll      Capability = "worlds:all"
	UIClient       Capability = "ui:client"
	// UIChromeArrange lets a client-level package go beyond adding its own launcher, menu and toolbar items:
	// place them between the built-in ones (an order below 100), reorder the built-in blocks and hide built-in
	// commands. Asked like other sensitive permissions. Packages signed for c/waypointmu/* (Principal.Official)
	// need no prompt and may also replace built-in commands.
	UIChromeArrange Capability = "ui:chrome.arrange"
	UIWorld         Capability = "ui:world"
	UIWorkspace     Capability = "ui:workspace"
	// UIScreen lets a package show its own web page inside the client, sandboxed and without
	// network access, and exchange messages with it (docs/adr/0006). Only our signed packages and
	// a developer's linked folder may use it.
	UIScreen       Capability = "ui:screen"
	SessionCapture Capability = "session:capture"
	SessionSend    Capability = "session:send"
	// SessionLines and PlayerInput are the standard's "lines" and "input" (gmcpkg-std part II,
	// section 3). SessionLines only reads; SessionCapture also sends.
	SessionLines Capability = "session:lines"
	PlayerInput  Capability = "input"
	GMCPSupports Capability = "gmcp:supports"
	Store        Capability = "store"
	Process      Capability = "process"
	Notify       Capability = "notify"
	Media        Capability = "media"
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
	// UIArrangement lets a package read and replace the arrangement of panels and widgets
	// of its own world (wpmu.ui.arrangement). A client-level extension may name
	// another world.
	UIArrangement Capability = "ui:arrangement"
	// UIWidgets lets a package list the widgets, switch one on or off in its own world, and read
	// when each is suggested (wpmu.widgets). A client-level extension may name another world and
	// change a widget's suggestion rules. A widget only ever starts because the player allowed
	// the package this.
	UIWidgets Capability = "ui:widgets"
	// UITheme lets a package add colour themes to the player's list and ask the player to use one
	// (wpmu.theme). It never changes what the player sees by itself.
	UITheme Capability = "ui:theme"
	// InputModes lets a world package offer modes on the input line (wpmu.input.modes): literal
	// prefixes the player picks. It reads nothing the player types.
	InputModes Capability = "input:modes"
	// UIBar lets a package put a row of buttons above the input line of its own world
	// (wpmu.ui.bar). A client-level extension names the world and also needs ui:worlds. The
	// buttons run the package's code only when the player clicks them.
	UIBar Capability = "ui:bar"
	// UISlot lets a package put buttons or a small layout in the places the shell lays out
	// itself: above and below the input line, the status bar, the top bar and the corners of the
	// game area (wpmu.ui.slot). Includes everything ui:bar allows.
	UISlot Capability = "ui:slot"
	// UIOverlay lets a package attach items (inline, edge or over) to its own windows and to the
	// windows of packages in its own namespace (wpmu.ui.target, docs/design 38). It never reaches
	// the text area, the shell or another namespace's window.
	UIOverlay Capability = "ui:overlay"
	// UIOverlayCover lets a package draw items OVER the text area (`textport`). One target, so it
	// takes no suffix. Never held by a package a game delivered.
	UIOverlayCover Capability = "ui:overlay.cover"
	// UIOverlayOther lets a package attach items to a window of a package in ANOTHER namespace.
	// It names its target: ui:overlay.other:<window key>[#region]; the blank form means any such
	// window and carries the hardest warning. Never held by a package a game delivered.
	UIOverlayOther Capability = "ui:overlay.other"
)

// SlotCap is the permission for one shell slot: ui:slot:input.above. The blank ui:slot covers all.
func SlotCap(slot string) Capability { return Capability("ui:slot:" + slot) }

// BarCap is the permission for the row above the input line: ui:bar:input.above.
func BarCap(slot string) Capability { return Capability("ui:bar:" + slot) }

// OverlayOtherCap is the permission for one window of another namespace, with an optional region:
// ui:overlay.other:c/waypointmu/waypoint-chat#messages.
func OverlayOtherCap(window, region string) Capability {
	if region != "" {
		window += "#" + region
	}
	return Capability("ui:overlay.other:" + window)
}

func FSRead(path string) Capability  { return Capability("fs:read:" + path) }
func FSWrite(path string) Capability { return Capability("fs:write:" + path) }
func Net(host string) Capability     { return Capability("net:" + strings.ToLower(host)) }
func GMCP(pkg string) Capability     { return Capability("gmcp:" + pkg) }

// GMCPSendPrefix starts the capability of sending one GMCP message to the game. Anything else a
// package does with gmcp:<name> (receiving, claiming) is implicit for a package in its world; a
// send is an outward action, so a package of the standard has to declare gmcp:<name> for it.
const GMCPSendPrefix = "gmcp:send:"

// GMCPSend is the permission to send the GMCP message name to the game.
func GMCPSend(name string) Capability { return Capability(GMCPSendPrefix + name) }

// GMCPSendName reports the message name when c is a GMCPSend capability.
func GMCPSendName(c Capability) (string, bool) {
	return strings.CutPrefix(string(c), GMCPSendPrefix)
}

// Exec is running the one program at an absolute path (wpmu.exec). It is only ever asked, once
// per path, through Confirm: it is no capability a manifest declares (that is Process).
func Exec(path string) Capability { return Capability("exec:" + path) }

// sessionScoped capabilities are granted per world even for extensions (lua:reflect is
// remembered per world too, 25 3.5).
func sessionScoped(c Capability) bool {
	s := string(c)
	return strings.HasPrefix(s, "session:") || strings.HasPrefix(s, "gmcp:") || c == LuaReflect
}

// askEveryTime capabilities are never remembered, not even for the session: moving a world's
// connection to another host (25 3.2).
func askEveryTime(c Capability) bool { return strings.HasPrefix(string(c), "session:connect:") }

// commandCap folds ui:menu into ui:commands: one answer covers a package's commands and menu
// items in a world (25 3.5, 3.6).
func commandCap(c Capability) Capability {
	if c == UIMenu {
		return UICommands
	}
	return c
}

// Covers reports whether a granted capability covers a wanted one: equal, or a gmcp package
// covering its sub-packages, or a file path covering what is under it (write covers read).
func Covers(granted, want Capability) bool {
	if commandCap(granted) == commandCap(want) {
		return true
	}
	g, w := string(granted), string(want)
	switch {
	case g == string(UISlot) && strings.HasPrefix(w, "ui:slot:"),
		g == string(UIBar) && strings.HasPrefix(w, "ui:bar:"),
		g == string(UIOverlayOther) && strings.HasPrefix(w, "ui:overlay.other:"),
		g == string(StateRead) && strings.HasPrefix(w, "state:read:"):
		return true // the blank form means any target of its kind
	case strings.HasPrefix(g, "state:read:") && strings.HasPrefix(w, "state:read:"):
		// a path covers the paths below it
		return w == g || strings.HasPrefix(w, g+"/")
	case strings.HasPrefix(g, "ui:overlay.other:") && strings.HasPrefix(w, "ui:overlay.other:"):
		// a window covers its regions
		return strings.HasPrefix(w, g+"#")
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
	ScopeWorld                         // packages a world or game delivered (default ask)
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
// Deny policy wins over grants; Allow needs none. It is ScopeDecision for UICommands.
func (m *Manager) CommandDecision(p Principal, scope CommandScope, policy Decision) Decision {
	return m.ScopeDecision(p, UICommands, policy)
}

// RequestCommands decides for p as CommandDecision does, asking through the Asker on Ask (done
// runs on the loop).
func (m *Manager) RequestCommands(p Principal, scope CommandScope, policy Decision, why string, done func(granted bool)) {
	m.RequestScope(p, UICommands, policy, why, done)
}

// ScopeDecision is the per-scope decision (the commands_user|installed|world policy of
// ScopeOf(p), passed in as policy) for a capability that policy governs: UICommands (addon
// commands) or UIMenu (world menus, 25 3.6). Both share one remembered answer per package and
// world. The policy's Allow and Deny stand; Ask takes an earlier answer when there is one.
func (m *Manager) ScopeDecision(p Principal, c Capability, policy Decision) Decision {
	return m.scopedDecision(p, commandCap(c), policy)
}

// RequestScope decides as ScopeDecision does, asking through the Asker on Ask (done runs on the
// loop). The question carries c; the answer is remembered for UICommands and UIMenu together.
func (m *Manager) RequestScope(p Principal, c Capability, policy Decision, why string, done func(granted bool)) {
	m.requestScoped(p, c, m.ScopeDecision(p, c, policy), why, done)
}

// MenuDecision is ScopeDecision for UIMenu.
func (m *Manager) MenuDecision(p Principal, policy Decision) Decision {
	return m.ScopeDecision(p, UIMenu, policy)
}

// RequestMenu is RequestScope for UIMenu.
func (m *Manager) RequestMenu(p Principal, policy Decision, why string, done func(granted bool)) {
	m.RequestScope(p, UIMenu, policy, why, done)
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
	if m.deniedNow(p, c) {
		return Deny
	}
	if m.granted(p, c) {
		return Allow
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
		m.answer(p, commandCap(c), a, done)
	})
}

// answer records a prompt's answer for c and reports it.
func (m *Manager) answer(p Principal, c Capability, a Answer, done func(bool)) {
	switch a {
	case AllowOnce, AllowAlways, AllowEveryWorld:
		if !askEveryTime(c) {
			if a == AllowEveryWorld {
				_ = m.GrantEveryWorld(p, c)
			} else {
				_ = m.Grant(p, c, a == AllowAlways)
			}
		}
		done(true)
	default:
		k := m.keyFor(p, c)
		m.denied[k] = append(m.denied[k], c)
		done(false)
	}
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
	// AllowEveryWorld is remembered for every world where the package is active (25 3.5, D4):
	// stored with world "*". Offered for user packages active in several worlds; a
	// game-delivered package gets AllowAlways in its world instead.
	AllowEveryWorld
)

// EveryWorld is the world key of a grant for every world where the package is active (D4).
const EveryWorld = "*"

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
	// Logf receives one line per refused Client-reach request of a package and per grant
	// dropped at Load (each line once). Nil: not logged.
	Logf func(format string, args ...any)
	// Records, when set, holds the declarations and remembered answers of the packages it
	// knows (packages of the gmcpkg standard); others are decided here as before.
	Records Records
	// Changed is called after the remembered grants kept here changed, so a client can save
	// them. Nil: not called.
	Changed func()
}

// Records keeps some packages' permissions outside this Manager. The hard refusals (process
// and cross-world reach for a world package, speech:listen for a pushed one, the kill switch)
// still apply to them.
type Records interface {
	// Decide says what p may do with c. handled is false for a package it does not keep.
	Decide(p Principal, c Capability) (d Decision, handled bool)
	// Remember keeps the player's yes for c in world (EveryWorld: every world where it is
	// active). It reports whether it keeps p's answers.
	Remember(p Principal, c Capability, world string) (handled bool, err error)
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
	speakWorld map[string]Decision // speech_packages per world
	speakAll   Decision            // speech_packages global (Allow by default, D7)
	logged     map[string]bool     // log lines already written
}

func NewManager(o Options) *Manager {
	if o.Clock == nil {
		o.Clock = core.RealClock{}
	}
	return &Manager{
		o: o, grants: map[key][]Grant{}, denied: map[key][]Capability{}, manifests: map[key][]Capability{},
		pushWorld: map[string]PushPolicy{}, offWorld: map[string]bool{},
		speakWorld: map[string]Decision{}, speakAll: Allow, logged: map[string]bool{},
	}
}

func (m *Manager) keyFor(p Principal, c Capability) key {
	w := p.World
	if p.Kind == Extension && !sessionScoped(c) {
		w = ""
	}
	return key{w, p.ID, p.Hash}
}

// implicit lists what a world package gets without asking in its own world.
func implicit(c Capability) bool {
	switch c {
	case UIWorld, Store, Media, FetchGamePacks, SessionSend, SessionCapture:
		return true
	}
	return strings.HasPrefix(string(c), "gmcp:") && c != GMCPSupports
}

// logOnce writes a log line the first time its text is seen.
func (m *Manager) logOnce(format string, args ...any) {
	if m.o.Logf == nil {
		return
	}
	line := fmt.Sprintf(format, args...)
	if m.logged[line] {
		return
	}
	m.logged[line] = true
	m.o.Logf("%s", line)
}

func (m *Manager) changed() {
	if m.o.Changed != nil {
		m.o.Changed()
	}
}

// elsewhere decides for a package whose permissions Options.Records keeps: what was answered
// for this session first, then the records.
func (m *Manager) elsewhere(p Principal, c Capability) (Decision, bool) {
	if m.o.Records == nil {
		return 0, false
	}
	d, ok := m.o.Records.Decide(p, c)
	if !ok {
		return 0, false
	}
	switch {
	case m.deniedNow(p, c):
		return Deny, true
	case m.granted(p, c):
		return Allow, true
	}
	return d, true
}

// deniedNow reports a deny answered this session for c (for ui:menu, ui:commands).
func (m *Manager) deniedNow(p Principal, c Capability) bool {
	c = commandCap(c)
	return slices.Contains(m.denied[m.keyFor(p, c)], c)
}

// granted reports a grant covering c in p's world, or for every world where p is active.
func (m *Manager) granted(p Principal, c Capability) bool {
	k := m.keyFor(p, c)
	keys := []key{k}
	if k.world != "" && k.world != EveryWorld {
		keys = append(keys, key{EveryWorld, k.subject, k.key})
	}
	for _, kk := range keys {
		for _, g := range m.grants[kk] {
			if Covers(g.Cap, c) {
				return true
			}
		}
	}
	return false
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
		if p.Pushed && neverPushed(c) {
			return Deny // a game-delivered package never covers the text or another namespace's window
		}
		if c == Process {
			return Deny // never granted to a world package (06)
		}
		if CrossWorld(c) {
			// confined to its world: never implicit, askable or grantable; loaded grants are
			// ignored (25 1.6, 3.5)
			m.logOnce("perm: %s in %s asked for %s; a world package cannot reach the whole client", p.ID, p.World, c)
			return Deny
		}
		if c == SpeechListen && p.Pushed {
			return Deny // a game-delivered package never listens (18, B2)
		}
		if d, ok := m.elsewhere(p, c); ok {
			return d
		}
		if implicit(c) {
			return Allow
		}
		if c == SpeechSpeak && !p.Pushed {
			if d := m.SpeechPackages(p.World); d != Ask {
				return d
			}
		}
	case Extension:
		if OfficialOnly(c) && !p.Official {
			m.logOnce("perm: extension %s asked for %s, which only the client's own extensions may have", p.ID, c)
			return Deny
		}
		if d, ok := m.elsewhere(p, c); ok {
			return d
		}
		for _, mc := range m.manifests[key{"", p.ID, p.Hash}] {
			if Covers(mc, c) {
				return Allow
			}
		}
		if c == SpeechSpeak && !p.Pushed {
			if d := m.SpeechPackages(p.World); d != Ask {
				return d
			}
		}
	}
	if m.deniedNow(p, c) {
		return Deny
	}
	if m.granted(p, c) || officialScreenExempt(p, c) {
		return Allow
	}
	if p.Kind == Extension && c.Reach() == ReachClient {
		// a global package declares its Client reach up front; undeclared, it is not asked
		m.logOnce("perm: extension %s asked for %s, which its manifest does not declare", p.ID, c)
		return Deny
	}
	return Ask
}

// Declared reports whether p's package declared c (or something covering it) and so may be asked
// for it: a package of the records answers Ask only for what it declared; any other principal
// has its approved manifest.
func (m *Manager) Declared(p Principal, c Capability) bool {
	if m.o.Records != nil {
		if d, ok := m.o.Records.Decide(p, c); ok {
			return d == Ask
		}
	}
	for _, mc := range m.manifests[key{"", p.ID, p.Hash}] {
		if Covers(mc, c) {
			return true
		}
	}
	return false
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
	m.o.Asker.Ask(Question{Principal: p, Cap: c, Why: why}, func(a Answer) { m.answer(p, c, a, done) })
}

// Confirm puts a question to the player through the Asker whatever the policy says, and hands
// the answer on without recording it: the caller keeps it (wpmu.exec's list of programs). With
// no Asker the answer is Deny. done runs on the loop.
func (m *Manager) Confirm(p Principal, c Capability, why string, done func(Answer)) {
	if m.o.Asker == nil {
		done(DenyAnswer)
		return
	}
	m.o.Asker.Ask(Question{Principal: p, Cap: c, Why: why}, done)
}

// Grant records a grant; remember=false lasts for this session only.
func (m *Manager) Grant(p Principal, c Capability, remember bool) error {
	if err := m.grantable(p, c); err != nil {
		return err
	}
	return m.grant(m.keyFor(p, c), p, c, remember)
}

// GrantEveryWorld records a remembered grant for every world where p is active (world "*",
// 25 3.5, D4). A game-delivered package is active only in its own world: it gets a grant there.
// Capabilities not kept per world (an extension's) are granted as Grant does.
func (m *Manager) GrantEveryWorld(p Principal, c Capability) error {
	if err := m.grantable(p, c); err != nil {
		return err
	}
	k := m.keyFor(p, c)
	if k.world != "" && !p.Pushed {
		m.denied[k] = removeCap(m.denied[k], c)
		k.world = EveryWorld
	}
	return m.grant(k, p, c, true)
}

// grantable refuses what is never granted: anything to the user or the game, process and
// Client reach to a world package, speech:listen to a game-delivered package, and
// session:connect:<host> (asked every time).
func (m *Manager) grantable(p Principal, c Capability) error {
	switch {
	case p.Kind == User || p.Kind == Game:
		return fmt.Errorf("perm: %v needs no grants", p.Kind)
	case c == Process && p.Kind == WorldPkg:
		return fmt.Errorf("perm: process is never granted to a world package")
	case OfficialOnly(c) && !(p.Kind == Extension && p.Official):
		return fmt.Errorf("perm: %s is only for the client's own extensions", c)
	case CrossWorld(c) && p.Kind == WorldPkg:
		return fmt.Errorf("perm: %s is never granted to a world package: %w", c, ErrWorldClientReach)
	case p.Pushed && neverPushed(c):
		return fmt.Errorf("perm: %s is never granted to a package the game delivered", c)
	case c == SpeechListen && p.Kind == WorldPkg && p.Pushed:
		return fmt.Errorf("perm: speech:listen is never granted to a package the game delivered")
	case askEveryTime(c):
		return fmt.Errorf("perm: %s is asked every time, never granted", c)
	}
	return nil
}

func (m *Manager) grant(k key, p Principal, c Capability, remember bool) error {
	m.denied[k] = removeCap(m.denied[k], c)
	if remember && m.o.Records != nil {
		if ok, err := m.o.Records.Remember(p, c, k.world); ok {
			return err
		}
	}
	if remember {
		defer m.changed()
	}
	for i, g := range m.grants[k] {
		if g.Cap == c {
			m.grants[k][i].Remember = m.grants[k][i].Remember || remember
			return nil
		}
	}
	m.grants[k] = append(m.grants[k], Grant{World: k.world, Subject: p.ID, Key: p.Hash, Cap: c, Since: m.o.Clock.Now(), Remember: remember})
	return nil
}

// Revoke removes a grant: p's grant in its world, else its grant for every world where it is
// active. The next call needing it asks again.
func (m *Manager) Revoke(p Principal, c Capability) error {
	k := m.keyFor(p, c)
	keys := []key{k}
	if k.world != "" && k.world != EveryWorld {
		keys = append(keys, key{EveryWorld, k.subject, k.key})
	}
	for _, k := range keys {
		gs := m.grants[k]
		for i, g := range gs {
			if g.Cap == c {
				m.grants[k] = append(gs[:i:i], gs[i+1:]...)
				if g.Remember {
					m.changed()
				}
				return nil
			}
		}
	}
	return fmt.Errorf("perm: no grant %s for %s", c, p.ID)
}

// Grants lists p's grants in its world, those for every world where it is active, and its
// world-independent ones, sorted by capability.
func (m *Manager) Grants(p Principal) []Grant {
	var out []Grant
	out = append(out, m.grants[key{p.World, p.ID, p.Hash}]...)
	if p.World != "" && p.World != EveryWorld {
		out = append(out, m.grants[key{EveryWorld, p.ID, p.Hash}]...)
	}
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

// Load adds remembered grants (from a file). A Client capability granted in a world (or for
// every world) can only be a world package's, which never has Client reach: it is dropped and
// logged once (25 3.5; an extension's Client grants are kept with world ""). So is a remembered
// session:connect:<host>, which is asked every time.
func (m *Manager) Load(gs []Grant) {
	for _, g := range gs {
		if g.World != "" && CrossWorld(g.Cap) {
			m.logOnce("perm: dropped the grant %s for %s in %s: a world package cannot reach the whole client", g.Cap, g.Subject, g.World)
			continue
		}
		if askEveryTime(g.Cap) {
			m.logOnce("perm: dropped the grant %s for %s: it is asked every time", g.Cap, g.Subject)
			continue
		}
		k := key{g.World, g.Subject, g.Key}
		g.Remember = true
		m.grants[k] = append(m.grants[k], g)
	}
}

// SetSpeechPackages sets speech_packages (allow | ask | deny): whether packages the user
// installed may speak (speech:speak) without asking (D7). world "" is the global setting;
// game-delivered packages always ask.
func (m *Manager) SetSpeechPackages(world string, d Decision) {
	if world == "" {
		m.speakAll = d
	} else {
		m.speakWorld[world] = d
	}
}

// ClearSpeechPackages removes a world's speech_packages override.
func (m *Manager) ClearSpeechPackages(world string) { delete(m.speakWorld, world) }

// SpeechPackages is speech_packages for world: its override, else the global setting (allow
// unless changed).
func (m *Manager) SpeechPackages(world string) Decision {
	if d, ok := m.speakWorld[world]; ok {
		return d
	}
	return m.speakAll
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

// RenameWorld moves everything remembered for world (grants, this session's denials, push,
// scripts-off and speech overrides) to newName: the world was renamed. Names match as TF matches
// world names (case-insensitively); grants for every world and world-independent ones stay. The
// caller saves Remembered afterwards.
func (m *Manager) RenameWorld(world, newName string) {
	if world == "" || world == EveryWorld || newName == "" || newName == EveryWorld || world == newName {
		return
	}
	same := func(w string) bool { return w != "" && w != EveryWorld && strings.EqualFold(w, world) }
	for k, gs := range m.grants {
		if same(k.world) {
			delete(m.grants, k)
			nk := key{newName, k.subject, k.key}
			for i := range gs {
				gs[i].World = newName
			}
			m.grants[nk] = append(m.grants[nk], gs...)
		}
	}
	for k, cs := range m.denied {
		if same(k.world) {
			delete(m.denied, k)
			m.denied[key{newName, k.subject, k.key}] = cs
		}
	}
	for k, cs := range m.manifests {
		if same(k.world) {
			delete(m.manifests, k)
			m.manifests[key{newName, k.subject, k.key}] = cs
		}
	}
	for w, v := range m.pushWorld {
		if same(w) {
			delete(m.pushWorld, w)
			m.pushWorld[newName] = v
		}
	}
	for w, v := range m.offWorld {
		if same(w) {
			delete(m.offWorld, w)
			m.offWorld[newName] = v
		}
	}
	for w, v := range m.speakWorld {
		if same(w) {
			delete(m.speakWorld, w)
			m.speakWorld[newName] = v
		}
	}
}
