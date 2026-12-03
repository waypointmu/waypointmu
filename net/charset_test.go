// SPDX-License-Identifier: GPL-3.0-or-later

package net

import (
	"errors"
	"slices"
	"strings"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/net/telnet"
)

func TestCharsetsList(t *testing.T) {
	names := Charsets()
	if names[0] != "ASCII" || names[1] != "UTF-8" {
		t.Fatalf("order: %v", names[:3])
	}
	for _, want := range []string{"ISO-8859-1", "BIG5", "BIG5-HKSCS", "GB18030", "CP437", "CP667", "CP737", "CP869", "MEDIEVIA", "ISO-8859-15", "WINDOWS-1252", "KOI8-R"} {
		if !slices.Contains(names, want) {
			t.Errorf("%s missing", want)
		}
	}
	for _, alias := range []string{"utf8", "latin1", "ISO 8859-7", "iso8859-7", "cp1252", "us-ascii", "Big5"} {
		if _, err := LookupCharset(alias); err != nil {
			t.Errorf("%s: %v", alias, err)
		}
	}
	if _, err := LookupCharset("NO-SUCH"); !errors.Is(err, ErrUnknownCharset) {
		t.Errorf("unknown: %v", err)
	}
}

func decodeAll(t *testing.T, name string, chunks ...string) string {
	t.Helper()
	cs, err := LookupCharset(name)
	if err != nil {
		t.Fatal(err)
	}
	d := cs.NewDecoder()
	var out []byte
	for _, c := range chunks {
		out = append(out, d.Decode([]byte(c))...)
	}
	return string(append(out, d.Flush()...))
}

func TestCharsetDecode(t *testing.T) {
	for _, c := range []struct {
		cs, in, want string
	}{
		{"CP437", "\x80\x81\x82\xa0", "Çüéá"},
		{"MEDIEVIA", "\x80", "╮"},
		{"CP869", "\x86\x87\x80", "Ά€�"},
		{"ASCII", "A\x86B", "A�B"},
		{"ISO-8859-1", "\xe5\xfe", "åþ"},
		{"UTF-8", "\xc3\xa9\xe2\x82\xac", "é€"},
		{"UTF-8", "\xc0\x80Z", "��Z"},
		{"UTF-8", "\xe2\x82AZ", "�AZ"},
		{"UTF-8", "\xe2\xe6\x97\xa5Z", "�日Z"},
		{"GBK", "\x80\xc4 Z", "�� Z"},
		{"GBK", "\xaa\xa1", ""},
		{"GB18030", "\x81\x30\x81\x30", "\u0080"},
		{"GB18030", "\x85\x31\x81\x30", "�"},
		{"EUC-KR", "~\x7f", "~�"},
		// SGR between the bytes of a double byte character moves after it
		{"BIG5", "\x1b[31m\xa4\x1b[32m\xa4X", "\x1b[31m中\x1b[32mX"},
		{"EUC-KR", "\xc7\x1b[31mX", "�\x1b[31mX"},
		{"BIG5", "\xa4\x1b[31m\x1b[2KX", "�\x1b[31m\x1b[2KX"},
		{"BIG5", "\xa4\x1b[31m", "�\x1b[31m"},
		{"GBK", "\xc4\xe3", "你"},
		{"BIG5", "\xa7\x41", "你"},
		{"EUC-KR", "\xc7\xd1", "한"},
		{"GB18030", "\x90\x30\x81\x30", "\U00010000"},
	} {
		if got := decodeAll(t, c.cs, c.in); got != c.want {
			t.Errorf("%s %q: got %q want %q", c.cs, c.in, got, c.want)
		}
	}
	// a character split between reads
	if got := decodeAll(t, "UTF-8", "x\xc3", "\xa9y"); got != "xéy" {
		t.Errorf("split UTF-8: %q", got)
	}
	if got := decodeAll(t, "GBK", "x\xc4", "\xe3y"); got != "x你y" {
		t.Errorf("split GBK: %q", got)
	}
	// left incomplete at the end
	if got := decodeAll(t, "UTF-8", "x\xe2\x82"); got != "x�" {
		t.Errorf("unfinished: %q", got)
	}
}

