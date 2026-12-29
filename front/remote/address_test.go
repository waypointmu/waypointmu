// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import "testing"

func TestParseAddress(t *testing.T) {
	for in, want := range map[string]Address{
		"nexus":                                 {Host: "nexus", Port: DefaultPort},
		"nexus:4000":                            {Host: "nexus", Port: 4000},
		"nexus:4000 ABCD-EFGH":                  {Host: "nexus", Port: 4000, Code: "ABCD-EFGH"},
		"  10.0.0.2 abcd efgh ":                 {Host: "10.0.0.2", Port: DefaultPort, Code: "abcd efgh"},
		"wss://relay.example.org/tfsp":          {Host: "relay.example.org", Port: 443, Path: "/tfsp"},
		"relay.example.org/mu/tfsp ABCD-EFGH":   {Host: "relay.example.org", Port: 443, Path: "/mu/tfsp", Code: "ABCD-EFGH"},
		"relay.example.org:8443/tfsp ABCD-EFGH": {Host: "relay.example.org", Port: 8443, Path: "/tfsp", Code: "ABCD-EFGH"},
		"fd00::1":                               {Host: "fd00::1", Port: DefaultPort},
		"[fd00::1]:4000":                        {Host: "fd00::1", Port: 4000},
	} {
		if got, err := ParseAddress(in, 0); err != nil || got != want {
			t.Errorf("%q: %+v %v, want %+v", in, got, err, want)
		}
	}
	for _, in := range []string{"", "ws://x:1", "x:0", "x:70000", "u@x"} {
		if got, err := ParseAddress(in, 0); err == nil {
			t.Errorf("%q accepted: %+v", in, got)
		}
	}
}
