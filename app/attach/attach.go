// SPDX-License-Identifier: GPL-3.0-or-later

// Package attach makes the WaypointMU Client a head of other engines: a `wpmu --headless` (or any
// wpmu with squatter=on) on this machine or another one. For each paired squatter
// (config.Squatter) it runs a waypointmu front/remote Link whose sink is a front/gui Head, so the
// engine's sessions, text and widget trees show in the window beside the local
// engine's, and what the window does goes back through the link. Covered here: pairing with a
// confirmed fingerprint, the connection list, link states, Suspend/Resume and the "While you were
// away" summary.
//
// Security is the link's: wss:// with the engine's certificate pinned by fingerprint (confirmed by
// the person when pairing), a device key kept in the OS keychain that never leaves the machine, a
// one-time pairing code sent once, and passwords (a session whose game turned echo off) sent with
// SWP's noEcho.
package attach

import (
	"context"
	"crypto/ed25519"
	"crypto/x509"
	"encoding/base64"
	"errors"
	"fmt"
	"net"
	"os"
	"sort"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/waypointmu/waypointmu/debug"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/swp/auth"
	"github.com/waypointmu/waypointmu/swp/proto"
	"github.com/waypointmu/waypointmu/swp/wire"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/wm"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
)

// Config is the part of config.Store the service uses.
type Config interface {
	Squatters() []config.Squatter
	SaveSquatter(config.Squatter) (config.Squatter, error)
	DeleteSquatter(id string) error
	Settings() config.Settings
}

// Options configure a Service.
type Options struct {
	Config  Config  // required
	Secrets Secrets // the device key's home (required)
	// RootCAs replaces the system's roots for relays paired by name (tests).
	RootCAs *x509.CertPool
	// Missing says whether an error from Secrets.Get means there is nothing stored (default
	// errors.Is(err, ErrNoSecret)). Only then is a new device key made.
	Missing func(error) bool
	// Emit sends an event to the window (required). Called on the links' goroutines.
	Emit func(name string, data any)
	// DeviceName is how the engine lists this device (default "WaypointMU Client on <host>").
	DeviceName string
	// Version is this client's version (sent to the engine as part of the display record).
	Version string
	// Path is the engine's SWP path (default remote.EnginePath, wpmu's /tfsp).
	Path string
	// OnDevtools receives a squatter's debug protocol answers and events (feature devtools), on its
	// link's goroutine; it must not block. OnLinkDown is called when a link stops being usable
	// (lost, closed), so commands still waiting on it can be answered.
	OnDevtools func(squatter string, m debug.Message)
	OnLinkDown func(squatter string)
	// OnRelayWorldRenamed is told when a relay renamed one of its worlds (worlds.go), on the link's
	// goroutine: local shortcuts to it follow.
	OnRelayWorldRenamed func(RelayWorldRenamed)
	// OnBook is told when a relay's book was read or changed (on the link's goroutine; it must not
	// block): the app converts old shortcuts to links by it, lazily, at each attach.
	OnBook func(relay string, book RelayBook)
	// OnRecordSession is told (on a goroutine of its own) of a session first seen that is a record
	// of its relay's book: the app may offer to link it to a local world.
	OnRecordSession func(session string)
	// LinksPath is where holder ids and links are kept (LinksFileName beside client.json); "" keeps
	// them in memory only.
	LinksPath string
	// AwayQuiet is how long the replay after a resume must be quiet before the summary is made
	// (default 1.5 s); AwayMax caps the wait (default 8 s).
	AwayQuiet, AwayMax time.Duration
	// Scripts runs attached worlds' packages and scripts on this computer (waypointmu
	// docs/design/25-package-scope-activation.md 5.3): the local engine. Nil: an attached world's
	// stream is shown as the relay sends it.
	Scripts Scripts
	// Echoes says whether this client shows typed lines (%kecho): a relay echoes every line it
	// is sent, and whoever views decides (echo.go). Nil: the local engine's EchoesTyped when
	// Scripts has one; else echoes are shown.
	Echoes func() bool
	// ForgetHistory is told the package world ("host:port @relay") of a tab the player closed, so its
	// packages drop the history they kept of it (the chat window's lines). Nil: the local engine's
	// ForgetWorldHistory when Scripts has one (an engine from before it has none).
	ForgetHistory func(world string)
	// Spool keeps relay sessions' lines on this computer (spool.go); nil keeps none. The service
	// flushes and closes it at Close.
	Spool *Spool
	// Data is the data layer as a history source (history.go): what the spool and the relay no
	// longer hold, read from the platform's sealed copy. Nil or NoDataLayer: none, and nothing
	// changes from before it existed.
	Data HistorySource
}