func TestCharsetLatin1Fallback(t *testing.T) {
	cs, _ := LookupCharset("UTF-8")
	d := cs.NewDecoder()
	d.Latin1Fallback = true
	if got := string(d.Decode([]byte("caf\xe9!"))); got != "café!" {
		t.Errorf("fallback: %q", got)
	}
}

func TestCharsetEncode(t *testing.T) {
	cp437, _ := LookupCharset("CP437")
	b, err := cp437.Encode("Çü")
	if err != nil || string(b) != "\x80\x81" {
		t.Fatalf("CP437: %q %v", b, err)
	}
	if _, err := cp437.Encode("中"); !errors.Is(err, ErrUnencodable) {
		t.Errorf("CP437 Chinese: %v", err)
	}
	if got := string(cp437.EncodeLossy("a中b")); got != "a?b" {
		t.Errorf("lossy: %q", got)
	}
	gbk, _ := LookupCharset("GBK")
	if b, err := gbk.Encode("你"); err != nil || string(b) != "\xc4\xe3" {
		t.Errorf("GBK: %q %v", b, err)
	}
	ascii, _ := LookupCharset("ASCII")
	if _, err := ascii.Encode("é"); err == nil {
		t.Error("ASCII took é")
	}
	// every code page goes out and back unchanged
	for _, n := range singleByteNames {
		cs, _ := LookupCharset(n)
		for i := 0x80; i < 0x100; i++ {
			r := cs.table[i-0x80]
			if r == '�' {
				continue
			}
			out, err := cs.Encode(string(r))
			if err != nil || len(out) != 1 {
				t.Fatalf("%s %#x: %v", n, i, err)
			}
			if back := string(cs.NewDecoder().Decode(out)); back != string(r) {
				t.Errorf("%s %#x: %q -> %q", n, i, string(r), back)
			}
		}
	}
}

func feedText(t *testing.T, l *Loopback, data string) string {
	t.Helper()
	var b strings.Builder
	if err := l.Feed([]byte(data), func(e Event) {
		if tx, ok := e.(Text); ok {
			b.Write(tx.Data)
		}
	}); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestLoopbackCharsetChange(t *testing.T) {
	l := NewLoopback(Options{})
	if err := l.SetCharset("GBK"); err != nil {
		t.Fatal(err)
	}
	// the server turns CHARSET on, then asks for BIG5 after half a GBK character
	feedText(t, l, "\xff\xfd\x2a")
	got := feedText(t, l, "in:\xc4\xff\xfa\x2a\x01;BIG5\xff\xf0")
	if l.Charset() != "BIG5" {
		t.Fatalf("charset %s", l.Charset())
	}
	got += feedText(t, l, "Z")
	if got != "in:�Z" {
		t.Errorf("got %q", got)
	}
}

func TestLoopbackNestedFeed(t *testing.T) {
	l := NewLoopback(Options{})
	var seen []string
	var emit func(Event)
	emit = func(e Event) {
		if tx, ok := e.(Text); ok {
			seen = append(seen, string(tx.Data))
			if string(tx.Data) == "a" {
				_ = l.Feed([]byte("c"), emit)
			}
		}
	}
	if err := l.Feed([]byte("a\xff\xf9b"), emit); err != nil {
		t.Fatal(err)
	}
	if strings.Join(seen, "|") != "a|c|b" {
		t.Errorf("order %v", seen)
	}
}

func TestChooseKeepsCurrent(t *testing.T) {
	env := telnet.NewEnv()
	ApplyCharset(env, "cp437")
	if c := EnvCharset(env); c.Name() != "CP437" {
		t.Fatalf("ApplyCharset: %s", c.Name())
	}
	ApplyCharset(env, "klingon")
	if c := EnvCharset(env); c.Name() != "ISO-8859-1" {
		t.Errorf("unknown setting: %s", c.Name())
	}
}
