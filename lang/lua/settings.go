// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import "github.com/waypointmu/waypointmu/world"

// SettingsHost is the optional part of the Host behind wpmu.settings: the world's settings
// (world.ScriptSettings: its /worldset values, then the client's preferences in
// world.ScriptPrefs, which are TF variables). Scripts read every one and change only those
// world.ScriptCanWrite allows (their own "scriptvar_" names and world.ScriptPrefs); the runtime
// checks that before calling SetSetting or UnsetSetting, and the host checks again. A host
// without it gives scripts a wpmu.settings that answers nil and "settings are not available in
// this client".
type SettingsHost interface {
	world.ScriptSettings
}

// Settings is the host's settings, nil when it has none (the Mudlet layer's getConfig and
// setConfig use it).
func (r *Runtime) Settings() SettingsHost {
	if sh, ok := r.host.(SettingsHost); ok {
		return sh
	}
	return nil
}