// Secrets is where a secret is kept: the OS keychain.
type Secrets interface {
	Get(key string) (string, error)
	Set(key, value string) error
}

// ErrNoSecret is what Secrets.Get returns for a key that was never set.
var ErrNoSecret = errors.New("attach: no such secret")

// DeviceKeyName is the secret holding this device's ed25519 seed.
const DeviceKeyName = "device-key"

// Scripts is the local engine as the attach service uses it (internal/engine).
type Scripts interface {
	// AttachedRunner is the script pipeline for one relay's worlds; window names a session's tab.
	AttachedRunner(relay string, window func(rid string) string) *engine.AttachedRunner
	// Post runs f on the engine's loop, in order, without waiting.
	Post(f func())
	// LocalWM reports whether an attached tab's panels are the local engine's (its scripts made
	// windows there). Must not wait for the engine's loop.
	LocalWM(window string) bool
}

// Squatter is config.Squatter with its live state: the frontend's SquatterConfig.
type Squatter struct {
	config.Squatter
	State     string   `json:"state"`
	Problem   string   `json:"problem,omitempty"`
	Message   string   `json:"message,omitempty"`
	Sessions  int      `json:"sessions"`
	Role      string   `json:"role,omitempty"`
	Features  []string `json:"features,omitempty"`
	Suspended bool     `json:"suspended,omitempty"`
}

// State is the payload of the window's "squatter" event.
type State struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Host      string `json:"host"`
	Port      int    `json:"port"`
	State     string `json:"state"`
	Problem   string `json:"problem,omitempty"`
	Message   string `json:"message,omitempty"`
	Sessions  int    `json:"sessions"`
	Suspended bool   `json:"suspended"`
}

// Squatter states as the window shows them.
const (
	SqIdle         = "idle"
	SqConnecting   = "connecting"
	SqConnected    = "connected"
	SqDisconnected = "disconnected"
	SqUnreachable  = "unreachable"
	SqRefused      = "refused" // the engine refused this device or its certificate changed: pair again
)

// PairResult is what a finished pairing made.
type PairResult struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// DefaultPort is wpmu's squatter port.
const DefaultPort = remote.DefaultPort

// Service runs the links to the paired engines.
type Service struct {
	o Options

	saved atomic.Pointer[[]config.World] // SetSavedWorlds

	keyMu sync.Mutex
	dmu   sync.Mutex // writing the closed sessions into the relays' records

	links *linkStore

	mu        sync.Mutex
	conns     map[string]*conn // squatter id ->
	suspended bool
	closed    bool
	pc        pkgConsents // the engines' install questions shown in the window (packages.go)
	ctx       context.Context
	cancel    context.CancelFunc
}

// New returns a service; Start connects the paired squatters.
func New(o Options) *Service {
	if o.DeviceName == "" {
		o.DeviceName = "WaypointMU Client"
		if h, err := os.Hostname(); err == nil && h != "" {
			o.DeviceName += " on " + h
		}
	}
	if o.Missing == nil {
		o.Missing = func(err error) bool { return errors.Is(err, ErrNoSecret) }
	}
	if o.Path == "" {
		o.Path = remote.EnginePath
	}
	if o.AwayQuiet <= 0 {
		o.AwayQuiet = 1500 * time.Millisecond
	}
	if o.AwayMax <= 0 {
		o.AwayMax = 8 * time.Second
	}
	ctx, cancel := context.WithCancel(context.Background())
	return &Service{o: o, links: openLinks(o.LinksPath), conns: map[string]*conn{}, ctx: ctx, cancel: cancel}
}

