// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/itsnotyoutoday/waypointmu/net/proto/charset"
	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
	"golang.org/x/text/transform"
)

// ErrUnknownCharset is returned for a charset name the connection cannot decode.
var ErrUnknownCharset = errors.New("net: unknown charset")

// ErrUnencodable is returned (wrapped) by Charset.Encode for text with a character the charset has
// no byte for.
var ErrUnencodable = errors.New("net: character not in the charset")

type csKind uint8

const (
	csASCII  csKind = iota // 7-bit only: a byte with its top bit set is U+FFFD
	csUTF8                 // UTF-8
	csLatin1               // ISO-8859-1: each byte is the code point of the same value
	csTable                // a single byte code page (Mudlet's TEncodingTable)
	csMulti                // a multibyte CJK encoding (golang.org/x/text)
)

// Charset is a game server text encoding: how the bytes of a connection's text become characters
// and back. The set is Mudlet's (its server encodings list): ASCII, UTF-8, the CJK multibyte
// encodings and the single byte code pages. Charsets are immutable and safe to share.
type Charset struct {
	name  string // canonical
	kind  csKind
	table *[128]rune
	rev   map[rune]byte
	enc   encoding.Encoding
}

// multiByte are the CJK encodings, in Mudlet's order.
var multiByte = []struct {
	name string
	enc  encoding.Encoding
}{
	{"EUC-KR", korean.EUCKR},
	{"SHIFT_JIS", japanese.ShiftJIS},
	{"EUC-JP", japanese.EUCJP},
	{"GBK", simplifiedchinese.GBK},
	{"GB18030", simplifiedchinese.GB18030},
	{"BIG5", traditionalchinese.Big5},
	// x/text's Big5 is the WHATWG one, which carries the HKSCS extensions
	{"BIG5-HKSCS", traditionalchinese.Big5},
}

var (
	charsets     = map[string]*Charset{} // canonical name -> charset
	charsetNames []string                // in Mudlet's order
)

func init() {
	charset.Lookup = charsetLookup
	add := func(c *Charset) {
		charsets[c.name] = c
		charsetNames = append(charsetNames, c.name)
	}
	add(&Charset{name: "ASCII", kind: csASCII})
	add(&Charset{name: "UTF-8", kind: csUTF8})
	for _, m := range multiByte {
		add(&Charset{name: m.name, kind: csMulti, enc: m.enc})
	}
	add(&Charset{name: "ISO-8859-1", kind: csLatin1})
	for _, n := range singleByteNames {
		t := singleByteTables[n]
		rev := make(map[rune]byte, 128)
		for i := len(t) - 1; i >= 0; i-- { // the lowest byte wins
			if t[i] != utf8.RuneError {
				rev[t[i]] = byte(0x80 + i)
			}
		}
		add(&Charset{name: canonicalName(n), kind: csTable, table: t, rev: rev})
	}
}

// charsetLookup is what TELNET CHARSET negotiation accepts: any charset we decode; a name with
// "ASCII" in it is ASCII (Mudlet's cTelnet::encodingForCharacterSet).
func charsetLookup(name string) string {
	if cs, err := LookupCharset(name); err == nil {
		return cs.name
	}
	if strings.Contains(strings.ToUpper(name), "ASCII") {
		return "ASCII"
	}
	return ""
}

// canonicalName spells "ISO 8859-2" (Mudlet's) as "ISO-8859-2" (IANA's).
func canonicalName(n string) string {
	if strings.HasPrefix(n, "ISO 8859-") {
		return "ISO-" + n[4:]
	}
	return n
}

