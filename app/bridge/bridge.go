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
	"fmt"
	"sort"

	"github.com/waypointmu/waypointmu/app"
	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/front/gui"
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
	svc     *app.Service
	methods map[string]func(json.RawMessage) (any, error)
}

// Start opens the worlds and settings in dataDir and starts the engine.
func Start(dataDir string, version string, secrets Secrets, listener Listener) (*Bridge, error) {
	cfg, err := config.Open(dataDir)
	if err != nil {
		return nil, fmt.Errorf("the settings could not be read: %w", err)
	}
	st := cfg.Settings()
	eng, err := engine.New(engine.Options{
		Emit: gui.EmitFunc(func(name string, data any) {
			b, err := json.Marshal(data)
			if err != nil {
				return
			}
			listener.Event(name, string(b))
		}),
		Version:    version,
		Variant:    "mobile",
		NoSystemRC: true,
		LocalEcho:  st.LocalEcho,
		EmojiType:  st.EmojiType,
		DataDir:    dataDir,
		HistoryDir: config.HistoryDir(dataDir),
		HistoryMax: func() int { return cfg.Settings().HistoryMax },
	})
	if err != nil {
		return nil, fmt.Errorf("the engine could not start: %w", err)
	}
	svc := app.NewService(eng, cfg, secrets)
	svc.ApplySettings()
	eng.Start()
	b := &Bridge{svc: svc}
	b.methods = b.table()
	return b, nil
}

// Close ends every connection.
func (b *Bridge) Close() { b.svc.Engine().Close() }

// Call runs one method. args is a JSON object of its arguments ("" for none). The answer is
// {"ok": value} or {"error": "what went wrong"}; Call itself never fails.
func (b *Bridge) Call(method string, args string) string {
	out := func(v any) string {
		s, err := json.Marshal(v)
		if err != nil {
			s, _ = json.Marshal(map[string]string{"error": err.Error()})
		}
		return string(s)
	}
	fn := b.methods[method]
	if fn == nil {
		return out(map[string]string{"error": fmt.Sprintf("%s is not available in this app", method)})
	}
	if args == "" {
		args = "{}"
	}
	v, err := fn(json.RawMessage(args))
	if err != nil {
		return out(map[string]string{"error": err.Error()})
	}
	return out(map[string]any{"ok": v})
}

// Methods lists what Call knows, sorted, as a JSON array.
func (b *Bridge) Methods() string {
	names := make([]string, 0, len(b.methods))
	for n := range b.methods {
		names = append(names, n)
	}
	sort.Strings(names)
	s, _ := json.Marshal(names)
	return string(s)
}

// take decodes a method's arguments and runs it.
func take[A any](fn func(A) (any, error)) func(json.RawMessage) (any, error) {
	return func(raw json.RawMessage) (any, error) {
		var a A
		if err := json.Unmarshal(raw, &a); err != nil {
			return nil, fmt.Errorf("the arguments could not be read: %w", err)
		}
		return fn(a)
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
		"listWorlds":  take(func(none) (any, error) { return s.Worlds(), nil }),
		"saveWorld":   take(func(w config.World) (any, error) { return s.SaveWorld(w) }),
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