func (s *Service) emit(name string, data any) {
	if s.o.Emit != nil {
		s.o.Emit(name, data)
	}
}

// Start makes a link for every paired squatter and connects them (in the background: a squatter
// that does not answer shows as unreachable).
func (s *Service) Start() {
	for _, q := range s.o.Config.Squatters() {
		if !q.Paired {
			continue
		}
		c, err := s.add(q)
		if err != nil {
			s.emit("notice", map[string]string{"level": "error", "text": fmt.Sprintf("relay %s: %v", q.Name, err)})
			continue
		}
		go c.connect(s.ctx, 20*time.Second)
	}
}

// Close ends every link; the sessions keep running in their engines.
func (s *Service) Close() {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return
	}
	s.closed = true
	cs := s.connList()
	s.mu.Unlock()
	s.cancel()
	for _, c := range cs {
		c.close()
	}
	s.o.Spool.Close()
}

// connList is every link, in squatter order (s.mu held).
func (s *Service) connList() []*conn {
	out := make([]*conn, 0, len(s.conns))
	for _, c := range s.conns {
		out = append(out, c)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].q.ID < out[j].q.ID })
	return out
}

func (s *Service) conn(id string) *conn {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conns[id]
}

// connOf is the link holding a window session id, with the engine's own id.
func (s *Service) connOf(id string) (*conn, string, error) {
	q, rid, ok := Split(id)
	if !ok {
		return nil, "", fmt.Errorf("attach: %q is not a session of an attached engine", id)
	}
	c := s.conn(q)
	if c == nil {
		return nil, "", fmt.Errorf("attach: no relay %s", q)
	}
	return c, rid, nil
}

// ---- the device key ----

// DeviceKey returns this device's ed25519 key from the OS keychain, made on first use. There is no
// plaintext fallback: a keychain failure is an error.
func (s *Service) DeviceKey() (ed25519.PrivateKey, error) {
	s.keyMu.Lock()
	defer s.keyMu.Unlock()
	v, err := s.o.Secrets.Get(DeviceKeyName)
	switch {
	case err == nil:
		seed, derr := base64.StdEncoding.DecodeString(v)
		if derr != nil || len(seed) != ed25519.SeedSize {
			return nil, errors.New("the stored device key is corrupt; remove the keychain entry " + DeviceKeyName + " and pair again")
		}
		return ed25519.NewKeyFromSeed(seed), nil
	case s.o.Missing(err):
		k, gerr := auth.GenerateKey()
		if gerr != nil {
			return nil, gerr
		}
		if serr := s.o.Secrets.Set(DeviceKeyName, base64.StdEncoding.EncodeToString(k.Seed())); serr != nil {
			return nil, fmt.Errorf("cannot keep the device key in the OS keychain: %w", serr)
		}
		return k, nil
	}
	return nil, fmt.Errorf("device key unavailable: %w", err)
}

// ---- pairing ----

