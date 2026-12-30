// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"fmt"
	"strings"

	"github.com/waypointmu/waypointmu/session"
	"github.com/waypointmu/waypointmu/tfe"
)

// GameTypeAccess is how the TF game-type command and functions reach a client's connections.
type GameTypeAccess struct {
	// Get returns a world's game type; false when the world has no connection.
	Get func(world string) (session.GameType, bool)
	// Set chooses the game type for the world's connection ("" or "auto": detection decides).
	Set func(world, gameType string) error
	// Echo shows a line on the screen.
	Echo func(string)
}

// RegisterGameType adds, to both clients' TF:
//
//	/gametype [-w<world>]                 show the game type
//	/gametype [-w<world>] <type>|auto     choose it for this connection (auto: detect again)
//	gametype([world])                     the type ("" when unknown or not connected)
//	gametype_info(field [, world])        type, family, name, source, confidence, signal, detected
func RegisterGameType(in *tfe.Interp, a GameTypeAccess) {
	cur := func(in *tfe.Interp, w string) string {
		if w == "" {
			w = in.CurrentWorld()
		}
		return w
	}
	in.RegisterCommand("gametype", func(in *tfe.Interp, args string) tfe.Value {
		f := strings.Fields(args)
		w := ""
		if len(f) > 0 && strings.HasPrefix(f[0], "-w") {
			w, f = f[0][2:], f[1:]
		}
		w = cur(in, w)
		if w == "" {
			a.Echo("% gametype: no world")
			return tfe.Int(0)
		}
		if len(f) == 0 {
			g, ok := a.Get(w)
			switch {
			case !ok:
				a.Echo("% gametype: " + w + " is not connected")
				return tfe.Int(0)
			case g.Type == "":
				a.Echo("% " + w + ": game type not detected yet")
			default:
				a.Echo(fmt.Sprintf("%% %s: game type %s (%s, %s %.2f: %s)", w, g.Type, g.Name, g.Source, g.Confidence, g.Signal))
			}
			return tfe.Int(1)
		}
		if err := a.Set(w, f[0]); err != nil {
			a.Echo("% gametype: " + err.Error())
			return tfe.Int(0)
		}
		return tfe.Int(1)
	})
	in.RegisterFunction("gametype", func(in *tfe.Interp, v []tfe.Value) (tfe.Value, error) {
		w := ""
		if len(v) > 0 {
			w = v[0].String()
		}
		g, _ := a.Get(cur(in, w))
		return tfe.Str(g.Type), nil
	})
	in.RegisterFunction("gametype_info", func(in *tfe.Interp, v []tfe.Value) (tfe.Value, error) {
		if len(v) == 0 {
			return tfe.Str(""), fmt.Errorf("gametype_info: field expected (type, family, name, source, confidence, signal, detected)")
		}
		w := ""
		if len(v) > 1 {
			w = v[1].String()
		}
		g, _ := a.Get(cur(in, w))
		x, ok := g.Fields()[strings.ToLower(v[0].String())]
		if !ok {
			return tfe.Str(""), fmt.Errorf("gametype_info: unknown field %q", v[0].String())
		}
		if f, isF := x.(float64); isF {
			return tfe.Str(fmt.Sprintf("%.2f", f)), nil
		}
		return tfe.Str(fmt.Sprint(x)), nil
	})
}
