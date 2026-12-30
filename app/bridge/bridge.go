// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package bridge is the door into the client for a shell that is not written in Go: the iOS and
// Android apps, through gomobile. It speaks strings and JSON only, which is what gomobile can carry.
//
//	b, err := bridge.Start(dataDir, "0.4.0", keychain, listener)
//	answer := b.Call("connect", `{"host":"example.org","port":4201}`)
//
// The method names and shapes are the UI's EngineAPI (waypointmu-ui-common, api/types.ts), so a
// shell's JavaScript engine adapter passes calls through. Events arrive at the Listener with the
// same names and payloads the desktop window gets.
package bridge

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"

	"github.com/waypointmu/waypointmu/app"
	"github.com/waypointmu/waypointmu/app/attach"
	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/app/errreport"
	"github.com/waypointmu/waypointmu/app/fsview"
	"github.com/waypointmu/waypointmu/app/notify"
	"github.com/waypointmu/waypointmu/app/relay"
	"github.com/waypointmu/waypointmu/app/userfiles"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
	"github.com/waypointmu/waypointmu/pkg/stdlib"
	"github.com/waypointmu/waypointmu/tfe"
)

// Listener receives the engine's events. It may be called from any goroutine.
type Listener interface {
	Event(name string, payloadJSON string)
}

// Secrets keeps game passwords for the shell: the Keychain on iOS, the Keystore on Android.
// It is app.Secrets, repeated here so gomobile generates it for this package.
type Secrets interface {
	Get(key string) (string, error)
	Set(key string, value string) error
	Delete(key string) error
}

// Bridge is one running client.
type Bridge struct {
	relay    *relay.Client
	own      *attach.Service // the player's own relays (attach.go)
	svc      *app.Service
	listener *guard
	reports  *errreport.Collector
	lines    chan gui.Line // game lines for the notification matcher
	done     chan struct{}
	closing  sync.Once
	rulesMu  sync.Mutex      // guards rules and muted
	muted    map[string]bool // sessions muted that have no saved world
	rules    notify.Rules
	// what the app runs on (Options.Platform, Options.Device)
	platform, device string
	// the two folders of the file area (files.go)
	dataDir, userDir string
	methods          map[string]func(json.RawMessage) (any, error)
}

// Options is what a shell may tell StartWith. DataDir and Version are Start's.
type Options struct {
	// DataDir holds the engine's own files: settings, worlds, pins, history, packages.
	DataDir string
	Version string
	// UserDir is the player's folder. With it, scripts see only that folder (as /home/waypoint)
	// and read-only /etc, /usr and /var under DataDir (app/fsview), and programs are refused. The
	// process's HOME, WPMU_HOME and working folder are set to match. Keep it apart from DataDir.
	// "" leaves scripts the whole file system, as on a desktop.
	UserDir string
	// SystemTree is the read-only tree that comes with the program, laid out as a system's:
	// etc/wpmu/mobile.rc (the startup file run before the player's) and
	// usr/local/share/waypointmu/libs (the packages the program carries). "" has neither.
	SystemTree string
	// LibDirs are folders of a script library that comes with the program (engine.Options).
	LibDirs []string
	// Platform and Device say what the app runs on, for wpmu.ui.chrome.info: "ios" or "android",
	// and "phone" or "tablet" (an iPad is ios, tablet). The page's setChromeInfo cannot change them.
	Platform, Device string
	// NoKeyboard says a phone or tablet starts with no hardware keyboard attached; "setKeyboard" follows it.
	NoKeyboard bool
	// OSVersion is the system's version and ReportURL the site's REST base for anonymous error
	// reports (app/errreport). With no ReportURL reports are queued and not sent.
	OSVersion, ReportURL string
	// SafeMode starts with no startup files, packages or scripts, and connects nothing by itself:
	// the way out of a start that failed or never finished. The world list and settings work.
	SafeMode bool
	// Remote carries out the player's /remote, for development builds only; nil in a release.
	Remote func(tab, verb string)
}

// Start opens the worlds and settings in dataDir and starts the engine.
func Start(dataDir string, version string, secrets Secrets, listener Listener) (*Bridge, error) {
	return StartWith(Options{DataDir: dataDir, Version: version}, secrets, listener)
}

