// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import "errors"

// Names reserved in the API and not implemented yet: JS throws when called, Lua has its own forms
// (Forms). A stub with a handler is a stub the table already knows how to answer.
func init() {
	stub := func(path, doc, lua string) *Entry {
		e := &Entry{Path: path, Kind: Stub, PermDoc: "n/a", Doc: doc,
			Handler: func(Ctx, Args) (any, error) { return nil, errors.New("wpmu." + path + " is not implemented yet") }}
		if lua != "" {
			e.Forms = map[string]string{"lua": lua}
			e.NoLua = "a reserved name in JS; Lua has " + lua
		} else {
			e.NoLua = "not implemented in either engine"
		}
		return e
	}
	Register(
		stub("head.on", "Stub: not implemented.", ""),
		stub("commands.add", "Stub: not implemented (a package declares its slash commands in its manifest).", ""),
		stub("pkg.info", "Stub: not implemented.", ""),
		stub("pkg.asset", "Stub: not implemented.", ""),
		stub("ui.notice", "Stub: not implemented.", ""),
		stub("session.send", "Stub: not implemented in JS (a world package sends with the input API).", "wpmu.send(text, world)"),
	)
}
