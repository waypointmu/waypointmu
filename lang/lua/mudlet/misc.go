// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"errors"
	"io/fs"
	"math"
	"os"
	"slices"
	"strings"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
)

// The rest of Mudlet's miscellaneous functions, each over what the engine has:
//   - setProfileIcon / resetProfileIcon: the icon is a "profileicon" file in the profile's folder,
//     /profile/profileicon here (vfs); the source is read through the sandbox like any io.open.
//   - raiseGlobalEvent: to the other worlds' Lua through lua.GlobalEventHost (none: nowhere).
//   - wait: Mudlet blocks its thread; here the engine loop may not block, so wait advances the
//     test clock in test mode and otherwise suspends the script's coroutine (lua.Runtime.Suspend):
//     the loop runs on, and a loop timer resumes the script after ms. Where the script cannot be
//     suspended (pcall, a metamethod, a nested call) it is a Lua error, never a sleep.
//   - showNotification: the host's Notify. alert and announce check their arguments as Mudlet does;
//     there is no attention or screen-reader hook yet, so they do nothing more.
//   - openWebPage / openUrl: a script never opens anything (security rule); false.
//   - invokeFileDialog: no dialog (scripts may not choose paths outside the sandbox); "".
//   - holdingModifiers: no keyboard state reaches the engine: no modifier is held.
//   - getProcessID, getWindowsCodepage, getMudletInfo, showUnzipProgress: Mudlet's answers.

