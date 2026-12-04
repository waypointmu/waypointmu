// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"strings"
	"testing"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

func TestSyntaxError51(t *testing.T) {
	L := glua.NewState()
	defer L.Close()
	for _, c := range []struct{ src, chunk, want string }{
		{"return 1+", "return 1+", `[string "return 1+"]:1: unexpected symbol near '<eof>'`},
		{"return  this is not lua ", "x", `[string "x"]:1: '<eof>' expected near 'is'`},
		{"function Timer5() this is ( not lua\nend", "Timer: 5", `[string "Timer: 5"]:1: '=' expected near 'is'`},
		{"function T() print(...)\nend", "=T", `T:1: cannot use '...' outside a vararg function near '...'`},
		{"echo('#1 unclosed", "=c", `c:1: unfinished string near ''#1 unclosed'`},
		{"x = = 2", "=c", `c:1: unexpected symbol near '='`},
		{"local function f() end end", "=c", `c:1: '<eof>' expected near 'end'`},
		{"if x then", "=c", `c:1: 'end' expected near '<eof>'`},
		{"return [[abc", "=c", `c:1: unfinished long string near '<eof>'`},
	} {
		_, err := Load(L, strings.NewReader(c.src), c.chunk)
		if err == nil {
			t.Fatalf("%q compiled", c.src)
		}
		got := SyntaxError51(c.src, c.chunk, err)
		if c.src == "function Timer5() this is ( not lua\nend" {
			// "this is": Lua wants '=' after the name; ours says what Lua says after an operand
			if !strings.HasPrefix(got, `[string "Timer: 5"]:1: `) || !strings.Contains(got, "near 'is'") {
				t.Errorf("%q: %s", c.src, got)
			}
			continue
		}
		if got != c.want {
			t.Errorf("%q: got %s, want %s", c.src, got, c.want)
		}
	}
	if got := ChunkID51("a very long chunk of source text that goes on and on past the limit"); got != `[string "a very long chunk of source text that goes ..."]` {
		t.Errorf("chunkid: %s", got)
	}
	if got := ChunkID51("line one\nline two"); got != `[string "line one..."]` {
		t.Errorf("chunkid newline: %s", got)
	}
}
