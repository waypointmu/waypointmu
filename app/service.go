// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package app

import (
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/media/picture"
	"github.com/waypointmu/waypointmu/tfe"
)

// Secrets keeps game passwords: the OS keychain on a desktop, the Keychain or Keystore on a phone.
// Get of a key that is not kept is an error.
type Secrets interface {
	Get(key string) (string, error)
	Set(key, value string) error
	Delete(key string) error
}

// WorldKey is the Secrets key of a world's game password.
func WorldKey(worldID string) string { return "world:" + worldID }

// Service is what every graphical client does with its own engine and the player's saved worlds
// and settings: sessions, input and output, worlds, passwords, settings. What only one client has
// (relays paired from the desktop, windows, menus) stays in that client, in front of this.
type Service struct {
	eng *engine.Engine
	cfg *config.Store
	sec Secrets
	// pics is the picture fetcher; nil = the process-wide one for the engine's data folder
	pics *picture.Fetcher
}

// NewService is a Service over an engine and a store the caller built.
func NewService(e *engine.Engine, cfg *config.Store, sec Secrets) *Service {
	if e != nil && cfg != nil {
		e.SetEncodingSaver(func(id, enc string) error { // /charset -w
			w, err := cfg.World(id)
			if err != nil {
				return err
			}
			w.Encoding = enc
			_, err = cfg.SaveWorld(w)
			return err
		})
		e.SetConnectionSaver(func(n engine.ConnectionNote) (bool, error) { return saveConnection(cfg, n) })
		if sec != nil {
			e.SetSavedPasswords(func(name string) (string, string, bool) { return savedPassword(cfg, sec, name) })
		}
	}
	return &Service{eng: e, cfg: cfg, sec: sec}
}

// savedPassword is the password Secrets holds for the saved world with the TF name name, and the
// one the world file holds for it.
func savedPassword(cfg *config.Store, sec Secrets, name string) (password, inFile string, ok bool) {
	for _, w := range cfg.Worlds() {
		if !strings.EqualFold(config.TFWorldName(w.Name), name) || w.Login == nil || !w.Login.HasPassword {
			continue
		}
		pw, err := sec.Get(WorldKey(w.ID))
		return pw, cfg.FilePassword(w.ID), err == nil && pw != ""
	}
	return "", "", false
}

// saveConnection keeps what a connection showed about a saved world.
func saveConnection(cfg *config.Store, n engine.ConnectionNote) (bool, error) {
	for _, w := range cfg.Worlds() {
		if !(w.ID == n.WorldID || n.WorldID == "" && config.TFWorldName(w.Name) == n.Name) ||
			!strings.EqualFold(w.Host, n.Host) || w.Port != n.Port {
			continue
		}
		was := w
		if n.Kind != "" {
			w.LastEndpoint = n.Kind
			w.EncryptedSeen = w.EncryptedSeen || engine.Encrypted(n.Kind)
		}
		w.TLS = w.TLS || n.NowTLS
		added := n.OfferedTLS > 0 && !slices.ContainsFunc(w.Endpoints, func(p config.Endpoint) bool { return p.Kind == "tls" && p.Port == n.OfferedTLS })
		if added {
			if len(w.Endpoints) == 0 {
				w.Endpoints = []config.Endpoint{{Kind: "plain"}}
			}
			w.Endpoints = append(w.Endpoints, config.Endpoint{Kind: "tls", Port: n.OfferedTLS})
		}
		if !added && w.LastEndpoint == was.LastEndpoint && w.EncryptedSeen == was.EncryptedSeen && w.TLS == was.TLS {
			return true, nil
		}
		_, err := cfg.SaveWorld(w)
		return err == nil, err
	}
	return false, nil // not a saved world
}

// Engine is the service's engine, for what a client does beyond the Service.
func (s *Service) Engine() *engine.Engine { return s.eng }

// Config is the service's worlds and settings.
func (s *Service) Config() *config.Store { return s.cfg }

// ---- sessions ----

