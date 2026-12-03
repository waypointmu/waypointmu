// SPDX-License-Identifier: GPL-3.0-or-later

package devtools

import (
	"encoding/json"
	"regexp"
	"strings"
)

// Hidden replaces a secret in a recorded frame.
const Hidden = "•••"

// secretLines recognise outgoing lines that carry a password by their shape: the same patterns the
// input history uses (connect <name> <password> and its short forms, @password, @newpassword).
// The first group is kept, the rest of the line is hidden.
var secretLines = []*regexp.Regexp{
	regexp.MustCompile(`(?i)^(\s*(?:co|con|conn|conne|connec|connect|cr|cre|crea|creat|create)\s+(?:"[^"]*"|\S+)\s+)(\S.*)$`),
	regexp.MustCompile(`(?i)^(\s*@(?:pass|password|newpass|newpassword)\s+)(\S.*)$`),
}

// redactText hides passwords in outgoing text, line by line. It reports whether anything changed.
func redactText(s string) (string, bool) {
	lines := strings.SplitAfter(s, "\n")
	changed := false
	for i, ln := range lines {
		body := strings.TrimRight(ln, "\r\n")
		end := ln[len(body):]
		for _, re := range secretLines {
			if m := re.FindStringSubmatch(body); m != nil {
				lines[i] = m[1] + Hidden + end
				changed = true
				break
			}
		}
	}
	if !changed {
		return s, false
	}
	return strings.Join(lines, ""), true
}

// redactValue hides the value of every key containing "pass" (any case) in decoded JSON.
func redactValue(v any) (any, bool) {
	switch t := v.(type) {
	case map[string]any:
		changed := false
		out := make(map[string]any, len(t))
		for k, x := range t {
			if strings.Contains(strings.ToLower(k), "pass") {
				out[k] = Hidden
				changed = true
				continue
			}
			nx, c := redactValue(x)
			out[k] = nx
			changed = changed || c
		}
		return out, changed
	case []any:
		changed := false
		out := make([]any, len(t))
		for i, x := range t {
			nx, c := redactValue(x)
			out[i] = nx
			changed = changed || c
		}
		return out, changed
	}
	return v, false
}

// redactOut applies the outgoing rules to a decoded frame.
func redactOut(f *Frame) {
	switch f.Kind {
	case KindText:
		if t, ok := redactText(f.Text); ok {
			f.Text, f.Raw, f.Redacted = t, []byte(t), true
		}
	case KindSB:
		if f.Proto != "gmcp" {
			return
		}
		if f.Value != nil {
			if v, ok := redactValue(f.Value); ok {
				f.Value, f.Redacted = v, true
				b, _ := json.Marshal(v)
				f.Raw = sbRaw(byte(f.Opt), append([]byte(f.Name+" "), b...))
			}
			return
		}
		// not JSON: hide the whole body when it mentions a password
		if strings.Contains(strings.ToLower(f.Text), "pass") {
			f.Text, f.Redacted = Hidden, true
			f.Raw = sbRaw(byte(f.Opt), []byte(f.Name+" "+Hidden))
		}
	}
}