// Pair registers this device with a relay using a pairing code (wire.Pair: the code is proved, not
// sent, and the proof covers the certificate), stores the relay and connects it. host may also be
// what /relay pair prints: an address, a space and the code. replace names a relay already paired
// that this pairing replaces (pairing again: a new code, address or name), which keeps its id, so
// the worlds, shortcuts and settings that name it stay its own; with replace the code may be empty,
// to move a relay that knows this device to a new address or name.
func (s *Service) Pair(host string, port int, name, code, replace string) (PairResult, error) {
	a, err := remote.ParseAddress(host, port)
	if err != nil {
		return PairResult{}, err
	}
	if code = strings.TrimSpace(code); code == "" {
		code = a.Code
	}
	name = strings.TrimSpace(name)
	if code == "" && replace == "" {
		return PairResult{}, errors.New("the pairing code is required: run /relay pair in wpmu, or `wpmu --pair` on the machine running `wpmu --headless`")
	}
	if name == "" {
		name = a.Host
	}
	q := config.Squatter{ID: "sq" + config.NewID(), Name: name, Host: a.Host, Port: a.Port, Path: a.Path, Kind: config.KindWPMU}
	var old *config.Squatter
	if replace != "" {
		for _, x := range s.o.Config.Squatters() {
			if x.ID == replace {
				o := x
				old = &o
			}
		}
		if old == nil {
			return PairResult{}, fmt.Errorf("no paired relay %s to pair again", replace)
		}
		q.ID, q.Fingerprint, q.AccountRelay = old.ID, old.Fingerprint, old.AccountRelay
	}
	if code != "" {
		key, err := s.DeviceKey()
		if err != nil {
			return PairResult{}, err
		}
		p, err := wire.Pair(s.ctx, s.url(q), wire.PairOptions{Key: key, Code: code, DeviceName: s.o.DeviceName, RootCAs: s.o.RootCAs})
		var pe *wire.ProtoError
		switch {
		case errors.As(err, &pe):
			return PairResult{}, fmt.Errorf("pairing failed: %s", pe.Message)
		case errors.Is(err, wire.ErrPairCode):
			return PairResult{}, fmt.Errorf("pairing failed: %w", err)
		case err != nil:
			return PairResult{}, fmt.Errorf("cannot reach %s:%d over TLS (is wpmu running with squatter=on, and is the port right?): %w", q.Host, q.Port, err)
		}
		q.Fingerprint = p.Fingerprint
	}
	return s.keep(q, old)
}

// keep stores the relay q, registered with it already, and connects it. old is the entry under
// q's id that this pairing replaces (nil: a new one).
func (s *Service) keep(q config.Squatter, old *config.Squatter) (PairResult, error) {
	if old != nil {
		s.drop(old.ID) // its link goes; the new pairing takes its place under the same id
	}
	restore := func() {
		s.drop(q.ID)
		if old == nil {
			_ = s.o.Config.DeleteSquatter(q.ID)
			return
		}
		// pairing again failed: the relay stays paired as it was
		if q, err := s.o.Config.SaveSquatter(*old); err == nil {
			if c, err := s.add(q); err == nil {
				go func() { _ = c.connect(s.ctx, 20*time.Second) }()
			}
		}
	}
	saved, err := s.o.Config.SaveSquatter(q)
	if err != nil {
		restore()
		return PairResult{}, err
	}
	q = saved
	c, err := s.add(q)
	if err != nil {
		restore()
		return PairResult{}, err
	}
	if err := c.connect(s.ctx, 20*time.Second); err != nil {
		why := c.why(err)
		restore()
		return PairResult{}, fmt.Errorf("pairing failed: %s", why)
	}
	q.Paired = true
	info := c.link.Info()
	// the same relay as one known already (paired twice, or forgotten and paired again): by its
	// announced holder id, else its fingerprint. It keeps its first sq id, so what names that id stays its own.
	if old == nil {
		if m, ok := s.links.match(info.HolderID, q.Fingerprint, q.ID); ok {
			return PairResult{ID: m, Name: q.Name}, s.relink(q, m, info.HolderID)
		}
	}
	s.links.note(q.ID, info.HolderID, q.Fingerprint, q.Name)
	c.setSquatter(q)
	_, err = s.o.Config.SaveSquatter(q)
	return PairResult{ID: q.ID, Name: q.Name}, err
}

// url is a relay's endpoint.
func (s *Service) url(q config.Squatter) string {
	path := q.Path
	if path == "" {
		path = s.o.Path
	}
	return "wss://" + net.JoinHostPort(q.Host, strconv.Itoa(q.Port)) + path
}

