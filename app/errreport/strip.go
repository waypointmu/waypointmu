// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package errreport

import (
	"regexp"
	"slices"
	"strings"
	"unicode"
)

// Strip reduces an error to what says what went wrong and nothing else. A package's error text can
// carry anything, so only words script engines and the package manager use are kept: quoted text,
// numbers, addresses, paths and names become "_". lang is "js", "lua", or "" for the package
// manager's own errors.
func Strip(raw, lang string) (errType, message, location string) {
	location = locationOf(raw)
	first, _, _ := strings.Cut(raw, "\n")
	named := typeRe.FindString(first)
	switch {
	case lang == "":
		errType = "InstallError"
	case named != "":
		errType = named
	case lang == "lua":
		errType = "LuaError"
	default:
		errType = "Error"
	}
	text := fileAtRe.ReplaceAllString(raw, "")
	if named != "" {
		text = regexp.MustCompile(`^\s*(?:Uncaught )?`+named+`:\s*`).ReplaceAllString(text, "")
	}
	return errType, stripMessage(text), location
}

var (
	vocab  = set(words)
	proper = set(properWords)

	typeRe   = regexp.MustCompile(`\b(` + strings.Join(errorTypes, "|") + `)\b`)
	fileAtRe = regexp.MustCompile(`^(?:[A-Za-z0-9_.-]+\.(?:mjs|js|lua):\d+(?::\d+)?:\s*)`)
	locRe    = regexp.MustCompile(`(?:^|[\s(\["'/\\])([A-Za-z0-9_][A-Za-z0-9_.-]{0,38}\.(?:mjs|js|lua))(?:"\])?:(\d{1,6})(?::(\d{1,6}))?`)
	chunkRe  = regexp.MustCompile(`\[string "([^"\n]{0,200})"\]:(\d{1,6}):`)
	traceRe  = regexp.MustCompile(`^\s*(at |stack traceback)`)
	aposRe   = regexp.MustCompile(`([A-Za-z])['’]((?:t|s|re|ll|ve|d|m)\b)`)
	quotedRe = regexp.MustCompile("\"(?:\\\\.|[^\"\\\\])*\"|'(?:\\\\.|[^'\\\\])*'|`(?:\\\\.|[^`\\\\])*`|“[^”]*”|‘[^’]*’|«[^»]*»")
	openRe   = regexp.MustCompile("[\"'`“”‘’«»].*$")
	pathRe   = regexp.MustCompile(`\S*(?:://|@|[\\/])\S*`)
	otherRe  = regexp.MustCompile(`[^\x20-\x7e]+`)
	digitRe  = regexp.MustCompile(`\S*\d\S*`)
	wordRe   = regexp.MustCompile(`[A-Za-z]+`)
	keptRe   = regexp.MustCompile(`[^A-Za-z _:(),.=<>+*-]+`)
	blanksRe = regexp.MustCompile(`_(?:[ .:,()=<>+*-]*_)+`)
	spaceRe  = regexp.MustCompile(`\s+`)
	letterRe = regexp.MustCompile(`[A-Za-z_]`)
	stopRe   = regexp.MustCompile(`[.:]\s*$`)
)

func set(s string) map[string]bool {
	m := map[string]bool{}
	for _, w := range strings.Fields(s) {
		m[w] = true
	}
	return m
}

// locationOf is a file name (no folders) and line in the package's code, or "".
func locationOf(raw string) string {
	if m := locRe.FindStringSubmatch(raw); m != nil {
		out := m[1] + ":" + m[2]
		if m[3] != "" {
			out += ":" + m[3]
		}
		return out
	}
	if m := chunkRe.FindStringSubmatch(raw); m != nil {
		return "chunk:" + m[2]
	}
	return ""
}

func stripMessage(raw string) string {
	if len(raw) > 2000 {
		raw = strings.ToValidUTF8(raw[:2000], "")
	}
	s := ""
	for _, l := range strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n") {
		if strings.TrimSpace(l) != "" && !traceRe.MatchString(l) {
			s = l
			break
		}
	}
	s = chunkRe.ReplaceAllString(s, " ")
	s = aposRe.ReplaceAllString(s, "$1$2") // apostrophes inside words are not quotes
	s = quotedRe.ReplaceAllString(s, " _ ")
	s = openRe.ReplaceAllString(s, " _ ") // a quote left open takes the rest with it
	s = pathRe.ReplaceAllString(s, " _ ")
	s = otherRe.ReplaceAllString(s, " _ ")
	s = digitRe.ReplaceAllString(s, " _ ")
	var out strings.Builder
	last := 0
	for _, at := range wordRe.FindAllStringIndex(s, -1) {
		out.WriteString(s[last:at[0]])
		last = at[1]
		w := s[at[0]:at[1]]
		switch {
		case proper[w] || slices.Contains(errorTypes, w):
		case !vocab[strings.ToLower(w)]:
			w = "_"
		default:
			// a capital in the middle of a sentence is how a name looks
			before := s[:at[0]]
			firstWord := !letterRe.MatchString(before) || stopRe.MatchString(before)
			if unicode.IsUpper(rune(w[0])) && !firstWord && !camel(w[1:]) {
				w = "_"
			}
		}
		out.WriteString(w)
	}
	out.WriteString(s[last:])
	s = keptRe.ReplaceAllString(out.String(), " ")
	s = blanksRe.ReplaceAllString(s, "_")
	s = strings.TrimSpace(spaceRe.ReplaceAllString(s, " "))
	s = strings.ReplaceAll(strings.ReplaceAll(s, "( ", "("), " )", ")")
	if len(s) > 200 {
		s = s[:200]
	}
	return strings.TrimSpace(s)
}

var camelRe = regexp.MustCompile(`^[a-z]*[A-Z]`)

func camel(rest string) bool { return camelRe.MatchString(rest) }
