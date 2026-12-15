// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/display"
	"github.com/waypointmu/waypointmu/perm"
)

// The fast host path: the hot wpmu.* functions whose arguments are plain scalars take them as
// engine values (no JSON text each way) through __wpmu_fh. The prelude sends a call down the path
// only when no argument is a function or an object; everything else, and every other function,
// crosses as before (api.go sync). The permission checks (contain), the error text and the
// results are those of the JSON path; the golden API shape does not change.

type fastFn func(r *Realm, a []any) (any, error)

var fastFns map[string]fastFn

func init() {
	logFn := func(level string) fastFn {
		return func(r *Realm, a []any) (any, error) {
			r.rt.rs.logf(level, r.id, "%s", fastStr(a, 0))
			return nil, nil
		}
	}
	fastFns = map[string]fastFn{
		"line.text": func(r *Realm, _ []any) (any, error) {
			if r.cur == nil {
				return nil, errors.New("no current line (only inside a trigger handler)")
			}
			if r.cur.Input != nil {
				return *r.cur.Input, nil
			}
			return r.cur.Cursor.Text(), nil
		},
		"line.gag": func(r *Realm, _ []any) (any, error) {
			if r.cur == nil || r.cur.Cursor == nil {
				return nil, errors.New("no current line (only inside a line trigger handler)")
			}
			r.cur.Cursor.Gag()
			return nil, nil
		},
		"line.replace": func(r *Realm, a []any) (any, error) {
			if r.cur == nil {
				return nil, errors.New("no current line (only inside a trigger handler)")
			}
			if r.cur.Input != nil {
				*r.cur.Input = fastStr(a, 0)
				return nil, nil
			}
			r.cur.Cursor.Replace(fastStr(a, 0))
			return nil, nil
		},
		"perm.has": func(r *Realm, a []any) (any, error) {
			c := fastStr(a, 0)
			if strings.HasPrefix(c, "exec:") {
				b, _ := json.Marshal([]string{c})
				var raw args
				_ = json.Unmarshal(b, &raw)
				return syncFns["perm.has"](r, raw)
			}
			return r.check(perm.Capability(c)) == nil, nil
		},
		"supports": func(r *Realm, a []any) (any, error) {
			var c display.Caps
			if r.rt.rs.o.Display != nil {
				c = r.rt.rs.o.Display(r.rt.world)
			}
			return c.Supports(fastStr(a, 0), display.SupportOptions{JS: true, Session: true}).String(), nil
		},
		"events.raise": func(r *Realm, a []any) (any, error) {
			rest := make([]any, 0, len(a))
			for i := 1; i < len(a); i++ {
				switch x := a[i].(type) {
				case int:
					rest = append(rest, float64(x))
				case int64:
					rest = append(rest, float64(x))
				case float64:
					if math.IsNaN(x) || math.IsInf(x, 0) {
						rest = append(rest, nil) // JSON has no NaN: null, as JSON.stringify gives
					} else if x == 0 {
						rest = append(rest, 0.0) // JSON.stringify(-0) is "0"
					} else {
						rest = append(rest, x)
					}
				case string:
					rest = append(rest, validJSString(x))
				default:
					rest = append(rest, a[i])
				}
			}
			r.rt.rs.bus.Raise(r.session(), fastStr(a, 0), rest...)
			return nil, nil
		},
		"log.info":  logFn("info"),
		"log.warn":  logFn("warn"),
		"log.error": logFn("error"),
	}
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
			return nil, fmt.Errorf("wpmu.%s: %w", name, err)
		}
		v, err := fn(r, in[1:])
		if err != nil {
			return nil, fmt.Errorf("wpmu.%s: %w", name, err)
		}
		return v, nil
	})
}
