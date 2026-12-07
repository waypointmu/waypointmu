// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"os"
	"testing"
)

// The tests of folder overrides run as a developer does.
func TestMain(m *testing.M) {
	os.Setenv("WPMU_DEVELOPER", "1")
	os.Exit(m.Run())
}