// StartWith is Start with more to say.
func StartWith(o Options, secrets Secrets, to Listener) (*Bridge, error) {
	listener := &guard{to: to}
	var files *fsview.Views
	home := ""
	if o.UserDir != "" {
		var err error
		if files, err = fsview.New(fsview.Layout{SystemDir: o.DataDir, UserDir: o.UserDir}); err != nil {
			return nil, fmt.Errorf("the file folders could not be opened: %w", err)
		}
		home = files.UserDir()
		for k, v := range map[string]string{"HOME": home, "WPMU_HOME": o.DataDir} {
			if err := os.Setenv(k, v); err != nil {
				return nil, err
			}
		}
		// relative names that the interpreter opens itself (/log, tfopen) are the player's
		if err := os.Chdir(home); err != nil {
			return nil, fmt.Errorf("the file folders could not be opened: %w", err)
		}
	}
	followContainer(o.DataDir)
	// configuration an import left waiting, before anything reads it
	if err := userfiles.ApplyPending(o.DataDir); err != nil {
		return nil, fmt.Errorf("the imported settings could not be put in place: %w", err)
	}
	cfg, err := config.Open(o.DataDir)
	if err != nil {
		return nil, fmt.Errorf("the settings could not be read: %w", err)
	}
	st := cfg.Settings()
	b := &Bridge{listener: listener, muted: map[string]bool{}, platform: o.Platform, device: o.Device,
		lines: make(chan gui.Line, 1000), done: make(chan struct{}),
		dataDir: o.DataDir, userDir: home,
		reports: errreport.New(errreport.Options{Dir: filepath.Join(o.DataDir, "reports"), URL: o.ReportURL,
			Version: o.Version, OS: o.Platform, OSVersion: o.OSVersion, Device: o.Device})}
	loader, err := systemTree(o.SystemTree, o.DataDir)
	if err != nil {
		return nil, fmt.Errorf("the program's own files could not be put in place: %w", err)
	}
	rc, logs := "", ""
	if home != "" {
		logs = "~/logs"
		if err := os.MkdirAll(filepath.Join(home, "logs"), 0o700); err != nil {
			return nil, fmt.Errorf("the file folders could not be opened: %w", err)
		}
		rc = filepath.Join(home, ".mobile.wpmurc")
		// builds before this name wrote ~/.wpmurc: what the player put there comes along
		if _, err := os.Stat(rc); errors.Is(err, os.ErrNotExist) {
			_ = os.Rename(filepath.Join(home, ".wpmurc"), rc)
		}
	}
	emit := func(name string, data any) {
		b.watch(name, data)
		out, err := json.Marshal(data)
		if err != nil {
			return
		}
		listener.Event(name, string(out))
	}
	b.relay = relay.New(relay.Options{Dir: o.DataDir, Version: o.Version, Platform: o.Platform})
	eng, err := engine.New(engine.Options{
		NoKeyboard: o.NoKeyboard,
		Relay: b.relay,
		// the game goes on while the phone has this application killed: the last lines and the
		// place in the game are kept
		ResumeDir: filepath.Join(o.DataDir, "relayback"),
		Via:       savedVia(cfg),
		// the phone has no TF library, so TinyFugue's own login is not defined
		DefaultLogin: "connect {name} {password}",
		ScriptError: func(lang, pkg, text string) {
			b.reports.Add(errreport.Error{Kind: errreport.Script, Lang: lang, Package: pkg, Message: text})
		},
		Emit:         gui.EmitFunc(emit),
		Version:      o.Version,
		Variant:      "mobile",
		Mode:         boot.Mode{Safe: o.SafeMode},
		NoSystemRC:   true,
		SystemLoader: loader,
		VerboseStart: st.VerboseStartup,
		LibDirs:      o.LibDirs,
		LogDir:       logs,
		Managed:      managed(o.SystemTree),
		RCFile:       rc,
		Screens:      true, // the page frames a package's own web page, sandboxed (screenPage)
		Clipboard:    phoneClipboard{listener},
		LocalEcho:    st.LocalEcho,
		EmojiType:    st.EmojiType,
		DataDir:      o.DataDir,
		Home:         home,
		Files:        files,
		Remote:       o.Remote,
		PermFile:     filepath.Join(o.DataDir, "client-grants.json"),
		Worlds:       func() []tfe.WorldInfo { return tfWorlds(cfg) },
		SavedWorldID: savedWorldID(cfg),
		HistoryDir:   config.HistoryDir(o.DataDir),
		HistoryMax:   func() int { return cfg.Settings().HistoryMax },
	})
	if err != nil {
		return nil, fmt.Errorf("the engine could not start: %w", err)
	}
	eng.SetWorldRecords(phoneWorlds{cfg}) // wpmu.worlds: the saved worlds (worlds.go)
	svc := app.NewService(eng, cfg, secrets)
	svc.ApplySettings()
	eng.Start()
	b.svc = svc
	b.rules, _ = notify.Load(b.rulesPath())
	go b.matchLines()
	if o.Platform != "" {
		b.setChrome(js.ChromeInfo{})
	}
	b.methods = b.table()
	for _, more := range []map[string]func(json.RawMessage) (any, error){b.setA(), b.reporting(), b.widgets(), b.hooks(), b.relayMethods(), b.files(), b.library(), b.diagnostics()} {
		for name, fn := range more {
			b.methods[name] = fn
		}
	}
	b.startAttach(cfg, secrets, o, emit)
	b.ownMethods(b.methods)
	return b, nil
}

