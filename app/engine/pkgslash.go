// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"strings"
	"unicode"
)

// packageSlash gives a typed line to the package that owns its slash command (api.on("command",
// "/mapper")), before TinyFugue would call it an unknown command. A command TinyFugue has, or a
// macro of that name, comes first. It reports whether the line was a package's.
func (e *Engine) packageSlash(world, text string) bool {
	word, ok := strings.CutPrefix(text, "/")
	if !ok || world == "" || e.sc == nil || e.sc.reg == nil || e.secretTyping(world, text) {
		return false
	}
	if i := strings.IndexFunc(word, unicode.IsSpace); i >= 0 {
		word = word[:i]
	}
	if word == "" || e.in.FindMacro(word) != nil {
		return false
	}
	if _, has := e.in.Command(word); has {
		return false
	}
	claimed := e.sc.rs != nil && e.sc.rs.HasCommand(world, word)
	if !claimed && e.sc.lua != nil {
		if rt, ok := e.sc.lua.Lookup(world); ok {
			claimed = rt.HasCommand(word)
		}
	}
	if !claimed {
		return false
	}
	e.sc.reg.AtSend(world, world, text)
	return true
}
