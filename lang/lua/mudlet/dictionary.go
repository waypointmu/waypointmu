// SPDX-License-Identifier: GPL-3.0-or-later

package mudlet

import (
	"slices"
	"strconv"
	"strings"
	"unicode"

	glua "github.com/itsnotyoutoday/gopher-lua"
)

// The profile's user dictionary (TSpellChecker): addWordToDictionary, removeWordFromDictionary,
// getDictionaryWordList, and spellCheckWord / spellSuggestWord against it. The words are kept as
// Mudlet keeps them, a count line then one word per line, in /profile/profile.dic (the world's vfs
// folder). There is no system (hunspell) dictionary: checking or suggesting against it answers
// Mudlet's message for a computer with none, "no main dictionaries found: ...".

const dictionaryFile = "profile.dic"

const unstorableWord = "the word \"%s\" cannot be stored in the user dictionary, it must have some text in it, fit on a single line, not start or end with whitespace, and contain no tab or \"/\" character"

func storableWord(w string) bool {
	return w != "" && w == strings.TrimSpace(w) && !strings.ContainsAny(w, "\n\r\t/")
}

func (m *Layer) dictWords() []string {
	if m.dict != nil {
		return m.dict
	}
	m.dict = []string{}
	if m.opts.Home == nil {
		return m.dict
	}
	b, err := m.opts.Home.ReadFile(dictionaryFile)
	if err != nil {
		return m.dict
	}
	for i, line := range strings.Split(string(b), "\n") {
		line = strings.TrimRight(line, "\r")
		if i == 0 {
			if _, err := strconv.Atoi(strings.TrimSpace(line)); err == nil {
				continue
			}
		}
		if line != "" && !slices.Contains(m.dict, line) {
			m.dict = append(m.dict, line)
		}
	}
	return m.dict
}

func (m *Layer) saveDict() {
	if m.opts.Home == nil {
		return
	}
	words := slices.Clone(m.dict)
	slices.Sort(words)
	_ = m.opts.Home.WriteFile(dictionaryFile, []byte(strconv.Itoa(len(words))+"\n"+strings.Join(words, "\n")+"\n"))
}

// editDistance is the Levenshtein distance between a and b, by character, ignoring case.
func editDistance(a, b string) int {
	ra, rb := []rune(strings.ToLower(a)), []rune(strings.ToLower(b))
	prev := make([]int, len(rb)+1)
	cur := make([]int, len(rb)+1)
	for j := range prev {
		prev[j] = j
	}
	for i := 1; i <= len(ra); i++ {
		cur[0] = i
		for j := 1; j <= len(rb); j++ {
			cost := 1
			if unicode.ToLower(ra[i-1]) == unicode.ToLower(rb[j-1]) {
				cost = 0
			}
			cur[j] = min(prev[j]+1, cur[j-1]+1, prev[j-1]+cost)
		}
		prev, cur = cur, prev
	}
	return prev[len(rb)]
}

func (m *Layer) installDictionary() {
	const noSystem = "no main dictionaries found: Mudlet has not been able to find any dictionary files to use so is unable to "
	m.fn("addWordToDictionary", func(L *glua.LState) int {
		w := strArg(L, "addWordToDictionary", 1, "word")
		if !storableWord(w) {
			return warn(L, false, unstorableWord, w)
		}
		if slices.Contains(m.dictWords(), w) {
			return warn(L, false, "the word \"%s\" already seems to be in the user dictionary", w)
		}
		m.dict = append(m.dict, w)
		m.saveDict()
		return pushTrue(L)
	})
	m.fn("removeWordFromDictionary", func(L *glua.LState) int {
		w := strArg(L, "removeWordFromDictionary", 1, "word")
		i := slices.Index(m.dictWords(), w)
		if i < 0 {
			if !storableWord(w) {
				return warn(L, false, unstorableWord, w)
			}
			return warn(L, false, "the word \"%s\" does not seem to be in the user dictionary", w)
		}
		m.dict = slices.Delete(m.dict, i, i+1)
		m.saveDict()
		return pushTrue(L)
	})
	m.fn("getDictionaryWordList", func(L *glua.LState) int {
		words := slices.Clone(m.dictWords())
		slices.Sort(words)
		t := L.CreateTable(len(words), 0)
		for _, w := range words {
			t.Append(glua.LString(w))
		}
		L.Push(t)
		return 1
	})
	m.fn("spellCheckWord", func(L *glua.LState) int {
		w := strArg(L, "spellCheckWord", 1, "word")
		user := false
		if L.GetTop() > 1 {
			user = boolArg(L, "spellCheckWord", 2, "check profile dictionary {use 'false' or omit to check against system dictionary}")
		}
		if !user {
			return warn(L, false, noSystem+"check your word")
		}
		L.Push(glua.LBool(slices.Contains(m.dictWords(), w)))
		return 1
	})
	m.fn("spellSuggestWord", func(L *glua.LState) int {
		w := strArg(L, "spellSuggestWord", 1, "word")
		user := false
		if L.GetTop() > 1 {
			user = boolArg(L, "spellSuggestWord", 2, "check profile dictionary {use 'false' or omit to check against system dictionary}")
		}
		if !user {
			return warn(L, false, noSystem+"make suggestions for your word")
		}
		var out []string
		for _, d := range m.dictWords() {
			if d != w && editDistance(d, w) <= 2 {
				out = append(out, d)
			}
		}
		slices.SortFunc(out, func(a, b string) int { return editDistance(a, w) - editDistance(b, w) })
		t := L.CreateTable(len(out), 0)
		for _, s := range out {
			t.Append(glua.LString(s))
		}
		L.Push(t)
		return 1
	})
}
