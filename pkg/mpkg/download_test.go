// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package mpkg

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// fetchedForRelay is a relay world's download as InstallOffers does it.
func fetchedForRelay(_ context.Context, developer bool, client *http.Client, origin string, relay RelayFetch, offers []gmcpkg.Offer) ([]gmcpkg.Offer, bool, []error) {
	out, set, failed := setRelayed(developer, client, origin, relay, offers)
	out, res := download(nil, out, set)
	return out, res.plain, append(failed, res.failed...)
}

func quickStalls(t *testing.T) {
	a, b, c, d := stallFirst, stallIdle, stallRelayFirst, retryWaits
	stallFirst, stallIdle, stallRelayFirst = 250*time.Millisecond, 250*time.Millisecond, 250*time.Millisecond
	retryWaits = []time.Duration{10 * time.Millisecond, 20 * time.Millisecond}
	t.Cleanup(func() { stallFirst, stallIdle, stallRelayFirst, retryWaits = a, b, c, d })
}

// server answers each request with h; calls counts them.
func countingServer(t *testing.T, h http.HandlerFunc) (*httptest.Server, *atomic.Int32) {
	var calls atomic.Int32
	s := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { calls.Add(1); h(w, r) }))
	t.Cleanup(func() { s.CloseClientConnections(); s.Close() })
	return s, &calls
}

func offersAt(url string, data []byte, n int) (out []gmcpkg.Offer) {
	for i := range n {
		out = append(out, gmcpkg.Offer{ID: "mu/t/p" + strconv.Itoa(i), Version: "1.0.0", Size: len(data), SHA256: gmcpkg.Hash(data),
			URL: url + "/p?k=SECRET"})
	}
	return out
}

func fetchSet(srv *httptest.Server, offers []gmcpkg.Offer) ([]gmcpkg.Offer, got) {
	return download(nil, offers, setHere(false, srv.Client(), "127.0.0.1:4201", nil, offers))
}

func said(r got) string {
	var s []string
	for _, e := range r.failed {
		s = append(s, e.Error())
	}
	return strings.Join(s, "\n")
}

// A server that sends nothing is tried twice and the set given up: the other packages are not waited for.
func TestDownloadStallStopsTheSet(t *testing.T) {
	quickStalls(t)
	srv, calls := countingServer(t, func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	start := time.Now()
	out, res := fetchSet(srv, offersAt(srv.URL, []byte("abc"), 8))
	if res.stopped == "" || calls.Load() != 2 || time.Since(start) > 3*time.Second {
		t.Fatalf("stopped %q after %d requests in %v", res.stopped, calls.Load(), time.Since(start))
	}
	for _, o := range out {
		if o.Data != nil || o.URL != "" {
			t.Fatalf("%+v", o)
		}
	}
	if s := said(res); strings.Contains(s, "SECRET") {
		t.Fatal(s)
	}
}

// A slow download that keeps coming is not given up, however long it takes in all.
func TestDownloadTrickle(t *testing.T) {
	quickStalls(t)
	data := []byte("0123456789")
	srv, _ := countingServer(t, func(w http.ResponseWriter, _ *http.Request) {
		for i := range data {
			w.Write(data[i : i+1])
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
	})
	out, res := fetchSet(srv, offersAt(srv.URL, data, 1))
	if len(res.failed) != 0 || string(out[0].Data) != string(data) {
		t.Fatal(said(res))
	}
}

// What may pass is tried again; what the server or the bytes settle is not.
func TestDownloadRetries(t *testing.T) {
	quickStalls(t)
	data := []byte("abc")
	for _, c := range []struct {
		name  string
		h     func(w http.ResponseWriter, n int32)
		calls int32
		ok    bool
	}{
		{"503 then there", func(w http.ResponseWriter, n int32) {
			if n < 3 {
				w.WriteHeader(503)
				return
			}
			w.Write(data)
		}, 3, true},
		{"always 503", func(w http.ResponseWriter, _ int32) { w.WriteHeader(503) }, 3, false},
		{"404", func(w http.ResponseWriter, _ int32) { w.WriteHeader(404) }, 1, false},
		{"other bytes", func(w http.ResponseWriter, _ int32) { w.Write([]byte("xyz")) }, 1, false},
		{"cut short", func(w http.ResponseWriter, n int32) {
			if n == 1 {
				w.Header().Set("Content-Length", "3")
				w.Write(data[:1])
				panic(http.ErrAbortHandler)
			}
			w.Write(data)
		}, 2, true},
	} {
		var seen atomic.Int32
		srv, calls := countingServer(t, func(w http.ResponseWriter, _ *http.Request) { c.h(w, seen.Add(1)) })
		out, res := fetchSet(srv, offersAt(srv.URL, data, 1))
		if calls.Load() != c.calls || (out[0].Data != nil) != c.ok || strings.Contains(said(res), "SECRET") {
			t.Errorf("%s: %d requests, data %q, %s", c.name, calls.Load(), out[0].Data, said(res))
		}
	}
}

// A busy relay is asked again.
func TestDownloadRelayBusy(t *testing.T) {
	quickStalls(t)
	data := []byte("abc")
	asked := 0
	relay := func(context.Context, gmcpkg.Offer) ([]byte, bool, error) {
		if asked++; asked < 2 {
			return nil, false, errors.New("the relay is busy fetching for this display; try again")
		}
		return data, false, nil
	}
	o := offersAt("https://only.relay.example", data, 1)
	out, _, failed := fetchedForRelay(context.Background(), false, http.DefaultClient, "game.example:1", relay, o)
	if asked != 2 || len(failed) != 0 || string(out[0].Data) != "abc" {
		t.Fatal(asked, failed)
	}
}

// Reasons never carry the address.
func TestDownloadReasonHasNoAddress(t *testing.T) {
	for _, s := range []string{`Get "https://h/timeout-503?k=SECRET": refused a redirect`, "h/x: 500 Internal Server Error"} {
		why, _, _ := reason(errors.New(s))
		if strings.Contains(why, "SECRET") || strings.Contains(why, "http") {
			t.Fatal(why)
		}
	}
}
