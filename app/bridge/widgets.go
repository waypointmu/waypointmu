// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/widgetset"
)

// The player's own widgets and the mute of one world, under the UI's EngineAPI names.
// userwidgets-changed and sound-mute are the events the page listens for.

type soundMute struct {
	Session string `json:"session"`
	Muted   string `json:"muted"` // "global", "world" or ""
}

// muteState is what mutes a session's sound: the global setting, its world's (saved, or for this
// connection), or nothing.
func (b *Bridge) muteState(session string) string {
	if b.svc.Config().Settings().SoundMuted {
		return "global"
	}
	for _, s := range b.svc.Sessions() {
		if s.ID != session || s.WorldID == "" {
			continue
		}
		if w, err := b.svc.Config().World(s.WorldID); err == nil {
			if w.SoundMuted {
				return "world"
			}
			return ""
		}
	}
	b.rulesMu.Lock()
	defer b.rulesMu.Unlock()
	if b.muted[session] {
		return "world"
	}
	return ""
}

func (b *Bridge) setWorldMuted(session string, muted bool) error {
	saved := false
	for _, s := range b.svc.Sessions() {
		if s.ID != session || s.WorldID == "" {
			continue
		}
		if w, err := b.svc.Config().World(s.WorldID); err == nil {
			w.SoundMuted, saved = muted, true
			if _, err := b.svc.SaveWorld(w); err != nil {
				return err
			}
		}
	}
	if !saved {
		b.rulesMu.Lock()
		b.muted[session] = muted
		b.rulesMu.Unlock()
	}
	out, err := json.Marshal(soundMute{session, b.muteState(session)})
	if err == nil {
		b.listener.Event("sound-mute", string(out))
	}
	return nil
}

func (b *Bridge) widgets() map[string]func(json.RawMessage) (any, error) {
	e := b.svc.Engine()
	type widget struct {
		World string `json:"world"`
		ID    string `json:"id"`
		On    bool   `json:"on"`
		All   bool   `json:"all"`
		Mode  string `json:"mode"`
		Lang  string `json:"lang"`
	}
	type file struct {
		Path string `json:"path"`
		Text string `json:"text"`
	}
	return map[string]func(json.RawMessage) (any, error){
		"userWidgets": take(func(a widget) (any, error) { return e.UserWidgetList(a.World) }),
		"userWidgetSave": take(func(a struct {
			Def       widgetset.Def `json:"def"`
			Replacing string        `json:"replacing"`
		}) (any, error) {
			return nil, e.UserWidgetSave(a.Def, a.Replacing)
		}),
		"userWidgetDelete":        take(func(a widget) (any, error) { return nil, e.UserWidgetDelete(a.ID) }),
		"userWidgetApplyDefaults": take(func(a widget) (any, error) { return nil, e.UserWidgetApplyDefaults(a.ID) }),
		"userWidgetKeepMine":      take(func(a widget) (any, error) { return nil, e.UserWidgetKeepMine(a.ID) }),
		"userWidgetSetDefault":    take(func(a widget) (any, error) { return e.UserWidgetSetDefault(a.ID, a.On) }),
		"userWidgetSwitch":        take(func(a widget) (any, error) { return e.UserWidgetSwitch(a.World, a.ID, a.On, a.All) }),
		"userWidgetImmersive":     take(func(a widget) (any, error) { return nil, e.UserWidgetImmersive(a.World, a.ID, a.Mode) }),
		"userWidgetNewScript":     take(func(a widget) (any, error) { return e.UserWidgetNewScript(a.ID, a.Lang) }),
		"userWidgetScriptRead":    take(func(a file) (any, error) { return e.UserWidgetScriptRead(a.Path) }),
		"userWidgetScriptSave":    take(func(a file) (any, error) { return nil, e.UserWidgetScriptSave(a.Path, a.Text) }),
		"setWorldSoundMuted": take(func(a struct {
			Session string `json:"session"`
			Muted   bool   `json:"muted"`
		}) (any, error) {
			return nil, b.setWorldMuted(a.Session, a.Muted)
		}),
		// the fields extensions add to a world's dialog, with a select's options resolved for the
		// world being edited ("" for a new one); values are the world's ext["<key>"]
		"worldFields": take(func(a widget) (any, error) {
			name := a.World
			if name != "" {
				name = config.TFWorldName(name)
			}
			return e.WorldFieldsFor(name), nil
		}),
		"soundMuteState": take(func(a session) (any, error) { return b.muteState(a.Session), nil }),
	}
}
