// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"maps"
	"path/filepath"
	"slices"

	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/trigger"
	"github.com/waypointmu/waypointmu/world"
)

// scriptinput.go gives scripts each world's input box and the world's settings (wpmu.input and
// wpmu.settings in Lua and JS, Mudlet's command-line functions and getConfig/setConfig;
// waypointmu docs/design/03-go-client-api.md, "The input line" and "Script settings").
//
// The input box lives in the window: it reports what is typed (InputText, on every change) and the
// engine keeps that per world, so a script reads it on the loop without asking the window. A
// script's change goes to the window as the "input-set" event ({session, text, select}). While
// the game asks for hidden input (local echo off: a password) the text is never readable.
//
// The settings are the world's own values in the data folder's worldsets-client.tf (the
// WaypointMU Client keeps no /worldset file of its own otherwise; wpmu's worldsets.tf is wpmu's)
// and the preferences in world.ScriptPrefs (TF variables).

// guiInput is one world's input box as the engine knows it.
type guiInput struct {
	text string
	comp head.Completions
}

func (e *Engine) inputOf(w string) *guiInput {
	if e.inputs == nil {
		e.inputs = map[string]*guiInput{}
	}
	in := e.inputs[w]
	if in == nil {
		in = &guiInput{}
		e.inputs[w] = in
	}
	return in
}

// secretTyping reports that what is typed in world w must reach no script: the game has hidden the typing (it
// echoes: a password), or the line is a login or password command.
func (e *Engine) secretTyping(w, text string) bool {
	return !e.in.LocalEcho(w) || trigger.SecretLine(text, e.secretWords[w])
}

// gameSecrets takes a game's Client.Secrets message, {"commands": ["auth"]}: more first words whose lines are
// secret. A game can only add to them.
func (e *Engine) gameSecrets(w, raw string) {
	var m struct {
		Commands []string `json:"commands"`
	}
	if json.Unmarshal([]byte(raw), &m) != nil {
		return
	}
	if e.secretWords == nil {
		e.secretWords = map[string][]string{}
	}
	for _, c := range m.Commands {
		if len(e.secretWords[w]) < 64 && !slices.Contains(e.secretWords[w], c) {
			e.secretWords[w] = append(e.secretWords[w], c)
		}
	}
}

// InputText records what the input box of session id holds now (the window calls it on every
// change).
func (e *Engine) InputText(id, text string) {
	_ = e.Do(func() { e.inputOf(id).text = text })
}

// engineInput is head.InputLine over the window's input boxes.
type engineInput struct{ e *Engine }

func (t engineInput) InputText(w string) string {
	text := t.e.inputOf(w).text
	if t.e.secretTyping(w, text) {
		return ""
	}
	return text
}

func (t engineInput) set(w, text string, sel bool) {
	t.e.inputOf(w).text = text
	t.e.emitOnce(w, "input-set", map[string]any{"session": w, "text": text, "select": sel})
}

func (t engineInput) SetInputText(w, text string)    { t.set(w, text, false) }
func (t engineInput) AppendInputText(w, text string) { t.set(w, t.e.inputOf(w).text+text, false) }
func (t engineInput) SelectInputText(w string)       { t.set(w, t.e.inputOf(w).text, true) }
func (t engineInput) Completions(w string) *head.Completions {
	return &t.e.inputOf(w).comp
}

// scriptSettings is world.ScriptSettings over the client's world settings file and the
// preferences in world.ScriptPrefs.
type scriptSettings struct{ e *Engine }

const scriptSettingsFile = "worldsets-client.tf"

func (s scriptSettings) book() *world.Book {
	if s.e.wsets == nil {
		s.e.wsets = world.NewBook(world.Options{})
		if s.e.data != "" {
			_ = s.e.wsets.LoadSettings(filepath.Join(s.e.data, scriptSettingsFile)) // none yet is fine
		}
	}
	return s.e.wsets
}

func (s scriptSettings) save() {
	if s.e.data != "" {
		if err := s.book().SaveSettings(filepath.Join(s.e.data, scriptSettingsFile)); err != nil {
			s.e.echo("% " + scriptSettingsFile + ": " + err.Error())
		}
	}
}

func (s scriptSettings) Setting(w, name string) (string, bool) {
	if v, ok := s.book().Setting(w, name); ok {
		return v, true
	}
	if world.ScriptPrefs[name] {
		if v := s.e.in.Var(name); v != "" {
			return v, true
		}
	}
	return "", false
}

func (s scriptSettings) SetSetting(w, name, value string) error {
	if err := world.CheckScriptWrite(name, value); err != nil {
		return err
	}
	if world.ScriptPrefs[name] {
		s.e.in.SetVar(name, value)
		return nil
	}
	if err := s.book().Set(w, name, value); err != nil {
		return err
	}
	s.save()
	return nil
}

func (s scriptSettings) UnsetSetting(w, name string) error {
	if err := world.CheckScriptWrite(name, ""); err != nil {
		return err
	}
	if s.book().Unset(w, name) {
		s.save()
	}
	return nil
}

func (s scriptSettings) SettingNames(w string) []string {
	return slices.Sorted(maps.Keys(s.book().WorldSettings(w)))
}

// lua.SettingsHost and lua.InputHost on the Lua host.

func (h luaHost) Setting(w, name string) (string, bool) { return scriptSettings{h.e}.Setting(w, name) }
func (h luaHost) SetSetting(w, name, value string) error {
	return scriptSettings{h.e}.SetSetting(w, name, value)
}
func (h luaHost) UnsetSetting(w, name string) error { return scriptSettings{h.e}.UnsetSetting(w, name) }
func (h luaHost) SettingNames(w string) []string    { return scriptSettings{h.e}.SettingNames(w) }
func (h luaHost) InputLine() head.InputLine         { return engineInput{h.e} }
