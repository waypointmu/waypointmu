// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/net/telnet"
)

// feedAll feeds each chunk as its own read and returns the text.
func feedAll(t *testing.T, l *Loopback, chunks ...string) string {
	t.Helper()
	var b strings.Builder
	for _, c := range chunks {
		b.WriteString(feedText(t, l, c))
	}
	return b.String()
}

func src(l *Loopback) string { return l.Env().Snapshot().CharsetSource }

func TestEveryAliasResolves(t *testing.T) {
	for a, canon := range aliases {
		if charsets[canon] == nil {
			t.Errorf("alias %q names %q, which is not a charset", a, canon)
		}
	}
	for _, n := range []string{"ISO_8859-1", "iso-8859-1:1987", "latin1", "l1", "IBM819", "CP819", "windows-1252", "cp1252",
		"IBM437", "cp437", "437", "csPC8CodePage437", "us-ascii", "ANSI_X3.4-1968", "ascii", "utf8", "UTF-8",
		"Unicode-1-1-UTF-8", "ISO-8859-2", "iso-8859-16", "KOI8-R", "koi8-u", "Big5", "GBK", "GB2312", "GB18030",
		"Shift_JIS", "EUC-JP", "EUC-KR", "x-penn-def"} {
		if _, err := LookupCharset(n); err != nil {
			t.Errorf("%q: %v", n, err)
		}
	}
	for _, n := range []string{"UTF-16", "EBCDIC-US", "klingon", ""} {
		if _, err := LookupCharset(n); err == nil {
			t.Errorf("%q should not be a charset we can decode", n)
		}
	}
}

