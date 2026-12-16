// SPDX-License-Identifier: GPL-3.0-or-later

// Package gfx is the sketch part of the gfx drawing namespace (docs/design/32-drawing-api.md): the
// surfaces a script paints, the encoded frame a surface sends to the client once per present, and
// the seam (Sink) the heads implement. The encoding in this file is the frame's wire layout.
package gfx

import (
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"math"
)

// FormatVersion is the first field of every encoded frame (doc 32 section 5). A decoder refuses any
// other version. Bump it with any change to the layout.
const FormatVersion = 1

// Op is an opcode of the frame. The numbers are the wire values; do not renumber.
type Op byte

const (
	OpClear Op = iota + 1
	OpFill
	OpStroke
	OpFont
	OpAlpha
	OpBlend
	OpLineCap
	OpLineDash
	OpShadow
	OpSave
	OpRestore
	OpTranslate
	OpRotate
	OpScale
	OpResetTransform
	OpRect
	OpRoundRect
	OpCircle
	OpEllipse
	OpLine
	OpPolygon
	OpArc
	OpBezier
	OpPath
	OpText
	OpTextWrapped
	OpClipRect
	OpClipCircle
	OpClipPath
	OpResetClip
)

var opNames = map[Op]string{
	OpClear: "CLEAR", OpFill: "FILL", OpStroke: "STROKE", OpFont: "FONT", OpAlpha: "ALPHA", OpBlend: "BLEND",
	OpLineCap: "LINECAP", OpLineDash: "LINEDASH", OpShadow: "SHADOW", OpSave: "SAVE", OpRestore: "RESTORE",
	OpTranslate: "TRANSLATE", OpRotate: "ROTATE", OpScale: "SCALE", OpResetTransform: "RESETTRANSFORM",
	OpRect: "RECT", OpRoundRect: "ROUNDRECT", OpCircle: "CIRCLE", OpEllipse: "ELLIPSE", OpLine: "LINE",
	OpPolygon: "POLYGON", OpArc: "ARC", OpBezier: "BEZIER", OpPath: "PATH", OpText: "TEXT",
	OpTextWrapped: "TEXTWRAPPED", OpClipRect: "CLIPRECT", OpClipCircle: "CLIPCIRCLE", OpClipPath: "CLIPPATH",
	OpResetClip: "RESETCLIP",
}

// String is the op's name in dumps and errors.
func (o Op) String() string {
	if s, ok := opNames[o]; ok {
		return s
	}
	return fmt.Sprintf("op(%d)", byte(o))
}

// MarshalText makes a JSON dump show the name, not the number.
func (o Op) MarshalText() ([]byte, error) { return []byte(o.String()), nil }

// SubOp is a path sub-command (PATH and CLIPPATH).
type SubOp byte

const (
	SubMoveTo SubOp = iota + 1
	SubLineTo
	SubArcTo
	SubBezierTo
	SubClosePath
)

var subNames = map[SubOp]string{
	SubMoveTo: "moveTo", SubLineTo: "lineTo", SubArcTo: "arcTo", SubBezierTo: "bezierTo", SubClosePath: "closePath",
}

// String is the sub-command's name in dumps and errors.
func (s SubOp) String() string {
	if n, ok := subNames[s]; ok {
		return n
	}
	return fmt.Sprintf("sub(%d)", byte(s))
}

// MarshalText makes a JSON dump show the name.
func (s SubOp) MarshalText() ([]byte, error) { return []byte(s.String()), nil }

// Sub is one path sub-command with its numbers.
type Sub struct {
	Op   SubOp     `json:"op"`
	Nums []float64 `json:"nums,omitempty"`
}

// Command is one decoded command. Which fields are used depends on Op:
//
//	CLEAR, FILL                 Colour
//	STROKE                      Colour, Nums = [width]
//	SHADOW                      Colour, Nums = [blur, dx, dy]
//	FONT, BLEND, LINECAP        Str
//	LINEDASH                    Nums = the dash list
//	POLYGON                     Nums = x, y pairs (an even count)
//	TEXT                        Str, Nums = [x, y]
//	TEXTWRAPPED                 Str, Nums = [x, y, maxWidth, lineHeight]
//	PATH, CLIPPATH              Subs
//	every other op              Nums, with the count its layout fixes
type Command struct {
	Op     Op        `json:"op"`
	Colour uint32    `json:"colour,omitempty"`
	Str    string    `json:"str,omitempty"`
	Nums   []float64 `json:"nums,omitempty"`
	Subs   []Sub     `json:"subs,omitempty"`
}

// fixed is the number count of each op with a fixed layout; variable-length ops (LINEDASH, POLYGON) are not listed.
var fixed = map[Op]int{
	OpAlpha: 1, OpTranslate: 2, OpRotate: 1, OpScale: 2,
	OpRect: 4, OpRoundRect: 5, OpCircle: 3, OpEllipse: 4, OpLine: 4, OpArc: 5, OpBezier: 8,
	OpClipRect: 4, OpClipCircle: 3,
}