// setChrome gives the engine the page's chrome with the shell's platform and device over it.
func (b *Bridge) setChrome(i js.ChromeInfo) {
	if b.platform != "" {
		i.Platform = b.platform
	}
	if b.device != "" {
		i.Device = b.device
	}
	if i.TitleBar == "" {
		i.TitleBar = "none"
	}
	if i.MenuStyle == "" {
		i.MenuStyle = "native"
	}
	if i.WidthClass == "" {
		i.WidthClass = "narrow"
		if i.Device == "tablet" {
			i.WidthClass = "medium"
		}
	}
	b.svc.Engine().SetChromeInfo(i)
}

// tfWorlds are the saved worlds as TinyFugue defines them, so /connect knows them.
func tfWorlds(cfg *config.Store) []tfe.WorldInfo {
	var out []tfe.WorldInfo
	for _, w := range cfg.Worlds() {
		t := tfe.WorldInfo{Name: config.TFWorldName(w.Name), Type: w.Type, Host: w.Host, Port: strconv.Itoa(w.Port), SSL: w.TLS, Password: cfg.FilePassword(w.ID), Charset: w.Encoding}
		if w.Login != nil {
			t.Character = w.Login.CharName
		}
		out = append(out, t)
	}
	return out
}

// savedWorldID names the saved world an open world is: the one at its address, else by name.
func savedWorldID(cfg *config.Store) func(name, host string, port int) string {
	return func(name, host string, port int) string {
		var hit []config.World
		for _, w := range cfg.Worlds() {
			if w.Port == port && strings.EqualFold(w.Host, host) {
				hit = append(hit, w)
			}
		}
		if len(hit) == 1 {
			return hit[0].ID
		}
		for _, w := range hit {
			if name != "" && (strings.EqualFold(w.Name, name) || strings.HasPrefix(strings.ToLower(name), strings.ToLower(w.Name)+" @")) {
				return w.ID
			}
		}
		return ""
	}
}

type none struct{}

type session struct {
	Session string `json:"session"`
}

type text struct {
	Session string `json:"session"`
	Text    string `json:"text"`
}

type id struct {
	ID string `json:"id"`
}

