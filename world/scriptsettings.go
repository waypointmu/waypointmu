// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"errors"
	"fmt"
	"strings"
	"unicode"
)

// Script settings: what a script may read and change of its world's settings (wpmu.settings in
// Lua and JS, Mudlet's getConfig and setConfig; docs/design/03-go-client-api.md, "world: script
// settings").
//
// A script reads every setting of its world: the world's /worldset values, then the client's
// preferences in ScriptPrefs (TF variables; no other TF variable, as one may hold anything, a
// password included). It changes only
//
//   - its own namespace, names starting with ScriptSettingPrefix ("scriptvar_"), kept as /worldset
//     values of the world (saved with the others in worldsets.tf), and
//   - the few preferences in ScriptPrefs, which a player could change by typing a command anyway
//     and which grant nothing (kecho: whether typed lines are shown).
//
// Everything else is refused with ErrScriptDenied: script limits, permission decisions
// (commands_*), routes (via), lua_mode, mudlet_push, TLS and the rest are the player's, never a
// script's. Values a script writes are checked by CheckScriptValue: worldsets.tf is read back
// through TF's loader in wpmu, so a value must not be able to end the line or reach TF's
// substitution.

// ScriptSettingPrefix starts the setting names scripts own.
const ScriptSettingPrefix = "scriptvar_"

// MaxScriptValue is the longest value a script may store in a setting, in bytes.
const MaxScriptValue = 4096

// ScriptPrefs are the client preferences (TF variables) a script may read and change.
var ScriptPrefs = map[string]bool{"kecho": true}

// ErrScriptDenied is returned (wrapped) for a setting a script may not change.
var ErrScriptDenied = errors.New("scripts may not change this setting")

// ScriptCanWrite reports whether a script may change the setting name.
func ScriptCanWrite(name string) bool {
	if ScriptPrefs[name] {
		return true
	}
	// never a script limit, whatever names core adds later
	return strings.HasPrefix(name, ScriptSettingPrefix) && len(name) > len(ScriptSettingPrefix) && ValidSettingName(name) && !IsScriptLimit(name)
}

// CheckScriptWrite checks a script's change of setting name to value: the name must be one
// scripts may change (ScriptCanWrite) and the value safe to store (CheckScriptValue).
func CheckScriptWrite(name, value string) error {
	if !ValidSettingName(name) {
		return fmt.Errorf("%w: setting name %q", ErrInvalid, name)
	}
	if !ScriptCanWrite(name) {
		return fmt.Errorf("%w: %s (a script's own settings start with %q)", ErrScriptDenied, name, ScriptSettingPrefix)
	}
	return CheckScriptValue(value)
}

// CheckScriptValue checks a value a script stores: at most MaxScriptValue bytes, printable text
// without %, $ or \ (TF's substitution and escapes, as worldsets.tf is loaded through TF).
func CheckScriptValue(value string) error {
	if len(value) > MaxScriptValue {
		return fmt.Errorf("%w: value longer than %d bytes", ErrInvalid, MaxScriptValue)
	}
	for _, r := range value {
		if r == '%' || r == '$' || r == '\\' || !unicode.IsPrint(r) && r != ' ' {
			return fmt.Errorf("%w: value contains %q (settings hold printable text without %%, $ or \\)", ErrInvalid, r)
		}
	}
	return nil
}

// ScriptSettings are a client's settings as scripts reach them (wpmu.settings in Lua and JS):
// the world's /worldset values, then the client's preferences in ScriptPrefs (TF variables). The
// Lua binding (lua.SettingsHost) and the JS binding (js.Options.Settings) take the same value.
// Every method runs on the engine loop.
type ScriptSettings interface {
	// Setting reads one setting of world.
	Setting(world, name string) (value string, ok bool)
	// SetSetting changes one: a scriptvar_ name is a /worldset value of world (saved with the
	// others), a ScriptPrefs name the client's preference. It must refuse what CheckScriptWrite
	// refuses (the bindings check first as well).
	SetSetting(world, name, value string) error
	// UnsetSetting removes a scriptvar_ value of world (no error when there was none).
	UnsetSetting(world, name string) error
	// SettingNames lists world's /worldset names.
	SettingNames(world string) []string
}

// ReducedMotion is the player's reduced-motion setting for a world (reducedMotion in the world's
// settings: /worldset reducedMotion=on). Unset, or anything but on, 1, true or yes, is false.
// TODO: move it to the client's Preferences window once that window has the item; until then it is
// per-world, as the owner decided.
func ReducedMotion(s ScriptSettings, name string) bool {
	if s == nil {
		return false
	}
	v, ok := s.Setting(name, "reducedMotion")
	if !ok {
		return false
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "on", "1", "true", "yes":
		return true
	}
	return false
}
