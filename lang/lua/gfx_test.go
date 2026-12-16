// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"

	"github.com/waypointmu/waypointmu/gfx"
)

// recSink records the frames a Lua script presents.
type recSink struct {
	presents [][]byte
	clears   int
}

func (s *recSink) Present(world, owner string, id gfx.SurfaceID, list []byte) {
	s.presents = append(s.presents, list)
}

func (s *recSink) Clear(world, owner string, id gfx.SurfaceID) { s.clears++ }

func TestGfxLuaPresentsAFrame(t *testing.T) {
	r, h := newRT(t, Options{})
	sink := &recSink{}
	h.surf = sink
	if err := r.Exec("w", `
	  local s = wpmu.gfx.sketch.surface(100, 50, {alt = "a box"})
	  s:fill(0xFF0000FF)
	  s:rect(1, 2, 3, 4)
	  s:present()
	`); err != nil {
		t.Fatal(err)
	}
	if len(sink.presents) != 1 {
		t.Fatalf("presents = %d, want 1", len(sink.presents))
	}
	cs, err := gfx.Decode(sink.presents[0])
	if err != nil || len(cs) != 2 || cs[0].Op != gfx.OpFill || cs[1].Op != gfx.OpRect {
		t.Fatalf("frame = %+v, %v", cs, err)
	}
}

func TestGfxLuaUnchangedFrameAndErrors(t *testing.T) {
	r, h := newRT(t, Options{})
	sink := &recSink{}
	h.surf = sink
	if err := r.Exec("w", `
	  s = wpmu.gfx.sketch.surface(10, 10)
	  for i = 1, 3 do s:circle(5, 5, 4); s:present() end
	  _, msg = pcall(function() wpmu.gfx.sketch.surface(4097, 10) end)
	  _, msg2 = pcall(function() s:alpha(2) end)
	  _, msg3 = pcall(function() s:clip("blob", 1) end)
	  _, msg4 = pcall(function() s:restore() end)
	  _, msg5 = pcall(function() s:close(); s:rect(0, 0, 1, 1) end)
	  _, msg6 = pcall(function() wpmu.gfx.sketch.surface(5, 5, {title = "x"}) end)
	`); err != nil {
		t.Fatal(err)
	}
	if len(sink.presents) != 1 {
		t.Fatalf("presents = %d, want 1 for three identical frames", len(sink.presents))
	}
	checks := map[string]string{"msg": "surface-size limit", "msg2": "from 0 to 1", "msg3": "rect", "msg4": "restore", "msg5": "closed", "msg6": "unknown surface option"}
	for name, frag := range checks {
		code := "assert(type(" + name + ") == 'string' and string.find(" + name + ", '" + frag + "', 1, true) ~= nil, tostring(" + name + "))"
		if err := r.Exec("w", code); err != nil {
			t.Errorf("%s: %v", name, err)
		}
	}
	if sink.clears != 1 {
		t.Fatalf("close cleared %d, want 1", sink.clears)
	}
}
