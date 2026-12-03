// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"fmt"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// traceback is debug.traceback in Lua 5.1's shape: one line per stack level, starting at the
// caller, Go functions shown as [C]. gopher-lua's own adds its own frame and a different layout,
// and Mudlet's printError/printDebug count the lines to find the caller's level.
func traceback(L *glua.LState) int {
	msg := ""
	level := 1
	arg := 1
	if _, ok := L.Get(1).(*glua.LState); ok {
		arg = 2
	}
	if v := L.Get(arg); v != glua.LNil {
		if _, isStr := v.(glua.LString); !isStr {
			if _, isNum := v.(glua.LNumber); !isNum {
				L.Push(v)
				return 1
			}
		}
		msg = v.String()
	}
	if n, ok := L.Get(arg + 1).(glua.LNumber); ok {
		level = int(n)
	}
	var b strings.Builder
	if msg != "" {
		b.WriteString(msg)
		b.WriteString("\n")
	}
	b.WriteString("stack traceback:")
	for lv := level; ; lv++ {
		dbg, ok := L.GetStack(lv)
		if !ok {
			break
		}
		if _, err := L.GetInfo("Sln", dbg, glua.LNil); err != nil {
			break
		}
		b.WriteString("\n\t")
		switch {
		case dbg.What == "G":
			if dbg.Name != "" {
				fmt.Fprintf(&b, "[C]: in function '%s'", dbg.Name)
			} else {
				b.WriteString("[C]: ?")
			}
		case dbg.What == "main":
			fmt.Fprintf(&b, "%s:%d: in main chunk", shortSrc(dbg.Source), dbg.CurrentLine)
		case dbg.Name != "":
			fmt.Fprintf(&b, "%s:%d: in function '%s'", shortSrc(dbg.Source), dbg.CurrentLine, dbg.Name)
		default:
			fmt.Fprintf(&b, "%s:%d: in function <%s:%d>", shortSrc(dbg.Source), dbg.CurrentLine, shortSrc(dbg.Source), dbg.LineDefined)
		}
	}
	L.Push(glua.LString(b.String()))
	return 1
}

// shortSrc is Lua 5.1's luaO_chunkid: "@file" -> file, "=name" -> name, source text ->
// [string "first line..."].
func shortSrc(src string) string {
	switch {
	case strings.HasPrefix(src, "@") || strings.HasPrefix(src, "="):
		return src[1:]
	}
	line, _, cut := strings.Cut(src, "\n")
	if len(line) > 45 {
		line, cut = line[:45], true
	}
	if cut {
		line += "..."
	}
	return `[string "` + line + `"]`
}
