package config

// The WaypointMU Client's files live in the data folder it shares with wpmu (~/.wpmu; on Windows
// %APPDATA%\WaypointMU, with startup files wpmurc.tf and clientrc.tf; see waypointmu/paths) (the way two
// programs of one vendor share a folder with differently named config files):
//
//	shared       libs/ and libs.lock, cache/, lua/, js/ (the engine's), worlds.tf (worldfile.go)
//	wpmu only    ~/.tfrc, ~/.wpmu/worldsets.tf, ~/.wpmu/grants.tf
//	both         ~/.wpmurc, the shared startup file (the GUI reads it before clientrc)
//	client only  ~/.wpmu/client.json (settings, window, squatters, the client's own world fields),
//	             ~/.wpmu/clientrc (its TF startup file; ~/.tfrc is never read), client-history/,
//	             client-grants.json
//
// Passwords are in the OS keychain (internal/secrets), never in these files.

import (
	"cmp"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/waypointmu/waypointmu/head/control"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/defaultworlds"
	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/paths"
	wsess "github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/tfe"
)

// EncodingAuto is the encoding setting that lets each connection find its charset out (TELNET
// CHARSET, else the bytes the game sends); any other value is the player's override.
const EncodingAuto = "auto"

// normalizeEncoding checks an encoding setting: "auto", or a charset the connection can use. The
// legacy spellings "utf-8" and "latin1" stay as they are; any other name is stored in its
// canonical spelling ("ISO 8859-7" and "iso-8859-7" both become "ISO-8859-7").
func normalizeEncoding(v string) (string, error) {
	switch v = strings.TrimSpace(v); strings.ToLower(v) {
	case "auto":
		return EncodingAuto, nil
	case "utf-8", "latin1":
		return strings.ToLower(v), nil
	}
	cs, err := gnet.LookupCharset(v)
	if err != nil {
		return "", fmt.Errorf("bad encoding %q", v)
	}
	if cs.IsUTF8() { // always "utf-8": a TinyFugue world's "UTF-8" means nobody chose (engine.encodingSetting)
		return "utf-8", nil
	}
	return cs.Name(), nil
}

// migrateEncodings runs once on a client.json from before "auto": "utf-8" was the default written
// for every world and was not a choice anyone made, so it becomes "auto"; "latin1" and any other
// value stay as the override they were. A "utf-8" saved afterwards is a deliberate override.
func (cf *clientFile) migrateEncodings() {
	if cf.EncodingAuto {
		return
	}
	cf.EncodingAuto = true
	if strings.EqualFold(cf.Settings.DefaultEncoding, "utf-8") || cf.Settings.DefaultEncoding == "" {
		cf.Settings.DefaultEncoding = EncodingAuto
	}
	for k, w := range cf.Worlds {
		if strings.EqualFold(w.Encoding, "utf-8") || w.Encoding == "" {
			w.Encoding = EncodingAuto
			cf.Worlds[k] = w
		}
	}
}

// CurrentVersion is the on-disk schema version of client.json (and of the legacy files).
const CurrentVersion = 1

// ClientFileName is the client's own settings file in ~/.wpmu.
const ClientFileName = "client.json"

// ErrNotFound is returned for unknown ids.
var ErrNotFound = errors.New("config: not found")

// DefaultDir is the data folder shared with wpmu (waypointmu/paths.DataDir: ~/.wpmu,
// %APPDATA%\WaypointMU on Windows, or $WPMU_HOME).
func DefaultDir() (string, error) {
	d := paths.DataDir()
	if d == "" || d == ".wpmu" {
		return "", errors.New("config: no home folder")
	}
	return d, nil
}

// OldDir is where the client kept its files before they moved to ~/.wpmu: <os user config
// dir>/WaypointMU. Migrate reads it once.
func OldDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: %w", err)
	}
	return filepath.Join(d, "WaypointMU"), nil
}

// LegacyDir is squatClient's folder, <os user config dir>/SquatClient. Migrate reads it once.
func LegacyDir() (string, error) {
	d, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("config: %w", err)
	}
	return filepath.Join(d, "SquatClient"), nil
}

// HistoryDir is where the client keeps each world's command history.
func HistoryDir(dir string) string { return filepath.Join(dir, "client-history") }

// clientFile is client.json.
type clientFile struct {
	Version     int        `json:"version"`
	Settings    Settings   `json:"settings"`
	Window      Window     `json:"window"`
	HelpWin     Window     `json:"helpWindow"`
	DevToolsWin Window     `json:"devToolsWindow"` // the popped-out Developer Tools window
	Squatters   []Squatter `json:"squatters"`
	LastFolder  string     `json:"lastFolder,omitempty"`
	// EncodingAuto is set once the pre-"auto" encoding values were migrated (migrateEncodings).
	EncodingAuto bool `json:"encodingAuto,omitempty"`
	// Worlds are the client's own fields of each world, keyed by its TF name in worlds.tf.
	Worlds map[string]World `json:"worlds"`
	// MigratedFrom records the folders Migrate read.
	MigratedFrom []string `json:"migratedFrom,omitempty"`
}

