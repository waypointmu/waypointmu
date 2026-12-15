// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"errors"
	"testing"

	"github.com/waypointmu/waypointmu/core"
)

func TestExternalEngineIsUsedByNew(t *testing.T) {
	l := core.NewLoop(core.LoopOptions{Workers: core.InlineWorkers})
	defer l.Close()
	boom := errors.New("external engine used")
	rs, err := New(Options{Loop: l, Engine: &ExternalEngine{
		NewVM:       func() (VM, error) { return nil, boom },
		Fingerprint: Fingerprint{Engine: "test"},
	}})
	if err != nil {
		t.Fatal(err) // must not be ErrUnavailable even in a wpmu_nojs build
	}
	if _, err := rs.eng.newVM(); !errors.Is(err, boom) {
		t.Fatalf("newVM: %v", err)
	}
	if rs.eng.fingerprint().Engine != "test" {
		t.Fatalf("fingerprint %+v", rs.eng.fingerprint())
	}
	if _, err := (ExternalEngine{}).newVM(); err == nil {
		t.Fatal("nil NewVM must error")
	}
}
