// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/world"
	"strings"
	"unicode"
)

// Hosts are the client services entries use; a nil member means "not available in this client".
type Hosts struct {
	Widgets WidgetsHost
	// Input is the front end's input line, Settings the world settings; nil: not available.
	Input    head.InputLine
	Settings world.ScriptSettings
	// GPlus is what GMCP+ presents in a world; Control says who controls its session. nil: not available.
	GPlus, Control func(world string) any
	// Worlds lists the player's worlds (wpmu.worlds); nil: not available.
	Worlds func() []WorldRef
	// Display are the head's capabilities for the caller's world; nil: none known.
	Display func(world string) display.Caps
}

// MaxWorldName bounds a world named by a script.
const MaxWorldName = 256

// ResolveWorld is the world a call acts on: the caller's own, or, for a client-level extension,
// the one it names (which also needs ui:worlds). what prefixes the messages ("widgets").
func ResolveWorld(c Ctx, named, what string) (string, error) {
	world := c.World()
	if named != "" && named != world {
		if !c.ClientLevel() {
			return "", WrapPermission("a world package acts on its own world only")
		}
		if err := c.Check("ui:worlds"); err != nil {
			return "", err
		}
		world = named
	} else if c.ClientLevel() {
		return "", errors.New(what + ": a client-level extension names the world")
	}
	if world == "" || len(world) > MaxWorldName || strings.ContainsFunc(world, unicode.IsControl) {
		return "", errors.New(what + ": a world name expected")
	}
	if world != c.World() && c.ScriptsOff(world) {
		return "", WrapPermission("scripts are off in %s", world)
	}
	return world, nil
}

// WidgetInfo is a widget as wpmu.widgets.list shows it.
type WidgetInfo struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Package   string `json:"package,omitempty"`
	BuiltIn   bool   `json:"builtIn"`
	Installed bool   `json:"installed"`
	On        bool   `json:"on"`
	OnAll     bool   `json:"onAll"`
	Rules     string `json:"rules"` // when it is suggested, in one plain sentence
}

// WidgetsHost is the client's widget set. Calls come on the engine loop. Rules are the JSON
// {when, never} of two expression trees.
type WidgetsHost interface {
	WidgetList(world string) ([]WidgetInfo, error)
	WidgetSwitch(world, id string, on bool) error
	WidgetRules(id string) (json.RawMessage, error)
	WidgetSetRules(id string, rules json.RawMessage) error
}
