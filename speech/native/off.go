// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_speech

package native

import "github.com/itsnotyoutoday/waypointmu/speech"

// Compiled reports whether this build has the wpmu_speech tag.
const Compiled = false

// Backend is nil in a build without wpmu_speech.
func Backend() (speech.Backend, string) { return nil, speech.WhyNotInBuild }