// Store is safe for concurrent use.
type Store struct {
	dir string
	mu  sync.Mutex

	cf       clientFile
	worlds   []World                  // in worlds.tf order
	tf       map[string]tfe.WorldInfo // the file's records, by TF name (kept whole when written back)
	stamp    time.Time                // worlds.tf's mtime when read
	warnings []string                 // repairs made while reading worlds.tf
}

func (s *Store) worldPath() string  { return filepath.Join(s.dir, WorldFileName) }
func (s *Store) clientPath() string { return filepath.Join(s.dir, ClientFileName) }

// Open loads the store in dir (creating it if needed). A corrupt client.json is moved aside as
// client.json.corrupt-<unix> and replaced by defaults; a newer version is an error (never
// overwritten).
func Open(dir string) (*Store, error) {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	s := &Store{dir: dir}
	s.cf = clientFile{Settings: DefaultSettings(), Worlds: map[string]World{}}
	b, err := os.ReadFile(s.clientPath())
	switch {
	case errors.Is(err, os.ErrNotExist):
	case err != nil:
		return nil, fmt.Errorf("config: %w", err)
	default:
		cf := clientFile{Settings: DefaultSettings()}
		if err := json.Unmarshal(b, &cf); err != nil {
			_ = os.Rename(s.clientPath(), fmt.Sprintf("%s.corrupt-%d", s.clientPath(), time.Now().Unix()))
		} else {
			if cf.Version > CurrentVersion {
				return nil, fmt.Errorf("config: %s has version %d, newer than supported %d", ClientFileName, cf.Version, CurrentVersion)
			}
			if cf.Worlds == nil {
				cf.Worlds = map[string]World{}
			}
			s.cf = cf
		}
	}
	s.cf.Version = CurrentVersion
	s.cf.Settings.migrate()
	s.cf.migrateEncodings()
	if err := s.reloadWorlds(true); err != nil {
		return nil, err
	}
	return s, nil
}

// Dir returns the directory the store lives in (~/.wpmu).
func (s *Store) Dir() string { return s.dir }

func (s *Store) saveClient() error {
	b, err := json.MarshalIndent(s.cf, "", "  ")
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	return atomicWrite(s.clientPath(), append(b, '\n'))
}