func TestDetectASCIIDecidesNothing(t *testing.T) {
	l := NewLoopback(Options{})
	feedAll(t, l, "hello\r\n", "world\r\n")
	if l.Charset() != "UTF-8" || src(l) != "" && src(l) != telnet.CharsetDefault {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
}

func TestDetectUTF8(t *testing.T) {
	l := NewLoopback(Options{})
	if got := feedAll(t, l, "caf\xc3\xa9\r\n"); got != "café\r\n" {
		t.Fatalf("%q", got)
	}
	if l.Charset() != "UTF-8" || src(l) != telnet.CharsetDetected {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
}

func TestDetectLegacyBytes(t *testing.T) {
	l := NewLoopback(Options{})
	// a lone e9 is not UTF-8; 0x93/0x94 are CP1252's curly quotes (Latin-1 has C1 controls there)
	if got := feedAll(t, l, "caf\xe9 \x93hi\x94\r\n"); got != "café “hi”\r\n" {
		t.Fatalf("%q", got)
	}
	if l.Charset() != "WINDOWS-1252" || src(l) != telnet.CharsetDetected {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
	// and what we send is in it too
	if b := EnvCharset(l.Env()).EncodeLossy("é"); string(b) != "\xe9" {
		t.Fatalf("% x", b)
	}
}

func TestDetectUTF8SplitAcrossReads(t *testing.T) {
	l := NewLoopback(Options{})
	got := feedAll(t, l, "a\xe2\x82", "\xacb\r\n")
	if got != "a€b\r\n" {
		t.Fatalf("%q", got)
	}
	if l.Charset() != "UTF-8" {
		t.Fatalf("a split sequence made it %s", l.Charset())
	}
}

func TestDetectSwitchesMidSessionButNotForever(t *testing.T) {
	l := NewLoopback(Options{})
	feedAll(t, l, "\xe9\r\n") // legacy first
	if l.Charset() != "WINDOWS-1252" {
		t.Fatalf("%s", l.Charset())
	}
	if got := feedAll(t, l, "\xe2\x82\xac\r\n"); got != "€\r\n" || l.Charset() != "UTF-8" { // the game turned out to be UTF-8
		t.Fatalf("%q %s", got, l.Charset())
	}
	feedAll(t, l, "\xe9\r\n")
	feedAll(t, l, "\xe2\x82\xac\r\n")
	feedAll(t, l, "\xe9\r\n")
	// two changes of mind is all it gets; the line is read leniently, not by flipping again
	if flips := l.c.flips; flips != maxFlips {
		t.Fatalf("flips %d", flips)
	}
}

func TestNoDetectionWhenChosenOrOverridden(t *testing.T) {
	l := NewLoopback(Options{})
	ApplyCharset(l.Env(), "latin1")
	feedAll(t, l, "\xc3\xa9\r\n")
	if l.Charset() != "ISO-8859-1" || src(l) != telnet.CharsetOverride {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
	l = NewLoopback(Options{})
	if err := l.SetCharset("UTF-8"); err != nil {
		t.Fatal(err)
	}
	feedAll(t, l, "\xe9\r\n")
	if l.Charset() != "UTF-8" || src(l) != telnet.CharsetChosen {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
	if err := l.SetCharset("auto"); err != nil {
		t.Fatal(err)
	}
	feedAll(t, l, "\xe9\r\n")
	if l.Charset() != "WINDOWS-1252" {
		t.Fatalf("auto did not detect: %s", l.Charset())
	}
}

func TestNegotiationBeatsDetection(t *testing.T) {
	l := NewLoopback(Options{})
	// DO CHARSET, then REQUEST ;ISO-8859-1;UTF-8
	feedText(t, l, "\xff\xfd\x2a")
	feedText(t, l, "\xff\xfa\x2a\x01;ISO-8859-1;UTF-8\xff\xf0")
	if l.Charset() != "UTF-8" || src(l) != telnet.CharsetNegotiated {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
	feedAll(t, l, "\xe9\r\n") // a stray byte afterwards does not undo what the game agreed to
	if l.Charset() != "UTF-8" {
		t.Fatalf("detection overrode negotiation: %s", l.Charset())
	}
}

func TestOverrideWinsNegotiation(t *testing.T) {
	l := NewLoopback(Options{})
	ApplyCharset(l.Env(), "latin1")
	feedText(t, l, "\xff\xfd\x2a")
	feedText(t, l, "\xff\xfa\x2a\x01;UTF-8;ISO-8859-1\xff\xf0")
	if l.Charset() != "ISO-8859-1" || src(l) != telnet.CharsetNegotiated {
		t.Fatalf("%s %q", l.Charset(), src(l))
	}
	if got := feedAll(t, l, "caf\xe9\r\n"); got != "café\r\n" {
		t.Fatalf("%q", got)
	}
	// a second REQUEST later in the session is answered the same way
	feedText(t, l, "\xff\xfa\x2a\x01;UTF-8;ISO-8859-1;\xff\xf0")
	if l.Charset() != "ISO-8859-1" {
		t.Fatalf("second request: %s", l.Charset())
	}
	// ... and when the game offers only UTF-8, it wins, the override is kept for a later request
	feedText(t, l, "\xff\xfa\x2a\x01;UTF-8\xff\xf0")
	if l.Charset() != "UTF-8" || l.Env().Snapshot().PrefCharset != "ISO-8859-1" {
		t.Fatalf("%s %+v", l.Charset(), l.Env().Snapshot())
	}
}

func TestMultibyteSplitAcrossNegotiation(t *testing.T) {
	l := NewLoopback(Options{})
	feedText(t, l, "\xff\xfd\x2a")
	got := feedAll(t, l, "a\xc3", "\xff\xfa\x2a\x01;ISO-8859-1\xff\xf0", "\xa9z")
	// the half character is ended as U+FFFD, never paired with a byte of the new charset
	if got != "a\uFFFD©z" {
		t.Fatalf("%q", got)
	}
}

func TestEncodeUnencodableIsLossy(t *testing.T) {
	cs := charsets["ISO-8859-1"]
	if b := cs.EncodeLossy("é😀x"); string(b) != "\xe9?x" {
		t.Fatalf("% x", b)
	}
	if _, err := cs.Encode("😀"); err == nil {
		t.Fatal("Encode should report it")
	}
}
