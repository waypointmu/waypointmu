// SPDX-License-Identifier: GPL-3.0-or-later

package gfx

import (
	"errors"
	"math"
	"strings"
	"testing"
)

type sinkRec struct {
	world, owner string
	id           SurfaceID
	list         []byte
}

type fakeSink struct {
	presents []sinkRec
	clears   []sinkRec
}

func (f *fakeSink) Present(world, owner string, id SurfaceID, list []byte) {
	f.presents = append(f.presents, sinkRec{world, owner, id, list})
}

func (f *fakeSink) Clear(world, owner string, id SurfaceID) {
	f.clears = append(f.clears, sinkRec{world: world, owner: owner, id: id})
}

const red, blue, white = 0xFF0000FF, 0x0000FFFF, 0xFFFFFFFF

func mustSurface(t *testing.T, st *Store) *Surface {
	t.Helper()
	s, err := st.Create("w", "pkg", 100, 50, "")
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func decodeOps(t *testing.T, list []byte) []Op {
	t.Helper()
	cs, err := Decode(list)
	if err != nil {
		t.Fatalf("Decode: %v", err)
	}
	ops := make([]Op, len(cs))
	for i, c := range cs {
		ops[i] = c.Op
	}
	return ops
}

func TestStateIsWrittenOnlyOnChange(t *testing.T) {
	sink := &fakeSink{}
	st := NewStore(sink)
	s := mustSurface(t, st)
	must(t, s.Fill(red))
	must(t, s.Fill(red))
	must(t, s.Rect(1, 2, 3, 4))
	must(t, s.Present())
	got := decodeOps(t, sink.presents[0].list)
	want := []Op{OpFill, OpRect}
	if len(got) != len(want) || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("ops = %v, want %v", got, want)
	}
}

func TestDefaultStateWritesNothing(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	must(t, s.Fill(white))
	must(t, s.Alpha(1))
	must(t, s.Blend("source-over"))
	must(t, s.LineCap("butt"))
	must(t, s.Font(""))
	must(t, s.Present())
	if got := decodeOps(t, sink.presents[0].list); len(got) != 0 {
		t.Fatalf("default state wrote %v", got)
	}
}

func TestSaveRestoreKeepsTrackedState(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	must(t, s.Fill(red))
	must(t, s.Save())
	must(t, s.Fill(blue))
	must(t, s.Restore())
	must(t, s.Fill(red)) // the restored state is red: nothing is written
	must(t, s.Present())
	got := decodeOps(t, sink.presents[0].list)
	want := []Op{OpFill, OpSave, OpFill, OpRestore}
	if len(got) != len(want) {
		t.Fatalf("ops = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ops = %v, want %v", got, want)
		}
	}
}

func TestRestoreWithoutSave(t *testing.T) {
	s := mustSurface(t, NewStore(nil))
	if err := s.Restore(); err == nil || !strings.Contains(err.Error(), "restore") {
		t.Fatalf("restore without save: err = %v", err)
	}
}

func TestUnchangedPresentSendsNothing(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	draw := func() {
		must(t, s.Rect(0, 0, 10, 10))
		must(t, s.Present())
	}
	draw()
	draw() // the same frame: no send
	draw()
	if len(sink.presents) != 1 {
		t.Fatalf("sends = %d, want 1 for three identical frames", len(sink.presents))
	}
	must(t, s.Rect(0, 0, 20, 10))
	must(t, s.Present())
	if len(sink.presents) != 2 {
		t.Fatalf("sends = %d, want 2 after a change", len(sink.presents))
	}
}

func TestFirstPresentSendsEvenEmpty(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	must(t, s.Present())
	if len(sink.presents) != 1 {
		t.Fatalf("the first present must send, got %d", len(sink.presents))
	}
	must(t, s.Present()) // empty again: unchanged
	if len(sink.presents) != 1 {
		t.Fatalf("an unchanged empty present sent: %d", len(sink.presents))
	}
}

func TestFrameStartsFromDefaults(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	must(t, s.Fill(red))
	must(t, s.Present())
	must(t, s.Fill(red)) // a new frame: red must be written again
	must(t, s.Rect(0, 0, 1, 1))
	must(t, s.Present())
	if got := decodeOps(t, sink.presents[1].list); len(got) != 2 || got[0] != OpFill {
		t.Fatalf("second frame ops = %v, want FILL then RECT", got)
	}
}

func TestCommandLimit(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	for i := 0; i < MaxCommands; i++ {
		must(t, s.Rect(0, 0, 1, 1))
	}
	err := s.Rect(0, 0, 1, 1)
	if err == nil || !strings.Contains(err.Error(), "commands-per-frame limit") {
		t.Fatalf("command %d: err = %v, want the commands-per-frame limit", MaxCommands+1, err)
	}
	must(t, s.Present())
	cs, _ := Decode(sink.presents[0].list)
	if len(cs) != MaxCommands {
		t.Fatalf("the refused call was recorded: %d commands", len(cs))
	}
}

