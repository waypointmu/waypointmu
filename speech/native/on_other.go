// SPDX-License-Identifier: GPL-3.0-or-later

//go:build wpmu_speech && !(darwin && cgo)

package native

import "github.com/itsnotyoutoday/waypointmu/speech"

// Compiled reports whether this build has the wpmu_speech tag.
const Compiled = true

// Backend: Windows (Windows.Media.SpeechRecognition) and Linux (a downloaded model) are designed
// (docs/design/18, B3) and not written yet.
func Backend() (speech.Backend, string) { return nil, speech.WhyNotOnPlatform }