func (m *Layer) installMisc() {
	m.fn("setProfileIcon", func(L *glua.LState) int {
		path := strArg(L, "setProfileIcon", 1, "icon file path")
		if path == "" {
			return warn(L, false, "a blank string is not a valid icon file path")
		}
		data, err := m.readFile(path)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return warn(L, false, "path '%s' doesn't exist", path)
			}
			return warn(L, false, "%s", errText(path, err))
		}
		if m.opts.Home == nil {
			return warn(L, false, "this world has no Mudlet file area")
		}
		if err := m.opts.Home.WriteFile("profileicon", data); err != nil {
			return warn(L, false, "%s", err.Error())
		}
		return pushTrue(L)
	})
	m.fn("resetProfileIcon", func(L *glua.LState) int {
		if m.opts.Home != nil {
			if err := m.opts.Home.Remove("profileicon"); err != nil && !errors.Is(err, fs.ErrNotExist) {
				return warn(L, false, "%s", err.Error())
			}
		}
		return pushTrue(L)
	})

	m.fn("raiseGlobalEvent", func(L *glua.LState) int {
		n := L.GetTop()
		if n == 0 {
			L.RaiseError("raiseGlobalEvent: missing argument #1 (eventName as, probably, a string expected!)")
		}
		args := make([]any, 0, n)
		for i := 1; i <= n; i++ {
			switch v := L.Get(i).(type) {
			case glua.LNumber:
				args = append(args, float64(v))
			case glua.LString:
				args = append(args, string(v))
			case glua.LBool:
				args = append(args, bool(v))
			case *glua.LNilType:
				args = append(args, nil)
			default:
				L.RaiseError("raiseGlobalEvent: bad argument #%d type (boolean, number, string or nil expected, got a %s!)", i, L.Get(i).Type().String())
			}
		}
		if g := m.r.GlobalEvents(); g != nil {
			name, _ := args[0].(string)
			if f, ok := args[0].(float64); ok {
				name = glua.LNumber(f).String()
			}
			g.RaiseGlobalEvent(m.world(), lua.GlobalEvent{From: m.opts.Profile, Name: name, Args: args[1:]})
		}
		return pushTrue(L)
	})

	m.fn("wait", func(L *glua.LState) int {
		if L.GetTop() != 1 {
			L.RaiseError("wait: wrong number of arguments")
		}
		ms := intArg(L, "wait", 1, "sleep time in msec")
		d := time.Duration(max(ms, 0)) * time.Millisecond
		if m.opts.TestMode && m.opts.Pump != nil {
			m.opts.Pump(d)
			return 0
		}
		_, n := m.r.Suspend(L, lua.SuspendSpec{Fn: "wait", Timeout: d})
		return n
	})

	m.fn("showNotification", func(L *glua.LState) int {
		n := L.GetTop()
		title := strArg(L, "showNotification", 1, "title")
		text := title
		if n >= 2 {
			text = strArg(L, "showNotification", 2, "message")
		}
		if n >= 3 {
			numArg(L, "showNotification", 3, "expiration time in seconds")
		}
		m.r.Host().Notify(title, text)
		return pushTrue(L)
	})
	m.fn("alert", func(L *glua.LState) int {
		if L.GetTop() > 0 {
			d := numArg(L, "alert", 1, "alert duration in seconds")
			if math.IsNaN(d) || d < 0 {
				L.RaiseError("alert: duration, in seconds, is optional but if given must be zero or greater.")
			}
		}
		return 0
	})
	kinds := []string{"importantall", "importantmostrecent", "all", "mostrecent", "currentthenmostrecent"}
	m.fn("announce", func(L *glua.LState) int {
		strArg(L, "announce", 1, "text to announce")
		if L.GetTop() > 1 {
			k := strArg(L, "announce", 2, "processing style")
			if !slices.Contains(kinds, k) {
				L.RaiseError("announce: bad argument #2 type (processing should be one of %s, got %s!)", strings.Join(kinds, ", "), k)
			}
		}
		return 0
	})
	refuseURL := func(fn, what string) {
		m.fn(fn, func(L *glua.LState) int {
			strArg(L, fn, 1, what)
			L.Push(glua.LFalse)
			return 1
		})
	}
	refuseURL("openWebPage", "URL")
	refuseURL("openUrl", "url")
	m.fn("invokeFileDialog", func(L *glua.LState) int {
		if _, ok := L.Get(1).(glua.LBool); !ok {
			L.RaiseError("invokeFileDialog: bad argument #1 type (fileOrFolder as boolean expected, got %s!)", typeName(L, 1))
		}
		strArg(L, "invokeFileDialog", 2, "dialogTitle")
		if L.GetTop() > 2 {
			strArg(L, "invokeFileDialog", 3, "dialogLocation")
		}
		L.Push(glua.LString(""))
		return 1
	})
	m.fn("holdingModifiers", func(L *glua.LState) int {
		L.Push(glua.LBool(intArg(L, "holdingModifiers", 1, "key modifier") == 0))
		return 1
	})
	m.fn("getProcessID", func(L *glua.LState) int {
		L.Push(glua.LNumber(os.Getpid()))
		return 1
	})
	m.fn("getWindowsCodepage", func(L *glua.LState) int {
		return warn(L, false, "this function is only needed on Windows, and does not work here")
	})
	m.fn("getMudletInfo", func(L *glua.LState) int {
		cur := m.serverEncoding()
		if cur == "" || cur == "ASCII" {
			cur = `"ASCII"`
		}
		list := append([]string{"ASCII"}, mudletEncodings()...)
		list = slices.Compact(list)
		slices.SortFunc(list, func(a, b string) int { return strings.Compare(strings.ToLower(a), strings.ToLower(b)) })
		m.echoMain("[ INFO ]  - Current encoding: " + cur + "\n")
		m.echoMain("[ INFO ]  - Available encodings:\n")
		m.echoMain("  " + strings.Join(list, ", ") + "\n")
		return 0
	})
	// deleteMap: Mudlet's profile always has a map, empty until something is mapped; with no
	// mapper here the map is always that empty one, so clearing it succeeds and changes nothing.
	m.fn("deleteMap", func(L *glua.LState) int { return pushTrue(L) })
	m.fn("showUnzipProgress", func(L *glua.LState) int {
		return warn(L, false, "removed command, this function is now inactive and does nothing")
	})
}

// globalEvent delivers another world's raiseGlobalEvent: its arguments, then the sending profile's
// name, as Mudlet's HostManager::postInterHostEvent does.
func (m *Layer) globalEvent(world string, ev lua.GlobalEvent) {
	args := []glua.LValue{glua.LString(ev.Name)}
	for _, a := range ev.Args {
		switch v := a.(type) {
		case string:
			args = append(args, glua.LString(v))
		case float64:
			args = append(args, glua.LNumber(v))
		case bool:
			args = append(args, glua.LBool(v))
		default:
			args = append(args, glua.LNil)
		}
	}
	args = append(args, glua.LString(ev.From))
	m.raiseEvent(world, args)
}
