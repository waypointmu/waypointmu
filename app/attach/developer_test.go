// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import "os"

// The tests load libraries from folders, as a developer does.
func init() { os.Setenv("WPMU_DEVELOPER", "1") }
