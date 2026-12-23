// SPDX-License-Identifier: GPL-3.0-or-later

package histstore

import (
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/line"
)

// Kind is what produced a line (the same values as bufstore.Kind).
type Kind uint8

const (
	Game   Kind = iota // text the world sent
	Prompt             // a prompt the world sent
	Echo               // what the player typed, echoed locally
	Script             // what a trigger, hook or script printed
	System             // the client's own notices
)

func (k Kind) String() string {
	names := []string{"game", "prompt", "echo", "script", "system"}
	if int(k) < len(names) {
		return names[k]
	}
	return fmt.Sprintf("kind%d", k)
}

// Record is one line of a world's history, as it was displayed. It carries the same information
// as bufstore.Record. World is the store key (the canonical WorldID); histstore does not import
// bufstore (which would link the SQLite driver), so callers convert field by field.
type Record struct {
	World   string
	Seq     uint64 // the line's number in its world (set by Append: gapless unless lines were dropped, never reused)
	Time    time.Time
	Kind    Kind
	Spans   []line.Span // as displayed (after hilites and substitutions)
	Raw     []line.Span // as the game sent it, when that differs from Spans (nil otherwise)
	Gagged  bool        // received but not shown
	Author  string      // who typed an echoed line: a device name, or "" for this client
	Session string      // the engine's session id at the time (informational)
	Private bool        // never written
}