var subFixed = map[SubOp]int{SubMoveTo: 2, SubLineTo: 2, SubArcTo: 5, SubBezierTo: 6, SubClosePath: 0}

// ErrFormat is wrapped by every decode and encode error about the layout.
var ErrFormat = errors.New("gfx: malformed frame")

// Header returns the format version field that starts an encoded frame.
func Header() []byte {
	return binary.AppendUvarint(nil, FormatVersion)
}

// AppendCommand appends the encoding of c to buf. It checks the layout (op, number counts, sub-command
// kinds) and not the values: finiteness and enum names are the recorder's rules.
func AppendCommand(buf []byte, c Command) ([]byte, error) {
	b := append(buf, byte(c.Op))
	switch c.Op {
	case OpClear, OpFill:
		b = appendU32(b, c.Colour)
	case OpStroke:
		if len(c.Nums) != 1 {
			return buf, layoutErr(c, 1)
		}
		b = appendU32(b, c.Colour)
		b = appendF64(b, c.Nums[0])
	case OpShadow:
		if len(c.Nums) != 3 {
			return buf, layoutErr(c, 3)
		}
		b = appendU32(b, c.Colour)
		b = appendNums(b, c.Nums)
	case OpFont, OpBlend, OpLineCap:
		b = appendString(b, c.Str)
	case OpLineDash:
		b = binary.AppendUvarint(b, uint64(len(c.Nums)))
		b = appendNums(b, c.Nums)
	case OpPolygon:
		if len(c.Nums) < 2 || len(c.Nums)%2 != 0 {
			return buf, fmt.Errorf("%w: POLYGON takes x y pairs", ErrFormat)
		}
		b = binary.AppendUvarint(b, uint64(len(c.Nums)))
		b = appendNums(b, c.Nums)
	case OpText:
		if len(c.Nums) != 2 {
			return buf, layoutErr(c, 2)
		}
		b = appendString(b, c.Str)
		b = appendNums(b, c.Nums)
	case OpTextWrapped:
		if len(c.Nums) != 4 {
			return buf, layoutErr(c, 4)
		}
		b = appendString(b, c.Str)
		b = appendNums(b, c.Nums)
	case OpPath, OpClipPath:
		var err error
		if b, err = appendSubs(b, c.Subs); err != nil {
			return buf, err
		}
	case OpSave, OpRestore, OpResetTransform, OpResetClip:
		if len(c.Nums) != 0 || c.Str != "" || c.Colour != 0 {
			return buf, fmt.Errorf("%w: %s takes no operands", ErrFormat, c.Op)
		}
	default:
		n, ok := fixed[c.Op]
		if !ok {
			return buf, fmt.Errorf("%w: unknown op %d", ErrFormat, byte(c.Op))
		}
		if len(c.Nums) != n {
			return buf, layoutErr(c, n)
		}
		b = appendNums(b, c.Nums)
	}
	return b, nil
}

func layoutErr(c Command, want int) error {
	return fmt.Errorf("%w: %s takes %d numbers, got %d", ErrFormat, c.Op, want, len(c.Nums))
}

func appendSubs(b []byte, subs []Sub) ([]byte, error) {
	b = binary.AppendUvarint(b, uint64(len(subs)))
	for _, s := range subs {
		n, ok := subFixed[s.Op]
		if !ok {
			return b, fmt.Errorf("%w: unknown path sub-command %d", ErrFormat, byte(s.Op))
		}
		if len(s.Nums) != n {
			return b, fmt.Errorf("%w: %s takes %d numbers, got %d", ErrFormat, s.Op, n, len(s.Nums))
		}
		b = append(b, byte(s.Op))
		b = appendNums(b, s.Nums)
	}
	return b, nil
}

