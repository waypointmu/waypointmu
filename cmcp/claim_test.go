// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"strings"
	"testing"

	"github.com/waypointmu/cmcp/sdks/go/msg"
	sdk "github.com/waypointmu/cmcp/sdks/go/session"
	"github.com/waypointmu/waypointmu/gmcp"
	"github.com/waypointmu/waypointmu/gmcp/gnext"
)

type gmcpWire struct{ sent []string }

func (w *gmcpWire) SendGMCP(_ string, p []byte) error {
	w.sent = append(w.sent, string(p))
	return nil
}

// A GMCP+ game does not answer CMCP, so the CMCP core takes no data package from it. Before, the
// core claimed Space.Ship.Status (which the SDK lists as always subscribed) as soon as it was
// attached, and GMCP+ could not subscribe to it.
func TestNoDataClaimUntilTheGameAnswersCMCP(t *testing.T) {
	w := &gmcpWire{}
	g := gmcp.New(gmcp.Options{Sender: w})
	core := New(Options{World: "w", Config: FrontConfig(FrontGUI, "test", "1", "")})
	defer Attach(g, "w", core)()
	gn := gnext.New(g, gnext.Options{})
	if err := gn.Attach("w"); err != nil {
		t.Fatal(err)
	}
	if err := g.Enable("w"); err != nil {
		t.Fatal(err)
	}
	core.Option(true)
	feed := func(p string) {
		t.Helper()
		if _, err := g.Feed("w", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	feed(`GNext.Core.Welcome {"edition":1}`)
	got := 0
	gn.OnData("w", "Space.Ship.Status", func(any) { got++ })
	if err := gn.Subscribe("w", gnext.SubReq{Pkg: "Space.Ship.Status"}); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(strings.Join(w.sent, "\n"), `GNext.Subscribe {"subs":[{"pkg":"Space.Ship.Status"}]}`) {
		t.Fatal(w.sent)
	}
	feed(`Space.Ship.Status {"f":{"hull":90}}`)
	if got != 1 {
		t.Fatal("data:", got)
	}
}

// A game that does answer gets the claim, as before.
func TestDataClaimedOnceTheGameAnswers(t *testing.T) {
	g := gmcp.New(gmcp.Options{Sender: &gmcpWire{}})
	core := New(Options{World: "w", Config: FrontConfig(FrontGUI, "test", "1", "")})
	defer Attach(g, "w", core)()
	if err := g.Enable("w"); err != nil {
		t.Fatal(err)
	}
	core.Option(true)
	for _, p := range []string{`Cobra.Server {"proto":[2],"server":"test"}`, `Cobra.Welcome {"proto":2,"session":"s1","commands":[]}`} {
		if _, err := g.Feed("w", []byte(p)); err != nil {
			t.Fatal(err)
		}
	}
	if st := core.UI().State; st != sdk.StateReady {
		t.Fatal("state", st)
	}
	if err := core.Subscribe(core.Now(), msg.SubSpec{Pkg: "Space.Ship.Status"}); err != nil {
		t.Fatal(err)
	}
	core.Pump()
	if _, err := g.ClaimSession("w", "Space.Ship.Status", func(gmcp.Message) {}); err == nil {
		t.Fatal("the CMCP core does not hold Space.Ship.Status")
	}
}
