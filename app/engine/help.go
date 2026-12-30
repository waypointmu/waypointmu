// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import "strings"

// /help shows WaypointMU's own help (the shared topics both clients use, in the window's help
// browser): the engine asks the window to open it at the topic.

type helpData struct{}

// showHelp is /help run by the interpreter (a script, a key binding): the window opens its help at
// the topic ("" the home page; a name that is no topic becomes a search).
func (e *Engine) showHelp(topic string) {
	topic = strings.TrimSpace(topic)
	switch strings.ToLower(strings.TrimPrefix(topic, "/")) {
	case "copyright", "copying", "warranty":
		e.showCopyright()
		return
	}
	e.emitOnce("", "help", map[string]any{"topic": topic})
}

// showCopyright says where the standard library comes from and opens the help page about licences.
func (e *Engine) showCopyright() {
	e.echo("The standard library (gtflib) is part of gtfparser2: Copyright (c) 2026 Rick Bird, MIT licence.")
	e.emitOnce("", "help", map[string]any{"topic": "copyright"})
}

// Help implements tf.Output.
func (e *Engine) Help(topic string) { e.showHelp(topic) }
