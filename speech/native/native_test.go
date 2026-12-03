// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !wpmu_speech

package native

import (
	"errors"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/speech"
)

// A build without wpmu_speech has the API and no backend, and says so (docs/design/18, B4).
func TestNotInBuild(t *testing.T) {
	b, why := Backend()
	if b != nil || Compiled || why != speech.WhyNotInBuild {
		t.Fatalf("backend %v compiled %v why %q", b, Compiled, why)
	}
	m := speech.New(speech.Options{Backend: b, Compiled: Compiled, Why: why})
	if m.Available() || m.Availability().Why != speech.WhyNotInBuild {
		t.Fatalf("availability %+v", m.Availability())
	}
	var err error
	m.Start(perm.Principal{Kind: perm.User}, "w", speech.RouteInput, speech.PushToTalk, true, func(e error) { err = e })
	if !errors.Is(err, speech.ErrUnavailable) {
		t.Fatalf("start: %v", err)
	}
}
