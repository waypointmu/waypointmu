// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/fetch"
)

// TestLiveRegistry installs tf-lib from the real registry. It needs the network, so it runs
// only with WPMU_LIVE_TEST=1.
func TestLiveRegistry(t *testing.T) {
	if os.Getenv("WPMU_LIVE_TEST") != "1" {
		t.Skip("set WPMU_LIVE_TEST=1 to install tf-lib from the real registry")
	}
	l := &Libs{Home: t.TempDir(), Fetch: fetch.New(fetch.Config{})}
	miss, err := l.Resolve(context.Background(), []Need{{ID: "tf-lib", Range: "^5.0.8"}})
	if err != nil || len(miss) != 1 {
		t.Fatal(err, miss)
	}
	f, err := l.Install(context.Background(), miss[0])
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(f.Dir, "stdlib.tf")); err != nil {
		t.Fatal(err)
	}
	t.Logf("installed tf-lib %s into %s", f.Version, f.Dir)
}
