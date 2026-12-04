// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"errors"
	"strconv"
	"strings"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/gopher-lua/parse"
)

// SyntaxError51 rewrites a compile error from Load (gopher-lua's parser and compiler) in Lua 5.1's
// form: `[string "chunk"]:line: message near 'token'`, with the chunk name as luaO_chunkid gives
// it ("=name" as name, "@file" as file, anything else as [string "first line..."]). gopher-lua says
// "syntax error" where Lua 5.1 names what it expected, so the message is rebuilt from the text
// before the offending token: after an operand (a name, a literal, a closing bracket, end) Lua
// stops because it wanted the block to end ("'<eof>' expected" at the top level, "'end' expected"
// inside a block); after an operator or a keyword it found an "unexpected symbol". Unfinished
// strings and '...' outside a vararg function keep Lua's wording. Scripts that print or match the
// message (Mudlet's specs, luassert's error_matches) see what Lua 5.1 shows. Any other error is
// returned as its text.
func SyntaxError51(src, chunk string, err error) string {
	id := ChunkID51(chunk)
	var pe *parse.Error
	var ce *glua.CompileError
	switch {
	case errors.As(err, &pe):
		line := pe.Pos.Line
		atEOF := line == parse.EOF
		if atEOF {
			line = strings.Count(src, "\n") + 1
		}
		switch {
		case strings.Contains(pe.Message, "unterminated multiline"):
			return id + ":" + strconv.Itoa(line) + ": unfinished long string near '<eof>'"
		case strings.Contains(pe.Message, "unterminated string"):
			start, tok := openString(src)
			if start >= 0 {
				line = strings.Count(src[:start], "\n") + 1
			}
			return id + ":" + strconv.Itoa(line) + ": unfinished string near '" + tok + "'"
		}
		tok, before := "<eof>", src
		if !atEOF {
			tok = pe.Token
			off := lineOffset(src, line) + pe.Pos.Column - len(tok)
			if off >= 0 && off <= len(src) {
				before = src[:off]
			}
		}
		msg := "unexpected symbol near '" + tok + "'"
		if operandEnds(before) {
			want := "<eof>"
			if blockDepth(before) > 0 {
				want = "end"
			}
			msg = "'" + want + "' expected near '" + tok + "'"
		} else if atEOF && blockDepth(before) > 0 && strings.TrimSpace(before) != "" && endsWithBlockOpener(before) {
			msg = "'end' expected near '<eof>'"
		}
		return id + ":" + strconv.Itoa(line) + ": " + msg
	case errors.As(err, &ce):
		msg := ce.Message
		if strings.Contains(msg, "outside a vararg function") {
			msg = "cannot use '...' outside a vararg function near '...'"
		}
		return id + ":" + strconv.Itoa(ce.Line) + ": " + msg
	}
	var ae *glua.ApiError
	if errors.As(err, &ae) && ae.Cause != nil && ae.Cause != err {
		return SyntaxError51(src, chunk, ae.Cause)
	}
	return strings.TrimSpace(err.Error())
}

// ChunkID51 is Lua 5.1's luaO_chunkid with LUA_IDSIZE 60.
func ChunkID51(source string) string {
	const idsize = 60
	switch {
	case strings.HasPrefix(source, "="):
		s := source[1:]
		if len(s) > idsize-1 {
			s = s[:idsize-1]
		}
		return s
	case strings.HasPrefix(source, "@"):
		s := source[1:]
		room := idsize - len(" '...' ") - 1
		if len(s) > room {
			return "..." + s[len(s)-room:]
		}
		return s
	}
	room := idsize - len(` [string "..."] `) - 1
	n := strings.IndexAny(source, "\r\n")
	if n < 0 {
		n = len(source)
	}
	if n > room {
		n = room
	}
	if n < len(source) {
		return `[string "` + source[:n] + `..."]`
	}
	return `[string "` + source + `"]`
}

func lineOffset(src string, line int) int {
	off := 0
	for l := 1; l < line; l++ {
		i := strings.IndexByte(src[off:], '\n')
		if i < 0 {
			return len(src)
		}
		off += i + 1
	}
	return off
}

// openString finds a string left open at the end of src: its start and its text to the line end.
func openString(src string) (int, string) {
	start := -1
	var q byte
	for i := 0; i < len(src); i++ {
		c := src[i]
		switch {
		case start >= 0:
			if c == '\\' {
				i++
			} else if c == q {
				start = -1
			} else if c == '\n' {
				return start, src[start:i]
			}
		case c == '-' && strings.HasPrefix(src[i:], "--"):
			if j := strings.IndexByte(src[i:], '\n'); j >= 0 {
				i += j
			} else {
				i = len(src)
			}
		case c == '"' || c == '\'':
			start, q = i, c
		}
	}
	if start < 0 {
		return -1, "<eof>"
	}
	return start, src[start:]
}

var luaWords = map[string]bool{"and": true, "break": true, "do": true, "else": true, "elseif": true,
	"for": true, "function": true, "if": true, "in": true, "local": true, "not": true, "or": true,
	"repeat": true, "return": true, "then": true, "until": true, "while": true}

func lastWord(s string) string {
	i := len(s)
	for i > 0 && (isIdent(s[i-1])) {
		i--
	}
	return s[i:]
}

func isIdent(c byte) bool {
	return c == '_' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= 0x80
}

// operandEnds: the text ends with a complete operand or statement.
func operandEnds(before string) bool {
	t := strings.TrimRight(before, " \t\r\n")
	if t == "" {
		return false
	}
	c := t[len(t)-1]
	switch {
	case isIdent(c):
		return !luaWords[lastWord(t)]
	case c == ')' || c == ']' || c == '}' || c == '"' || c == '\'':
		return true
	}
	return false
}

func endsWithBlockOpener(before string) bool {
	switch lastWord(strings.TrimRight(before, " \t\r\n")) {
	case "then", "do", "else", "repeat":
		return true
	}
	return false
}

// blockDepth counts the blocks open at the end of src (keywords outside strings and comments).
func blockDepth(src string) int {
	d := 0
	for i := 0; i < len(src); {
		c := src[i]
		switch {
		case c == '-' && strings.HasPrefix(src[i:], "--"):
			j := strings.IndexByte(src[i:], '\n')
			if j < 0 {
				return d
			}
			i += j + 1
			continue
		case c == '"' || c == '\'':
			j := i + 1
			for j < len(src) && src[j] != c && src[j] != '\n' {
				if src[j] == '\\' {
					j++
				}
				j++
			}
			i = j + 1
			continue
		case isIdent(c):
			j := i
			for j < len(src) && isIdent(src[j]) {
				j++
			}
			switch src[i:j] {
			case "function", "do", "then", "repeat":
				d++
			case "elseif":
				d-- // its then opens the same block again
			case "end", "until":
				d--
			}
			i = j
			continue
		}
		i++
	}
	return d
}