func TestByteLimitRefusesWithoutRecording(t *testing.T) {
	sink := &fakeSink{}
	s := mustSurface(t, NewStore(sink))
	big := strings.Repeat("x", 1048000)
	for i := 0; i < 4; i++ {
		must(t, s.Text(big, 0, 0))
	}
	err := s.Text(big, 0, 0)
	if err == nil || !strings.Contains(err.Error(), "frame-size limit") {
		t.Fatalf("err = %v, want the frame-size limit", err)
	}
	must(t, s.Present())
	cs, _ := Decode(sink.presents[0].list)
	if len(cs) != 4 {
		t.Fatalf("frame has %d commands, want the 4 that fitted", len(cs))
	}
}

func TestSurfaceSizeLimit(t *testing.T) {
	st := NewStore(nil)
	if _, err := st.Create("w", "p", MaxSide, MaxSide, ""); err != nil {
		t.Fatalf("4096 by 4096 refused: %v", err)
	}
	if _, err := st.Create("w", "p", MaxSide+1, 10, ""); err == nil || !strings.Contains(err.Error(), "surface-size limit") {
		t.Fatalf("4097 wide: err = %v", err)
	}
	if _, err := st.Create("w", "p", 0, 10, ""); err == nil {
		t.Fatal("a zero-width surface was accepted")
	}
}

func TestSurfacesPerPackagePerWorld(t *testing.T) {
	st := NewStore(nil)
	for i := 0; i < MaxSurfaces; i++ {
		if _, err := st.Create("w", "p", 10, 10, ""); err != nil {
			t.Fatalf("surface %d: %v", i+1, err)
		}
	}
	if _, err := st.Create("w", "p", 10, 10, ""); err == nil || !strings.Contains(err.Error(), "surfaces-per-package limit") {
		t.Fatalf("surface %d: err = %v", MaxSurfaces+1, err)
	}
	if _, err := st.Create("other", "p", 10, 10, ""); err != nil {
		t.Fatalf("the same package in another world refused: %v", err)
	}
}

func TestCloseClearsAndEndsSurface(t *testing.T) {
	sink := &fakeSink{}
	st := NewStore(sink)
	s := mustSurface(t, st)
	id := s.ID()
	must(t, s.Close())
	if len(sink.clears) != 1 || sink.clears[0].id != id || sink.clears[0].owner != "pkg" {
		t.Fatalf("clears = %+v", sink.clears)
	}
	if err := s.Rect(0, 0, 1, 1); !errors.Is(err, ErrClosed) {
		t.Fatalf("draw after close: err = %v", err)
	}
	if _, err := st.Lookup("w", "pkg", id); !errors.Is(err, ErrClosed) {
		t.Fatalf("lookup after close: err = %v", err)
	}
}

func TestDropOwnerClearsItsSurfaces(t *testing.T) {
	sink := &fakeSink{}
	st := NewStore(sink)
	mustSurface(t, st)
	mustSurface(t, st)
	st.DropOwner("w", "pkg")
	if len(sink.clears) != 2 {
		t.Fatalf("clears = %d, want 2", len(sink.clears))
	}
	st.Drop(func(world, name string) bool { return true }) // nothing left: no panic, no more clears
	if len(sink.clears) != 2 {
		t.Fatalf("clears after drop = %d, want 2", len(sink.clears))
	}
}

func TestHeadlessStoreRecordsAndPresents(t *testing.T) {
	s := mustSurface(t, NewStore(nil))
	must(t, s.Rect(0, 0, 1, 1))
	must(t, s.Present())
	must(t, s.Close())
}

func TestBadArguments(t *testing.T) {
	s := mustSurface(t, NewStore(nil))
	cases := map[string]error{
		"nan rect":       s.Rect(math.NaN(), 0, 1, 1),
		"alpha too big":  s.Alpha(1.5),
		"unknown blend":  s.Blend("glow"),
		"unknown cap":    s.LineCap("pointy"),
		"negative width": s.Stroke(red, -1),
		"short polygon":  s.Polygon([]float64{1, 2}),
		"path no moveTo": s.Path([]Sub{{Op: SubLineTo, Nums: []float64{1, 1}}}),
		"negative arcTo": s.Path([]Sub{{Op: SubMoveTo, Nums: []float64{0, 0}}, {Op: SubArcTo, Nums: []float64{1, 1, 2, 2, -3}}}),
		"zero wrap":      s.TextWrapped("x", 0, 0, 0, 10),
	}
	for name, err := range cases {
		if err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}
