// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "strings"

// %emojitype and /emojitype, as in wpmu: typed emoticons become emoji. The window does the
// converting; it is told here when the variable changes, and its checkbox sets the variable.

func onOff(on bool) string {
	if on {
		return "on"
	}
	return "off"
}

// EmojiTypeOn reads %emojitype.
func (e *Engine) EmojiTypeOn() (on bool) {
	_ = e.Do(func() { on = e.emojiTypeVar() })
	return on
}

func (e *Engine) emojiTypeVar() bool {
	switch strings.ToLower(strings.TrimSpace(e.in.Var("emojitype"))) {
	case "off", "0", "no", "false":
		return false
	}
	return true
}

func (e *Engine) pollEmojiType() {
	if on := e.emojiTypeVar(); on != e.emojiType {
		e.emojiType = on
		e.emitOnce("", "emojitype", map[string]any{"on": on})
	}
}

// cmdEmojitype is /emojitype [on|off].
func (e *Engine) cmdEmojitype(args string) {
	switch v := strings.ToLower(strings.TrimSpace(args)); v {
	case "":
	case "on", "off":
		e.in.SetVar("emojitype", v)
		e.pollEmojiType()
	default:
		e.echo("% usage: /emojitype [on|off]")
		return
	}
	e.echo("% emojitype is " + onOff(e.emojiTypeVar()) + ".")
}
