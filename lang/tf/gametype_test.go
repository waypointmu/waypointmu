// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/session"
)

func TestGameTypeTF(t *testing.T) {
	in := newInterp(t)
	d := session.NewDetector("", "")
	d.MSSP("CODEBASE", "CobraMUSH v1.0")
	var echoes []string
	RegisterGameType(in, GameTypeAccess{
		Get: func(w string) (session.GameType, bool) {
			if w != "Typhon" {
				return session.GameType{}, false
			}
			return d.Result(), true
		},
		Set:  func(w, g string) error { _, err := d.SetOverride(g, session.GameSourceUser); return err },
		Echo: func(s string) { echoes = append(echoes, s) },
	})
	if v, _ := in.EvalExpr(`gametype("Typhon")`); v.String() != "cobramush" {
		t.Fatalf("gametype() = %q", v.String())
	}
	if v, _ := in.EvalExpr(`gametype_info("family", "Typhon")`); v.String() != "mush" {
		t.Fatalf("family = %q", v.String())
	}
	if v, _ := in.EvalExpr(`gametype_info("confidence", "Typhon")`); v.String() != "0.95" {
		t.Fatalf("confidence = %q", v.String())
	}
	if v, _ := in.EvalExpr(`gametype("Nowhere")`); v.String() != "" {
		t.Fatalf("not connected = %q", v.String())
	}
	in.Exec("/gametype -wTyphon")
	if len(echoes) != 1 || !strings.Contains(echoes[0], "cobramush (CobraMUSH, mssp 0.95") {
		t.Fatalf("echoes %q", echoes)
	}
	in.Exec("/gametype -wTyphon pennmush")
	if g := d.Result(); g.Type != "pennmush" || g.Source != session.GameSourceUser {
		t.Fatalf("set: %+v", g)
	}
	in.Exec("/gametype -wTyphon klingon")
	if !strings.Contains(echoes[len(echoes)-1], "unknown game type") {
		t.Fatalf("echoes %q", echoes)
	}
	in.Exec("/gametype -wTyphon auto")
	if d.Result().Type != "cobramush" {
		t.Fatal("auto did not restore detection")
	}
}
