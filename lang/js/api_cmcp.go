// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"unicode/utf8"

	"github.com/itsnotyoutoday/waypointmu/gmcp"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/ui"
)

// Generic services the cmcp-0.2 extension needs (docs/design/09-cmcp-0.3.md, part 7): a per-session
// GMCP namespace claim that delivers each message as it arrives (not merged into the GMCP tree),
// hashing and base64 decoding for definitions and inline packs, and evaluation of CMCP's
// expression language for action arguments. None of it is CMCP-specific logic.
var cmcpAPI = []APIEntry{
	{"gmcp.claim", Sync, []string{"prefix", "fn"}},
	{"gmcp.release", Sync, []string{"handle"}},
	{"crypto.sha256", Sync, []string{"input"}},
	{"encoding.base64ToText", Sync, []string{"b64"}},
	{"ui._raw.cmcpEval", Sync, []string{"expr", "locals"}},
	{"ui._raw.cmcpCheck", Sync, []string{"expr"}},
}

func init() {
	API = append(API, cmcpAPI...)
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
		// ui._raw.cmcpEval(expr, locals): a CMCP expression (cmcp spec 06 6.8) against this world's
		// "cmcp" data root and the given locals ({ui, ctx, row, value, index}).
		"ui._raw.cmcpEval": func(r *Realm, a args) (any, error) {
			t := r.rt.rs.o.UI
			if t == nil {
				return nil, errors.New("ui is not available")
			}
			locals, _ := a.any(1).(map[string]any)
			lv := make(map[string]ui.Value, len(locals))
			for k, v := range locals {
				lv[k] = v
			}
			return t.EvalCMCP(r.session(), a.str(0), lv)
		},
		// ui._raw.cmcpCheck(expr): "" when the expression parses, else the reason (packs are
		// checked whole at load time).
		"ui._raw.cmcpCheck": func(_ *Realm, a args) (any, error) {
			if _, err := ui.ParseCMCPExpr(a.str(0)); err != nil {
				return err.Error(), nil
			}
			return "", nil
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
