// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"encoding/json"
	"slices"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/gplus"

	"github.com/waypointmu/waypointmu/app/engine"
)

// What scripts and packages put on screen, and the player's answers to it, under the UI's
// EngineAPI names (waypointmu-mobile docs/SCRIPT-HOOKS.md). The matching events need nothing here:
// every engine event reaches the listener.

// phoneClipboard hands text a script copies to the shell. A script cannot read the phone's clipboard.
type phoneClipboard struct{ listener Listener }

func (phoneClipboard) ClipboardText() (string, bool) { return "", false }

func (c phoneClipboard) SetClipboardText(text string) error {
	out, err := json.Marshal(map[string]string{"text": text})
	if err == nil {
		c.listener.Event("clipboard-write", string(out))
	}
	return err
}

// packageWorld is the engine's name for what the page calls a world: a saved world's id, or a session.
func (b *Bridge) packageWorld(id string) string {
	if name, err := b.worldName(id); err == nil {
		return name
	}
	return id
}

func empty[T any](in []T) []T {
	if in == nil {
		return []T{}
	}
	return in
}

type hookArgs struct {
	Session string   `json:"session"`
	World   string   `json:"world"`
	ID      string   `json:"id"`
	Package string   `json:"package"`
	Section string   `json:"section"`
	Set     string   `json:"set"`
	Item    string   `json:"item"`
	Screen  string   `json:"screen"`
	Arg     string   `json:"arg"`
	Data    string   `json:"data"`
	Letter  string   `json:"letter"`
	Window  string   `json:"window"`
	Zone    string   `json:"zone"`
	Op      string   `json:"op"`
	Owner   string   `json:"owner"`
	Action  string   `json:"action"`
	Name    string   `json:"name"`
	Key     string   `json:"key"`
	Value   string   `json:"value"`
	Keys    []string `json:"keys"`
	Ids     []string `json:"ids"`
	Shown   bool     `json:"shown"`
	Hidden  bool     `json:"hidden"`
	Always  bool     `json:"always"`
	Compact bool     `json:"compact"`
	DX      float64  `json:"dx"`
	DY      float64  `json:"dy"`
}

// numbered is for the calls whose "id" is a number (menu items, addon commands, questions).
type numbered struct {
	Session string `json:"session"`
	World   string `json:"world"`
	ID      int    `json:"id"`
	Yes     bool   `json:"yes"`
	Href    string `json:"href"`
	Entry   int    `json:"entry"`
}

