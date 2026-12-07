// SPDX-License-Identifier: GPL-3.0-or-later

package js

// api_anim.go: wpmu.ui._raw.anim, the renderer-side animation of elements (ui/wm/anim.go; GMCP+
// section 3.2.17; the calls are ui/wm's raw.go, shared with Lua). The entries are the calls cairn-js makes through its abi.anim host object: a
// tween and an effect start, and each answers a handle id; stop (with finish), pause, resume and
// done act on that id. The frame runs on the engine's loop clock, so no script runs per frame and
// a finished animation's done callback runs on a later loop turn, as ui.el's callbacks do.

var uiAnimAPI = []APIEntry{
	{"ui._raw.anim.tween", Sync, []string{"target", "to", "opts"}},
	{"ui._raw.anim.effect", Sync, []string{"target", "name", "opts"}},
	{"ui._raw.anim.stop", Sync, []string{"id", "opts"}},
	{"ui._raw.anim.pause", Sync, []string{"id"}},
	{"ui._raw.anim.resume", Sync, []string{"id"}},
	{"ui._raw.anim.done", Sync, []string{"id", "fn"}},
}

func init() { API = append(API, uiAnimAPI...) }
