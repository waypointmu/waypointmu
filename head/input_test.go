// SPDX-License-Identifier: GPL-3.0-or-later

package head

import (
	"slices"
	"testing"
)

func TestCompletions(t *testing.T) {
	var c Completions
	c.Add(Suggest, "Gandalf")
	c.Add(Suggest, "gate")
	c.Add(Block, "garden")
	if got := c.Complete("GA", []string{"garden", "gate", "gamble", "north"}); !slices.Equal(got, []string{"Gandalf", "gate", "gamble"}) {
		t.Fatalf("complete %v", got)
	}
	c.Remove(Suggest, "gate")
	c.Clear(Block)
	if got := c.List(Suggest); !slices.Equal(got, []string{"Gandalf"}) {
		t.Fatalf("suggest %v", got)
	}
	if len(c.List(Block)) != 0 {
		t.Fatal("block not cleared")
	}
}
