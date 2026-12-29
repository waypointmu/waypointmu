// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"path/filepath"
	"strings"

	"github.com/waypointmu/waypointmu/app/errreport"
	"github.com/waypointmu/waypointmu/app/notify"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/pkg/mpkg"
)

// notice is the "notify" event: a line from a game worth telling the player about. The shell
// decides whether to show it (the app in the back, not this tab). Text is for a notification on this
// device only; a push through anyone's server carries no message text.
type notice struct {
	notify.Hit
	Session string `json:"session"`
	World   string `json:"world"`
	Seq     uint64 `json:"seq"`
	Text    string `json:"text"`
}

// watch looks at what the engine emits. It runs on the engine's goroutine: it may not call into
// the engine.
func (b *Bridge) watch(name string, data any) {
	switch v := data.(type) {
	case gui.Lines:
		if name != gui.EvLines {
			return
		}
		for _, l := range v {
			if l.Kind != gui.KindGame || l.Session == "" || l.Replay { // old news is not told
				continue
			}
			select {
			case b.lines <- l:
			default: // a flood: these are not told
			}
		}
	case mpkg.StepEvent:
		if v.Step == mpkg.StepFailed {
			id := v.ID
			if id == "" {
				id = v.Arg
			}
			b.reports.Add(errreport.Error{Kind: errreport.Install, Package: id, Version: v.Version, Message: v.Error})
		}
	}
}

// matchLines tells the player's notification matches until the bridge is closed.
func (b *Bridge) matchLines() {
	for {
		select {
		case <-b.done:
			return
		case l := <-b.lines:
			var sb strings.Builder
			for _, s := range l.Spans {
				sb.WriteString(s.S)
			}
			world, names := b.who(l.Session)
			b.rulesMu.Lock()
			rules := b.rules
			b.rulesMu.Unlock()
			if hit, ok := rules.Match(sb.String(), names); ok {
				out, err := json.Marshal(notice{Hit: hit, Session: l.Session, World: world, Seq: l.Seq, Text: sb.String()})
				if err == nil {
					b.listener.Event("notify", string(out))
				}
			}
		}
	}
}

// who is a session's world and the player's character there.
func (b *Bridge) who(session string) (world string, names []string) {
	for _, s := range b.svc.Sessions() {
		if s.ID != session {
			continue
		}
		for _, w := range b.svc.Config().Worlds() {
			if w.ID == s.WorldID && w.Login != nil {
				names = append(names, w.Login.CharName)
			}
		}
		return s.Name, names
	}
	return "", nil
}

func (b *Bridge) rulesPath() string { return filepath.Join(b.svc.Config().Dir(), "notify.json") }

func (b *Bridge) reporting() map[string]func(json.RawMessage) (any, error) {
	return map[string]func(json.RawMessage) (any, error){
		"notifyRules": take(func(none) (any, error) {
			b.rulesMu.Lock()
			defer b.rulesMu.Unlock()
			return b.rules, nil
		}),
		"setNotifyRules": take(func(r notify.Rules) (any, error) {
			if r.Words == nil {
				r.Words = []string{}
			}
			b.rulesMu.Lock()
			defer b.rulesMu.Unlock()
			if err := notify.Save(b.rulesPath(), r); err != nil {
				return nil, err
			}
			b.rules = r
			return nil, nil
		}),
		// shells hand in crashes and hangs, the page its web view's errors
		"reportError":    take(func(e errreport.Error) (any, error) { b.reports.Add(e); return nil, nil }),
		"errorReporting": take(func(none) (any, error) { return b.reports.Enabled(), nil }),
		"setErrorReporting": take(func(a struct {
			On bool `json:"on"`
		}) (any, error) {
			return nil, b.reports.SetEnabled(a.On)
		}),
	}
}
