// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
)

// stalledServer sends nothing for any request until it is called off.
func stalledServer(t *testing.T) *httptest.Server {
	s := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() }))
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s
}

// Stalled downloads hold up neither the loop (game text, input) nor other network work (dialing).
func TestStalledDownloadsHoldUpNothing(t *testing.T) {
	m, _, _, _ := stdSetup(t)
	srv := stalledServer(t)
	loop := core.NewLoop(core.LoopOptions{})
	go loop.Run(context.Background())
	m.o.Loop = loop
	m.o.Std.HTTP = gmcpkg.HTTPOptions{Client: srv.Client()}
	offer := gmcpkg.Offer{ID: "mu/typhon/core", Version: "1.0.0", Manifest: "x", Size: 10, URL: srv.URL + "/a.mudcpk"}
	for _, w := range []string{"A", "B", "C"} {
		loop.Post(0, func() {
			m.InstallOffers(w, "127.0.0.1:4201", false, []gmcpkg.Offer{offer}, perm.PushAsk, nil, func([]OfferResult) {})
		})
	}
	time.Sleep(200 * time.Millisecond)
	alive, dialled := make(chan struct{}), make(chan struct{})
	loop.Post(0, func() {
		close(alive)
		core.Async(loop, 0, func(context.Context) (int, error) { return 0, nil }, func(int, error) { close(dialled) })
	})
	for name, c := range map[string]chan struct{}{"the loop": alive, "a network job (a dial)": dialled} {
		select {
		case <-c:
		case <-time.After(2 * time.Second):
			t.Errorf("%s was held up by stalled downloads", name)
		}
	}
	srv.CloseClientConnections()
}
