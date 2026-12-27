// SPDX-License-Identifier: GPL-3.0-or-later

package picture

import (
	"bytes"
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

func pngBytes(w, h int) []byte {
	var b bytes.Buffer
	_ = png.Encode(&b, image.NewRGBA(image.Rect(0, 0, w, h)))
	return b.Bytes()
}

type rig struct {
	f     *Fetcher
	srv   *httptest.Server
	dials atomic.Int32
}

// newRig serves h on a local port; every name in hosts resolves to its ip, and every dial that
// the policy lets through is connected to the test server.
func newRig(t *testing.T, h http.Handler, hosts map[string]string) *rig {
	t.Helper()
	r := &rig{srv: httptest.NewServer(h)}
	t.Cleanup(r.srv.Close)
	r.f = New(Config{
		Dir: t.TempDir(),
		Lookup: func(_ context.Context, host string) ([]net.IP, error) {
			if ip, ok := hosts[host]; ok {
				return []net.IP{net.ParseIP(ip)}, nil
			}
			return nil, errors.New("no such host")
		},
		Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			r.dials.Add(1)
			return (&net.Dialer{}).DialContext(ctx, network, r.srv.Listener.Addr().String())
		},
	})
	return r
}

func (r *rig) port() string { _, p, _ := net.SplitHostPort(r.srv.Listener.Addr().String()); return p }

func servePNG(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write(pngBytes(3, 2)) }

var own = Policy{Mode: Auto, OwnHost: "pennmush.org"}
var pubHosts = map[string]string{"mush.pennmush.org": "93.184.216.34", "pennmush.org": "93.184.216.34",
	"other.example": "93.184.216.35", "inner.pennmush.org": "10.0.0.5"}

func TestOwnHostHTTPAllowed(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	res, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/mush.jpg")
	if err != nil {
		t.Fatal(err)
	}
	if res.Mime != "image/png" || res.W != 3 || res.H != 2 || !strings.HasPrefix(res.Data, "data:image/png;base64,") {
		t.Fatalf("%+v", res)
	}
}

func TestOtherHostHTTPRefused(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	for _, u := range []string{"http://other.example/a.png", "http://evilpennmush.org/a.png", "http://pennmush.org.evil.example/a.png"} {
		if _, err := r.f.Fetch(context.Background(), "w", own, u); !errors.Is(err, ErrNotHTTPS) {
			t.Fatalf("%s: %v", u, err)
		}
	}
	if r.dials.Load() != 0 {
		t.Fatal("dialled")
	}
}

func TestModes(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	ctx := context.Background()
	if _, err := r.f.Fetch(ctx, "w", Policy{Mode: HTTPS, OwnHost: "pennmush.org"}, "http://mush.pennmush.org/a.png"); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("https mode: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", Policy{Mode: Off, OwnHost: "pennmush.org"}, "http://mush.pennmush.org/a.png"); !errors.Is(err, ErrOff) {
		t.Fatalf("off mode: %v", err)
	}
	for _, u := range []string{"ftp://x/a.png", "/a.png", "https://u:p@other.example/a.png", "file:///etc/passwd", "javascript:alert(1)"} {
		if _, err := r.f.Fetch(ctx, "w", own, u); err == nil {
			t.Fatalf("%s accepted", u)
		}
	}
}

func TestOwnHostMatch(t *testing.T) {
	for host, want := range map[string]bool{"pennmush.org": true, "MUSH.PennMUSH.org.": true, "evilpennmush.org": false, "pennmush.org.evil.com": false, "org": false} {
		if OwnHost(host, "pennmush.org") != want {
			t.Errorf("%s", host)
		}
	}
	if OwnHost("1.2.3.4", "3.4") {
		t.Error("ip suffix")
	}
}

func TestPortRule(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	ctx := context.Background()
	if _, err := r.f.Fetch(ctx, "w", own, "http://pennmush.org:"+r.port()+"/a.png"); err != nil {
		t.Fatalf("own host odd port: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", own, "http://mush.pennmush.org:"+r.port()+"/a.png"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("subdomain odd port: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", own, "https://other.example:8443/a.png"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("other odd port: %v", err)
	}
}

func TestRedirectToPrivateRefused(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, "http://inner.pennmush.org/x.png", http.StatusFound)
	}), pubHosts)
	if _, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/hop"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("%v", err)
	}
	// a hop to another host's plain http is refused by the same rules
	r2 := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, "http://other.example/x.png", http.StatusFound)
	}), pubHosts)
	if _, err := r2.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/hop"); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("%v", err)
	}
}

