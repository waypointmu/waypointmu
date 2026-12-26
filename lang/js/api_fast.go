// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"fmt"
	"unicode/utf8"
)

// The fast host path: the hot wpmu.* functions whose arguments are plain scalars take them as
// engine values (no JSON text each way) through __wpmu_fh. The prelude sends a call down the path
// only when no argument is a function or an object; everything else, and every other function,
// crosses as before (api.go sync). The permission checks (contain), the error text and the
// results are those of the JSON path; the golden API shape does not change.

type fastFn func(r *Realm, a []any) (any, error)

var fastFns map[string]fastFn

func init() {
	fastFns = map[string]fastFn{}
}

// fastStr is argument i as a string, "" when it is missing or not a string (args.str's rule).
func fastStr(a []any, i int) string {
	if i < len(a) {
		s, _ := a[i].(string)
		return validJSString(s)
	}
	return ""
}

// validJSString is s as the JSON path would deliver it: the engine hands a lone surrogate over as
// its three WTF-8 bytes (invalid UTF-8), where JSON text round-trips it to one U+FFFD.
func validJSString(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	b := make([]byte, 0, len(s))
	for i := 0; i < len(s); {
		r, n := utf8.DecodeRuneInString(s[i:])
		if r == utf8.RuneError && n == 1 {
			if i+2 < len(s) && s[i] == 0xED && s[i+1] >= 0xA0 && s[i+1] <= 0xBF && s[i+2] >= 0x80 && s[i+2] <= 0xBF {
				n = 3 // a lone surrogate
			}
			b = append(b, "\uFFFD"...)
			i += n
			continue
		}
		b = append(b, s[i:i+n]...)
		i += n
	}
	return string(b)
}

// installFast registers __wpmu_fh, the host side of the fast path.
func (r *Realm) installFast() error {
	return r.vm.Host("__wpmu_fh", func(in []any) (any, error) {
		if len(in) == 0 {
			return nil, errors.New("wpmu: bad host call")
		}
		name, _ := in[0].(string)
		fn := fastFns[name]
		if fn == nil {
			return nil, fmt.Errorf("wpmu.%s is not a fast function", name)
		}
		if err := r.contain(name, nil); err != nil {
			return nil, fmt.Errorf("%s: %w", apiName(name), err)
		}
		v, err := fn(r, in[1:])
		if err != nil {
			return nil, fmt.Errorf("%s: %w", apiName(name), err)
		}
		return v, nil
	})
}
