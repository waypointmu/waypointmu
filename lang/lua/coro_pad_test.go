// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"reflect"
	"testing"
	"time"
)

// A suspended call resumed with fewer values than the script takes gives nil for the rest, as
// Lua's own adjustment does: `local a = wpmu.sleep(0)` leaves a nil, not a hole.
func TestResumePadsMissingResultsWithNil(t *testing.T) {
	r, h := newRT(t, Options{})
	mustLoad(t, r, `
	  wpmu.trigger{match = "go", fn = function()
	    local a = wpmu.sleep(0)
	    wpmu.send(tostring(a))
	    local b, c, d = wpmu.sleep(0)
	    wpmu.send(tostring(b) .. " " .. tostring(c) .. " " .. tostring(d) .. " " .. type(d))
	    local t = {wpmu.sleep(0)}
	    wpmu.send("n=" .. #t .. " " .. select("#", wpmu.sleep(0)))
	  end}
	`)
	r.OnLine("w", line("go"), true)
	h.advance(time.Second)
	want := []string{"nil", "nil nil nil nil", "n=0 0"}
	if got := sentTexts(h); !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v, want %v; errors %v", got, want, h.errorsLogged())
	}
	if e := h.errorsLogged(); len(e) != 0 {
		t.Fatalf("errors: %v", e)
	}
}
