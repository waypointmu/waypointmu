// SPDX-License-Identifier: GPL-3.0-or-later

package lua

import (
	"testing"
	"time"
)

// TestGarbageDoesNotTripHeapLimit: a call that allocates far more than the heap limit but keeps
// little (garbage) runs to the end; only live growth trips the budget (TestHugeAllocationAborts
// is the other side).
func TestGarbageDoesNotTripHeapLimit(t *testing.T) {
	r, _ := newRT(t, wall(t, 20*time.Second, Options{MaxInstructions: -1, MaxHeapGrowth: 16 << 20}))
	err := r.LoadString("t", `for i = 1, 40 do local t = {} for j = 1, 20000 do t[j] = {j, j, j} end end`)
	if err != nil {
		t.Fatalf("garbage tripped the heap limit: %v", err)
	}
}
