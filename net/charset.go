// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/net/proto/charset"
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
	// IANA registry names and aliases (iana.org/assignments/character-sets), the ones games send
	"IBM819": "ISO-8859-1", "CP819": "ISO-8859-1", "ISO-IR-100": "ISO-8859-1", "CSISOLATIN1": "ISO-8859-1",
	"LATIN2": "ISO-8859-2", "L2": "ISO-8859-2", "LATIN3": "ISO-8859-3", "L3": "ISO-8859-3",
	"LATIN4": "ISO-8859-4", "L4": "ISO-8859-4", "CYRILLIC": "ISO-8859-5", "ARABIC": "ISO-8859-6",
	"GREEK": "ISO-8859-7", "HEBREW": "ISO-8859-8", "LATIN5": "ISO-8859-9", "L5": "ISO-8859-9",
	"LATIN6": "ISO-8859-10", "L6": "ISO-8859-10", "LATIN7": "ISO-8859-13", "L7": "ISO-8859-13",
	"LATIN8": "ISO-8859-14", "L8": "ISO-8859-14", "LATIN9": "ISO-8859-15", "L9": "ISO-8859-15",
	"LATIN10": "ISO-8859-16", "L10": "ISO-8859-16",
	"437": "CP437", "CSPC8CODEPAGE437": "CP437", "850": "CP850", "CSPC850MULTILINGUAL": "CP850",
	"866": "CP866", "CSIBM866": "CP866",
	"US": "ASCII", "ISO646-US": "ASCII", "ISO_646.IRV:1991": "ASCII", "CP367": "ASCII", "IBM367": "ASCII",
	"CSASCII": "ASCII", "ISO-IR-6": "ASCII", "UNICODE-1-1-UTF-8": "UTF-8", "UNICODE11UTF8": "UTF-8",
	"CSUTF8": "UTF-8", "UTF-8N": "UTF-8", "KOI8R": "KOI8-R", "KOI8U": "KOI8-U", "CSKOI8R": "KOI8-R",
	"GB2312": "GBK", "EUC-CN": "GBK", "CSGB2312": "GBK", "GB-2312": "GBK", "CP949": "EUC-KR", "KS_C_5601-1987": "EUC-KR",
	"CP932": "SHIFT_JIS", "WINDOWS-31J": "SHIFT_JIS", "X-SJIS": "SHIFT_JIS", "CSSHIFTJIS": "SHIFT_JIS",
	"CP950": "BIG5", "X-EUC-JP": "EUC-JP", "EXTENDED_UNIX_CODE_PACKED_FORMAT_FOR_JAPANESE": "EUC-JP",
	// PennMUSH's default 8-bit set, which it offers in a CHARSET request, is Latin-1 (its own
	// conversion routines to and from UTF-8 are Latin-1 ones)
	"X-PENN-DEF": "ISO-8859-1",
	"SJIS":       "SHIFT_JIS", "SHIFT-JIS": "SHIFT_JIS", "MS_KANJI": "SHIFT_JIS",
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
	// "ISO-8859-1:1987": the registry's alias with the year of the standard
	if i := strings.IndexByte(n, ':'); i > 0 && !strings.HasPrefix(n, "ISO_646") {
		n = n[:i]
	}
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
	rest := d.carry[1:]
	d.carry = nil
	if d.t != nil {
		d.t.Reset()
	}
	out := []byte(string(utf8.RuneError))
	if d.cs.kind == csMulti && len(rest) > 0 {
		// only the lead byte is lost: what followed it (a digit of a GB18030 four byte form, an
		// SGR sequence waiting for the trail byte) is read in its own right
		out = append(out, d.Decode(rest)...)
		out = append(out, d.Flush()...)
	}
	return out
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
		out = d.decodeUTF8(out, data)
	case csMulti:
		if data = d.sgrBetween(data); len(data) == 0 {
			break
		}
		switch d.cs.name {
		case "GBK", "GB18030":
			out = d.decodeGB(out, data, d.cs.name == "GB18030")
		case "EUC-KR":
			// Mudlet rejects 0x7F, which x/text passes as ASCII: it cannot be a trail byte, so the
			// data is decoded around it
			for {
				i := bytes.IndexByte(data, 0x7f)
				if i < 0 {
					out = d.decodeX(out, data)
					break
				}
				out = d.decodeX(out, data[:i])
				out = append(out, d.Flush()...)
				out = utf8.AppendRune(out, utf8.RuneError)
				data = data[i+1:]
			}
		default:
			out = d.decodeX(out, data)
		}
	}
	return out
}

