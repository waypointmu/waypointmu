// SPDX-License-Identifier: GPL-3.0-or-later

//go:build !js

package fetch

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/cookiejar"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
)

func echoServer(t *testing.T, tls bool) *httptest.Server {
	mux := http.NewServeMux()
	mux.HandleFunc("/echo", func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		http.SetCookie(w, &http.Cookie{Name: "fx", Value: "1", Path: "/"})
		w.Header().Set("X-Fixture", "1")
		io.WriteString(w, r.Method+" "+r.Header.Get("X-Test")+" "+r.Header.Get("User-Agent")+" "+string(b))
	})
	mux.HandleFunc("/gone", func(w http.ResponseWriter, r *http.Request) { http.NotFound(w, r) })
	mux.HandleFunc("/big", func(w http.ResponseWriter, r *http.Request) { w.Write(make([]byte, 100<<10)) })
	mux.HandleFunc("/down", func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, "http://127.0.0.1:1/x", http.StatusFound)
	})
	var s *httptest.Server
	if tls {
		s = httptest.NewTLSServer(mux)
	} else {
		s = httptest.NewServer(mux)
	}
	t.Cleanup(s.Close)
	return s
}

func TestDoMethodsHeadersBody(t *testing.T) {
	s := echoServer(t, false)
	jar, _ := cookiejar.New(nil)
	cl := New(Config{AllowHTTP: true, UserAgent: "ua/1", Jar: jar})
	r, err := cl.Do(context.Background(), Request{Method: "REPORT", URL: s.URL + "/echo",
		Header: map[string]string{"X-Test": "h"}, Body: []byte("payload")}, nil)
	if err != nil || !r.OK() || string(r.Body) != "REPORT h ua/1 payload" {
		t.Fatalf("%+v %v", r, err)
	}
	if r.Cookies["fx"] != "1" || r.URL != s.URL+"/echo" || r.Reason != "OK" {
		t.Fatalf("cookies/url/reason: %+v", r)
	}
	found := false
	for _, h := range r.Headers {
		found = found || (h.Name == "X-Fixture" && h.Value == "1")
	}
	if !found {
		t.Fatalf("headers: %+v", r.Headers)
	}
	// a header replaces the client's User-Agent
	r, _ = cl.Do(context.Background(), Request{URL: s.URL + "/echo", Header: map[string]string{"User-Agent": "mine"}}, nil)
	if string(r.Body) != "GET  mine " {
		t.Fatalf("ua override: %q", r.Body)
	}
}

func TestDoStatusIsNotAnError(t *testing.T) {
	s := echoServer(t, false)
	cl := New(Config{AllowHTTP: true})
	r, err := cl.Do(context.Background(), Request{URL: s.URL + "/gone"}, nil)
	if err != nil || r.Status != 404 || r.OK() || r.Reason != "Not Found" {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestDoRules(t *testing.T) {
	s := echoServer(t, false)
	if _, err := New(Config{}).Do(context.Background(), Request{URL: s.URL + "/echo"}, nil); !errors.Is(err, ErrHTTP) {
		t.Fatalf("plain http: %v", err)
	}
	if _, err := New(Config{}).Do(context.Background(), Request{URL: "file:///etc/passwd"}, nil); !errors.Is(err, ErrScheme) {
		t.Fatalf("file: %v", err)
	}
	if _, err := New(Config{AllowHTTP: true}).Do(context.Background(), Request{Method: "BAD METHOD", URL: s.URL}, nil); !errors.Is(err, ErrMethod) {
		t.Fatalf("method: %v", err)
	}
	var last Progress
	_, err := New(Config{AllowHTTP: true, MaxSize: 1 << 10}).Do(context.Background(), Request{URL: s.URL + "/big"}, func(p Progress) { last = p })
	if !errors.Is(err, ErrTooLarge) {
		t.Fatalf("cap: %v", err)
	}
	r, err := New(Config{AllowHTTP: true}).Do(context.Background(), Request{URL: s.URL + "/big"}, func(p Progress) { last = p })
	if err != nil || last.Got != 100<<10 || last.Total != 100<<10 || len(r.Body) != 100<<10 {
		t.Fatalf("progress %+v %v", last, err)
	}
	// https never redirects to http
	ts := echoServer(t, true)
	cl := New(Config{AllowHTTP: true, HTTP: ts.Client()})
	if _, err := cl.Do(context.Background(), Request{URL: ts.URL + "/down"}, nil); !errors.Is(err, ErrScheme) {
		t.Fatalf("downgrade: %v", err)
	}
}

type countAsker struct {
	n    int
	ans  perm.Answer
	hold *func(perm.Answer)
}

func (a *countAsker) Ask(q perm.Question, answer func(perm.Answer)) {
	a.n++
	if a.hold != nil {
		*a.hold = answer
		return
	}
	answer(a.ans)
}

func runUntil(t *testing.T, l *core.Loop, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("timed out")
		}
		l.RunUntilIdle()
		time.Sleep(time.Millisecond)
	}
}

