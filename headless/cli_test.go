// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

func TestDecodeCLIResult(t *testing.T) {
	ok := map[string]CLIResult{
		``:     {},
		`null`: {},
		`{}`:   {},
		`{"exitCode":3,"stdout":"o","stderr":"e"}`: {3, "o", "e"},
		`{"exitCode":256}`:                         {255, "", ""}, // never 0 by masking
		`{"exitCode":-1}`:                          {255, "", ""},
		`{"exitCode":257}`:                         {1, "", ""},
	}
	for in, want := range ok {
		got, err := DecodeCLIResult(json.RawMessage(in))
		if err != nil || got != want {
			t.Errorf("%q: %+v %v", in, got, err)
		}
	}
	// not usable: the output that could be read stays, the exit code is 1, the result is not repeated
	for in, out := range map[string]string{`{"exitCode":null,"stdout":"o"}`: "o", `{"exitCode":1.5,"stdout":"o"}`: "o",
		`{"exitCode":"x","stdout":"o"}`: "o", `{"stdout":1}`: "", `5`: "", `"secret"`: ""} {
		got, err := DecodeCLIResult(json.RawMessage(in))
		var bad *ResultError
		if !errors.As(err, &bad) || got.ExitCode != 1 && in != `5` && in != `"secret"` || got.Stdout != out || strings.Contains(err.Error(), "secret") {
			t.Errorf("%s: %+v %v", in, got, err)
		}
	}
}

func TestStorageName(t *testing.T) {
	a, _ := storageName("dev/a/b")
	b, _ := storageName("a_b")
	c, _ := storageName("a%2Fb")
	if a == b || a == c || b == c {
		t.Errorf("collide: %q %q %q", a, b, c)
	}
	for _, id := range []string{"", ".", "..", "a\nb", "a\x00"} {
		if _, err := storageName(id); err == nil {
			t.Errorf("%q accepted", id)
		}
	}
	if n, err := storageName("../x"); err != nil || strings.ContainsAny(n, "/\\") {
		t.Errorf("%q %v", n, err)
	}
}

func TestLuaOptionsUseLimits(t *testing.T) {
	h, _ := newHost(t)
	o := Options{World: "w", Limits: func(string) core.ScriptLimits { return core.ScriptLimits{Deadline: core.Duration(time.Hour)} }}
	if lo := luaOptions(o, h); lo.Limits.Handler.Hard != time.Hour {
		t.Errorf("handler limit %v", lo.Limits.Handler.Hard)
	}
}