func (b *Bridge) table() map[string]func(json.RawMessage) (any, error) {
	s, e := b.svc, b.svc.Engine()
	return map[string]func(json.RawMessage) (any, error){
		// sessions
		"listSessions": take(func(none) (any, error) { return s.Sessions(), nil }),
		"connect":      take(func(t app.ConnectTarget) (any, error) { return s.Connect(t) }),
		"disconnect":   take(func(a session) (any, error) { return nil, s.Disconnect(a.Session) }),
		"dismiss":      take(func(a session) (any, error) { return nil, s.Dismiss(a.Session) }),
		"foreground":   take(func(a session) (any, error) { s.Foreground(a.Session); return nil, nil }),
		"renameSession": take(func(a struct {
			Session string `json:"session"`
			Name    string `json:"name"`
		}) (any, error) {
			return nil, s.RenameSession(a.Session, a.Name)
		}),

		// text in and out
		"input":      take(func(a text) (any, error) { s.Input(a.Session, a.Text, false); return nil, nil }),
		"inputTyped": take(func(a text) (any, error) { s.Input(a.Session, a.Text, true); return nil, nil }),
		"inputModes": take(func(a session) (any, error) { return s.InputModes(a.Session), nil }),
		"inputMode": take(func(a struct {
			Session  string `json:"session"`
			Text     string `json:"text"`
			ByPlayer bool   `json:"byPlayer"`
			engine.ModeLine
		}) (any, error) {
			return nil, s.InputMode(a.Session, a.Text, a.ModeLine, a.ByPlayer)
		}),
		"inputText": take(func(a text) (any, error) { s.InputText(a.Session, a.Text); return nil, nil }),
		"resize": take(func(a struct {
			Session    string `json:"session"`
			Cols, Rows int
		}) (any, error) {
			s.Resize(a.Session, a.Cols, a.Rows)
			return nil, nil
		}),
		"scrollback": take(func(a struct {
			Session   string `json:"session"`
			BeforeSeq int    `json:"beforeSeq"`
			Limit     int    `json:"limit"`
		}) (any, error) {
			return s.Scrollback(a.Session, a.BeforeSeq, a.Limit), nil
		}),
		"consoleLines": take(func(a struct {
			AfterSeq int `json:"afterSeq"`
		}) (any, error) {
			return s.ConsoleLines(a.AfterSeq), nil
		}),
		"ack": take(func(a struct {
			Session string `json:"session"`
			Seq     int    `json:"seq"`
		}) (any, error) {
			s.Ack(a.Session, a.Seq)
			return nil, nil
		}),

		// worlds
		"listWorlds": take(func(none) (any, error) { return s.Worlds(), nil }),
		"saveWorld": take(func(w config.World) (any, error) {
			if w.ID == "" && w.Connect == "" && !w.TLS && w.RelayWorld == "" {
				w.Connect = "auto" // a new world finds out about TLS itself and keeps what worked
			}
			return s.SaveWorld(w)
		}),
		"setKeyboard": take(func(a struct {
			Attached bool `json:"attached"`
		}) (any, error) {
			e.SetKeyboard(a.Attached)
			return nil, nil
		}),
		"allowPlain": take(func(a struct {
			Session string `json:"session"`
			Answer  string `json:"answer"`
		}) (any, error) {
			return s.AllowPlain(a.Session, a.Answer)
		}),
		"deleteWorld": take(func(a id) (any, error) { return nil, s.DeleteWorld(a.ID) }),
		"setWorldPassword": take(func(a struct {
			ID       string `json:"id"`
			Password string `json:"password"`
		}) (any, error) {
			return nil, s.SetWorldPassword(a.ID, a.Password)
		}),

		// settings
		"getSettings":  take(func(none) (any, error) { return s.Settings(), nil }),
		"saveSettings": take(func(st config.Settings) (any, error) { return nil, s.SaveSettings(st) }),

		// packages' screens and widgets
		"screens": take(func(none) (any, error) { return e.Screens(), nil }),
		"gplusState": take(func(a session) (any, error) {
			return e.GplusState(a.Session)
		}),
		"gplusWindow": take(func(a struct {
			ReducedMotion bool `json:"reducedMotion"`
		}) (any, error) {
			return nil, e.GplusWindow(a.ReducedMotion)
		}),

		// permission questions from scripts and packages
		"pendingPermissions": take(func(none) (any, error) { return e.PendingPermissions(), nil }),
		"grants":             take(func(none) (any, error) { return e.Grants(), nil }),
	}
}

// systemTree takes in the program's own tree: its packages are offered to the engine where they lie
// (WPMU_SHIPPED), and its startup file is copied into the data folder's etc, which scripts read as
// /etc and cannot write. It answers that copy, made anew at every start; "" when there is none.
func systemTree(tree, dataDir string) (string, error) {
	if tree == "" {
		return "", nil
	}
	if err := os.Setenv("WPMU_SHIPPED", filepath.Join(tree, "usr", "local", "share", "waypointmu", "libs")); err != nil {
		return "", err
	}
	text, err := os.ReadFile(filepath.Join(tree, "etc", "wpmu", "mobile.rc"))
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	to := filepath.Join(dataDir, "etc", "wpmu", "mobile.rc")
	if err := os.MkdirAll(filepath.Dir(to), 0o700); err != nil {
		return "", err
	}
	return to, os.WriteFile(to, text, 0o600)
}

// managed is the system libraries that are part of the app and pinned to it, as in the web client:
// cairn-gtf as the app carries it, and cairn for Lua and JavaScript as the engine does.
func managed(tree string) func(string) (string, bool) {
	if tree == "" {
		return nil
	}
	set := map[string]string{}
	for _, p := range pkg.ReadShipped() {
		if path.Base(p.ID) == "cairn-gtf" {
			set[p.ID] = p.Version
		}
	}
	for lang, src := range stdlib.Sources {
		set["cairn-"+lang] = src.Version
	}
	return mpkg.ManagedSet(set)
}