func TestGateAsksOncePerHost(t *testing.T) {
	s := echoServer(t, false)
	l := core.NewLoop(core.LoopOptions{})
	defer l.Close()
	var held func(perm.Answer)
	a := &countAsker{hold: &held}
	g := &Gate{Loop: l, Perm: perm.NewManager(perm.Options{Asker: a}),
		Client: func(perm.Principal) *Client { return New(Config{AllowHTTP: true}) }}
	pkg := perm.Principal{Kind: perm.WorldPkg, ID: "p", World: "w", Hash: "sha256:x"}
	var got []string
	for range 2 {
		g.Do(pkg, Request{URL: s.URL + "/echo"}, "test", nil, func(r Response, err error) {
			got = append(got, string(r.Body)+errString(err))
		})
	}
	if a.n != 1 || held == nil {
		t.Fatalf("asked %d times", a.n)
	}
	held(perm.AllowOnce)
	runUntil(t, l, func() bool { return len(got) == 2 })
	for _, g := range got {
		if !strings.HasPrefix(g, "GET") {
			t.Fatalf("%q", got)
		}
	}
	// granted for the session: no new question
	held = nil
	a.hold = nil
	done := false
	g.Do(pkg, Request{URL: s.URL + "/echo"}, "test", nil, func(Response, error) { done = true })
	runUntil(t, l, func() bool { return done })
	if a.n != 1 {
		t.Fatalf("asked again: %d", a.n)
	}
}

func TestGateDeniedAndUnavailable(t *testing.T) {
	s := echoServer(t, false)
	l := core.NewLoop(core.LoopOptions{})
	defer l.Close()
	g := &Gate{Loop: l, Perm: perm.NewManager(perm.Options{Asker: &countAsker{ans: perm.DenyAnswer}}),
		Client: func(perm.Principal) *Client { return New(Config{AllowHTTP: true}) }}
	var err1 error
	called := false
	g.Do(perm.Principal{Kind: perm.WorldPkg, ID: "p", World: "w"}, Request{URL: s.URL + "/echo"}, "", nil, func(_ Response, err error) { called, err1 = true, err })
	if called {
		t.Fatal("done ran inside Do")
	}
	runUntil(t, l, func() bool { return called })
	if !errors.Is(err1, ErrDenied) || !strings.Contains(err1.Error(), "net:127.0.0.1") {
		t.Fatalf("%v", err1)
	}
	// the player's own scripts need no grant
	called = false
	var body string
	g.Do(perm.Principal{Kind: perm.User, World: "w"}, Request{URL: s.URL + "/echo"}, "", nil, func(r Response, _ error) { called, body = true, string(r.Body) })
	runUntil(t, l, func() bool { return called })
	if !strings.HasPrefix(body, "GET") {
		t.Fatalf("%q", body)
	}
	g.Client = nil
	called = false
	g.Do(perm.Principal{Kind: perm.User}, Request{URL: s.URL}, "", nil, func(_ Response, err error) { called, err1 = true, err })
	runUntil(t, l, func() bool { return called })
	if !errors.Is(err1, ErrUnavailable) {
		t.Fatalf("%v", err1)
	}
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
