// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package tf

import "testing"

func TestPastedAddress(t *testing.T) {
	for in, want := range map[string]string{
		"telnet://mud.example":         "mud.example 23",
		"telnets://mud.example:4202":   "-x mud.example 4202",
		"ws://mud.example:4201/socket": "ws://mud.example:4201/socket 4201",
		"-r Nexus wss://mud.example":   "-r Nexus wss://mud.example 443",
		"mud.example 23":               "mud.example 23",
		"Typhon_Accords":               "Typhon_Accords",
		"ftp://mud.example":            "ftp://mud.example",
		"":                             "",
	} {
		if got := pastedAddress(in); got != want {
			t.Errorf("pastedAddress(%q) = %q, want %q", in, got, want)
		}
	}
}