// reloadWorlds reads worlds.tf again when it changed (wpmu saved it) and merges in the client's
// own fields. A world is the same world when its id is: the id its line carries (worldids.go), so a
// rename or a hand edit of the line keeps its history and settings. A line with no id is matched
// by name to a world whose id no other line claims (the one-time migration of an id kept only in
// client.json), then, for a renamed id-less line, by host, port and character when that is
// unambiguous; otherwise it is a new world. A second line with an id already taken (a copied
// line) is a new world with a new id, reported by Warnings. Every world's id is then written
// into the file. A world wpmu removed is forgotten. Caller holds mu.
func (s *Store) reloadWorlds(force bool) error {
	st, err := os.Stat(s.worldPath())
	var mt time.Time
	if err == nil {
		mt = st.ModTime()
	}
	if !force && mt.Equal(s.stamp) {
		return nil
	}
	tfs, fids, err := readWorldFileIDs(s.worldPath())
	if err != nil {
		return fmt.Errorf("config: %s: %w", WorldFileName, err)
	}
	s.stamp = mt
	s.tf = map[string]tfe.WorldInfo{}
	s.worlds = s.worlds[:0]
	dirty := false

	// the client's records, by id (client.json is keyed by name: the key is only the old way in)
	stored := map[string]World{}
	storedByName := map[string]World{}
	for k, w := range s.cf.Worlds {
		if w.ID == "" {
			w.ID = NewID()
			dirty = true
		}
		if _, dup := stored[w.ID]; dup {
			continue
		}
		stored[w.ID] = w
		storedByName[k] = w
	}

	// pass 1: the ids the file's lines carry; the first line of an id has it
	fileID := make([]string, len(tfs))
	dup := make([]bool, len(tfs))
	claimed := map[string]bool{}
	for i, t := range tfs {
		id := fids[strings.ToLower(t.Name)]
		if id == "" {
			continue
		}
		if claimed[id] {
			dup[i] = true
			s.warnf("the world %q has the same id as an earlier line of %s: it gets a new id", t.Name, WorldFileName)
			continue
		}
		claimed[id] = true
		fileID[i] = id
	}
	// pass 2: id-less lines take the client's record of the same name, unless a line claims it
	used := map[string]bool{}
	for id := range claimed {
		used[id] = true
	}
	match := make([]string, len(tfs)) // the stored record each line continues, "" none
	for i, t := range tfs {
		if dup[i] {
			continue
		}
		if fileID[i] != "" {
			if _, ok := stored[fileID[i]]; ok {
				match[i] = fileID[i]
			}
			continue
		}
		if w, ok := storedByName[t.Name]; ok && !used[w.ID] {
			match[i] = w.ID
			used[w.ID] = true
		}
	}
	// pass 3: an id-less line that no record carries the name of: a hand renamed world when exactly
	// one unclaimed record and this line alone share host, port and character
	key := func(host string, port int, char string) string {
		return fmt.Sprintf("%s\x00%d\x00%s", strings.ToLower(host), port, char)
	}
	left := map[string][]string{}
	for id, w := range stored {
		if used[id] {
			continue
		}
		c := ""
		if w.Login != nil {
			c = w.Login.CharName
		}
		left[key(w.Host, w.Port, c)] = append(left[key(w.Host, w.Port, c)], id)
	}
	lines := map[string]int{}
	for i, t := range tfs {
		if fileID[i] == "" && match[i] == "" && !dup[i] {
			p, _ := strconv.Atoi(t.Port)
			lines[key(t.Host, p, t.Character)]++
		}
	}
	for i, t := range tfs {
		if fileID[i] != "" || match[i] != "" || dup[i] {
			continue
		}
		p, _ := strconv.Atoi(t.Port)
		k := key(t.Host, p, t.Character)
		if t.Host != "" && len(left[k]) == 1 && lines[k] == 1 {
			match[i] = left[k][0]
		}
	}

	keep := map[string]World{}
	stamp := map[string]string{}
	for i, t := range tfs {
		s.tf[t.Name] = t
		var w World
		if m := match[i]; m != "" {
			w = stored[m]
		} else {
			w = World{ID: fileID[i], Name: t.Name, TLSVerify: "strict", Encoding: EncodingAuto, Via: "direct"}
			if w.ID == "" {
				w.ID = NewID()
				for stored[w.ID].ID != "" {
					w.ID = NewID()
				}
			}
			dirty = true
		}
		if TFWorldName(w.Name) != t.Name {
			w.Name = t.Name
			dirty = true
		}
		w.Host, w.TLS, w.Type = t.Host, t.SSL, t.Type
		w.MacrosFile = t.MFile
		w.Port, _ = strconv.Atoi(t.Port)
		if t.Character != "" || w.Login != nil {
			l := Login{Template: "connect {name} {password}"}
			if w.Login != nil {
				l = *w.Login
			}
			l.CharName = t.Character
			w.Login = &l
		}
		keep[t.Name] = w
		stamp[strings.ToLower(t.Name)] = w.ID
		s.worlds = append(s.worlds, w)
	}
	if len(keep) != len(s.cf.Worlds) {
		dirty = true
	}
	for k, w := range keep {
		if old, ok := s.cf.Worlds[k]; !ok || old.ID != w.ID {
			dirty = true
		}
	}
	s.cf.Worlds = keep
	// the ids go into the file, once; a file that cannot be written keeps them in client.json
	if len(tfs) > 0 {
		if stampWorldIDs(s.worldPath(), stamp) == nil {
			if st, err := os.Stat(s.worldPath()); err == nil {
				s.stamp = st.ModTime()
			}
		}
	}
	if dirty && fileExists(s.clientPath()) {
		return s.saveClient()
	}
	return nil
}

// Warnings returns what the last loads of worlds.tf found wrong and repaired (a duplicated id).
func (s *Store) Warnings() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.warnings...)
}

