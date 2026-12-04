// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"encoding/json"
	"fmt"
	"strings"
)

// Scopes is a manifest's "scope" (docs/design/25 2.1, 24 1.2): where a package may run, "world"
// (one jailed copy per world it is active in) or "global" (once for the whole client). It is
// written as one string or as a list; with a list the first is the default and the others are the
// scopes the user may move it to (a re-activation, never an edit of the package).
//
//	"scope": "world"
//	"scope": ["global", "world"]
//
// Decoding never fails (any other shape is kept as written); Check says whether it is valid.
type Scopes []string

// Scope values.
const (
	ScopeWorld  = "world"
	ScopeGlobal = "global"
)

// UnmarshalJSON reads one string or a list of strings.
func (s *Scopes) UnmarshalJSON(b []byte) error {
	var one string
	if err := json.Unmarshal(b, &one); err == nil {
		*s = nil
		if strings.TrimSpace(one) != "" {
			*s = Scopes{one}
		}
		return nil
	}
	var list []string
	if err := json.Unmarshal(b, &list); err != nil {
		// kept as written, so the rest of the manifest still reads and Check names it
		*s = Scopes{string(b)}
		return nil
	}
	*s = Scopes(list)
	return nil
}

// MarshalJSON writes one scope as a string, several as a list.
func (s Scopes) MarshalJSON() ([]byte, error) {
	if len(s) == 1 {
		return json.Marshal(s[0])
	}
	return json.Marshal([]string(s))
}

// Check reports a scope that is neither world nor global, or one listed twice.
func (s Scopes) Check() error {
	seen := map[string]bool{}
	for _, x := range s {
		x = strings.ToLower(strings.TrimSpace(x))
		if x != ScopeWorld && x != ScopeGlobal {
			return fmt.Errorf("scope %q: want %q or %q", x, ScopeWorld, ScopeGlobal)
		}
		if seen[x] {
			return fmt.Errorf("scope %q is listed twice", x)
		}
		seen[x] = true
	}
	return nil
}

// Norm is the list in lower case, or def alone when the manifest says nothing.
func (s Scopes) Norm(def string) []string {
	if len(s) == 0 {
		return []string{def}
	}
	out := make([]string, 0, len(s))
	for _, x := range s {
		out = append(out, strings.ToLower(strings.TrimSpace(x)))
	}
	return out
}

// Default is the first scope, or def when the manifest says nothing.
func (s Scopes) Default(def string) string { return s.Norm(def)[0] }

// Has reports whether scope x is listed (def standing in for an empty list).
func (s Scopes) Has(x, def string) bool {
	for _, y := range s.Norm(def) {
		if y == x {
			return true
		}
	}
	return false
}
