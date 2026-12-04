// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"time"

	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"

	"github.com/itsnotyoutoday/waypointmu/media"
)

// Cues turns the core's checked sound requests (a Sound event) into the cues a host relays to the
// displays that play sound (docs/design/05-forwarding.md, "Media cues").
func Cues(session string, at time.Time, reqs []sdk.SoundRequest) []media.Cue {
	var out []media.Cue
	for _, r := range reqs {
		switch {
		case r.Kind == sdk.SoundPlay && r.Play != nil:
			p := r.Play
			c := media.Cue{Session: session, At: at, Op: media.OpPlay, Event: p.Event, ID: p.Sound, Pack: p.Pack, Tag: p.Key, Volume: 1}
			if p.Volume != nil {
				c.Volume = *p.Volume
			}
			if p.Loop {
				c.Loops = -1
			}
			out = append(out, c)
		case r.Kind == sdk.SoundStop && r.Stop != nil:
			out = append(out, media.Cue{Session: session, At: at, Op: media.OpStop, Event: r.Stop.Event, Tag: r.Stop.Key})
		}
	}
	return out
}