// utf8Second is the range the second byte of a sequence must fall in for its lead byte (Unicode's
// well-formed table): this rules out overlong forms, surrogates and code points past U+10FFFF.
func utf8Second(lead byte) (lo, hi byte, n int) {
	switch {
	case lead >= 0xc2 && lead <= 0xdf:
		return 0x80, 0xbf, 2
	case lead == 0xe0:
		return 0xa0, 0xbf, 3
	case lead == 0xed:
		return 0x80, 0x9f, 3
	case lead >= 0xe1 && lead <= 0xef:
		return 0x80, 0xbf, 3
	case lead == 0xf0:
		return 0x90, 0xbf, 4
	case lead >= 0xf1 && lead <= 0xf3:
		return 0x80, 0xbf, 4
	case lead == 0xf4:
		return 0x80, 0x8f, 4
	}
	return 0, 0, 0
}

// decodeUTF8 is TBuffer's UTF-8: a byte that cannot start a sequence is one U+FFFD; a sequence cut
// short by a byte that cannot continue it is one U+FFFD and that byte is then read in its own
// right; a sequence the data ends in is held for the next call.
func (d *TextDecoder) decodeUTF8(out, data []byte) []byte {
	bad := func(out, seq []byte) []byte {
		if d.Latin1Fallback {
			for _, b := range seq {
				out = utf8.AppendRune(out, rune(b))
			}
			return out
		}
		return utf8.AppendRune(out, utf8.RuneError)
	}
	for i := 0; i < len(data); {
		b := data[i]
		if b < utf8.RuneSelf {
			out = append(out, b)
			i++
			continue
		}
		lo, hi, n := utf8Second(b)
		if n == 0 {
			out = bad(out, data[i:i+1])
			i++
			continue
		}
		j := i + 1
		for j < len(data) && j < i+n {
			c := data[j]
			if j == i+1 && (c < lo || c > hi) || j > i+1 && (c < 0x80 || c > 0xbf) {
				break
			}
			j++
		}
		switch {
		case j == i+n:
			out = append(out, data[i:j]...)
		case j == len(data):
			d.carry = append(append([]byte(nil), data[i:]...), d.carry...)
			return out
		default:
			out = bad(out, data[i:j])
		}
		i = j
	}
	return out
}

// decodeX decodes with x/text's decoder, holding a sequence the data ends in.
func (d *TextDecoder) decodeX(out, src []byte) []byte {
	if cap(d.buf) < 4096 {
		d.buf = make([]byte, 4096)
	}
	for len(src) > 0 {
		nDst, nSrc, err := d.t.Transform(d.buf[:cap(d.buf)], src, false)
		out = append(out, d.buf[:nDst]...)
		src = src[nSrc:]
		if err == transform.ErrShortDst {
			continue
		}
		if err == transform.ErrShortSrc {
			d.carry = append(append([]byte(nil), src...), d.carry...) // after it: what sgrBetween held
		} else if err != nil && len(src) > 0 {
			// not expected from x/text's decoders (they replace): mark one byte and go on
			out = utf8.AppendRune(out, utf8.RuneError)
			src = src[1:]
			continue
		}
		break
	}
	return out
}

// decodeGB is GBK and GB18030 as Mudlet's TBuffer::processGBSequence frames them: a lead byte
// 0x81-0xFE takes a second byte 0x40-0x7E or 0x80-0xFE (two bytes), or, in GB18030, a digit then a
// lead-range byte and a digit (four bytes); any other byte after a lead costs only the lead (one
// U+FFFD) and is read in its own right; 0x80 and 0xFF are U+FFFD. The user defined areas are the
// private use characters Qt gives them; the rest is x/text's table.
func (d *TextDecoder) decodeGB(out, data []byte, gb18030 bool) []byte {
	for i := 0; i < len(data); {
		b := data[i]
		if b < 0x80 {
			out = append(out, b)
			i++
			continue
		}
		if b == 0x80 || b == 0xff {
			out = utf8.AppendRune(out, utf8.RuneError)
			i++
			continue
		}
		if i+1 >= len(data) {
			d.carry = append(append([]byte(nil), data[i:]...), d.carry...)
			return out
		}
		c := data[i+1]
		switch {
		case c >= 0x40 && c <= 0xfe && c != 0x7f:
			out = utf8.AppendRune(out, gbPair(b, c))
			i += 2
		case gb18030 && c >= 0x30 && c <= 0x39:
			if i+2 >= len(data) {
				d.carry = append(append([]byte(nil), data[i:]...), d.carry...)
				return out
			}
			if e := data[i+2]; e < 0x81 || e > 0xfe {
				out = utf8.AppendRune(out, utf8.RuneError) // the lead only: the digit is shown
				i++
				continue
			}
			if i+3 >= len(data) {
				d.carry = append(append([]byte(nil), data[i:]...), d.carry...)
				return out
			}
			if f := data[i+3]; f < 0x30 || f > 0x39 {
				out = utf8.AppendRune(out, utf8.RuneError)
				i++
				continue
			}
			r, _ := utf8.DecodeRune(gb18030Decode(data[i : i+4]))
			out = utf8.AppendRune(out, r) // U+FFFD when the four bytes name nothing
			i += 4
		default:
			out = utf8.AppendRune(out, utf8.RuneError)
			i++
		}
	}
	return out
}