func (s *Store) warnf(format string, a ...any) {
	m := fmt.Sprintf(format, a...)
	for _, w := range s.warnings {
		if w == m {
			return
		}
	}
	s.warnings = append(s.warnings, m)
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// writeWorlds writes worlds.tf and client.json from s.tf, s.cf.Worlds and order. Caller holds mu.
func (s *Store) writeWorlds(order []string) error {
	ws := make([]tfe.WorldInfo, 0, len(order))
	for _, n := range order {
		ws = append(ws, s.tf[n])
	}
	ids := map[string]string{}
	for _, n := range order {
		ids[strings.ToLower(n)] = s.cf.Worlds[n].ID
	}
	if err := writeWorldFile(s.worldPath(), ws, ids); err != nil {
		return err
	}
	if st, err := os.Stat(s.worldPath()); err == nil {
		s.stamp = st.ModTime()
	}
	s.worlds = s.worlds[:0]
	for _, n := range order {
		s.worlds = append(s.worlds, s.cf.Worlds[n])
	}
	return s.saveClient()
}

func (s *Store) order() []string {
	out := make([]string, 0, len(s.worlds))
	for _, w := range s.worlds {
		out = append(out, TFWorldName(w.Name))
	}
	return out
}

func atomicWrite(path string, data []byte) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return fmt.Errorf("config: %w", err)
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), filepath.Base(path)+".tmp-*")
	if err != nil {
		return fmt.Errorf("config: %w", err)
	}
	name := tmp.Name()
	cleanup := func() { _ = os.Remove(name) }
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("config: %w", err)
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		cleanup()
		return fmt.Errorf("config: %w", err)
	}
	if err := tmp.Close(); err != nil {
		cleanup()
		return fmt.Errorf("config: %w", err)
	}
	if err := os.Chmod(name, 0o600); err != nil {
		cleanup()
		return fmt.Errorf("config: %w", err)
	}
	if err := os.Rename(name, path); err != nil {
		cleanup()
		return fmt.Errorf("config: %w", err)
	}
	return nil
}

// NewID returns a random 16-hex-digit id.
func NewID() string {
	var b [8]byte
	_, _ = rand.Read(b[:])
	return hex.EncodeToString(b[:])
}

// ---- worlds -----------------------------------------------------------

// Worlds returns a copy of the world list (read again when wpmu changed worlds.tf).
func (s *Store) Worlds() []World {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorlds(false)
	return cloneWorlds(s.worlds)
}

// DefaultGroup is the group a world belongs to when it has not been put in another one: every world always has a group.
const DefaultGroup = "My Worlds"

func cloneWorlds(in []World) []World {
	out := make([]World, len(in))
	for i, w := range in {
		out[i] = w
		if strings.TrimSpace(out[i].Group) == "" {
			out[i].Group = DefaultGroup
		}
		if w.Login != nil {
			l := *w.Login
			out[i].Login = &l
		}
		out[i].Endpoints = slices.Clone(w.Endpoints)
		if w.ScriptLimits != nil {
			l := *w.ScriptLimits
			out[i].ScriptLimits = &l
		}
		if w.Ext != nil {
			out[i].Ext = maps.Clone(w.Ext)
		}
		if w.Catalog != nil {
			l := *w.Catalog
			out[i].Catalog = &l
		}
	}
	return out
}

// World returns one world.
func (s *Store) World(id string) (World, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorlds(false)
	for _, w := range s.worlds {
		if w.ID == id {
			return cloneWorlds([]World{w})[0], nil
		}
	}
	return World{}, ErrNotFound
}

// WorldFilePath is the world list's file, worlds.tf in the store's folder.
func (s *Store) WorldFilePath() string { return s.worldPath() }

// TFWorld is a world as TinyFugue knows it (the record worlds.tf holds for it), without a
// password: what the client writes into another TinyFugue world file (SaveWorldLine).
func (s *Store) TFWorld(id string) (tfe.WorldInfo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorlds(false)
	for _, w := range s.worlds {
		if w.ID == id {
			t, ok := s.tf[TFWorldName(w.Name)]
			if !ok {
				t = tfWorld(w, "", "")
			}
			t.Password = ""
			return t, nil
		}
	}
	return tfe.WorldInfo{}, ErrNotFound
}

// FilePassword is the password worlds.tf holds for a world, which only wpmu writes there ("" for
// the client's own worlds, whose passwords are in the keychain).
func (s *Store) FilePassword(id string) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, w := range s.worlds {
		if w.ID == id {
			return s.tf[TFWorldName(w.Name)].Password
		}
	}
	return ""
}