// aliases are other spellings games and users write.
var aliases = map[string]string{
	"UTF8": "UTF-8", "US-ASCII": "ASCII", "ANSI_X3.4-1968": "ASCII",
	"LATIN1": "ISO-8859-1", "LATIN-1": "ISO-8859-1", "L1": "ISO-8859-1",
	"SJIS": "SHIFT_JIS", "SHIFT-JIS": "SHIFT_JIS", "MS_KANJI": "SHIFT_JIS",
	"EUCKR": "EUC-KR", "EUCJP": "EUC-JP", "BIG-5": "BIG5", "CP936": "GBK",
	"IBM437": "CP437", "IBM850": "CP850", "IBM866": "CP866", "IBM869": "CP869", "IBM737": "CP737",
	"CP1250": "WINDOWS-1250", "CP1251": "WINDOWS-1251", "CP1252": "WINDOWS-1252", "CP1253": "WINDOWS-1253",
	"CP1254": "WINDOWS-1254", "CP1255": "WINDOWS-1255", "CP1256": "WINDOWS-1256", "CP1257": "WINDOWS-1257",
	"CP1258": "WINDOWS-1258", "MAC": "MACINTOSH", "MACROMAN": "MACINTOSH",
}

// LookupCharset finds a charset by name, in any case: the canonical names Charsets lists,
// Mudlet's spellings ("ISO 8859-1") and the common aliases ("latin1", "utf8", "cp1252").
func LookupCharset(name string) (*Charset, error) {
	n := strings.ToUpper(strings.TrimSpace(name))
	if c, ok := charsets[n]; ok {
		return c, nil
	}
	if a, ok := aliases[n]; ok {
		return charsets[a], nil
	}
	// "ISO 8859-2", "ISO8859-2", "ISO_8859-2", "ISO-8859-2"
	if rest, ok := strings.CutPrefix(n, "ISO"); ok {
		rest = strings.TrimLeft(rest, " -_")
		if c, ok := charsets["ISO-"+rest]; ok {
			return c, nil
		}
	}
	return nil, fmt.Errorf("%w %q", ErrUnknownCharset, name)
}

// Charsets lists the canonical names of every charset a connection can use, in Mudlet's order
// (ASCII, UTF-8, the CJK encodings, ISO-8859-1, then the code pages sorted by name).
func Charsets() []string { return append([]string(nil), charsetNames...) }

// Name is the charset's canonical name ("UTF-8", "ISO-8859-1", "CP437", "BIG5").
func (c *Charset) Name() string { return c.name }

// IsUTF8 reports whether the charset is UTF-8.
func (c *Charset) IsUTF8() bool { return c.kind == csUTF8 }

// Encode converts UTF-8 text to the charset. A character the charset has no byte for is an
// error wrapping ErrUnencodable (ASCII takes only 7-bit characters).
func (c *Charset) Encode(s string) ([]byte, error) {
	return c.encode(s, false)
}

// EncodeLossy is Encode with '?' for each character the charset has no byte for.
func (c *Charset) EncodeLossy(s string) []byte {
	b, _ := c.encode(s, true)
	return b
}

func (c *Charset) encode(s string, lossy bool) ([]byte, error) {
	switch c.kind {
	case csUTF8:
		return []byte(s), nil
	case csMulti:
		if b, err := c.enc.NewEncoder().Bytes([]byte(s)); err == nil {
			return b, nil
		}
		// rune by rune, to name (or replace) the one it cannot take
		out := make([]byte, 0, len(s))
		e := c.enc.NewEncoder()
		for _, r := range s {
			b, err := e.Bytes([]byte(string(r)))
			if err != nil {
				if !lossy {
					return nil, fmt.Errorf("%w: %q in %s", ErrUnencodable, r, c.name)
				}
				b = []byte{'?'}
			}
			out = append(out, b...)
		}
		return out, nil
	}
	out := make([]byte, 0, len(s))
	for _, r := range s {
		switch {
		case r < 0x80:
			out = append(out, byte(r))
			continue
		case c.kind == csLatin1 && r < 0x100:
			out = append(out, byte(r))
			continue
		case c.kind == csTable:
			if b, ok := c.rev[r]; ok {
				out = append(out, b)
				continue
			}
		}
		if !lossy {
			return nil, fmt.Errorf("%w: %q in %s", ErrUnencodable, r, c.name)
		}
		out = append(out, '?')
	}
	return out, nil
}

