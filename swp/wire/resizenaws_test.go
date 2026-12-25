// SPDX-License-Identifier: GPL-3.0-or-later

package wire

import (
	"context"
	"fmt"
	"slices"
	"testing"
	"time"
)

// nawsFake is a backend that takes the width a render client wants the game told.
type nawsFake struct {
	*fakeBackend
}

func (n nawsFake) ResizeNAWS(p Peer, s string, c, r, w int) error {
	return n.rec(fmt.Sprintf("naws %s %d %d", s, c, w))
}

// A resize carrying naws reaches a backend that takes it; a backend that does not (an older relay's)
// gets the plain Resize with the real columns, and a plain Resize from an older client reaches either.
func TestResizeNAWSReachesTheBackendOrFallsBack(t *testing.T) {
	for _, withNAWS := range []bool{false, true} {
		r := newRig(t, func(c *ServerConfig) {
			if withNAWS {
				c.Backend = nawsFake{c.Backend.(*fakeBackend)}
			}
		})
		c, err := r.dial(ClientOptions{})
		if err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		_ = c.ResizeNAWS(ctx, "s-1", 120, 30, 70)
		_ = c.Resize(ctx, "s-1", 100, 30)
		cancel()
		want := []string{"resize s-1", "resize s-1"}
		if withNAWS {
			want = []string{"naws s-1 120 70", "resize s-1"}
		}
		deadline := time.Now().Add(5 * time.Second)
		for len(r.fb.records()) < 2 && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if got := r.fb.records(); !slices.Equal(got, want) {
			t.Fatalf("withNAWS=%v: backend saw %v, want %v", withNAWS, got, want)
		}
		c.Close()
	}
}
