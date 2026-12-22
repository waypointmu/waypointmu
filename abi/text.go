// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
)

// The TinyFugue binder's text form (TF is string-based: variables, commands, macros). It does not
// bind per call: one generic command (/abi, app/engine/abicmd.go) takes the entry's path and its
// arguments as text, calls the same handler through Invoke, and hands the result back as text.

// TFOffered reports whether the TF binder offers the entry.
func (e *Entry) TFOffered() bool { return e.TF != "none" && e.Handler != nil && e.TierOf() != Native }

// ParseText reads arguments from TF text: either one JSON array ("[1, \"a\"]"), or words separated
// by spaces. In the word form a "double quoted" word is a string with spaces; a bare word is JSON
// when it is (a number, true, false, null, {...}, [...]), else a string. A function argument cannot
// be given: an entry that needs one is not offered to TF.
func ParseText(text string) (Args, error) {
	text = strings.TrimSpace(text)
	if strings.HasPrefix(text, "[") {
		var a []any
		if err := json.Unmarshal([]byte(text), &a); err == nil {
			return Args(a), nil
		}
	}
	var out Args
	for text != "" {
		var w string
		var quoted bool
		switch text[0] {
		case '"':
			end := -1
			for i := 1; i < len(text); i++ {
				if text[i] == '\\' {
					i++
				} else if text[i] == '"' {
					end = i
					break
				}
			}
			if end < 0 {
				return nil, errors.New("an unterminated quote")
			}
			if err := json.Unmarshal([]byte(text[:end+1]), &w); err != nil {
				return nil, fmt.Errorf("a bad quoted word: %v", err)
			}
			quoted = true
			text = strings.TrimSpace(text[end+1:])
		case '{', '[':
			depth, end, inStr := 0, -1, false
			for i := 0; i < len(text) && end < 0; i++ {
				switch c := text[i]; {
				case inStr:
					if c == '\\' {
						i++
					} else if c == '"' {
						inStr = false
					}
				case c == '"':
					inStr = true
				case c == '{' || c == '[':
					depth++
				case c == '}' || c == ']':
					depth--
					if depth == 0 {
						end = i
					}
				}
			}
			if end < 0 {
				return nil, errors.New("an unterminated {...} or [...]")
			}
			var v any
			if err := json.Unmarshal([]byte(text[:end+1]), &v); err != nil {
				return nil, fmt.Errorf("a bad JSON word: %v", err)
			}
			out = append(out, v)
			text = strings.TrimSpace(text[end+1:])
			continue
		default:
			i := strings.IndexAny(text, " \t")
			if i < 0 {
				i = len(text)
			}
			w, text = text[:i], strings.TrimSpace(text[i:])
		}
		if quoted {
			out = append(out, w)
			continue
		}
		var v any
		if json.Unmarshal([]byte(w), &v) == nil && !strings.HasPrefix(w, "\"") {
			out = append(out, v)
		} else {
			out = append(out, w)
		}
	}
	return out, nil
}

// FormatResult is a result as TF text: a string as it is, nothing as "", anything else as JSON.
func FormatResult(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return x
	}
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Sprint(v)
	}
	return string(b)
}

// CallText runs the entry at path with TF text arguments and returns the result as TF text.
func CallText(c Ctx, path, argText string) (string, error) {
	e, ok := Lookup(path)
	if !ok {
		return "", fmt.Errorf("no such entry %q (try /abi -l)", path)
	}
	if !e.TFOffered() {
		return "", fmt.Errorf("%s is not offered to TinyFugue (use /js or /lua)", path)
	}
	a, err := ParseText(argText)
	if err != nil {
		return "", err
	}
	v, err := Invoke(c, e, a)
	if err != nil {
		return "", err
	}
	return FormatResult(plain(v)), nil
}

// plain makes a handler result JSON-shaped (structs through JSON).
func plain(v any) any {
	switch v.(type) {
	case nil, bool, float64, string, []any, map[string]any:
		return v
	}
	b, err := json.Marshal(v)
	if err != nil {
		return nil
	}
	var out any
	_ = json.Unmarshal(b, &out)
	return out
}

// HelpText is the /abi help generated from the table: one line per offered entry.
func HelpText() string {
	var b strings.Builder
	b.WriteString("/abi [-c macro] <path> [args...]: call a wpmu.* entry. Arguments are words (a number, true, false, null, {json} or [json] stays that type; \"quote\" a string with spaces) or one JSON array. The result is in %{abi_result} (and printed with -p); an error is in %{abi_error}; -c runs /macro <result>. /abi -l lists the entries; /abi -h <path> describes one.\n")
	for _, e := range Table() {
		if !e.TFOffered() {
			continue
		}
		fmt.Fprintf(&b, "  %s(%s)\n", e.Path, strings.Join(e.ParamNames(), ", "))
	}
	return b.String()
}
