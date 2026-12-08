// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

// Short keys for widgets (a1…a99, then b1…), so that a player can name one in a few strokes.
// A widget's key never changes: it is kept in the choices file under "keys", by
// "<package>#<widget>", and a key once given is not given to another widget. Only the client
// asks for them; no package can set one.

import (
	"strconv"
	"strings"
)

const (
	keysMember = "keys"
	keysPer    = 99
	maxKeys    = 26 * keysPer
)

// keyNumber is a key's place in the series a1…a99, b1…; -1 when s is not a key.
func keyNumber(s string) int {
	if len(s) < 2 || s[0] < 'a' || s[0] > 'z' || s[1] == '0' {
		return -1
	}
	n, err := strconv.Atoi(s[1:])
	if err != nil || n < 1 || n > keysPer || s[1:] != strconv.Itoa(n) {
		return -1
	}
	return int(s[0]-'a')*keysPer + n - 1
}

func keyName(i int) string { return string(rune('a'+i/keysPer)) + strconv.Itoa(i%keysPer+1) }

// Keys returns the key of every widget of the catalogue, wherever the player is, by the id
// Catalogue uses. A widget seen for the first time is given the next one and the file is
// written; the error is the writing's. A widget of a package that is not presented now, of the
// same widget id (another look of a screen), passes its key on.
func (w *World) Keys() (map[string]string, error) {
	all := w.catalogue()
	if len(all) == 0 {
		return nil, nil
	}
	stored := object(w.choices.doc, keysMember)
	next := 0
	// the stored entries of packages not presented, by widget id: the lowest key of each
	live := map[string]bool{}
	for _, c := range all {
		live[c.pkg.id+"#"+c.w.ID] = true
	}
	other := map[string]int{}
	for full, v := range stored {
		s, _ := v.(string)
		n := keyNumber(s)
		if n < 0 {
			continue
		}
		next = max(next, n+1)
		if _, id, ok := strings.Cut(full, "#"); ok && !live[full] {
			if old, seen := other[id]; !seen || n < old {
				other[id] = n
			}
		}
	}
	out := make(map[string]string, len(all))
	used := map[string]bool{}
	var fresh []catWidget
	for _, c := range all {
		s, _ := stored[c.pkg.id+"#"+c.w.ID].(string)
		if keyNumber(s) < 0 || used[s] {
			fresh = append(fresh, c)
			continue
		}
		out[c.id], used[s] = s, true
	}
	changed := false
	for _, c := range fresh {
		s := ""
		if n, ok := other[c.w.ID]; ok && !used[keyName(n)] {
			s = keyName(n)
		} else if next < maxKeys {
			s = keyName(next)
			next++
		} else {
			continue
		}
		ensure(w.choices.doc, keysMember)[c.pkg.id+"#"+c.w.ID] = s
		out[c.id], used[s], changed = s, true, true
	}
	if !changed {
		return out, nil
	}
	return out, w.choices.Save()
}
