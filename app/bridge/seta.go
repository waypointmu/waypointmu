// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/app/engine"
	"github.com/waypointmu/waypointmu/app/themes"
	"github.com/waypointmu/waypointmu/emoji"
	"github.com/waypointmu/waypointmu/front/gui"
	"github.com/waypointmu/waypointmu/lang/js"
	"github.com/waypointmu/waypointmu/ui"
)

// Set A: what a client needs to be usable. The names and argument names are the UI's EngineAPI
// as the phone page sends it (waypointmu-mobile app/src/engine/bridgeMethods.ts).

type searchHit struct {
	Seq     uint64 `json:"seq"`
	Preview string `json:"preview"`
}

type worldPin struct {
	Fingerprint string `json:"fingerprint"`
	Host        string `json:"host,omitempty"`
	Port        string `json:"port,omitempty"`
	Added       int64  `json:"added,omitempty"` // ms since the epoch
}

type intAnswer struct {
	ID     int    `json:"id"`
	Answer string `json:"answer"`
}

// maxSearchHits bounds what one search answers, newest kept.
const maxSearchHits = 500

func (b *Bridge) themes() *themes.Manager {
	cfg := b.svc.Config()
	if d := config.ExpandPath(cfg.Settings().ThemesDir); d != "" {
		return themes.New(d)
	}
	return themes.New(filepath.Join(cfg.Dir(), "themes"))
}

// search finds query in a session's scrollback, oldest first.
func (b *Bridge) search(id, query string, isRegex, caseSensitive bool) ([]searchHit, error) {
	out := []searchHit{}
	if query == "" {
		return out, nil
	}
	if !isRegex {
		query = regexp.QuoteMeta(query)
	}
	if !caseSensitive {
		query = "(?i)" + query
	}
	re, err := regexp.Compile(query)
	if err != nil {
		return nil, errors.New("that is not a regular expression: " + err.Error())
	}
	for _, l := range b.svc.Engine().Scrollback(id, 0, 1<<30) {
		var sb strings.Builder
		for _, s := range l.Spans {
			sb.WriteString(s.S)
		}
		text := sb.String()
		if re.MatchString(text) {
			if r := []rune(text); len(r) > 200 {
				text = string(r[:200])
			}
			out = append(out, searchHit{uint64(l.Seq), text})
		}
	}
	if len(out) > maxSearchHits {
		out = out[len(out)-maxSearchHits:]
	}
	return out, nil
}

func (b *Bridge) worldName(worldID string) (string, error) {
	w, err := b.svc.Config().World(worldID)
	if err != nil {
		return "", err
	}
	return config.TFWorldName(w.Name), nil
}

