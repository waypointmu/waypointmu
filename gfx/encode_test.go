// SPDX-License-Identifier: GPL-3.0-or-later

package gfx

import (
	"bytes"
	"errors"
	"math"
	"reflect"
	"strings"
	"testing"
)

// sampleCommands has one command per op, with the shapes the decoder must give back.
func sampleCommands() []Command {
	return []Command{
		{Op: OpClear, Colour: 0x112233FF},
		{Op: OpFill, Colour: 0xFFFFFFFF},
		{Op: OpStroke, Colour: 0x00FF00FF, Nums: []float64{2.5}},
		{Op: OpFont, Str: "mono 12 ünï"},
		{Op: OpAlpha, Nums: []float64{0.5}},
		{Op: OpBlend, Str: "multiply"},
		{Op: OpLineCap, Str: "round"},
		{Op: OpLineDash, Nums: []float64{4, 2, 1, 2}},
		{Op: OpLineDash},
		{Op: OpShadow, Colour: 0x000000FF, Nums: []float64{3, 1, -1}},
		{Op: OpSave},
		{Op: OpRestore},
		{Op: OpTranslate, Nums: []float64{10, -20}},
		{Op: OpRotate, Nums: []float64{math.Pi / 4}},
		{Op: OpScale, Nums: []float64{2, 0.5}},
		{Op: OpResetTransform},
		{Op: OpRect, Nums: []float64{1, 2, 3, 4}},
		{Op: OpRoundRect, Nums: []float64{1, 2, 3, 4, 5}},
		{Op: OpCircle, Nums: []float64{1, 2, 3}},
		{Op: OpEllipse, Nums: []float64{1, 2, 3, 4}},
		{Op: OpLine, Nums: []float64{1, 2, 3, 4}},
		{Op: OpPolygon, Nums: []float64{0, 0, 10, 0, 5, 9}},
		{Op: OpArc, Nums: []float64{1, 2, 3, 0, math.Pi}},
		{Op: OpBezier, Nums: []float64{0, 0, 1, 2, 3, 4, 5, 6}},
		{Op: OpPath, Subs: []Sub{
			{Op: SubMoveTo, Nums: []float64{0, 0}},
			{Op: SubLineTo, Nums: []float64{4, 0}},
			{Op: SubArcTo, Nums: []float64{4, 4, 0, 4, 2}},
			{Op: SubBezierTo, Nums: []float64{1, 1, 2, 2, 3, 3}},
			{Op: SubClosePath},
		}},
		{Op: OpText, Str: "hello, world", Nums: []float64{5, 6}},
		{Op: OpTextWrapped, Str: "", Nums: []float64{5, 6, 100, 14}},
		{Op: OpClipRect, Nums: []float64{0, 0, 50, 50}},
		{Op: OpClipCircle, Nums: []float64{25, 25, 10}},
		{Op: OpClipPath, Subs: []Sub{{Op: SubMoveTo, Nums: []float64{1, 1}}, {Op: SubClosePath}}},
		{Op: OpResetClip},
	}
}

func encodeAll(t *testing.T, cs []Command) []byte {
	t.Helper()
	b := Header()
	for _, c := range cs {
		var err error
		if b, err = AppendCommand(b, c); err != nil {
			t.Fatalf("AppendCommand(%s): %v", c.Op, err)
		}
	}
	return b
}

func TestRoundTrip(t *testing.T) {
	want := sampleCommands()
	got, err := Decode(encodeAll(t, want))
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("round trip differs:\n got %+v\nwant %+v", got, want)
	}
}

func TestEmptyFrame(t *testing.T) {
	got, err := Decode(Header())
	if err != nil || len(got) != 0 {
		t.Fatalf("empty frame: %v, %v", got, err)
	}
	js, err := DumpJSON(Header())
	if err != nil || string(js) != "[]" {
		t.Fatalf("empty dump = %q, %v", js, err)
	}
}

func TestFormatBytesArePinned(t *testing.T) {
	// version 1, then FILL (2) and colour 0xFF0000FF little-endian.
	b, err := AppendCommand(Header(), Command{Op: OpFill, Colour: 0xFF0000FF})
	if err != nil {
		t.Fatal(err)
	}
	want := []byte{1, 2, 0xFF, 0x00, 0x00, 0xFF}
	if !bytes.Equal(b, want) {
		t.Fatalf("bytes = % x, want % x", b, want)
	}
}

func TestVersionIsRefused(t *testing.T) {
	b := append([]byte{2}, encodeAll(t, nil)[1:]...)
	if _, err := Decode(b); !errors.Is(err, ErrFormat) {
		t.Fatalf("version 2: err = %v, want ErrFormat", err)
	}
}

func TestTruncatedFrameIsRefused(t *testing.T) {
	b := encodeAll(t, sampleCommands())
	for cut := 1; cut < len(b); cut++ {
		_, _ = Decode(b[:cut]) // must not panic; a cut between commands may decode as a shorter frame
	}
	tail := encodeAll(t, []Command{{Op: OpFill, Colour: 1}, {Op: OpRect, Nums: []float64{1, 2, 3, 4}}})
	if _, err := Decode(tail[:len(tail)-1]); !errors.Is(err, ErrFormat) {
		t.Fatalf("a frame cut inside its last command: err = %v, want ErrFormat", err)
	}
}

func TestHugeCountDoesNotAllocate(t *testing.T) {
	// LINEDASH claiming 2^40 numbers in a frame of a few bytes
	b := []byte{1, byte(OpLineDash), 0x80, 0x80, 0x80, 0x80, 0x80, 0x20}
	if _, err := Decode(b); !errors.Is(err, ErrFormat) {
		t.Fatalf("err = %v, want ErrFormat", err)
	}
}

func TestAppendRejectsBadLayout(t *testing.T) {
	bad := []Command{
		{Op: OpRect, Nums: []float64{1, 2, 3}},
		{Op: OpSave, Nums: []float64{1}},
		{Op: OpPolygon, Nums: []float64{1, 2, 3}},
		{Op: OpPath, Subs: []Sub{{Op: SubMoveTo, Nums: []float64{1}}}},
		{Op: OpPath, Subs: []Sub{{Op: SubOp(9)}}},
		{Op: Op(200)},
	}
	for _, c := range bad {
		if _, err := AppendCommand(nil, c); !errors.Is(err, ErrFormat) {
			t.Errorf("%s %v: err = %v, want ErrFormat", c.Op, c.Nums, err)
		}
	}
}

func TestDumpJSONNamesOps(t *testing.T) {
	js, err := DumpJSON(encodeAll(t, []Command{{Op: OpRect, Nums: []float64{1, 2, 3, 4}}}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(js), `"op": "RECT"`) {
		t.Fatalf("dump does not name the op: %s", js)
	}
}
