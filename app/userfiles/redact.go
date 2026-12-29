// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package userfiles

import (
	"bytes"
	"encoding/json"
	"path"
	"regexp"
	"strings"
)

// secretName says whether a file holds secrets by its name: it never leaves the app.
func secretName(name string) bool {
	n := strings.ToLower(name)
	switch path.Ext(n) {
	case ".key", ".pem", ".p12", ".pfx", ".keys", ".keychain":
		return true
	}
	for _, w := range []string{"password", "passwd", "secret", "token", "credential", "apikey", "api_key", "api-key",
		"identity", "history-keys", "sealed"} {
		if strings.Contains(n, w) {
			return true
		}
	}
	return false
}

var secretKey = regexp.MustCompile(`(?i)(password|passwd|secret|token|api[_-]?key|credential|privatekey)`)

// "connect name password" as a script or a login line sends it. A template's {password} is kept.
var connectLine = regexp.MustCompile(`(?i)^(\s*(?:/?send\s+|/quote\s+)?(?:connect|conn|co)\s+(?:"[^"]*"|\S+)\s+)([^\s{}%$]+)(\s*)$`)

// The sixth argument of addworld("name", "type", "host", "port", "char", "pass", ...), as
// /saveworld writes it.
var addworldCall = regexp.MustCompile(`(?i)^(\s*/test\s+addworld\((?:\s*"(?:[^"\\]|\\.)*"\s*,){5}\s*)"(?:[^"\\]|\\.)+"`)

var word = regexp.MustCompile(`"(?:[^"\\]|\\.)*"|'(?:[^'\\]|\\.)*'|\S+`)

// redactAddworld blanks the password of "/addworld [options] name [type] char password host port
// [file [flags]]".
func redactAddworld(line string) string {
	all := word.FindAllStringIndex(line, -1)
	if len(all) == 0 || !strings.EqualFold(line[all[0][0]:all[0][1]], "/addworld") {
		return line
	}
	i := 1
	for i < len(all) && line[all[i][0]] == '-' {
		// -T type and -s host may be written apart
		if f := line[all[i][0]:all[i][1]]; f == "-T" || f == "-s" {
			i++
		}
		i++
	}
	args := all[min(i, len(all)):]
	// the port is the last all-digit word: name, char, password, host, port
	for p := len(args) - 1; p >= 4; p-- {
		if isDigits(line[args[p][0]:args[p][1]]) {
			pw := args[p-2]
			return line[:pw[0]] + `""` + line[pw[1]:]
		}
	}
	return line
}

func isDigits(s string) bool {
	return s != "" && strings.Trim(s, "0123456789") == ""
}

func redactLine(line string) string {
	body := strings.TrimRight(line, "\r")
	end := line[len(body):]
	out := addworldCall.ReplaceAllString(body, `${1}""`)
	out = redactAddworld(out)
	out = connectLine.ReplaceAllString(out, "${1}********${3}")
	return out + end
}

func redactText(b []byte) ([]byte, bool) {
	lines := strings.Split(string(b), "\n")
	changed := false
	for i, l := range lines {
		if r := redactLine(l); r != l {
			lines[i], changed = r, true
		}
	}
	if !changed {
		return b, false
	}
	return []byte(strings.Join(lines, "\n")), true
}

func redactJSON(v any) (any, bool) {
	changed := false
	switch t := v.(type) {
	case map[string]any:
		for k, x := range t {
			if s, ok := x.(string); ok {
				if secretKey.MatchString(k) && s != "" {
					t[k], changed = "", true
				} else if r := redactLine(s); r != s {
					t[k], changed = r, true
				}
				continue
			}
			n, c := redactJSON(x)
			t[k], changed = n, changed || c
		}
	case []any:
		for i, x := range t {
			n, c := redactJSON(x)
			t[i], changed = n, changed || c
		}
	}
	return v, changed
}

// redact leaves saved secrets out of a file's content. A binary file is as it was.
func redact(name string, b []byte) ([]byte, bool) {
	if !isText(b) {
		return b, false
	}
	if strings.EqualFold(path.Ext(name), ".json") {
		d := json.NewDecoder(bytes.NewReader(b))
		d.UseNumber()
		var v any
		if d.Decode(&v) == nil {
			n, changed := redactJSON(v)
			if !changed {
				return b, false
			}
			var out bytes.Buffer
			e := json.NewEncoder(&out)
			e.SetEscapeHTML(false)
			e.SetIndent("", "  ")
			if e.Encode(n) != nil {
				return []byte("{}\n"), true
			}
			return out.Bytes(), true
		}
	}
	return redactText(b)
}

// HoldsSecret says whether a file's content has something redact would leave out.
func HoldsSecret(name string, b []byte) bool {
	if secretName(name) {
		return true
	}
	_, changed := redact(name, b)
	return changed
}
