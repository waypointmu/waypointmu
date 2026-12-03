// SPDX-License-Identifier: GPL-3.0-or-later

// Package native picks this platform's speech-to-text backend (docs/design/18, B3, B4). Only a
// build with the tag wpmu_speech compiles one: without it Backend returns nil and
// speech.WhyNotInBuild, and no backend code, cgo or Objective-C is linked.
//
//	b, why := native.Backend()
//	m := speech.New(speech.Options{Backend: b, Compiled: native.Compiled, Why: why, ...})
package native