// Validate normalises and checks a world (defaults tlsVerify, encoding, via).
func (w *World) Validate(defaultEncoding string) error {
	w.Name = strings.TrimSpace(w.Name)
	w.Host = strings.TrimSpace(w.Host)
	if w.Name == "" {
		return errors.New("world name is required")
	}
	if strings.EqualFold(TFWorldName(w.Name), "default") || strings.HasPrefix(w.Name, "(") {
		return fmt.Errorf("%q cannot be a world name", w.Name)
	}
	if w.Host == "" {
		return errors.New("host is required")
	}
	if w.Port < 1 || w.Port > 65535 {
		return fmt.Errorf("port %d out of range", w.Port)
	}
	for _, p := range w.Endpoints {
		ws := p.Kind == "ws" || p.Kind == "wss"
		if !ws && p.Kind != "tls" && p.Kind != "plain" {
			return fmt.Errorf("bad endpoint kind %q", p.Kind)
		}
		if p.Port < 0 || p.Port > 65535 || p.URL != "" && (!ws || !strings.HasPrefix(p.URL, p.Kind+"://")) {
			return fmt.Errorf("bad %s endpoint", p.Kind)
		}
	}
	switch w.Connect {
	case "", "auto", "tls", "wss", "plain", "ws":
	default:
		return fmt.Errorf("bad connect %q", w.Connect)
	}
	switch w.TLSVerify {
	case "", "verify":
		w.TLSVerify = "strict"
	case "strict", "pin", "insecure":
	default:
		return fmt.Errorf("bad tlsVerify %q", w.TLSVerify)
	}
	switch w.LocalEcho {
	case "", "on", "off":
	default:
		return fmt.Errorf("bad localEcho %q", w.LocalEcho)
	}
	for _, v := range []struct{ name, val string }{{"emoji", w.Emoji}, {"emojiType", w.EmojiType}} {
		switch v.val {
		case "", "on", "off":
		default:
			return fmt.Errorf("bad %s %q", v.name, v.val)
		}
	}
	switch w.Images {
	case "", "auto", "https", "off":
	default:
		return fmt.Errorf("bad images setting %q (auto, https or off)", w.Images)
	}
	for _, v := range []string{w.Mxp, w.Pueblo} {
		switch v {
		case "", "auto", "on", "off":
		default:
			return fmt.Errorf("bad protocol setting %q (auto, on or off)", v)
		}
	}
	for _, v := range []string{w.Lua, w.JS} {
		switch v {
		case "", "on", "off":
		default:
			return fmt.Errorf("bad language switch %q (on or off)", v)
		}
	}
	switch w.LuaMode {
	case "", "native", "mudlet":
	default:
		return fmt.Errorf("bad luaMode %q (native or mudlet)", w.LuaMode)
	}
	if err := validForceMudlet(w.LuaForceMudlet); err != nil {
		return err
	}
	if err := validCommands(w.AddonCommands); err != nil {
		return err
	}
	if err := validPush(w.MudletPush); err != nil {
		return err
	}
	if err := validOnOff(w.GameSignedInstall); err != nil {
		return err
	}
	if err := validPlace(w.UIPlace); err != nil {
		return err
	}
	if err := ValidWorldExt(w.Ext); err != nil {
		return err
	}
	if w.GameType == "auto" {
		w.GameType = ""
	}
	if !wsess.ValidGameType(w.GameType) { // the engine's kinds (session.GameKinds), other, or "" to detect
		return fmt.Errorf("bad gameType %q (known: %s)", w.GameType, wsess.GameTypeNames())
	}
	if w.Encoding == "" {
		w.Encoding = defaultEncoding
		if w.Encoding == "" {
			w.Encoding = EncodingAuto
		}
	}
	enc, err := normalizeEncoding(w.Encoding)
	if err != nil {
		return err
	}
	w.Encoding = enc
	if w.Via == "" {
		w.Via = "direct"
	}
	return nil
}

