// SPDX-License-Identifier: GPL-3.0-or-later

package config

import "testing"

func TestAddress(t *testing.T) {
	for in, want := range map[string]Endpoint{
		"telnet://mud.example:4000": {Kind: "auto", Host: "mud.example", Port: 4000},
		"telnets://mud.example":     {Kind: "tls", Host: "mud.example", Port: 992},
		"wss://mud.example/telnet":  {Kind: "wss", Host: "mud.example", Port: 443, URL: "wss://mud.example/telnet"},
		"https://mud.example:9/ws":  {Kind: "wss", Host: "mud.example", Port: 9, URL: "wss://mud.example:9/ws"},
		"ws://mud.example:4201":     {Kind: "ws", Host: "mud.example", Port: 4201, URL: "ws://mud.example:4201"},
	} {
		got, ok, err := Address(in)
		if !ok || err != nil || got != want {
			t.Errorf("%s: %+v %v %v", in, got, ok, err)
		}
	}
	if _, ok, err := Address("mud.example"); ok || err != nil {
		t.Error("a host name is not an address")
	}
	if _, _, err := Address("ftp://x"); err == nil {
		t.Error("ftp")
	}
}
