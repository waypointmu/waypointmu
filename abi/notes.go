// SPDX-License-Identifier: GPL-3.0-or-later

package abi

// formNotes are the per-language form notes of the entries whose forms differ: how a language spells or
// shapes the call differently from the table's own form. The two languages need not be called the
// same; the cairn libraries give both sides the same complete surface. The contract scenarios
// (testdata/contracts) run each of these in both languages with the language's own arguments.
var formNotes = map[string]map[string]string{
	"dialog.form": {
		"js":  "Returns a promise of {button, values, cancelled}; spec.onChange is a function (values, fieldId).",
		"lua": "wpmu.dialog.form(spec, fn): fn({button, values, cancelled}) is called when the dialog closes (without fn the call waits for it, in the script's own body only); spec.onChange is a function(values, fieldId).",
	},
	"dialog.prompt": {
		"js":  "Returns a promise of the text, or null when the player cancels.",
		"lua": "wpmu.dialog.prompt(opts, fn): fn(text) is called later, or fn(nil) when the player cancels; the call returns true.",
	},
	"fetch": {
		"js":  "wpmu.fetch(url, opts) returns a promise of {text, sha256, fromCache}: a cached text fetch.",
		"lua": "wpmu.http.fetch(url, opts) waits for the answer and returns the response table {status, reason, url, headers, cookies, body}; it cannot run under pcall, in a nested call or in a trigger condition.",
	},
	"fs.watch": {
		"lua": "Returns nil and \"files are not available\" for a script that is not a package with its own folder.",
	},
	"http.request": {
		"js":  "Returns a promise of {status, reason, url, ok, headers, cookies, text}.",
		"lua": "wpmu.http.request(url, opts, fn): fn(response, err) is called later with {status, reason, url, headers, cookies, body}; the call returns true.",
	},
	"session.capture": {
		"js":  "Returns a promise of the lines (strings, or runs of styled text with the color option).",
		"lua": "Waits for the lines and returns them; it cannot run under pcall or in a nested call.",
	},
	"session.gameType":    {"lua": "Spelled wpmu.session.game_type."},
	"session.setCharset":  {"lua": "Spelled wpmu.session.set_charset."},
	"session.setGameType": {"lua": "Spelled wpmu.session.set_game_type."},
	"sleep": {
		"js":  "Returns a promise: await wpmu.sleep(ms).",
		"lua": "Suspends the script until the time has passed; it cannot run under pcall or in a nested call, only in the script's own body or a handler.",
	},
	"timer.after": {
		"js":  "wpmu.timer.after(ms, fn) takes milliseconds and returns a handle.",
		"lua": "wpmu.after(seconds, fn) takes seconds and returns an id.",
	},
	"timer.cancel": {"lua": "Spelled wpmu.cancel(id); it returns true when the timer existed."},
	"timer.every": {
		"js":  "wpmu.timer.every(ms, fn) takes milliseconds.",
		"lua": "wpmu.timer{every = seconds, fn = fn, count = n?} takes a table and seconds.",
	},
	"triggers.add": {
		"js":  "wpmu.triggers.add({pattern, fn, style?, kind?, name?, group?, priority?, shots?, nocase?}); fn gets the match.",
		"lua": "wpmu.trigger{match, fn, regex?, icase?, gag?, ...}; fn gets the match table, and the line cursor for edits.",
	},
	"triggers.remove": {"lua": "Spelled wpmu.remove(id); it returns true when the rule existed."},
	"ui._raw.mapview.effects": {
		"lua": "An empty table passed as effects is read as a missing tree rather than as effects: JavaScript passes lists and objects as JSON, Lua as tables.",
	},
	"ui._raw.wm.focus": {
		"lua": "The player's own scripts hold ui:focus; a JavaScript package must declare it (game packages never have it).",
	},
	"ui.el.batch": {
		"lua": "wpmu.ui.el.batch(function() ... end): the same, with a Lua function.",
	},
	"ui.el.elementsAt": {"lua": "Spelled wpmu.ui.el.elements_at."},
	"ui.el.field": {
		"lua": "A path into a list counts from 1 (JavaScript from 0).",
	},
	"ui.el.fields": {
		"lua": "The values of list fields are Lua tables, counted from 1.",
	},
	"ui.el.loadLayout": {"lua": "Spelled wpmu.ui.el.load_layout."},
	"ui.el.saveLayout": {"lua": "Spelled wpmu.ui.el.save_layout."},
	"ui.el.setField": {
		"lua": "Spelled wpmu.ui.el.set_field; a path into a list counts from 1 (JavaScript from 0).",
	},
	"ui.el.setState": {"lua": "Spelled wpmu.ui.el.set_state."},
	"ui.imageInfo": {
		"js":  "Takes the path of an image in the package's own files and returns a promise of {format, width, height, frames}.",
		"lua": "Takes the image's bytes (a Lua string) and returns {format, width, height, frames}.",
	},
	"ui.menu.add": {
		"js":  "Takes {path, onClick, ...} and returns {id, notice}; notice says when a shortcut was left off because the app uses it.",
		"lua": "Takes {path, fn, ...} and returns the id; a shortcut the app uses is dropped without a notice.",
	},
	"ui.menu.list": {
		"js":  "Items are {id, name, menuPath, shortcut, enabled, checked, top, separator, owner, package, world, toolbar}.",
		"lua": "Items are {id, name, path, shortcut, enabled, checked, top, separator, pending}.",
	},
	"ui.menu.update": {
		"js":  "Returns {ok, notice}.",
		"lua": "Returns true.",
	},
	"ui.panels": {
		"js":  "Lists the world's panels from its window manager; it fails when there is none.",
		"lua": "Lists the panels the client's panels hook gives; with none it lists nothing.",
	},
}
