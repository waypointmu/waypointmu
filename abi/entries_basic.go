// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"strings"

	"github.com/waypointmu/waypointmu/display"
)

// perm.has, log.*, display and supports: small, scalar, written once.

func capsOf(c Ctx) display.Caps {
	if f := c.Hosts().Display; f != nil {
		return f(c.World())
	}
	return display.Caps{}
}

func logEntry(level string) *Entry {
	return &Entry{Path: "log." + level, Kind: Sync, Params: []Param{{Name: "text", Type: "string"}},
		PermDoc: "none", Doc: map[string]string{"info": "Writes an info line to the package log.", "warn": "Writes a warning line to the package log.", "error": "Writes an error line to the package log."}[level],
		Handler: func(c Ctx, a Args) (any, error) { c.Log(level, a.Str(0)); return nil, nil }}
}

func init() {
	Register(
		&Entry{Path: "perm.has", Kind: Sync, Params: []Param{{Name: "cap", Type: "string"}}, Result: "boolean",
			PermDoc: "none",
			Doc:     "Reports whether a capability string is currently allowed.",
			Handler: func(c Ctx, a Args) (any, error) {
				cap := a.Str(0)
				if path, ok := strings.CutPrefix(cap, "exec:"); ok {
					return c.ExecAllowed(path), nil
				}
				return c.Check(cap) == nil, nil
			}},
		logEntry("info"), logEntry("warn"), logEntry("error"),
		&Entry{Path: "display", Kind: Sync, Result: "object", PermDoc: "none",
			Doc:     "Returns the display capabilities of the world's front end.",
			Handler: func(c Ctx, _ Args) (any, error) { return capsOf(c), nil }},
		&Entry{Path: "supports", Kind: Sync, Params: []Param{{Name: "name", Type: "string"}}, Result: "string", PermDoc: "none",
			Doc: "Asks how well the display supports a named feature (full, degraded, none).",
			Handler: func(c Ctx, a Args) (any, error) {
				return capsOf(c).Supports(a.Str(0), display.SupportOptions{JS: c.Language() == "js", Session: true}).String(), nil
			}},
	)
}