func (b *Bridge) hooks() map[string]func(json.RawMessage) (any, error) {
	e := b.svc.Engine()
	num := func(f func(numbered) (any, error)) func(json.RawMessage) (any, error) { return take(f) }
	arg := func(f func(hookArgs) (any, error)) func(json.RawMessage) (any, error) { return take(f) }
	return map[string]func(json.RawMessage) (any, error){
		// menus, the launcher, toolbar commands
		"menuModel":              arg(func(hookArgs) (any, error) { return e.MenuModel(), nil }),
		"runMenuItem":            num(func(a numbered) (any, error) { return nil, e.RunMenuItem(a.World, a.ID) }),
		"removeMenuItem":         num(func(a numbered) (any, error) { return e.RemoveMenuItem(a.World, a.ID), nil }),
		"removePackageMenuItems": arg(func(a hookArgs) (any, error) { return e.RemovePackageMenuItems(a.World, a.Package), nil }),
		"menuSections":           arg(func(hookArgs) (any, error) { return empty(e.MenuSections()), nil }),
		"runMenuSection":         arg(func(a hookArgs) (any, error) { return nil, e.RunMenuSection(a.Package, a.Section, a.Item) }),
		"addonCommands":          arg(func(a hookArgs) (any, error) { return empty(e.AddonCommands(a.Session)), nil }),
		"runAddonCommand":        num(func(a numbered) (any, error) { return nil, e.RunAddonCommand(a.Session, a.ID) }),
		"removeAddonCommand":     num(func(a numbered) (any, error) { return e.RemoveAddonCommand(a.Session, a.ID), nil }),
		"commandSuggest": take(func(a struct {
			Text string `json:"text"`
		}) (any, error) {
			return e.CommandSuggest(a.Text), nil
		}),
		"chromeCommands":    arg(func(hookArgs) (any, error) { return empty(e.ChromeCommands()), nil }),
		"runChromeCommand":  arg(func(a hookArgs) (any, error) { return nil, e.RunChromeCommand(a.Package, a.Set, a.Item) }),
		"launcherHidden":    arg(func(hookArgs) (any, error) { return empty(e.LauncherHidden()), nil }),
		"setLauncherHidden": arg(func(a hookArgs) (any, error) { return nil, e.SetLauncherHidden(a.Ids) }),
		"slots":             arg(func(a hookArgs) (any, error) { return empty(e.Slots(a.Session)), nil }),

		// GMCP+ widgets and screens
		"gplusActivate": take(func(a struct {
			Session string      `json:"session"`
			Event   gplus.Event `json:"event"`
		}) (any, error) {
			return nil, e.GplusActivate(a.Session, a.Event)
		}),
		"gplusKey":   arg(func(a hookArgs) (any, error) { return e.GplusKey(a.Session, a.Letter) }),
		"gplusShown": arg(func(a hookArgs) (any, error) { return nil, e.GplusShown(a.Session, a.Shown) }),
		"gplusCatalogue": arg(func(a hookArgs) (any, error) {
			l, err := e.GplusCatalogue(a.Session)
			return empty(l), err
		}),
		"gplusArrange": take(func(a struct {
			Session string         `json:"session"`
			Op      engine.GplusOp `json:"op"`
		}) (any, error) {
			return nil, e.GplusArrange(a.Session, a.Op)
		}),
		"gplusCompact": arg(func(a hookArgs) (any, error) { return nil, e.SetGplusCompact(a.Compact) }),

		// panels. A phone has no popped-out windows, so there is nothing to close or hide.
		"panelClose": arg(func(hookArgs) (any, error) { return nil, nil }),
		"panelHide":  arg(func(hookArgs) (any, error) { return nil, nil }),
		"panelPlace": arg(func(a hookArgs) (any, error) { return nil, e.PanelPlace(a.Session, a.Window, a.Op, a.Arg) }),
		"panelDrag": arg(func(a hookArgs) (any, error) {
			return nil, e.PanelDrag(a.Session, a.Window, a.Zone, a.DX, a.DY)
		}),
		"acceptPanels":    arg(func(a hookArgs) (any, error) { return nil, b.acceptPanels(a.Session, a.Owner, a.Always) }),
		"widgetLayout":    arg(func(a hookArgs) (any, error) { return e.WidgetLayout(a.Session) }),
		"setWidgetLayout": arg(func(a hookArgs) (any, error) { return nil, e.SetWidgetLayout(a.Session, a.Data) }),

		// a package's own web page
		"screenPage": arg(func(a hookArgs) (any, error) { return e.ScreenPage(a.Session, a.Package, a.ID) }),
		"openScreen": arg(func(a hookArgs) (any, error) { return e.OpenScreen(a.Session, a.Screen, a.Arg) }),
		"screenMessage": arg(func(a hookArgs) (any, error) {
			return nil, e.ScreenMessage(a.Session, a.Package, a.Screen, a.Data)
		}),

		// packages: the list, the install question, their settings
		"packages": arg(func(a hookArgs) (any, error) { return empty(e.PackageList(b.packageWorld(a.World))), nil }),
		"packageAction": arg(func(a hookArgs) (any, error) {
			return e.PackageAction(b.packageWorld(a.World), a.Action, a.Name)
		}),
		"pendingPackageConsents": arg(func(hookArgs) (any, error) { return empty(e.PendingPackageConsents()), nil }),
		"answerPackageConsent":   num(func(a numbered) (any, error) { return nil, e.AnswerPackageConsent(a.ID, a.Yes) }),
		"packageSettings":        arg(func(a hookArgs) (any, error) { return e.PackageSettings(b.packageWorld(a.World), a.ID) }),
		"setPackageSetting": arg(func(a hookArgs) (any, error) {
			return e.SetPackageSetting(b.packageWorld(a.World), a.ID, a.Key, a.Value)
		}),
		"resetPackageSettings": arg(func(a hookArgs) (any, error) {
			return e.ResetPackageSettings(b.packageWorld(a.World), a.ID, a.Keys)
		}),

		// Mudlet links, hints, the script log
		"mudletLink":      num(func(a numbered) (any, error) { return nil, e.MudletLink(a.Session, a.Href, a.Entry) }),
		"hintSettings":    arg(func(hookArgs) (any, error) { return e.HintSettings(), nil }),
		"setHintSettings": take(func(a engine.HintSettings) (any, error) { return nil, e.SetHintSettings(a) }),
		"scriptLog":       arg(func(hookArgs) (any, error) { return empty(e.ScriptLog()), nil }),
		"clearScriptLog":  arg(func(hookArgs) (any, error) { e.ClearScriptLog(); return nil, nil }),
	}
}

// acceptPanels shows a game's held panels; always saves the package on the world.
func (b *Bridge) acceptPanels(session, owner string, always bool) error {
	cfg := b.svc.Config()
	if always {
		for _, w := range cfg.Worlds() {
			if config.TFWorldName(w.Name) != session || slices.Contains(w.UIPlaceAllow, owner) {
				continue
			}
			w.UIPlaceAllow = append(w.UIPlaceAllow, owner)
			if _, err := b.svc.SaveWorld(w); err != nil {
				return err
			}
		}
	}
	return b.svc.Engine().AcceptPanels(session, owner)
}
