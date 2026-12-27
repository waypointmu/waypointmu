// SPDX-License-Identifier: GPL-3.0-or-later

package diaglog

import (
	"regexp"
	"strings"
)

// Hidden replaces a secret.
const Hidden = "[redacted]"

// The rules err on the side of removing too much: a log that lost a harmless word is still useful,
// a log that kept a password is not. They run on every entry before it is written, and again on
// whatever leaves in a bug report.
type rule struct {
	re   *regexp.Regexp
	repl string
}

var rules = []rule{
	// connect <name> <password> and create <name> <password>, anywhere (quoted names allowed)
	{regexp.MustCompile(`(?i)\b((?:connect|create)\s+(?:"[^"]*"|'[^']*'|\S+)\s+)("[^"]*"|'[^']*'|[^\s|]+)`), `${1}` + Hidden},
	// the short forms (co, con, ch, char, cr, login...) where a typed line starts: the start, or after a quote, '>' or ':'
	{regexp.MustCompile(`(?i)((?:^|["'>:]\s*)(?:co|con|conn|conne|connec|ch|cha|char|cr|cre|crea|creat|login|log)\s+(?:"[^"]*"|\S+)\s+)([^\s|]+)`), `${1}` + Hidden},
	// @password old=new, @newpassword ..., @pcreate name=password: the rest of the line
	{regexp.MustCompile(`(?i)(@(?:new)?pass(?:word)?\s+|@pcreate\s+)([^|]+)`), `${1}` + Hidden},
	// a TinyFugue world definition carries a character and a password: keep the command, drop the arguments
	{regexp.MustCompile(`(?i)((?:^|[\s"'>:])/(?:add[a-z]*|world)\b)([^|]*)`), `${1} ` + Hidden},
	// squatter pairing codes
	{regexp.MustCompile(`(?i)((?:^|[\s"'>:])/(?:(?:squatter|relay)\s+)?pair\w*\s+)\S+`), `${1}` + Hidden},
	{regexp.MustCompile(`(?i)(pair(?:ing)?[ _-]?code\s*[:=]\s*)("[^"]*"|\S+)`), `${1}` + Hidden},
	// a GMCP login (Char.Login, Core.Login, Char.Login.Credentials...): its whole body
	{regexp.MustCompile(`(?i)(\b(?:char|core|client|account)\.login[\w.]*\s+)([^|]+)`), `${1}` + Hidden},
	// Authorization headers
	{regexp.MustCompile(`(?i)(authorization["']?\s*[:=]\s*)((?:bearer|basic)\s+)?("[^"]*"|[^\s,;|]+)`), `${1}` + Hidden},
	// fields that hold secrets, as JSON, key=value or key: value
	{regexp.MustCompile(`(?i)("?[\w.-]*(?:pass(?:word|wd|phrase)?|pwd|secret|token|api[_-]?key|private[_-]?key|privkey|session[_-]?key|cookie|credentials?)[\w.-]*"?\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;&}\]|]+)`), `${1}` + Hidden},
	// free text: "my password is hunter2"
	{regexp.MustCompile(`(?i)(\b(?:password|passwd|passphrase)\s+(?:is|was|=)\s+)(\S+)`), `${1}` + Hidden},
	// an address's query (a signed download's signature, a login's token)
	{regexp.MustCompile(`(?i)(\b(?:https?|wss?)://[^\s"'|?#]+\?)[^\s"'|)\]}>]+`), `${1}` + Hidden},
	// user:password@ (or a token@) in an address
	{regexp.MustCompile(`(?i)(://)[^/\s@|]+@`), `${1}` + Hidden + `@`},
}

// triggers: a line holding none of them cannot match a rule (the regular expressions are skipped).
var triggers = []string{"connect", "create", "co", "ch", "cr", "log", "pass", "pwd", "/", "pair", "auth", "secret", "token",
	"key", "cookie", "credential", "://"}

// longToken finds key-like strings; pure hex (a content hash) and paths are left alone.
var (
	longToken = regexp.MustCompile(`[A-Za-z0-9+/_\-]{40,}={0,2}`)
	hexOnly   = regexp.MustCompile(`^[0-9a-fA-F]+$`)
)

// Redact removes passwords, login lines, keys and tokens from one line; it returns the clean line
// and how many things it removed.
func Redact(s string) (string, int) {
	n := 0
	low := strings.ToLower(s)
	hit := false
	for _, t := range triggers {
		if strings.Contains(low, t) {
			hit = true
			break
		}
	}
	if hit {
		for _, r := range rules {
			if !r.re.MatchString(s) {
				continue
			}
			s = r.re.ReplaceAllStringFunc(s, func(m string) string {
				out := r.re.ReplaceAllString(m, r.repl)
				if out != m {
					n++
				}
				return out
			})
		}
	}
	if hasLongRun(s) {
		s = longToken.ReplaceAllStringFunc(s, func(m string) string {
			if hexOnly.MatchString(m) || strings.Contains(m, "/") || !hasDigit(m) {
				return m
			}
			n++
			return Hidden
		})
	}
	return s, n
}

// RedactText is Redact for a block of text, line by line.
func RedactText(s string) (string, int) {
	total := 0
	lines := strings.Split(s, "\n")
	for i, l := range lines {
		c, n := Redact(l)
		lines[i] = c
		total += n
	}
	return strings.Join(lines, "\n"), total
}

func hasDigit(s string) bool { return strings.ContainsAny(s, "0123456789") }

// hasLongRun is true when s has 40 or more key-like characters in a row.
func hasLongRun(s string) bool {
	run := 0
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '+' || c == '/' || c == '_' || c == '-' {
			if run++; run >= 40 {
				return true
			}
		} else {
			run = 0
		}
	}
	return false
}