// ConnectTarget is a saved world or a quick connect.
type ConnectTarget struct {
	WorldID string `json:"worldId,omitempty"`
	Host    string `json:"host,omitempty"`
	Port    int    `json:"port,omitempty"`
	TLS     bool   `json:"tls,omitempty"`
	Name    string `json:"name,omitempty"`
	// Character and Password log a quick connect in (TinyFugue's login); a reconnect logs in again.
	Character string `json:"character,omitempty"`
	Password  string `json:"password,omitempty"`
	// Mxp and Pueblo are a quick connect's protocol settings (auto, on, off; "" = the TF variable); a
	// saved world has its own.
	Mxp    string `json:"mxp,omitempty"`
	Pueblo string `json:"pueblo,omitempty"`
	// Via overrides the world's route for this connection: "direct" or a squatter id.
	Via string `json:"via,omitempty"`
	// Background connects without bringing the world to the front (TinyFugue's /connect -b).
	Background bool `json:"background,omitempty"`
}

// Sessions lists the engine's sessions.
func (s *Service) Sessions() []engine.SessionInfo {
	ss, _ := s.eng.Sessions()
	return nonNil(ss)
}

// Connect opens a connection from this device: a saved world with its login, or an address.
func (s *Service) Connect(t ConnectTarget) (engine.SessionInfo, error) {
	quickKind, quickURL := "auto", ""
	if a, ok, err := config.Address(t.Host); err != nil {
		return engine.SessionInfo{}, err
	} else if ok {
		t.Host, t.Port, t.TLS, quickKind, quickURL = a.Host, a.Port, a.Kind == "tls", a.Kind, a.URL
	}
	spec := engine.WorldSpec{Host: t.Host, Port: t.Port, TLS: t.TLS, Name: t.Name, Character: t.Character, Password: t.Password,
		Mxp: t.Mxp, Pueblo: t.Pueblo, Background: t.Background, Charset: s.cfg.Settings().DefaultEncoding, Via: hosted(t.Via)}
	if t.WorldID == "" && !t.TLS { // added with no kind chosen: find it out
		spec.Route = &engine.Route{Host: t.Host, Port: t.Port, Choice: quickKind}
		if quickURL != "" {
			spec.Route.Choice, spec.Route.Endpoints = "auto", []engine.Endpoint{{Kind: quickKind, URL: quickURL}}
		}
	}
	if t.WorldID != "" {
		w, err := s.cfg.World(t.WorldID)
		if err != nil {
			return engine.SessionInfo{}, err
		}
		spec = engine.WorldSpec{ID: w.ID, Name: w.Name, Type: w.Type, Host: w.Host, Port: w.Port, TLS: w.TLS, DevHTTP: w.DevHTTP,
			Mxp: w.Mxp, Pueblo: w.Pueblo, LocalEcho: w.LocalEcho, TLSVerify: w.TLSVerify, Background: t.Background, GameType: w.GameType, Charset: w.Encoding,
			Via: hosted(t.Via)}
		if t.Via == "" {
			spec.Via = hosted(w.Via)
		}
		spec.Route = routeOf(w)
		if w.Login != nil {
			spec.Character = w.Login.CharName
			spec.LoginTemplate, spec.LoginDelayMs = w.Login.Template, w.Login.DelayMs
			if w.Login.HasPassword {
				if pw, err := s.sec.Get(WorldKey(w.ID)); err == nil {
					spec.Password = pw
					s.eng.KeepPassword(engine.WorldName(spec), pw, s.cfg.FilePassword(w.ID))
				} else {
					slog.Warn("world password", "world", w.Name, "err", err)
				}
			}
		}
		if spec.Password == "" {
			spec.Password = s.cfg.FilePassword(w.ID) // a world wpmu saved with its password in worlds.tf
		}
	}
	return s.eng.Connect(spec)
}