// TextDecoder decodes one stream of text in a charset. It holds an incomplete multibyte character
// at the end of one call over to the next (a game can split one between packets); a byte that
// cannot be decoded becomes U+FFFD, as Mudlet's TBuffer shows it. Not safe for concurrent use.
type TextDecoder struct {
	cs    *Charset
	carry []byte
	t     transform.Transformer
	buf   []byte
	// Latin1Fallback reads a byte that is not valid UTF-8 as the Latin-1 character of the same
	// value instead of U+FFFD (a connection whose charset nobody chose: many games send Latin-1
	// without saying so). Only UTF-8 uses it.
	Latin1Fallback bool
}

// NewDecoder returns a decoder for a new stream.
func (c *Charset) NewDecoder() *TextDecoder {
	d := &TextDecoder{cs: c}
	if c.kind == csMulti {
		d.t = c.enc.NewDecoder()
	}
	return d
}

// Charset is the decoder's charset.
func (d *TextDecoder) Charset() *Charset { return d.cs }

// Pending reports whether an incomplete character is held over.
func (d *TextDecoder) Pending() bool { return len(d.carry) > 0 }

// Flush ends the held over character, if any, as one U+FFFD (the stream ended or changed charset
// part way through it), and returns that.
func (d *TextDecoder) Flush() []byte {
	if len(d.carry) == 0 {
		return nil
	}
	d.carry = nil
	if d.t != nil {
		d.t.Reset()
	}
	return []byte(string(utf8.RuneError))
}

// Decode converts the next bytes of the stream to UTF-8.
func (d *TextDecoder) Decode(data []byte) []byte {
	if len(d.carry) > 0 {
		data = append(append([]byte(nil), d.carry...), data...)
		d.carry = nil
	}
	out := make([]byte, 0, len(data)+8)
	switch d.cs.kind {
	case csASCII:
		for _, b := range data {
			if b < 0x80 {
				out = append(out, b)
			} else {
				out = utf8.AppendRune(out, utf8.RuneError)
			}
		}
	case csLatin1:
		for _, b := range data {
			out = utf8.AppendRune(out, rune(b))
		}
	case csTable:
		for _, b := range data {
			if b < 0x80 {
				out = append(out, b)
			} else {
				out = utf8.AppendRune(out, d.cs.table[b-0x80])
			}
		}
	case csUTF8:
		for i := 0; i < len(data); {
			b := data[i]
			if b < utf8.RuneSelf {
				out = append(out, b)
				i++
				continue
			}
			if !utf8.FullRune(data[i:]) {
				d.carry = append([]byte(nil), data[i:]...)
				break
			}
			r, n := utf8.DecodeRune(data[i:])
			if r == utf8.RuneError && n == 1 {
				if d.Latin1Fallback {
					out = utf8.AppendRune(out, rune(b))
				} else {
					out = utf8.AppendRune(out, utf8.RuneError)
				}
				i++
				continue
			}
			out = append(out, data[i:i+n]...)
			i += n
		}
	case csMulti:
		if cap(d.buf) < 4096 {
			d.buf = make([]byte, 4096)
		}
		src := data
		for len(src) > 0 {
			nDst, nSrc, err := d.t.Transform(d.buf[:cap(d.buf)], src, false)
			out = append(out, d.buf[:nDst]...)
			src = src[nSrc:]
			if err == transform.ErrShortDst {
				continue
			}
			if err == transform.ErrShortSrc {
				d.carry = append([]byte(nil), src...)
			} else if err != nil && len(src) > 0 {
				// not expected from x/text's decoders (they replace): mark one byte and go on
				out = utf8.AppendRune(out, utf8.RuneError)
				src = src[1:]
				continue
			}
			break
		}
	}
	return out
}