// Text is the record's plain text.
func (r Record) Text() string {
	var b strings.Builder
	for _, s := range r.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

var crcTable = crc32.MakeTable(crc32.Castagnoli)

// Record types inside a frame.
const (
	typeLine  = 1
	typeInput = 2
	typeMark  = 3
)

// Line payload flags.
const (
	fGagged = 1 << iota
	fRaw
	fAuthor
	fSession
)

// Span flags.
const (
	sLink = 1 << iota
	sTags
)

var errCorrupt = errors.New("histstore: corrupt record")

func appendUvarint(b []byte, v uint64) []byte {
	for v >= 0x80 {
		b = append(b, byte(v)|0x80)
		v >>= 7
	}
	return append(b, byte(v))
}

func appendString(b []byte, s string) []byte {
	b = appendUvarint(b, uint64(len(s)))
	return append(b, s...)
}

func appendStrings(b []byte, ss []string) []byte {
	b = appendUvarint(b, uint64(len(ss)))
	for _, s := range ss {
		b = appendString(b, s)
	}
	return b
}

func zigzag(v int64) uint64   { return uint64(v<<1) ^ uint64(v>>63) }
func unzigzag(u uint64) int64 { return int64(u>>1) ^ -int64(u&1) }

func colorOut(c line.Color) uint32 {
	switch c.Kind {
	case line.Indexed:
		return 1<<24 | uint32(c.Index)
	case line.RGB:
		return 2<<24 | c.RGB&0xFFFFFF
	}
	return 0
}

func colorIn(v uint64) (line.Color, error) {
	if v>>32 != 0 {
		return line.Color{}, errCorrupt
	}
	switch v >> 24 {
	case 0:
		if v != 0 {
			return line.Color{}, errCorrupt
		}
		return line.Color{}, nil
	case 1:
		if v&0xFFFF00 != 0 {
			return line.Color{}, errCorrupt
		}
		return line.IndexColor(uint8(v)), nil
	case 2:
		return line.RGBColor(uint32(v) & 0xFFFFFF), nil
	}
	return line.Color{}, errCorrupt
}

func appendSpans(b []byte, spans []line.Span) []byte {
	b = appendUvarint(b, uint64(len(spans)))
	for i := range spans {
		s := &spans[i]
		var fl byte
		if s.Link != nil {
			fl |= sLink
		}
		if len(s.Tags) > 0 {
			fl |= sTags
		}
		b = append(b, fl)
		b = appendString(b, s.Text)
		b = appendUvarint(b, uint64(colorOut(s.Fg)))
		b = appendUvarint(b, uint64(colorOut(s.Bg)))
		b = appendUvarint(b, uint64(s.Attr))
		if fl&sTags != 0 {
			b = appendStrings(b, s.Tags)
		}
		if l := s.Link; l != nil {
			b = appendUvarint(b, uint64(l.Kind))
			b = appendString(b, l.URL)
			b = appendString(b, l.Action)
			b = appendString(b, l.Hint)
			b = appendStrings(b, l.Hrefs)
			b = appendStrings(b, l.Hints)
			b = appendString(b, l.Expire)
			b = appendString(b, l.Source)
		}
	}
	return b
}

// appendLinePayload appends r's payload (everything but the frame).
func appendLinePayload(b []byte, r *Record) []byte {
	var fl byte
	if r.Gagged {
		fl |= fGagged
	}
	if len(r.Raw) > 0 {
		fl |= fRaw
	}
	if r.Author != "" {
		fl |= fAuthor
	}
	if r.Session != "" {
		fl |= fSession
	}
	b = append(b, fl, byte(r.Kind))
	b = appendSpans(b, r.Spans)
	if fl&fRaw != 0 {
		b = appendSpans(b, r.Raw)
	}
	if fl&fAuthor != 0 {
		b = appendString(b, r.Author)
	}
	if fl&fSession != 0 {
		b = appendString(b, r.Session)
	}
	return b
}

// reader is a bounds-checked cursor: any overrun sets err and every later read returns zero.
type reader struct {
	b   []byte
	off int
	err error
}

func (r *reader) fail() { r.err = errCorrupt }

func (r *reader) byte() byte {
	if r.err != nil || r.off >= len(r.b) {
		r.fail()
		return 0
	}
	c := r.b[r.off]
	r.off++
	return c
}

func (r *reader) uvarint() uint64 {
	var v uint64
	for shift := uint(0); shift < 70; shift += 7 {
		c := r.byte()
		if r.err != nil {
			return 0
		}
		if shift == 63 && c > 1 {
			r.fail()
			return 0
		}
		v |= uint64(c&0x7f) << shift
		if c < 0x80 {
			return v
		}
	}
	r.fail()
	return 0
}

func (r *reader) str() string {
	n := r.uvarint()
	if r.err != nil || n > uint64(len(r.b)-r.off) {
		r.fail()
		return ""
	}
	s := string(r.b[r.off : r.off+int(n)])
	r.off += int(n)
	return s
}

// count reads a length that promises at least minEach bytes per element, so a hostile count can
// never allocate more than the input holds.
func (r *reader) count(minEach int) int {
	n := r.uvarint()
	if r.err != nil || n > uint64(len(r.b)-r.off)/uint64(minEach) {
		r.fail()
		return 0
	}
	return int(n)
}

func (r *reader) strs() []string {
	n := r.count(1)
	if n == 0 {
		return nil
	}
	out := make([]string, n)
	for i := range out {
		out[i] = r.str()
	}
	return out
}

func (r *reader) spans() []line.Span {
	n := r.count(5)
	if n == 0 {
		return nil
	}
	out := make([]line.Span, n)
	for i := range out {
		fl := r.byte()
		s := &out[i]
		s.Text = r.str()
		var err error
		if s.Fg, err = colorIn(r.uvarint()); err != nil {
			r.fail()
		}
		if s.Bg, err = colorIn(r.uvarint()); err != nil {
			r.fail()
		}
		a := r.uvarint()
		if a > 0xFFFF {
			r.fail()
		}
		s.Attr = line.Attr(a)
		if fl&^(sLink|sTags) != 0 {
			r.fail()
		}
		if fl&sTags != 0 {
			s.Tags = r.strs()
		}
		if fl&sLink != 0 {
			k := r.uvarint()
			if k > 0xFF {
				r.fail()
			}
			s.Link = &line.Link{Kind: line.LinkKind(k), URL: r.str(), Action: r.str(), Hint: r.str(),
				Hrefs: r.strs(), Hints: r.strs(), Expire: r.str(), Source: r.str()}
		}
		if r.err != nil {
			return nil
		}
	}
	return out
}

// decodeLinePayload fills rec's Kind, Spans, Raw, Gagged, Author and Session from a payload.
func decodeLinePayload(p []byte, rec *Record) error {
	r := reader{b: p}
	fl := r.byte()
	k := r.byte()
	if fl&^(fGagged|fRaw|fAuthor|fSession) != 0 {
		return errCorrupt
	}
	rec.Kind, rec.Gagged = Kind(k), fl&fGagged != 0
	rec.Spans = r.spans()
	if fl&fRaw != 0 {
		rec.Raw = r.spans()
	}
	if fl&fAuthor != 0 {
		rec.Author = r.str()
	}
	if fl&fSession != 0 {
		rec.Session = r.str()
	}
	if r.err != nil {
		return r.err
	}
	if r.off != len(p) {
		return errCorrupt
	}
	return nil
}

// appendFrame appends one framed record: len | type | seq | time delta | payload | crc32c.
// len counts the bytes after itself up to and including the crc.
func appendFrame(dst []byte, typ byte, seq uint64, tdelta int64, payload []byte) []byte {
	var head [1 + 10 + 10]byte
	h := head[:0]
	h = append(h, typ)
	h = appendUvarint(h, seq)
	h = appendUvarint(h, zigzag(tdelta))
	n := len(h) + len(payload) + 4
	dst = appendUvarint(dst, uint64(n))
	start := len(dst)
	dst = append(dst, h...)
	dst = append(dst, payload...)
	sum := crc32.Checksum(dst[start:], crcTable)
	return append(dst, byte(sum), byte(sum>>8), byte(sum>>16), byte(sum>>24))
}

// frame is one record read back from a byte run.
type frame struct {
	typ     byte
	seq     uint64
	tdelta  int64
	payload []byte
}

// scanFrames calls fn for each valid frame of b, in order, and returns the offset just past the
// last valid one. The first frame whose length overruns b, whose crc fails or that is malformed
// ends the scan (a torn tail); fn returning false also ends it, and the offset is then just before
// the frame fn refused (so the offset is always the length of the accepted prefix).
func scanFrames(b []byte, fn func(f frame) bool) int {
	off := 0
	for off < len(b) {
		r := reader{b: b, off: off}
		n := r.uvarint()
		if r.err != nil || n < 7 || n > uint64(len(b)-r.off) {
			return off
		}
		body := b[r.off : r.off+int(n)-4]
		want := b[r.off+int(n)-4 : r.off+int(n)]
		sum := crc32.Checksum(body, crcTable)
		if want[0] != byte(sum) || want[1] != byte(sum>>8) || want[2] != byte(sum>>16) || want[3] != byte(sum>>24) {
			return off
		}
		br := reader{b: body}
		f := frame{typ: br.byte()}
		f.seq = br.uvarint()
		f.tdelta = unzigzag(br.uvarint())
		if br.err != nil {
			return off
		}
		f.payload = body[br.off:]
		if !fn(f) {
			return off
		}
		off = r.off + int(n)
	}
	return off
}