// relink makes the pairing q (connected already, so the relay knows this device's key) the entry
// m again: same sq id, so its worlds, links, tabs and dismissed sessions are its own. m's record
// may still be there (paired twice) or be gone (forgotten).
func (s *Service) relink(q config.Squatter, m, holderID string) error {
	s.drop(q.ID)
	_ = s.o.Config.DeleteSquatter(q.ID)
	s.links.merge(q.ID, m)
	var old *config.Squatter
	for _, x := range s.o.Config.Squatters() {
		if x.ID == m {
			o := x
			old = &o
		}
	}
	nq := q
	nq.ID = m
	if old != nil {
		nq = *old
		nq.Host, nq.Port, nq.Path, nq.Fingerprint, nq.Paired = q.Host, q.Port, q.Path, q.Fingerprint, true
		if q.AccountRelay != "" {
			nq.AccountRelay = q.AccountRelay
		}
	}
	s.drop(m)
	saved, err := s.o.Config.SaveSquatter(nq)
	if err != nil {
		return err
	}
	undo := func() {
		s.drop(m)
		if old != nil {
			_, _ = s.o.Config.SaveSquatter(*old)
			if c, err := s.add(*old); err == nil {
				go func() { _ = c.connect(s.ctx, 20*time.Second) }()
			}
			return
		}
		_ = s.o.Config.DeleteSquatter(m)
		s.links.forget(m)
	}
	c, err := s.add(saved)
	if err != nil {
		undo()
		return err
	}
	if err := c.connect(s.ctx, 20*time.Second); err != nil {
		why := c.why(err)
		undo()
		return fmt.Errorf("pairing failed: %s", why)
	}
	s.links.note(m, holderID, saved.Fingerprint, saved.Name)
	s.links.revive(m)
	c.setSquatter(saved)
	s.emit("relay-relinked", map[string]string{"id": m, "from": q.ID, "name": saved.Name})
	s.reemit()
	return nil
}

// add makes the link of a squatter (not connected yet).
func (s *Service) add(q config.Squatter) (*conn, error) {
	key, err := s.DeviceKey()
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return nil, errors.New("attach: closed")
	}
	if old := s.conns[q.ID]; old != nil {
		return old, nil
	}
	s.links.note(q.ID, "", q.Fingerprint, q.Name)
	c := newConn(s, q, key, s.suspended)
	s.conns[q.ID] = c
	return c, nil
}

// drop closes and forgets a link; its sessions leave the window.
func (s *Service) drop(id string) {
	s.mu.Lock()
	c := s.conns[id]
	delete(s.conns, id)
	s.mu.Unlock()
	if c != nil {
		c.close()
		c.removeAll()
	}
}

// Remove forgets a squatter on this device. The engine keeps running its sessions (unpair the
// device there with /relay unpair).
func (s *Service) Remove(id string) error {
	s.drop(id)
	s.links.forget(id) // its links are kept, broken; pairing the same relay again mends them
	if err := s.o.Config.DeleteSquatter(id); err != nil && !errors.Is(err, config.ErrNotFound) {
		return err
	}
	return nil
}

// Reconnect connects a squatter now.
func (s *Service) Reconnect(id string) error {
	c := s.conn(id)
	if c == nil {
		for _, q := range s.o.Config.Squatters() {
			if q.ID == id && q.Paired {
				var err error
				if c, err = s.add(q); err != nil {
					return err
				}
			}
		}
	}
	if c == nil {
		return fmt.Errorf("no paired relay %s", id)
	}
	if err := c.connect(s.ctx, 20*time.Second); err != nil {
		return errors.New(c.why(err))
	}
	return nil
}

// Nudge retries every unreachable link at once (the window came back, the network returned) and
// returns how many it is retrying.
func (s *Service) Nudge() int {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	n := 0
	for _, c := range cs {
		if c.link.Info().State == remote.StateUnreachable && c.retryable() {
			n++
			go func() { _ = c.connect(s.ctx, 20*time.Second) }()
		}
	}
	return n
}

// List is every stored squatter with its live state.
func (s *Service) List() []Squatter {
	out := []Squatter{}
	for _, q := range s.o.Config.Squatters() {
		v := Squatter{Squatter: q, State: SqIdle}
		if c := s.conn(q.ID); c != nil {
			st := c.state()
			v.State, v.Problem, v.Message, v.Sessions, v.Suspended = st.State, st.Problem, st.Message, st.Sessions, st.Suspended
			in := c.link.Info()
			v.Role, v.Features = in.Role, in.Features
		}
		out = append(out, v)
	}
	return out
}

// Suspended reports whether Suspend detached the sessions.
func (s *Service) Suspended() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.suspended
}

