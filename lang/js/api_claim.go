// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/perm"
)

// A per-session GMCP namespace claim that delivers each message as it arrives (not merged into the
// GMCP tree), and the hashing and base64 decoding a script needs to check what arrived that way.
var claimAPI = []APIEntry{
	{"gmcp.claim", Sync, []string{"prefix", "fn"}},
	{"gmcp.release", Sync, []string{"handle"}},
	{"crypto.sha256", Sync, []string{"input"}},
	{"encoding.base64ToText", Sync, []string{"b64"}},
}

func init() {
	API = append(API, claimAPI...)
	fns := map[string]syncFn{
		// gmcp.claim(prefix, fn): fn(pkg, data) for every message of this world's session whose
		// package the prefix covers. Returns a handle for gmcp.release.
		"gmcp.claim": func(r *Realm, a args) (any, error) {
			prefix := a.str(0)
			if err := r.check(perm.GMCP(prefix)); err != nil {
				return nil, err
			}
			g := r.rt.rs.o.GMCP
			if g == nil {
				return nil, errors.New("GMCP is not available")
			}
			cb, err := a.cb(1)
			if err != nil {
				return nil, err
			}
			release, err := g.ClaimSession(r.session(), prefix, func(m gmcp.Message) {
				_, _ = r.fire(callHandler, "gmcp "+m.Package, cb, m.Package, m.Data)
			})
			if err != nil {
				return nil, err
			}
			r.nextSub++
			h := r.nextSub
			r.subs[h] = release
			return h, nil
		},
		"gmcp.release": func(r *Realm, a args) (any, error) { r.unsubscribe(int(a.num(0))); return nil, nil },

		// crypto.sha256(input): hex SHA-256 of a string (as UTF-8) or of {base64: string | string[]}
		// (the decoded bytes, parts concatenated).
		"crypto.sha256": func(_ *Realm, a args) (any, error) {
			b, err := bytesOf(a, 0)
			if err != nil {
				return nil, err
			}
			s := sha256.Sum256(b)
			return hex.EncodeToString(s[:]), nil
		},
		// encoding.base64ToText(b64 | b64[]): the decoded bytes, parts concatenated, as UTF-8 text.
		"encoding.base64ToText": func(_ *Realm, a args) (any, error) {
			b, err := decode64(a, 0)
			if err != nil {
				return nil, err
			}
			if !utf8.Valid(b) {
				return nil, errors.New("base64ToText: not UTF-8")
			}
			return string(b), nil
		},
	}
	for k, v := range fns {
		syncFns[k] = v
	}
}

func bytesOf(a args, i int) ([]byte, error) {
	var s string
	if i < len(a) && json.Unmarshal(a[i], &s) == nil {
		return []byte(s), nil
	}
	var o struct {
		Base64 json.RawMessage `json:"base64"`
	}
	if i < len(a) && json.Unmarshal(a[i], &o) == nil && o.Base64 != nil {
		return decode64(args{o.Base64}, 0)
	}
	return nil, errors.New("sha256: input must be a string or {base64}")
}

func decode64(a args, i int) ([]byte, error) {
	if i >= len(a) {
		return nil, errors.New("base64: missing input")
	}
	var parts []string
	var one string
	if json.Unmarshal(a[i], &one) == nil {
		parts = []string{one}
	} else if json.Unmarshal(a[i], &parts) != nil {
		return nil, errors.New("base64: input must be a string or an array of strings")
	}
	var out []byte
	for _, p := range parts {
		b, err := base64.StdEncoding.DecodeString(p)
		if err != nil {
			return nil, err
		}
		out = append(out, b...)
	}
	return out, nil
}