// AllowPlain answers a session waiting to connect without encryption: "once", "always" (the world's
// connection becomes plain) or "no".
func (s *Service) AllowPlain(id, answer string) (engine.SessionInfo, error) {
	switch answer {
	case "no":
		return engine.SessionInfo{}, nil
	case "once", "always":
	default:
		return engine.SessionInfo{}, fmt.Errorf("answer once, always or no")
	}
	in, err := s.eng.AllowPlain(id, answer == "always")
	if err != nil || answer != "always" || in.WorldID == "" {
		return in, err
	}
	w, err := s.cfg.World(in.WorldID)
	if err != nil {
		return in, err
	}
	w.Connect, w.TLS = engine.KindPlain, false
	_, err = s.cfg.SaveWorld(w)
	return in, err
}

// hosted keeps the connection choices the engine acts on: the hosted relay, or not it. A squatter's
// id is the application's to route, not the engine's.
func hosted(via string) string {
	switch via {
	case "relay", "direct":
		return via
	}
	return ""
}

// Disconnect closes a session's connection.
func (s *Service) Disconnect(id string) error { return s.eng.Disconnect(id) }

// Dismiss closes a session's tab.
func (s *Service) Dismiss(id string) error { return s.eng.Dismiss(id) }

// Foreground brings a session to the front ("" = the console).
func (s *Service) Foreground(id string) { s.eng.Foreground(id) }

// InputText reports what a session's input box holds now, so scripts read it.
func (s *Service) InputText(id, text string) { s.eng.InputText(id, text) }

// EchoesTyped is %kecho: whether this client shows typed lines (attach.Options.Echoes).
func (s *Service) EchoesTyped() bool { return s.eng.EchoesTyped() }

// InputModes are the input line modes packages offer in a session's world.
func (s *Service) InputModes(id string) []head.InputModeSet { return s.eng.InputModes(id) }

// InputMode sends the input box with one of those modes chosen.
func (s *Service) InputMode(id, text string, m engine.ModeLine, byPlayer bool) error {
	return s.eng.SendInMode(id, text, m, byPlayer)
}

// Input runs text in a session ("" = the console), a line at a time. byPlayer is for a line the
// player entered in the input box, every character their own; anything else (a button, a link, a
// line something wrote on) cannot raise what code may do.
func (s *Service) Input(id, text string, byPlayer bool) {
	for _, l := range strings.Split(strings.ReplaceAll(text, "\r\n", "\n"), "\n") {
		if byPlayer {
			s.eng.PlayerSend(id, l)
		} else {
			s.eng.Head().SendLine(id, l)
		}
	}
}

// Resize is the output area's size in character cells.
func (s *Service) Resize(id string, cols, rows int) { s.eng.Head().Resize(id, cols, rows, false) }

// Scrollback returns up to limit lines older than beforeSeq (0 = the newest).
func (s *Service) Scrollback(id string, beforeSeq, limit int) []gui.Line {
	return nonNil(s.eng.Scrollback(id, uint64(max(beforeSeq, 0)), limit))
}

// ConsoleLines returns the console's lines newer than afterSeq.
func (s *Service) ConsoleLines(afterSeq int) []gui.Line {
	return nonNil(s.eng.ConsoleLines(uint64(max(afterSeq, 0))))
}

// Ack records what the window has shown.
func (s *Service) Ack(id string, seq int) { s.eng.Ack(id, uint64(max(seq, 0))) }

// ---- worlds ----

// Worlds lists the saved worlds.
func (s *Service) Worlds() []config.World { return nonNil(s.cfg.Worlds()) }