// Suspend is /suspend: every attached engine's sessions are detached (they keep
// running there, recording what happens) and the links stay connected so session states still
// arrive. It returns how many sessions were detached.
func (s *Service) Suspend() int {
	s.mu.Lock()
	s.suspended = true
	cs := s.connList()
	s.mu.Unlock()
	n := 0
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	for _, c := range cs {
		n += c.suspend(ctx)
	}
	s.emit("suspend", map[string]bool{"suspended": true})
	return n
}

// Resume re-attaches every session from the last line this window holds; what was missed is
// replayed from the engine's ring and summarised in the "While you were away" event. A link that
// is down connects again first. The error is the first failure.
func (s *Service) Resume() error {
	s.mu.Lock()
	s.suspended = false
	cs := s.connList()
	s.mu.Unlock()
	s.emit("suspend", map[string]bool{"suspended": false})
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	var first error
	for _, c := range cs {
		if err := c.resume(ctx); err != nil && first == nil {
			first = fmt.Errorf("%s: %s", c.q.Name, c.why(err))
		}
	}
	return first
}

// ---- the sessions, for the window ----

// Sessions lists the attached engines' sessions as the window shows them.
func (s *Service) Sessions() []engine.SessionInfo {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	var out []engine.SessionInfo
	for _, c := range cs {
		out = append(out, c.sessionInfos()...)
	}
	return out
}

// Owns reports whether a window session id is an attached engine's.
func (s *Service) Owns(id string) bool { return IsRemote(id) }

// errEnded answers a line typed where the game is gone.
var errEnded = errors.New("this game connection has ended: the line was not sent")

// SendLine is a line typed in a session. A session whose game turned echo off (a password
// prompt) gets it with SWP's noEcho: the engine never records, echoes or logs it.
func (s *Service) SendLine(id, text string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	if c.ended(rid) {
		return errEnded
	}
	if c.remoteEcho(rid) {
		c.link.SendSecret(rid, text)
		return nil
	}
	c.gh.SendLine(rid, text)
	return nil
}

// Key sends a key the window does not handle itself (TF /bind notation) to the engine's bindings.
func (s *Service) Key(id, key string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.gh.Key(rid, key)
	return nil
}

// Resize reports a session's output area in character cells.
func (s *Service) Resize(id string, cols, rows int) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.gh.Resize(rid, cols, rows, false)
	return nil
}

// Focus tells the engine which session this window shows.
func (s *Service) Focus(id string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.gh.Focus(rid)
	return nil
}

// PanelPlace is the player's move of a panel of an attached engine's world (dock, float, tab,
// untab, hide, show, reset, depth, cycle; accept with window = an owner). The engine keeps it as
// this window's own layout of the world (ext.head wm; waypointmu docs/design/05-forwarding.md).
func (s *Service) PanelPlace(id, window, op, arg string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	if !c.link.Has(remote.FeatWM) {
		return fmt.Errorf("attach: that engine does not keep this window's layout (no ext.head wm)")
	}
	c.link.Input(head.Input{Session: rid, Kind: head.Window, Data: head.WindowOp{Kind: wm.OpPlace, Window: window, Op: op, Arg: arg}})
	return nil
}

// Activate is a click on a widget of an attached engine's tree. A focus with no tree (the window's
// panel ring moved) is this window's own focus in the engine's world (ext.head wm).
func (s *Service) Activate(id string, a gui.Activation) error {
	if a.Tree == "" && a.Event == "focus" {
		c, rid, err := s.connOf(id)
		if err != nil {
			return err
		}
		if c.link.Has(remote.FeatWM) {
			c.link.Input(head.Input{Session: rid, Kind: head.Window, Data: head.WindowOp{Kind: wm.OpFocus, Window: a.Window}})
		}
		return nil
	}
	q, _, ok := Split(a.Tree)
	if !ok {
		if q, _, ok = Split(id); !ok {
			return fmt.Errorf("attach: %q is not an attached engine's tree", a.Tree)
		}
	}
	c := s.conn(q)
	if c == nil {
		return fmt.Errorf("attach: no relay %s", q)
	}
	p := prefixer(q)
	a.Tree = p.unid(a.Tree)
	c.gh.Activate(p.unid(id), a)
	return nil
}