// SaveWorld creates (empty id) or replaces a world and returns it as stored.
// hasPassword is preserved from the stored copy: only SetHasPassword changes it.
func (s *Store) SaveWorld(w World) (World, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := w.fromAddress(); err != nil {
		return World{}, err
	}
	if err := w.Validate(s.cf.Settings.DefaultEncoding); err != nil {
		return World{}, err
	}
	// a per-world override is checked as it applies: the defaults, the global limits, the override
	if w.ScriptLimits != nil {
		if *w.ScriptLimits == (core.ScriptLimits{}) {
			w.ScriptLimits = nil
		} else if err := s.cf.Settings.ScriptLimits.WithDefaults().Merge(*w.ScriptLimits).Validate(); err != nil {
			return World{}, err
		}
	}
	_ = s.reloadWorlds(false)
	if w.ID == "" {
		w.ID = NewID()
	}
	w.Group = strings.TrimSpace(w.Group)
	if w.Group == "" {
		w.Group = DefaultGroup
	}
	name := TFWorldName(w.Name)
	idx := -1
	for i, old := range s.worlds {
		if old.ID == w.ID {
			idx = i
		} else if TFWorldName(old.Name) == name {
			return World{}, fmt.Errorf("there is already a world named %s", name)
		}
	}
	order := s.order()
	prev := tfe.WorldInfo{}
	if idx >= 0 {
		oldName := order[idx]
		prev = s.tf[oldName]
		// an edit that does not mention the extensions' values keeps them: they belong to the
		// extensions, installed or not, and only SetWorldExt removes one
		if w.Ext == nil && s.worlds[idx].Ext != nil {
			w.Ext = maps.Clone(s.worlds[idx].Ext)
		}
		if w.Login != nil && s.worlds[idx].Login != nil {
			w.Login.HasPassword = s.worlds[idx].Login.HasPassword
		} else if w.Login != nil {
			w.Login.HasPassword = false
		}
		// what the client learned or a form does not show is kept while the address is the same one, and
		// dropped with it when the address changes (a form hands the old address's back)
		was := s.worlds[idx]
		if !strings.EqualFold(was.Host, w.Host) || was.Port != w.Port {
			if slices.Equal(w.Endpoints, was.Endpoints) {
				w.Endpoints = nil
			}
			w.LastEndpoint, w.EncryptedSeen = "", false
		}
		if strings.EqualFold(was.Host, w.Host) {
			moved := was.Port != w.Port
			if w.Endpoints == nil && !moved {
				w.Endpoints = slices.Clone(was.Endpoints)
			}
			w.Connect = cmp.Or(w.Connect, was.Connect)
			if !moved {
				w.LastEndpoint = cmp.Or(w.LastEndpoint, was.LastEndpoint)
				w.EncryptedSeen = w.EncryptedSeen || was.EncryptedSeen
			}
		}
		delete(s.tf, oldName)
		delete(s.cf.Worlds, oldName)
		order[idx] = name
	} else {
		if w.Login != nil {
			w.Login.HasPassword = false
		}
		order = append(order, name)
	}
	w.Type = strings.TrimSpace(w.Type)
	if strings.ContainsAny(w.Type, " \t\"") {
		return World{}, fmt.Errorf("the world type %q may not contain spaces or quotes", w.Type)
	}
	t := tfWorld(w, w.Type, prev.Password)
	t.SrcHost, t.NoProxy, t.Echo = prev.SrcHost, prev.NoProxy, prev.Echo
	t.Charset, t.DefaultedCharset = prev.Charset, prev.DefaultedCharset
	// a form does not show these either: the link and the game type, shown name and -o options
	t.Link, t.Opts = prev.Link, maps.Clone(prev.Opts)
	t.MFile = strings.TrimSpace(w.MacrosFile) // TF's macro file field: wpmu's /addworld file, the same world
	s.tf[name] = t
	s.cf.Worlds[name] = cloneWorlds([]World{w})[0]
	if err := s.writeWorlds(order); err != nil {
		return World{}, err
	}
	return cloneWorlds([]World{w})[0], nil
}

// SetWorldExt stores one extension value of a world (nil removes it) without touching the rest of
// the record. The key is "<package id>.<field id>".
func (s *Store) SetWorldExt(id, key string, v any) error {
	s.mu.Lock()
	_ = s.reloadWorlds(false)
	var w World
	found := false
	for _, x := range s.worlds {
		if x.ID == id {
			w, found = cloneWorlds([]World{x})[0], true
		}
	}
	s.mu.Unlock()
	if !found {
		return ErrNotFound
	}
	ext := maps.Clone(w.Ext)
	if ext == nil {
		ext = map[string]any{}
	}
	if v == nil {
		delete(ext, key)
	} else {
		ext[key] = v
	}
	if len(ext) == 0 {
		ext = nil
	}
	w.Ext = ext
	_, err := s.SaveWorld(w)
	return err
}

// SeedWorlds saves the given worlds only on a first run (no world file and no client file yet).
// It reports whether it seeded.
func (s *Store) SeedWorlds(defs []World) (bool, error) {
	if fileExists(s.worldPath()) || fileExists(s.clientPath()) {
		return false, nil
	}
	s.mu.Lock()
	has := len(s.worlds) > 0
	s.mu.Unlock()
	if has {
		return false, nil
	}
	for _, w := range defs {
		if _, err := s.SaveWorld(w); err != nil {
			return false, err
		}
	}
	return len(defs) > 0, nil
}

// DeleteWorld removes a world.
func (s *Store) DeleteWorld(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorlds(false)
	order := s.order()
	for i, w := range s.worlds {
		if w.ID != id {
			continue
		}
		name := order[i]
		delete(s.tf, name)
		delete(s.cf.Worlds, name)
		return s.writeWorlds(append(order[:i:i], order[i+1:]...))
	}
	return ErrNotFound
}

// SetHasPassword records whether the keychain holds a password for the world.
func (s *Store) SetHasPassword(id string, has bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	_ = s.reloadWorlds(false)
	for _, w := range s.worlds {
		if w.ID != id {
			continue
		}
		name := TFWorldName(w.Name)
		if w.Login == nil {
			w.Login = &Login{Template: "connect {name} {password}"}
		} else {
			l := *w.Login
			w.Login = &l
		}
		w.Login.HasPassword = has
		s.cf.Worlds[name] = w
		return s.writeWorlds(s.order())
	}
	return ErrNotFound
}