// SaveWorld adds or replaces a world.
func (s *Service) SaveWorld(w config.World) (config.World, error) {
	// a rename of a saved world renames it in the engine first, also while it is connected (the
	// connection, its tab and everything kept by its name follow): a name the engine refuses (another
	// world has it) leaves the saved world as it was
	oldTF, newTF := "", config.TFWorldName(w.Name)
	if w.ID != "" {
		for _, x := range s.cfg.Worlds() {
			if x.ID == w.ID {
				oldTF = config.TFWorldName(x.Name)
			}
		}
	}
	renamed := oldTF != "" && oldTF != newTF
	if renamed {
		for _, x := range s.cfg.Worlds() {
			if x.ID != w.ID && config.TFWorldName(x.Name) == newTF {
				return config.World{}, fmt.Errorf("there is already a world named %s", newTF)
			}
		}
		if err := s.eng.RenameWorld(oldTF, newTF); err != nil {
			return config.World{}, fmt.Errorf("renaming %s: %w", oldTF, err)
		}
	}
	saved, err := s.cfg.SaveWorld(w)
	if err != nil {
		if renamed {
			_ = s.eng.RenameWorld(newTF, oldTF) // the saved world keeps its name: so does the engine's
		}
		return saved, err
	}
	s.defineWorld(saved) // /connect and /listworlds know it at once, not from the next start
	s.ApplySettings()
	s.eng.SetWorldGameType(saved.ID, saved.GameType) // a live connection follows the world's game type
	s.eng.SetWorldType(newTF, saved.Type)            // a defined world follows its TF type
	return saved, nil
}

// defineWorld gives the engine's TfScript a saved world, as the start does (engine.Options.Worlds).
func (s *Service) defineWorld(w config.World) {
	t := tfe.WorldInfo{Name: config.TFWorldName(w.Name), Type: w.Type, Host: w.Host, Port: strconv.Itoa(w.Port),
		SSL: w.TLS, Password: s.cfg.FilePassword(w.ID), Charset: w.Encoding}
	if w.Login != nil {
		t.Character = w.Login.CharName
	}
	s.eng.DefineSavedWorld(t)
}

// RenameSession renames a tab's world, also while it is connected: a saved world is renamed with
// it, a quick connect in the engine only.
func (s *Service) RenameSession(id, newName string) error {
	newName = strings.TrimSpace(newName)
	if newName == "" {
		return fmt.Errorf("give the world a name")
	}
	for _, in := range s.Sessions() {
		if in.ID != id {
			continue
		}
		if in.Link != "" || in.Via != "" && in.Via != "direct" && in.Via != "relay" {
			return fmt.Errorf("%s is held by a relay: rename it on the relay", in.Name)
		}
		if in.WorldID != "" {
			for _, w := range s.cfg.Worlds() {
				if w.ID == in.WorldID {
					w.Name = newName
					_, err := s.SaveWorld(w)
					return err
				}
			}
		}
		return s.eng.RenameWorld(id, config.TFWorldName(newName))
	}
	return fmt.Errorf("no session %s", id)
}

// DeleteWorld removes a world and its password.
func (s *Service) DeleteWorld(id string) error {
	name := ""
	for _, x := range s.cfg.Worlds() {
		if x.ID == id {
			name = config.TFWorldName(x.Name)
		}
	}
	if err := s.cfg.DeleteWorld(id); err != nil {
		return err
	}
	_ = s.sec.Delete(WorldKey(id))
	if name != "" {
		s.eng.ForgetSavedWorld(name)
		s.eng.ForgetKeptWorld(name)
	}
	return nil
}

// SetWorldPassword keeps a world's password in Secrets ("" removes it).
func (s *Service) SetWorldPassword(id, pw string) error {
	if pw == "" {
		if err := s.sec.Delete(WorldKey(id)); err != nil {
			return err
		}
		return s.cfg.SetHasPassword(id, false)
	}
	if err := s.sec.Set(WorldKey(id), pw); err != nil {
		return err
	}
	return s.cfg.SetHasPassword(id, true)
}

// ---- settings ----

// Settings returns the settings.
func (s *Service) Settings() config.Settings {
	st := s.cfg.Settings()
	st.EmojiType = s.eng.EmojiTypeOn() // a startup file or /emojitype may have changed it
	return st
}

// SaveSettings stores the settings and gives the engine the ones it uses.
func (s *Service) SaveSettings(st config.Settings) error {
	if err := s.cfg.SaveSettings(st); err != nil {
		return err
	}
	onoff := func(b bool) string {
		if b {
			return "on"
		}
		return "off"
	}
	s.eng.Exec("", "/set kecho="+onoff(st.LocalEcho))
	s.eng.Exec("", "/set emojitype="+onoff(st.EmojiType))
	s.ApplySettings()
	return nil
}

