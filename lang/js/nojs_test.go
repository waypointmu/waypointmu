// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_nojs

package js

import (
	"errors"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/core"
)

func TestNoJSBuildReportsUnavailable(t *testing.T) {
	if Available {
		t.Fatal("Available in a wpmu_nojs build")
	}
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	defer l.Close()
	if _, err := New(Options{Loop: l}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("New: %v", err)
	}
}
