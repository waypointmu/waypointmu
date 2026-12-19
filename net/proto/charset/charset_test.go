// SPDX-License-Identifier: GPL-3.0-or-later

package charset_test

import (
	"slices"
	"testing"

	_ "github.com/waypointmu/waypointmu/net" // registers the charsets Choose looks names up in
	. "github.com/waypointmu/waypointmu/net/proto/charset"
)

func TestChoose(t *testing.T) {
	penn := []string{"UTF-8", "ISO-8859-1", "US-ASCII", "ASCII", "x-penn-def"}
	for _, c := range []struct {
		name     string
		offer    []string
		override string
		offered  string
		canon    string
	}{
		{"auto prefers UTF-8", penn, "", "UTF-8", "UTF-8"},
		{"UTF-8 wins wherever it sits", []string{"ISO-8859-1", "UTF-8"}, "", "UTF-8", "UTF-8"},
		{"override on offer wins", penn, "ISO-8859-1", "ISO-8859-1", "ISO-8859-1"},
		{"override by alias in the offer", []string{"UTF-8", "latin1"}, "ISO-8859-1", "latin1", "ISO-8859-1"},
		{"override not offered falls back to UTF-8", []string{"UTF-8", "US-ASCII"}, "ISO-8859-1", "UTF-8", "UTF-8"},
		{"override not offered, no UTF-8: first readable", []string{"CP437", "ISO-8859-1"}, "BIG5", "CP437", "CP437"},
		{"8-bit before ASCII-only", []string{"US-ASCII", "ISO-8859-1"}, "", "ISO-8859-1", "ISO-8859-1"},
		{"ASCII when it is all there is", []string{"US-ASCII", "klingon"}, "", "US-ASCII", "ASCII"},
		{"explicit ASCII override", []string{"UTF-8", "US-ASCII"}, "ASCII", "US-ASCII", "ASCII"},
		{"unreadable names are never chosen", []string{"EBCDIC-US", "UTF-16"}, "", "", ""},
		{"empty offer", nil, "", "", ""},
		{"penn default set is Latin-1", []string{"x-penn-def"}, "", "x-penn-def", "ISO-8859-1"},
		{"IANA aliases", []string{"IBM819"}, "", "IBM819", "ISO-8859-1"},
		{"registry year suffix", []string{"iso-8859-1:1987"}, "", "iso-8859-1:1987", "ISO-8859-1"},
		{"spaces are ignored", []string{" utf8 "}, "", " utf8 ", "UTF-8"},
		{"windows-1252", []string{"windows-1252", "US-ASCII"}, "", "windows-1252", "WINDOWS-1252"},
	} {
		t.Run(c.name, func(t *testing.T) {
			o, k := Choose(c.offer, c.override)
			if o != c.offered || k != c.canon {
				t.Errorf("Choose(%q, %q) = %q, %q; want %q, %q", c.offer, c.override, o, k, c.offered, c.canon)
			}
		})
	}
}

func TestParseRequest(t *testing.T) {
	for _, c := range []struct {
		name string
		in   string
		want []string
	}{
		{"semicolon list", ";UTF-8;ISO-8859-1", []string{"UTF-8", "ISO-8859-1"}},
		{"space separator", " UTF-8 ISO-8859-1", []string{"UTF-8", "ISO-8859-1"}},
		{"trailing separator", ";UTF-8;", []string{"UTF-8"}},
		{"empty items", ";;UTF-8;;ASCII", []string{"UTF-8", "ASCII"}},
		{"ttable then list", "[TTABLE]\x01;UTF-8;ASCII", []string{"UTF-8", "ASCII"}},
		{"ttable alone", "[TTABLE]\x01", nil},
		{"ttable without version", "[TTABLE]", nil},
		{"nothing", "", nil},
		{"separator only", ";", nil},
		{"one name", "|UTF-8", []string{"UTF-8"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := ParseRequest([]byte(c.in)); !slices.Equal(got, c.want) {
				t.Errorf("ParseRequest(%q) = %q, want %q", c.in, got, c.want)
			}
		})
	}
}
