// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
)

// A game's offered package over a server that stalls, then works: what the display is told, that
// calling it off ends the request, and that a failure stays until dismissed.
func TestTransferReportsCancelAndRetry(t *testing.T) {
	quickStalls(t)
	stallFirst = 5 * time.Second
	m, _, _, repo := stdSetup(t)
	manifest, files := worldPkg("c/waypointmu/vitals", "1.0.0", "")
	data := repo.Archive(manifest, files)
	p, err := gmcpkg.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	mode, ended := make(chan string, 10), make(chan struct{}, 10)
	srv, _ := countingServer(t, func(w http.ResponseWriter, r *http.Request) {
		switch <-mode {
		case "stall":
			w.Header().Set("Content-Length", "1000000")
			w.Write(data[:10])
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			ended <- struct{}{}
		case "404":
			w.WriteHeader(404)
		default:
			// in two parts, so that the downloading stage lasts long enough to be reported
			w.Header().Set("Content-Length", strconv.Itoa(len(data)))
			w.Write(data[:len(data)/2])
			w.(http.Flusher).Flush()
			time.Sleep(2 * transferEvery)
			w.Write(data[len(data)/2:])
		}
	})
	loop := core.NewLoop(core.LoopOptions{})
	go loop.Run(context.Background())
	m.o.Loop = loop
	m.o.Std.HTTP = gmcpkg.HTTPOptions{Client: srv.Client()}
	seen := make(chan Transfer, 1000)
	m.o.Transfer = func(x Transfer) { seen <- x }
	until := func(stage string) (got []Transfer) {
		t.Helper()
		for {
			select {
			case x := <-seen:
				got = append(got, x)
				if x.Stage == stage {
					return got
				}
			case <-time.After(10 * time.Second):
				t.Fatalf("no %q; %+v", stage, got)
			}
		}
	}
	offer := gmcpkg.Offer{ID: p.Manifest.ID, Version: "1.0.0", Manifest: p.SHA, Size: len(data), URL: srv.URL + "/a?k=SECRET"}
	results := make(chan []OfferResult, 10)
	install := func() {
		loop.Post(0, func() {
			m.InstallOffers("W", "127.0.0.1:4201", false, []gmcpkg.Offer{offer}, perm.PushAsk, nil, func(r []OfferResult) { results <- r })
		})
	}
	mode <- "stall"
	install()
	got := until(TransferDownloading)
	if x := got[len(got)-1]; x.Of != 1 || x.N != 1 || x.Total != int64(len(data)) || x.Name != "vitals 1.0.0" || !x.CanCancel {
		t.Fatalf("%+v", x)
	}
	loop.Post(0, func() {
		if !m.CancelTransfer("W") {
			t.Error("nothing to cancel")
		}
	})
	until(TransferCancelled)
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("the request was not ended")
	}
	if r := <-results; len(r) != 1 || !r[0].Retry || r[0].State == OfferRunning {
		t.Fatalf("%+v", r)
	}

	mode <- "404"
	install()
	got = until(TransferFailed)
	x := got[len(got)-1]
	if !x.CanRetry || !strings.Contains(x.Message, "404") {
		t.Fatalf("%+v", x)
	}
	for _, y := range got {
		if strings.Contains(y.Message+y.Name, "SECRET") || strings.Contains(y.Message, "://") {
			t.Fatalf("%+v", y)
		}
	}
	<-results
	kept := make(chan []Transfer, 1)
	loop.Post(0, func() { kept <- m.Transfers() })
	if k := <-kept; len(k) != 1 || k[0].Stage != TransferFailed {
		t.Fatalf("%+v", k)
	}
	loop.Post(0, func() { m.DismissTransfer("W") })
	until(TransferIdle)

	mode <- "there"
	install()
	got = until(TransferInstalled)
	for _, stage := range []string{TransferConnecting, TransferDownloading, TransferChecking, TransferInstalling} {
		if !slices.ContainsFunc(got, func(y Transfer) bool { return y.Stage == stage }) {
			t.Errorf("no %s stage: %+v", stage, got)
		}
	}
}