// Decode reads an encoded frame back into commands. It refuses a frame of another format version or
// one whose layout is wrong, and never allocates more than the bytes it has.
func Decode(list []byte) ([]Command, error) {
	ver, n := binary.Uvarint(list)
	if n <= 0 {
		return nil, fmt.Errorf("%w: no format version", ErrFormat)
	}
	if ver != FormatVersion {
		return nil, fmt.Errorf("%w: format version %d, want %d", ErrFormat, ver, FormatVersion)
	}
	r := &reader{b: list[n:]}
	var out []Command
	for !r.done() {
		c, err := r.command()
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

// DumpJSON is the frame as JSON, for tests and debugging.
func DumpJSON(list []byte) ([]byte, error) {
	cs, err := Decode(list)
	if err != nil {
		return nil, err
	}
	if cs == nil {
		cs = []Command{}
	}
	return json.MarshalIndent(cs, "", "  ")
}

type reader struct {
	b []byte
}

func (r *reader) done() bool { return len(r.b) == 0 }

func (r *reader) take(n int) ([]byte, error) {
	if n < 0 || n > len(r.b) {
		return nil, fmt.Errorf("%w: truncated", ErrFormat)
	}
	p := r.b[:n]
	r.b = r.b[n:]
	return p, nil
}

func (r *reader) byte() (byte, error) {
	p, err := r.take(1)
	if err != nil {
		return 0, err
	}
	return p[0], nil
}

func (r *reader) uvarint() (uint64, error) {
	v, n := binary.Uvarint(r.b)
	if n <= 0 {
		return 0, fmt.Errorf("%w: bad varint", ErrFormat)
	}
	r.b = r.b[n:]
	return v, nil
}

// count reads a count of items that each take size bytes, refusing counts the rest of the frame cannot hold.
func (r *reader) count(size int) (int, error) {
	v, err := r.uvarint()
	if err != nil {
		return 0, err
	}
	if size > 0 && v > uint64(len(r.b)/size) {
		return 0, fmt.Errorf("%w: count %d runs past the frame", ErrFormat, v)
	}
	return int(v), nil
}

func (r *reader) f64() (float64, error) {
	p, err := r.take(8)
	if err != nil {
		return 0, err
	}
	return math.Float64frombits(binary.LittleEndian.Uint64(p)), nil
}

func (r *reader) nums(n int) ([]float64, error) {
	if n == 0 {
		return nil, nil
	}
	out := make([]float64, n)
	for i := range out {
		v, err := r.f64()
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	return out, nil
}

func (r *reader) u32() (uint32, error) {
	p, err := r.take(4)
	if err != nil {
		return 0, err
	}
	return binary.LittleEndian.Uint32(p), nil
}

func (r *reader) str() (string, error) {
	n, err := r.count(1)
	if err != nil {
		return "", err
	}
	p, err := r.take(n)
	if err != nil {
		return "", err
	}
	return string(p), nil
}

func (r *reader) command() (Command, error) {
	ob, err := r.byte()
	if err != nil {
		return Command{}, err
	}
	c := Command{Op: Op(ob)}
	switch c.Op {
	case OpClear, OpFill:
		c.Colour, err = r.u32()
	case OpStroke:
		c.Colour, err = r.u32()
		if err == nil {
			c.Nums, err = r.nums(1)
		}
	case OpShadow:
		c.Colour, err = r.u32()
		if err == nil {
			c.Nums, err = r.nums(3)
		}
	case OpFont, OpBlend, OpLineCap:
		c.Str, err = r.str()
	case OpLineDash:
		var n int
		if n, err = r.count(8); err == nil {
			c.Nums, err = r.nums(n)
		}
	case OpPolygon:
		var n int
		if n, err = r.count(8); err == nil {
			if n < 2 || n%2 != 0 {
				return c, fmt.Errorf("%w: POLYGON takes x y pairs", ErrFormat)
			}
			c.Nums, err = r.nums(n)
		}
	case OpText:
		c.Str, err = r.str()
		if err == nil {
			c.Nums, err = r.nums(2)
		}
	case OpTextWrapped:
		c.Str, err = r.str()
		if err == nil {
			c.Nums, err = r.nums(4)
		}
	case OpPath, OpClipPath:
		c.Subs, err = r.subs()
	case OpSave, OpRestore, OpResetTransform, OpResetClip:
	default:
		n, ok := fixed[c.Op]
		if !ok {
			return c, fmt.Errorf("%w: unknown op %d", ErrFormat, ob)
		}
		c.Nums, err = r.nums(n)
	}
	return c, err
}

func (r *reader) subs() ([]Sub, error) {
	n, err := r.count(1)
	if err != nil {
		return nil, err
	}
	out := make([]Sub, 0, n)
	for i := 0; i < n; i++ {
		sb, err := r.byte()
		if err != nil {
			return nil, err
		}
		k, ok := subFixed[SubOp(sb)]
		if !ok {
			return nil, fmt.Errorf("%w: unknown path sub-command %d", ErrFormat, sb)
		}
		s := Sub{Op: SubOp(sb)}
		if k > 0 {
			if s.Nums, err = r.nums(k); err != nil {
				return nil, err
			}
		}
		out = append(out, s)
	}
	return out, nil
}

func appendU32(b []byte, v uint32) []byte {
	return binary.LittleEndian.AppendUint32(b, v)
}

func appendF64(b []byte, v float64) []byte {
	return binary.LittleEndian.AppendUint64(b, math.Float64bits(v))
}

func appendNums(b []byte, vs []float64) []byte {
	for _, v := range vs {
		b = appendF64(b, v)
	}
	return b
}

func appendString(b []byte, s string) []byte {
	b = binary.AppendUvarint(b, uint64(len(s)))
	return append(b, s...)
}