// ---- settings ----------------------------------------------------------

// Settings returns the current settings.
func (s *Store) Settings() Settings {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cf.Settings
}

// SaveSettings validates and stores settings. Truecolor is always on.
func (s *Store) SaveSettings(in Settings) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	in.Truecolor = true
	in.ClientLabel = control.CleanName(in.ClientLabel)
	// Settings come back from the window after the load-time migration ran, so a theme chosen here is the user's
	// choice: keep it even when the window doesn't send the BrandTheme flag.
	in.BrandTheme = true
	in.migrate()
	in.clampCommandWindow()
	in.clampDialogSizes()
	if in.ScrollbackLines < 100 {
		return fmt.Errorf("scrollbackLines %d too small (min 100)", in.ScrollbackLines)
	}
	if in.FontSize < 6 || in.FontSize > 72 {
		return fmt.Errorf("fontSize %v out of range", in.FontSize)
	}
	if in.DefaultEncoding == "" {
		in.DefaultEncoding = EncodingAuto
	}
	enc, encErr := normalizeEncoding(in.DefaultEncoding)
	if encErr != nil {
		return fmt.Errorf("bad defaultEncoding %q", in.DefaultEncoding)
	}
	in.DefaultEncoding = enc
	if in.Theme == "" {
		return errors.New("theme is required")
	}
	switch in.TitleBar {
	case "", "system", "themed", "integrated":
	default:
		return fmt.Errorf("bad titleBar %q (system, themed or integrated)", in.TitleBar)
	}
	switch in.Images {
	case "", "auto", "https", "off":
	default:
		return fmt.Errorf("bad images setting %q (auto, https or off)", in.Images)
	}
	for _, v := range []string{in.Mxp, in.Pueblo} {
		switch v {
		case "", "auto", "on", "off":
		default:
			return fmt.Errorf("bad protocol setting %q (auto, on or off)", v)
		}
	}
	if err := validCommands(in.AddonCommands); err != nil {
		return err
	}
	switch in.PanelPackageName {
	case "", "always", "never":
	default:
		return fmt.Errorf("bad panelPackageName %q (always or never)", in.PanelPackageName)
	}
	if err := validPush(in.MudletPush); err != nil {
		return err
	}
	if err := validOnOff(in.GameSignedInstall); err != nil {
		return err
	}
	if err := validPlace(in.UIPlace); err != nil {
		return err
	}
	if err := in.ScriptLimits.WithDefaults().Validate(); err != nil {
		return err
	}
	switch in.ScriptErrors {
	case "":
		in.ScriptErrors = "output"
	case "output", "log", "both":
	default:
		return fmt.Errorf("bad scriptErrors %q (output, log or both)", in.ScriptErrors)
	}
	switch in.SpeechRoute {
	case "":
		in.SpeechRoute = "input"
	case "input", "send":
	default:
		return fmt.Errorf("bad speechRoute %q (input or send)", in.SpeechRoute)
	}
	if in.SpeechKey == "" {
		in.SpeechKey = "F8"
	}
	var err error
	if in.ScriptsDir, in.LibDirs, err = CleanScriptDirs(in.ScriptsDir, in.LibDirs); err != nil {
		return err
	}
	old := s.cf.Settings
	s.cf.Settings = in
	if err := s.saveClient(); err != nil {
		s.cf.Settings = old
		return err
	}
	return nil
}

// ---- squatters -----------------------------------------------------------

// Squatters returns a copy of the stored squatters.
func (s *Store) Squatters() []Squatter {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]Squatter(nil), s.cf.Squatters...)
}

// SaveSquatter adds or replaces a squatter (empty id = new).
func (s *Store) SaveSquatter(q Squatter) (Squatter, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if q.ID == "" {
		q.ID = NewID()
	}
	old := s.cf.Squatters
	next := append([]Squatter(nil), old...)
	replaced := false
	for i := range next {
		if next[i].ID == q.ID {
			next[i], replaced = q, true
		}
	}
	if !replaced {
		next = append(next, q)
	}
	s.cf.Squatters = next
	if err := s.saveClient(); err != nil {
		s.cf.Squatters = old
		return Squatter{}, err
	}
	return q, nil
}

// DeleteSquatter removes a squatter.
func (s *Store) DeleteSquatter(id string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	old := s.cf.Squatters
	next := make([]Squatter, 0, len(old))
	found := false
	for _, q := range old {
		if q.ID == id {
			found = true
			continue
		}
		next = append(next, q)
	}
	if !found {
		return ErrNotFound
	}
	s.cf.Squatters = next
	if err := s.saveClient(); err != nil {
		s.cf.Squatters = old
		return err
	}
	return nil
}

// ---- window --------------------------------------------------------------