func TestRedirectLimit(t *testing.T) {
	var n atomic.Int32
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if k := n.Add(1); k <= MaxRedirects { // three hops: allowed
			http.Redirect(w, q, fmt.Sprintf("/r%d", k), http.StatusFound)
			return
		}
		servePNG(w, q)
	}), pubHosts)
	if _, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/a"); err != nil {
		t.Fatalf("3 redirects: %v", err)
	}
	r2 := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		http.Redirect(w, q, q.URL.Path+"x", http.StatusFound)
	}), pubHosts)
	if _, err := r2.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/a"); !errors.Is(err, ErrRedirects) {
		t.Fatalf("%v", err)
	}
}

func TestOversize(t *testing.T) {
	big := append(pngBytes(2, 2), make([]byte, 3<<20)...)
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.URL.Path == "/chunked" {
			w.(http.Flusher).Flush() // no Content-Length
		}
		_, _ = w.Write(big)
	}), pubHosts)
	for _, p := range []string{"/len", "/chunked"} {
		if _, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org"+p); !errors.Is(err, ErrTooLarge) {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestNotAPicture(t *testing.T) {
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		w.Header().Set("Content-Type", "image/png")
		if q.URL.Path == "/svg" {
			w.Header().Set("Content-Type", "image/svg+xml")
			_, _ = w.Write([]byte(`<svg xmlns="http://www.w3.org/2000/svg"/>`))
			return
		}
		_, _ = w.Write([]byte("<html><script>alert(1)</script></html>"))
	}), pubHosts)
	for _, p := range []string{"/x.png", "/svg"} {
		if _, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org"+p); !errors.Is(err, ErrNotPic) {
			t.Fatalf("%s: %v", p, err)
		}
	}
}

func TestFormats(t *testing.T) {
	var jb, gb bytes.Buffer
	_ = jpeg.Encode(&jb, image.NewRGBA(image.Rect(0, 0, 7, 5)), nil)
	pal := image.NewPaletted(image.Rect(0, 0, 4, 9), color.Palette{color.Black, color.White})
	_ = gif.Encode(&gb, pal, nil)
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		switch q.URL.Path {
		case "/j":
			_, _ = w.Write(jb.Bytes())
		case "/g":
			_, _ = w.Write(gb.Bytes())
		default:
			servePNG(w, q)
		}
	}), pubHosts)
	for p, want := range map[string][3]any{"/p": {"image/png", 3, 2}, "/j": {"image/jpeg", 7, 5}, "/g": {"image/gif", 4, 9}} {
		res, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org"+p)
		if err != nil || res.Mime != want[0] || res.W != want[1] || res.H != want[2] {
			t.Fatalf("%s: %+v %v", p, res, err)
		}
		raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(res.Data, "data:"+res.Mime+";base64,"))
		if err != nil || len(raw) == 0 {
			t.Fatal("data uri")
		}
	}
}

func TestCacheAndModeChange(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	ctx := context.Background()
	u := "http://mush.pennmush.org/mush.jpg"
	if _, err := r.f.Fetch(ctx, "w", own, u); err != nil {
		t.Fatal(err)
	}
	d := r.dials.Load()
	r.srv.Close()
	if res, err := r.f.Fetch(ctx, "w", own, u); err != nil || res.W != 3 {
		t.Fatalf("cache hit: %+v %v", res, err)
	}
	if r.dials.Load() != d {
		t.Fatal("cache hit used the network")
	}
	if _, err := r.f.Fetch(ctx, "w", Policy{Mode: HTTPS, OwnHost: "pennmush.org"}, u); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("https: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", Policy{Mode: Off, OwnHost: "pennmush.org"}, u); !errors.Is(err, ErrOff) {
		t.Fatalf("off: %v", err)
	}
	// another world whose own host differs must not be served an http picture from the cache
	if _, err := r.f.Fetch(ctx, "v", Policy{Mode: Auto, OwnHost: "elsewhere.example"}, u); !errors.Is(err, ErrNotHTTPS) {
		t.Fatalf("other world: %v", err)
	}
}

