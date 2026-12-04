// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/net"
	"github.com/itsnotyoutoday/waypointmu/perm"
	"github.com/itsnotyoutoday/waypointmu/session"
)

type jsSessHost struct {
	charset string
	fed     []string
	dc      int
	gt      *session.Detector
}

func (h *jsSessHost) GameType(string) session.GameType { return h.gt.Result() }
func (h *jsSessHost) SetGameType(_, t string) error {
	_, err := h.gt.SetOverride(t, session.GameSourceUser)
	return err
}

func (h *jsSessHost) Charset(string) string { return h.charset }
func (h *jsSessHost) SetCharset(_, name string) error {
	cs, err := net.LookupCharset(name)
	if err == nil {
		h.charset = cs.Name()
	}
	return err
}
func (h *jsSessHost) Disconnect(string) error      { h.dc++; return nil }
func (h *jsSessHost) CharacterName(string) string  { return "" }
func (h *jsSessHost) Latency(string) time.Duration { return time.Second }
func (h *jsSessHost) Feed(_ string, data []byte) error {
	h.fed = append(h.fed, string(data))
	return nil
}

func TestSessionAPI(t *testing.T) {
	h := &jsSessHost{charset: "UTF-8", gt: session.NewDetector("", "")}
	h.gt.GMCP("Cobra.Server", `{"server":"CobraMUSH"}`)
	g := newRig(t, func(o *Options) { o.Sessions = h })
	var realm *Realm
	g.rs.World("w").Load(perm.Principal{Kind: perm.User, ID: "p", World: "w"}, Package{Files: map[string]string{"p.js": "export function start() {}"}, Entry: "p.js"}, func(r *Realm, err error) {
		if err != nil {
			t.Fatal(err)
		}
		realm = r
	})
	g.loop.RunUntilIdle()
	err := realm.Eval(`
		if (wpmu.session.charset() !== "UTF-8") throw new Error("charset");
		wpmu.session.setCharset("cp437");
		if (wpmu.session.charset() !== "CP437") throw new Error("set");
		let threw = false;
		try { wpmu.session.setCharset("klingon"); } catch (e) { threw = true; }
		if (!threw) throw new Error("unknown charset taken");
		if (wpmu.session.charsets()[0] !== "ASCII") throw new Error("charsets");
		wpmu.session.feed("<T_IAC><T_GA>", {codes: true});
		wpmu.session.feed([65, 255, 66]);
		wpmu.session.disconnect();
		if (wpmu.session.character() !== undefined) throw new Error("character");
		if (wpmu.session.latency() !== 1) throw new Error("latency");
		let g = wpmu.session.gameType();
		if (g.type !== "cobramush" || g.family !== "mush" || g.source !== "gmcp") throw new Error("gameType " + JSON.stringify(g));
		wpmu.session.setGameType("evennia");
		g = wpmu.session.gameType();
		if (g.type !== "evennia" || g.source !== "user" || g.detected !== "cobramush") throw new Error("set " + JSON.stringify(g));
		let bad = false;
		try { wpmu.session.setGameType("klingon"); } catch (e) { bad = true; }
		if (!bad) throw new Error("unknown game type taken");
	`)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.fed) != 2 || h.fed[0] != "\xff\xf9" || h.fed[1] != "A\xffB" || h.dc != 1 {
		t.Errorf("fed %q dc %d", h.fed, h.dc)
	}
}