// Window returns the saved window state (Valid=false if none).
func (s *Store) Window() Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cf.Window
}

// SaveWindow stores window geometry.
func (s *Store) SaveWindow(w Window) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Valid = w.Width > 0 && w.Height > 0
	old := s.cf.Window
	s.cf.Window = w
	if err := s.saveClient(); err != nil {
		s.cf.Window = old
		return err
	}
	return nil
}

// HelpWindow returns the help window's saved place (Valid=false if none).
func (s *Store) HelpWindow() Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cf.HelpWin
}

// SaveHelpWindow stores the help window's place.
func (s *Store) SaveHelpWindow(w Window) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Valid = w.Width > 0 && w.Height > 0
	old := s.cf.HelpWin
	s.cf.HelpWin = w
	if err := s.saveClient(); err != nil {
		s.cf.HelpWin = old
		return err
	}
	return nil
}

// ---- the file picker -------------------------------------------------------

// LastFolder returns the folder the file picker last used ("" if none or it vanished).
func (s *Store) LastFolder() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	f := s.cf.LastFolder
	if st, err := os.Stat(f); f == "" || err != nil || !st.IsDir() {
		return ""
	}
	return f
}

// SetLastFolder remembers the folder of the last file the user chose.
func (s *Store) SetLastFolder(dir string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.cf.LastFolder = dir
	return s.saveClient()
}

// validOnOff checks gameSignedInstall ("", on, off).
func validOnOff(v string) error {
	switch v {
	case "", "on", "off":
		return nil
	}
	return fmt.Errorf("bad gameSignedInstall %q (on or off)", v)
}

// validPush checks a policy for packages a game offers ("", never, ask, automatic).
func validPush(push string) error {
	switch push {
	case "", "never", "ask", "automatic":
	default:
		return fmt.Errorf("bad mudletPush %q (never, ask or automatic)", push)
	}
	return nil
}

func validPlace(v string) error {
	switch v {
	case "", "allow", "ask", "deny":
	default:
		return fmt.Errorf("bad uiPlace %q (allow, ask or deny)", v)
	}
	return nil
}

// DevToolsWindow is where the popped-out Developer Tools window was.
func (s *Store) DevToolsWindow() Window {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.cf.DevToolsWin
}

// SaveDevToolsWindow stores the Developer Tools window's place.
func (s *Store) SaveDevToolsWindow(w Window) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	w.Valid = w.Width > 0 && w.Height > 0
	old := s.cf.DevToolsWin
	s.cf.DevToolsWin = w
	if err := s.saveClient(); err != nil {
		s.cf.DevToolsWin = old
		return err
	}
	return nil
}

// validCommands checks an addon-commands policy: scopes user, installed, world; values allow, ask,
// deny or "" (follow the default).
func validCommands(m map[string]string) error {
	for k, v := range m {
		switch k {
		case "user", "installed", "world":
		default:
			return fmt.Errorf("bad addonCommands scope %q (user, installed or world)", k)
		}
		switch v {
		case "", "allow", "ask", "deny":
		default:
			return fmt.Errorf("bad addonCommands %s value %q (allow, ask or deny)", k, v)
		}
	}
	return nil
}

// validForceMudlet checks lua_force_mudlet: "all", or module names separated by commas (letters,
// digits, ".", "_", "-", "/").
func validForceMudlet(v string) error {
	if strings.TrimSpace(v) == "" || strings.EqualFold(strings.TrimSpace(v), "all") {
		return nil
	}
	for _, m := range strings.Split(v, ",") {
		m = strings.TrimSpace(m)
		if m == "" {
			continue
		}
		for _, r := range m {
			if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || strings.ContainsRune("._-/", r)) {
				return fmt.Errorf("bad luaForceMudlet %q (all, or module names separated by commas)", v)
			}
		}
	}
	return nil
}

// SeedDefaultWorlds gives a first start the worlds every new user gets (c/waypointmu/defaultworlds: Typhon
// Accords, a CobraMUSH game), through SeedWorlds: only a folder with no settings and no world list is
// seeded, and only once, so a user who deletes the world does not get it back. wpmu seeds the same
// worlds.tf, and the shared marker keeps either client from doing it twice.
func (s *Store) SeedDefaultWorlds() (bool, error) {
	if defaultworlds.Marked(s.dir) {
		return false, nil
	}
	var defs []World
	for _, d := range defaultworlds.Worlds {
		port, _ := strconv.Atoi(d.Port)
		defs = append(defs, World{Name: d.Name, Host: d.Host, Port: port, GameType: d.GameType})
	}
	ok, err := s.SeedWorlds(defs)
	if err != nil {
		return false, err
	}
	return ok, defaultworlds.Mark(s.dir)
}