// gbPair decodes one two byte GBK/GB18030 character.
func gbPair(lead, trail byte) rune {
	if trail >= 0xa1 && trail <= 0xfe {
		switch {
		case lead >= 0xaa && lead <= 0xaf: // user defined area 1
			return 0xe000 + rune(lead-0xaa)*94 + rune(trail-0xa1)
		case lead >= 0xf8 && lead <= 0xfe: // user defined area 2
			return 0xe234 + rune(lead-0xf8)*94 + rune(trail-0xa1)
		}
	}
	r, _ := utf8.DecodeRune(gb18030Decode([]byte{lead, trail}))
	return r
}

func gb18030Decode(b []byte) []byte {
	out, err := simplifiedchinese.GB18030.NewDecoder().Bytes(b)
	if err != nil || len(out) == 0 {
		return []byte(string(utf8.RuneError))
	}
	return out
}

// leadTrail reports whether b can start a double byte character of the charset, and whether t can
// be its second byte.
func (c *Charset) leadTrail(b, t byte) (lead, trail bool) {
	switch c.name {
	case "BIG5", "BIG5-HKSCS":
		return b >= 0x81 && b <= 0xfe, t >= 0x40 && t <= 0x7e || t >= 0xa1 && t <= 0xfe
	case "GBK", "GB18030":
		return b >= 0x81 && b <= 0xfe, t >= 0x40 && t <= 0xfe && t != 0x7f
	case "EUC-KR":
		return b >= 0x81 && b <= 0xfe, t >= 0xa1 && t <= 0xfe
	case "SHIFT_JIS":
		return b >= 0x81 && b <= 0x9f || b >= 0xe0 && b <= 0xfc, t >= 0x40 && t <= 0x7e || t >= 0x80 && t <= 0xfc
	case "EUC-JP":
		return b == 0x8e || b >= 0xa1 && b <= 0xfe, t >= 0xa1 && t <= 0xfe
	}
	return false, false
}

// sgrBetween moves SGR sequences that come between the two bytes of a double byte character to
// after it, as TBuffer reads them: only SGR may come between them, the character takes the colour
// of its first byte, and the text after it the new one. A lead byte at the end of data, or a lead
// byte and SGR sequences, wait for the next call (held over like any incomplete character).
func (d *TextDecoder) sgrBetween(data []byte) []byte {
	for i := 0; i < len(data); i++ {
		b := data[i]
		if b < 0x80 {
			continue
		}
		if lead, _ := d.cs.leadTrail(b, 0); !lead {
			continue
		}
		j := i + 1
		for j < len(data) && data[j] == 0x1b {
			k := j + 1
			if k >= len(data) {
				j = k
				break
			}
			if data[k] != '[' {
				break
			}
			k++
			for k < len(data) && (data[k] >= '0' && data[k] <= '9' || data[k] == ';' || data[k] == ':') {
				k++
			}
			if k >= len(data) {
				j = k
				break
			}
			if data[k] != 'm' {
				break
			}
			j = k + 1
		}
		if j >= len(data) {
			if j > i+1 { // a lead byte and SGR at the very end: wait for what follows
				d.carry = append([]byte(nil), data[i:]...)
				return data[:i]
			}
			continue // a lone lead byte at the end: the framer holds it
		}
		if j == i+1 {
			i++ // a pair, or a lead byte without one: the framer reads it
			continue
		}
		if _, trail := d.cs.leadTrail(b, data[j]); !trail {
			i = j - 1
			continue
		}
		moved := make([]byte, 0, len(data))
		moved = append(moved, data[:i]...)
		moved = append(moved, b, data[j])
		moved = append(moved, data[i+1:j]...)
		data = append(moved, data[j+1:]...)
		i = j
	}
	return data
}