func (b *Bridge) setA() map[string]func(json.RawMessage) (any, error) {
	s, e := b.svc, b.svc.Engine()
	themesChanged := func() { b.listener.Event("themes-changed", "{}") }
	return map[string]func(json.RawMessage) (any, error){
		"reconnect": take(func(a session) (any, error) { return e.Reconnect(a.Session) }),

		// questions for the player
		"answerPermission": take(func(a intAnswer) (any, error) { return nil, e.AnswerPermission(a.ID, a.Answer) }),
		"revokeGrant":      take(func(g engine.GrantInfo) (any, error) { return nil, e.RevokeGrant(g) }),
		"pendingPrompts":   take(func(none) (any, error) { return e.PendingPrompts(), nil }),
		"answerPrompt": take(func(a struct {
			ID   int    `json:"id"`
			OK   bool   `json:"ok"`
			Text string `json:"text"`
		}) (any, error) {
			return nil, e.AnswerPrompt(a.ID, a.OK, a.Text)
		}),
		"pendingQuestions": take(func(none) (any, error) {
			type question struct {
				engine.AskQuestion
				Details []string `json:"details"` // a list, also when there is nothing to say
			}
			out := []question{}
			for _, q := range e.PendingQuestions() {
				out = append(out, question{q, append([]string{}, q.Details...)})
			}
			return out, nil
		}),
		"answerQuestion": take(func(a struct {
			ID  int  `json:"id"`
			Yes bool `json:"yes"`
		}) (any, error) {
			return nil, e.AnswerQuestion(a.ID, a.Yes)
		}),

		// certificates
		"trustCertificate": take(func(a struct {
			World   string `json:"world"`
			WorldID string `json:"worldId"`
			Mode    string `json:"mode"`
		}) (any, error) {
			fp, err := e.TrustCertificate(a.World, a.Mode)
			if err != nil || a.WorldID == "" {
				return fp, err
			}
			w, err := s.Config().World(a.WorldID)
			if err != nil {
				return fp, err
			}
			w.TLSVerify = a.Mode
			_, err = s.Config().SaveWorld(w)
			return fp, err
		}),
		"worldPin": take(func(a id) (any, error) {
			name, err := b.worldName(a.ID)
			if err != nil {
				return nil, err
			}
			p, ok := e.WorldPin(name)
			if !ok {
				return nil, nil
			}
			out := worldPin{Fingerprint: p.Fingerprint, Host: p.Host, Port: p.Port}
			if !p.Added.IsZero() {
				out.Added = p.Added.UnixMilli()
			}
			return out, nil
		}),
		"forgetWorldPin": take(func(a id) (any, error) {
			name, err := b.worldName(a.ID)
			if err != nil {
				return nil, err
			}
			return nil, e.ForgetWorldPin(name)
		}),

		// history and scrollback
		"history": take(func(a struct {
			Session string `json:"session"`
			Query   string `json:"query"`
			engine.HistoryOpts
		}) (any, error) {
			return e.History(a.Session, a.Query, a.HistoryOpts)
		}),
		"recordHistory": take(func(a text) (any, error) { return nil, e.RecordHistory(a.Session, a.Text) }),
		"deleteHistory": take(func(a struct {
			Session string `json:"session"`
			ID      int    `json:"id"`
		}) (any, error) {
			return nil, e.DeleteHistory(a.Session, uint64(max(a.ID, 0)))
		}),
		"clearHistory": take(func(a session) (any, error) { return nil, e.ClearHistory(a.Session) }),
		"search": take(func(a struct {
			Session       string `json:"session"`
			Query         string `json:"query"`
			Regex         bool   `json:"regex"`
			CaseSensitive bool   `json:"caseSensitive"`
		}) (any, error) {
			return b.search(a.Session, a.Query, a.Regex, a.CaseSensitive)
		}),

		// sending
		"sendLink":   take(func(a text) (any, error) { return nil, e.SendLink(a.Session, a.Text) }),
		"sendSecret": take(func(a text) (any, error) { return nil, e.SendSecret(a.Session, a.Text) }),

		// the session and the model
		"setGameType": take(func(a struct {
			Session  string `json:"session"`
			GameType string `json:"gameType"`
		}) (any, error) {
			return nil, e.SetGameType(a.Session, a.GameType)
		}),
		"bootMode":   take(func(none) (any, error) { return e.BootMode(), nil }),
		"bootStatus": take(func(none) (any, error) { return e.BootStatus(), nil }),
		"model": take(func(none) (any, error) {
			snap, layouts := e.Model()
			if layouts == nil {
				layouts = []gui.Layout{}
			}
			if snap.Trees == nil {
				snap.Trees = []ui.TreeSnapshot{}
			}
			return map[string]any{"snapshot": snap, "layouts": layouts}, nil
		}),
		"activate": take(func(a struct {
			Session string `json:"session"`
			gui.Activation
		}) (any, error) {
			e.Head().Activate(a.Session, a.Activation)
			return nil, nil
		}),

		"setChromeInfo": take(func(i js.ChromeInfo) (any, error) { b.setChrome(i); return nil, nil }),

		// themes and emoji
		"listThemes": take(func(none) (any, error) { return b.themes().Load(), nil }),
		"saveTheme": take(func(a struct {
			ID   string `json:"id"`
			JSON string `json:"json"`
		}) (any, error) {
			err := b.themes().Save(a.ID, a.JSON)
			if err == nil {
				themesChanged()
			}
			return nil, err
		}),
		"deleteTheme": take(func(a id) (any, error) {
			err := b.themes().Delete(a.ID)
			if err == nil {
				themesChanged()
			}
			return nil, err
		}),
		"emojiTable": take(func(none) (any, error) { return emoji.Table(), nil }),
		"emojiSuggest": take(func(a struct {
			Prefix string   `json:"prefix"`
			Recent []string `json:"recent"`
			Max    int      `json:"max"`
		}) (any, error) {
			if a.Max <= 0 || a.Max > 50 {
				a.Max = 8
			}
			out := []map[string]string{}
			for _, m := range emoji.Suggest(a.Prefix, a.Recent, a.Max) {
				out = append(out, map[string]string{"char": m.Emoji.Char, "code": m.Code})
			}
			return out, nil
		}),

		// keys scripts have bound
		"scriptKeys": take(func(a session) (any, error) { return e.ScriptKeys(a.Session), nil }),
		"scriptKey": take(func(a struct {
			Session string `json:"session"`
			Chord   string `json:"chord"`
		}) (any, error) {
			return e.ScriptKey(a.Session, a.Chord), nil
		}),
	}
}