func TestLoopbackWorld(t *testing.T) {
	hosts := map[string]string{"game.lan": "127.0.0.1", "evil.example": "127.0.0.1"}
	r := newRig(t, http.HandlerFunc(servePNG), hosts)
	ctx := context.Background()
	lan := Policy{Mode: Auto, OwnHost: "game.lan"}
	u := "http://game.lan:" + r.port() + "/a.png"
	if _, err := r.f.Fetch(ctx, "w", lan, u); err != nil {
		t.Fatalf("own loopback host: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", lan, "https://evil.example/a.png"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("other host to loopback: %v", err)
	}
	// a public world may not point at loopback, even on its own subdomain
	r2 := newRig(t, http.HandlerFunc(servePNG), map[string]string{"x.pennmush.org": "127.0.0.1", "pennmush.org": "93.184.216.34"})
	if _, err := r2.f.Fetch(ctx, "w", own, "http://x.pennmush.org/a.png"); !errors.Is(err, ErrBlocked) {
		t.Fatalf("public world to loopback: %v", err)
	}
	// the cached private picture is not served to a world whose own host is public
	r3 := newRig(t, http.HandlerFunc(servePNG), hosts)
	r3.f.c.Dir = r.f.c.Dir
	hosts2 := map[string]string{"game.lan": "93.184.216.34"}
	r3.f.c.Lookup = func(_ context.Context, h string) ([]net.IP, error) { return []net.IP{net.ParseIP(hosts2[h])}, nil }
	if _, err := r3.f.Fetch(ctx, "w", lan, u); err != nil || r3.dials.Load() == 0 {
		t.Fatalf("private cache entry served to a public world (dials %d, err %v)", r3.dials.Load(), err)
	}
}

func TestCoalesce(t *testing.T) {
	var n atomic.Int32
	gate := make(chan struct{})
	r := newRig(t, http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		n.Add(1)
		<-gate
		servePNG(w, q)
	}), pubHosts)
	var wg sync.WaitGroup
	for range 5 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.f.Fetch(context.Background(), "w", own, "http://mush.pennmush.org/a.png"); err != nil {
				t.Error(err)
			}
		}()
	}
	for n.Load() == 0 {
	}
	close(gate)
	wg.Wait()
	if n.Load() != 1 {
		t.Fatalf("%d requests", n.Load())
	}
}

func TestRateLimit(t *testing.T) {
	r := newRig(t, http.HandlerFunc(servePNG), pubHosts)
	ctx := context.Background()
	for i := range MaxPerMinute {
		if _, err := r.f.Fetch(ctx, "w", own, fmt.Sprintf("http://mush.pennmush.org/%d.png", i)); err != nil {
			t.Fatal(i, err)
		}
	}
	if _, err := r.f.Fetch(ctx, "w", own, "http://mush.pennmush.org/over.png"); !errors.Is(err, ErrBusy) {
		t.Fatalf("%v", err)
	}
	if _, err := r.f.Fetch(ctx, "w", own, "http://mush.pennmush.org/0.png"); err != nil {
		t.Fatalf("cached picture still served: %v", err)
	}
	if _, err := r.f.Fetch(ctx, "other", own, "http://mush.pennmush.org/over.png"); err != nil {
		t.Fatalf("another world has its own budget: %v", err)
	}
}

func TestPublicAddresses(t *testing.T) {
	for ip, want := range map[string]bool{"8.8.8.8": true, "127.0.0.1": false, "10.1.2.3": false, "172.16.0.1": false, "192.168.1.1": false,
		"169.254.1.1": false, "::1": false, "fc00::1": false, "fe80::1": false, "224.0.0.1": false, "0.0.0.0": false, "::": false,
		"::ffff:127.0.0.1": false, "2606:4700::1": true} {
		if Public(net.ParseIP(ip)) != want {
			t.Errorf("%s", ip)
		}
	}
}
