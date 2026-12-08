// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"bytes"
	"encoding/json"
	"regexp"
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/diaglog"
)

// Scrubber removes secrets from what goes out: the passwords the client knows, the server's own
// token, and whatever looks like a password, login line, key or token (diaglog's rules, which err
// on the side of removing too much).
type Scrubber struct{ secrets []string }

func newScrubber(secrets []string) *Scrubber {
	s := &Scrubber{}
	for _, x := range secrets {
		if x = strings.TrimSpace(x); x != "" {
			s.secrets = append(s.secrets, x)
		}
	}
	// the longest first, so that one secret inside another leaves nothing behind
	sort.Slice(s.secrets, func(i, j int) bool { return len(s.secrets[i]) > len(s.secrets[j]) })
	return s
}

// Text cleans a line or a block of text.
func (s *Scrubber) Text(v string) string {
	for _, x := range s.secrets {
		if len(x) >= 4 {
			v = strings.ReplaceAll(v, x, diaglog.Hidden)
		} else {
			v = replaceWord(v, x)
		}
	}
	v, _ = diaglog.RedactText(v)
	return v
}

// replaceWord removes a very short secret where it stands as a word.
func replaceWord(v, x string) string {
	boundary := func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }
	var b strings.Builder
	for {
		i := strings.Index(v, x)
		if i < 0 {
			b.WriteString(v)
			return b.String()
		}
		before, _ := utf8.DecodeLastRuneInString(v[:i])
		after, _ := utf8.DecodeRuneInString(v[i+len(x):])
		b.WriteString(v[:i])
		if (i == 0 || boundary(before)) && (i+len(x) == len(v) || boundary(after)) {
			b.WriteString(diaglog.Hidden)
		} else {
			b.WriteString(x)
		}
		v = v[i+len(x):]
	}
}

// secretKey names a member whose value never goes out. "tokens" (a screen's palette) is not one.
var secretKey = regexp.MustCompile(`(?i)(password|passwd|passphrase|^pass$|[_.-]pass$|^pwd$|secret|token$|token[_.-]|credential|cookie|^auth$|authorization|api[_-]?key|private[_-]?key|session[_-]?key|signing[_-]?key)`)

// Value cleans any value that can be written as JSON.
func (s *Scrubber) Value(v any) any {
	b, err := json.Marshal(v)
	if err != nil {
		return diaglog.Hidden
	}
	var x any
	d := json.NewDecoder(bytes.NewReader(b))
	d.UseNumber()
	if d.Decode(&x) != nil {
		return diaglog.Hidden
	}
	return s.walk(x)
}

func (s *Scrubber) walk(v any) any {
	switch t := v.(type) {
	case string:
		return s.Text(t)
	case map[string]any:
		out := make(map[string]any, len(t))
		for k, x := range t {
			if secretKey.MatchString(k) && x != nil {
				out[k] = diaglog.Hidden
				continue
			}
			out[s.Text(k)] = s.walk(x)
		}
		return out
	case []any:
		for i := range t {
			t[i] = s.walk(t[i])
		}
	case json.Number:
		for _, x := range s.secrets {
			if len(x) >= 4 && t.String() == x {
				return diaglog.Hidden
			}
		}
	}
	return v
}

// clip cuts a string to at most n bytes at a rune boundary.
func clip(s string, n int) string {
	if len(s) <= n {
		return s
	}
	for n > 0 && !utf8.RuneStart(s[n]) {
		n--
	}
	return s[:n] + "..."
}

func oneLine(s string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return ' '
		}
		return r
	}, s)
}