// ApplySettings pushes the settings the engine uses: script limits and languages (global and per
// world), MXP and Pueblo, what packages may place, and each world's TLS rule.
func (s *Service) ApplySettings() {
	e, st, worlds := s.eng, s.cfg.Settings(), s.cfg.Worlds()
	limits := map[string]core.ScriptLimits{}
	langs := map[string]engine.WorldLangs{}
	tlsModes := map[string]string{}
	routes := map[string]engine.Route{}
	modes := map[string]engine.WorldModes{}
	for _, w := range worlds {
		if w.ScriptLimits != nil {
			limits[w.ID] = *w.ScriptLimits
		}
		if w.Lua != "" || w.JS != "" || w.LuaMode != "" || w.LuaForceMudlet != "" {
			langs[w.ID] = engine.WorldLangs{Lua: w.Lua, JS: w.JS, LuaMode: w.LuaMode, ForceMudlet: w.LuaForceMudlet}
		}
		name := config.TFWorldName(w.Name)
		tlsModes[name] = w.TLSVerify
		if r := routeOf(w); r != nil {
			routes[name] = *r
		}
		if w.MudletPush != "" || w.GameSignedInstall != "" || len(w.AddonCommands) > 0 || w.UIPlace != "" || len(w.UIPlaceAllow) > 0 {
			modes[name] = engine.WorldModes{MudletPush: w.MudletPush, GameSignedInstall: w.GameSignedInstall, Commands: w.AddonCommands, UIPlace: w.UIPlace, UIPlaceAllow: w.UIPlaceAllow}
		}
	}
	e.SetScreenReader(st.ToldScreenReader()) // the MTTS screen reader bit (Accessibility mode, or the player's own choice)
	if err := e.SetScriptLimits(st.ScriptLimits, limits); err != nil {
		slog.Warn("script limits", "err", err)
	}
	auto := func(v string) string {
		if v == "" {
			return "auto"
		}
		return v
	}
	_ = e.Do(func() { e.SetSpeechLanguage(st.SpeechLanguage) })
	e.Exec("", "/set mxp="+auto(st.Mxp))
	e.Exec("", "/set pueblo="+auto(st.Pueblo))
	e.Exec("", "/set wrapsize="+strconv.Itoa(st.WrapSize)) // the wrap column the window uses; 0 = its width
	e.SetScriptLanguages(engine.LangSettings{LuaOff: st.LuaOff, JSOff: st.JSOff}, langs)
	e.SetScriptErrors(st.ScriptErrors, st.ScriptStackTraces)
	e.SetGplusLayoutMode(st.GplusView)
	global := engine.WorldModes{PackageNames: st.PanelPackageName, MudletPush: st.MudletPush, GameSignedInstall: st.GameSignedInstall, Commands: st.AddonCommands, UIPlace: st.UIPlace}
	if global.MudletPush == "" {
		global.MudletPush = "never"
	}
	e.SetWorldModes(global, modes)
	e.SetWorldTLS(tlsModes)
	e.SetWorldRoutes(routes)
}

// routeOf is the engine's route of a saved world: nil for one with a single address and nothing recorded.
func routeOf(w config.World) *engine.Route {
	if len(w.Endpoints) == 0 && w.Connect == "" {
		return nil
	}
	r := &engine.Route{Host: w.Host, Port: w.Port, Choice: w.Connect, Last: w.LastEndpoint, Secure: w.EncryptedSeen}
	for _, p := range w.Endpoints {
		r.Endpoints = append(r.Endpoints, engine.Endpoint{Kind: p.Kind, Host: p.Host, Port: p.Port, URL: p.URL})
	}
	return r
}

func nonNil[T any](s []T) []T {
	if s == nil {
		return []T{}
	}
	return s
}
