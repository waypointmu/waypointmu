// SPDX-License-Identifier: GPL-3.0-or-later

package emoji

import "strings"

// Emoticons are the typed faces the "emojitype" option converts (docs/design/18, A5). Kept small
// on purpose: each must be unlikely as ordinary text when it stands alone.
var Emoticons = []struct{ Text, Emoji string }{
	{":)", "🙂"}, {":-)", "🙂"},
	{":(", "🙁"}, {":-(", "🙁"},
	{":D", "😄"}, {":-D", "😄"},
	{";)", "😉"}, {";-)", "😉"},
	{":P", "😛"}, {":-P", "😛"}, {":p", "😛"},
	{":O", "😮"}, {":o", "😮"},
	{":|", "😐"},
	{":/", "😕"},
	{":'(", "😢"},
	{":*", "😘"},
	{"<3", "❤️"}, {"</3", "💔"},
}

var emoticonMap = func() map[string]string {
	m := make(map[string]string, len(Emoticons))
	for _, e := range Emoticons {
		m[e.Text] = e.Emoji
	}
	return m
}()

// EmoticonAt finds an emoticon that ends at end (a byte offset) and stands alone: whitespace or
// the line's edge on both sides. It is never converted at the very start of the line (on MUSH and
// its relatives ':' starts a pose and ';' a semipose), nor anywhere in a line that starts with one
// of cmdPrefixes (TinyFugue's "/" commands). It returns where the emoticon starts and its emoji.
func EmoticonAt(text string, end int, cmdPrefixes ...string) (start int, emoji string, ok bool) {
	if end <= 0 || end > len(text) {
		return 0, "", false
	}
	if end < len(text) && !isSpace(text[end]) {
		return 0, "", false
	}
	for _, p := range cmdPrefixes {
		if p != "" && strings.HasPrefix(strings.TrimLeft(text, " \t"), p) {
			return 0, "", false
		}
	}
	start = end
	for start > 0 && !isSpace(text[start-1]) {
		start--
	}
	if start == 0 {
		return 0, "", false
	}
	e, ok := emoticonMap[text[start:end]]
	if !ok {
		return 0, "", false
	}
	return start, e, true
}

func isSpace(b byte) bool { return b == ' ' || b == '\t' || b == '\n' }