// Scrollback is up to limit lines of a session older than beforeSeq (0: the newest), oldest first.
func (s *Service) Scrollback(id string, beforeSeq uint64, limit int) ([]gui.Line, error) {
	c, rid, err := s.connOf(id)
	if err != nil {
		return nil, err
	}
	return c.scrollback(rid, beforeSeq, limit), nil
}

// OpenWorld asks an attached engine to connect a world (a world whose "Connect via" is that
// squatter). The session runs in the engine; the window attaches to it like to every other.
func (s *Service) OpenWorld(squatter string, w proto.World) (engine.SessionInfo, error) {
	c := s.conn(squatter)
	if c == nil {
		return engine.SessionInfo{}, fmt.Errorf("the relay this world connects through is not paired on this device (%s)", squatter)
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	if st := c.link.Info().State; st == remote.StateUnreachable || st == remote.StateIdle {
		if err := c.link.Connect(ctx); err != nil {
			return engine.SessionInfo{}, fmt.Errorf("%s: %s", c.q.Name, c.why(err))
		}
	}
	in, err := c.link.OpenWorld(ctx, w)
	if err != nil {
		return engine.SessionInfo{}, fmt.Errorf("%s: %w", c.q.Name, err)
	}
	c.sessionState(in)
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.infoLocked(in.ID, c.sess[in.ID]), nil
}

// Ack records what the window has shown of a session.
func (s *Service) Ack(id string, seq uint64) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.ack(rid, seq)
	return nil
}

// Disconnect asks the engine to close a session's game connection.
func (s *Service) Disconnect(id string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	return c.link.CloseWorld(ctx, rid)
}

// Dismiss closes a session's tab: an ended session is forgotten, on the relay too (conn.dismiss).
func (s *Service) Dismiss(id string) error {
	c, rid, err := s.connOf(id)
	if err != nil {
		return err
	}
	c.dismiss(rid)
	return nil
}

// Model is every attached engine's widget trees and layouts, for a window that (re)loads.
func (s *Service) Model() ([]SourcedTree, []gui.Layout) {
	s.mu.Lock()
	cs := s.connList()
	s.mu.Unlock()
	var trees []SourcedTree
	var ls []gui.Layout
	for _, c := range cs {
		snap, l := c.gh.Model()
		trees = append(trees, sourced(c.q.ID, snap).Trees...)
		ls = append(ls, l...)
	}
	return trees, ls
}

// LocalTrees wraps the local engine's trees in the same form (Source "").
func LocalTrees(s ui.Snapshot) []SourcedTree { return sourced("", s).Trees }

// ---- remote DevTools (feature devtools) ----

// Devtools sends a debug protocol command to a squatter's engine. agreed is false when the engine
// does not serve DevTools to this device (its devtools_remote setting); err when there is no such
// squatter or its link is not up.
func (s *Service) Devtools(squatter string, m debug.Message) (agreed bool, err error) {
	c := s.conn(squatter)
	if c == nil {
		return false, fmt.Errorf("no relay %s", squatter)
	}
	switch c.link.Info().State {
	case remote.StateAttached, remote.StateDetached:
	default:
		c.mu.Lock()
		name := c.q.Name
		c.mu.Unlock()
		return false, fmt.Errorf("%s is not connected", name)
	}
	return c.link.Devtools(m), nil
}

// HostSession is the engine's own DevTools session name for a window session id: its world's
// name (the engine's hub names sessions by world), else its session id.
func (s *Service) HostSession(id string) (squatter, name string, ok bool) {
	q, rid, ok := Split(id)
	if !ok {
		return "", "", false
	}
	if c := s.conn(q); c != nil {
		c.mu.Lock()
		r := c.sess[rid]
		c.mu.Unlock()
		if r != nil && r.info.Name != "" {
			return q, r.info.Name, true
		}
	}
	return q, rid, true
}

// WindowSession is the window's id for a name in a squatter's DevTools streams.
func (s *Service) WindowSession(squatter, name string) string {
	if name == "" {
		return ""
	}
	if c := s.conn(squatter); c != nil {
		return Join(squatter, c.sessionID(name))
	}
	return Join(squatter, name)
}
