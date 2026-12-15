// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package fetch

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

func hash(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

func server(t *testing.T, hits *atomic.Int32) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/pack", func(w http.ResponseWriter, r *http.Request) { hits.Add(1); w.Write([]byte("pack-bytes")) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 100)) })
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/loop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/loop", http.StatusFound) })
	mux.HandleFunc("/hop", func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/pack", http.StatusFound) })
	s := httptest.NewTLSServer(mux)
	t.Cleanup(s.Close)
	return s
}

func client(s *httptest.Server, c Config) *Client {
	c.HTTP = s.Client()
	return New(c)
}

func TestGetAndCache(t *testing.T) {
	var hits atomic.Int32
	s := server(t, &hits)
	dir := t.TempDir()
	cl := client(s, Config{CacheDir: dir})
	want := hash([]byte("pack-bytes"))
	r, err := cl.Get(context.Background(), s.URL+"/pack", Options{SHA256: want})
	if err != nil || string(r.Body) != "pack-bytes" || r.FromCache || r.SHA256 != want {
		t.Fatalf("first get: %+v %v", r, err)
	}
	r, err = cl.Get(context.Background(), s.URL+"/pack", Options{SHA256: strings.ToUpper(want)})
	if err != nil || !r.FromCache || string(r.Body) != "pack-bytes" || hits.Load() != 1 {
		t.Fatalf("cache hit: %+v %v hits=%d", r, err, hits.Load())
	}
	raw, _ := os.ReadFile(filepath.Join(dir, want))
	if string(raw) == "pack-bytes" || len(raw) == 0 {
		t.Fatal("cache entry is not zstd-compressed")
	}
	// a corrupt entry is dropped and refetched
	os.WriteFile(filepath.Join(dir, want), []byte("junk"), 0o600)
	if r, err = cl.Get(context.Background(), s.URL+"/pack", Options{SHA256: want}); err != nil || r.FromCache {
		t.Fatalf("after corruption: %+v %v", r, err)
	}
}

func TestBadHashNotCached(t *testing.T) {
	var hits atomic.Int32
	s := server(t, &hits)
	dir := t.TempDir()
	cl := client(s, Config{CacheDir: dir})
	bad := hash([]byte("other"))
	if _, err := cl.Get(context.Background(), s.URL+"/pack", Options{SHA256: bad}); !errors.Is(err, ErrHash) {
		t.Fatalf("want ErrHash, got %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, bad)); err == nil {
		t.Fatal("bad body cached under the wanted hash")
	}
}

func TestLimits(t *testing.T) {
	var hits atomic.Int32
	s := server(t, &hits)
	cl := client(s, Config{MaxSize: 50, MaxRedirects: 3})
	ctx := context.Background()
	if _, err := cl.Get(ctx, s.URL+"/big", Options{}); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize: %v", err)
	}
	if _, err := cl.Get(ctx, s.URL+"/big", Options{MaxSize: 200}); err != nil {
		t.Fatalf("per-call cap: %v", err)
	}
	if _, err := cl.Get(ctx, s.URL+"/loop", Options{}); !errors.Is(err, ErrRedirects) {
		t.Fatalf("redirect loop: %v", err)
	}
	if r, err := cl.Get(ctx, s.URL+"/hop", Options{}); err != nil || string(r.Body) != "pack-bytes" {
		t.Fatalf("one redirect: %v", err)
	}
	if _, err := cl.Get(ctx, s.URL+"/gone", Options{}); !errors.Is(err, ErrStatus) {
		t.Fatalf("404: %v", err)
	}
	if _, err := cl.Get(ctx, "ftp://x/y", Options{}); !errors.Is(err, ErrScheme) {
		t.Fatalf("ftp: %v", err)
	}
}

func TestHTTPOnlyWhenAllowed(t *testing.T) {
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.Write([]byte("dev")) }))
	defer plain.Close()
	if _, err := New(Config{}).Get(context.Background(), plain.URL, Options{}); !errors.Is(err, ErrHTTP) {
		t.Fatalf("http without the switch: %v", err)
	}
	if r, err := New(Config{AllowHTTP: true}).Get(context.Background(), plain.URL, Options{}); err != nil || string(r.Body) != "dev" {
		t.Fatalf("http with the switch: %v", err)
	}
	// an https server redirecting to http is refused even with the switch
	down := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) }))
	defer down.Close()
	cl := New(Config{AllowHTTP: true, HTTP: down.Client()})
	if _, err := cl.Get(context.Background(), down.URL, Options{}); !errors.Is(err, ErrScheme) {
		t.Fatalf("https->http redirect: %v", err)
	}
}

func TestAsyncPostsBackToLoop(t *testing.T) {
	var hits atomic.Int32
	s := server(t, &hits)
	cl := client(s, Config{})
	l := core.NewLoop(core.LoopOptions{Clock: core.NewFakeClock(time.Unix(0, 0)), Workers: core.InlineWorkers})
	var got string
	var onLoop bool
	cl.Async(l, 1, s.URL+"/pack", Options{}, func(r Result, err error) { got, onLoop = string(r.Body), l.OnLoop() })
	l.RunUntilIdle()
	l.Close()
	if got != "pack-bytes" || !onLoop {
		t.Fatalf("got %q onLoop=%v", got, onLoop)
	}
}
