// SPDX-License-Identifier: GPL-3.0-or-later

package attach

// GMCP+ through a real relay: a `wpmu --headless` on this computer holding the GMCP+ test game, and
// a desktop engine attached to it. Run with WPMU_RELAY_ADDR (127.0.0.1:port) and WPMU_RELAY_CODE.

import (
	"net"
	"os"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/gui"

	"github.com/waypointmu/waypointmu/app/engine"
)

func TestGplusThroughALiveRelay(t *testing.T) {
	addr, code := os.Getenv("WPMU_RELAY_ADDR"), os.Getenv("WPMU_RELAY_CODE")
	if addr == "" {
		t.Skip("WPMU_RELAY_ADDR not set")
	}
	host, ps, err := net.SplitHostPort(addr)
	if err != nil || host != "127.0.0.1" {
		t.Fatal("only a relay on this computer")
	}
	port, _ := strconv.Atoi(ps)
	var mu sync.Mutex
	views := map[string]engine.GplusView{}
	var text []string
	data := t.TempDir()
	e, err := engine.New(engine.Options{Version: "test", Home: t.TempDir(), DataDir: data, NoRC: true,
		Emit: gui.EmitFunc(func(name string, d any) {
			mu.Lock()
			defer mu.Unlock()
			switch v := d.(type) {
			case engine.GplusView:
				views[v.Session] = v
			case gui.Lines:
				for _, l := range v {
					text = append(text, l.Text())
				}
			}
		})})
	if err != nil {
		t.Fatal(err)
	}
	e.Start()
	t.Cleanup(e.Close)
	answer := func() {
		for _, q := range e.PendingPackageConsents() {
			t.Logf("question here (%s): %s %v", q.World, q.Title, q.Lines)
			_ = e.AnswerPackageConsent(q.ID, true)
		}
	}
	if err := e.SetDeveloperMode("", true); err != nil {
		t.Fatal(err)
	}
	wait := func(what string, f func() bool) {
		t.Helper()
		deadline := time.Now().Add(40 * time.Second)
		for !f() {
			if time.Now().After(deadline) {
				mu.Lock()
				defer mu.Unlock()
				t.Fatalf("timed out: %s; text %s", what, strings.Join(text, "\n"))
			}
			answer()
			time.Sleep(50 * time.Millisecond)
		}
	}
	wait("developer mode", func() bool { on, _ := e.DeveloperMode(); return on })

	w := &window{}
	cfg := &memConfig{}
	s := New(Options{Config: cfg, Secrets: newMemory(), Emit: w.emit, Scripts: e})
	t.Cleanup(s.Close)
	e.SetAttachedShow(func(win string, spans []gui.Span) {
		var b strings.Builder
		for _, sp := range spans {
			b.WriteString(sp.S)
		}
		t.Log("shown: " + b.String())
		s.Show(win, spans)
	})
	_, err = s.Pair(host, port, "Testrelay", code, "")
	if err != nil {
		t.Fatal(err)
	}
	var tab string
	wait("the session", func() bool {
		for _, si := range s.Sessions() {
			if si.State != "ended" {
				tab = si.ID
				return true
			}
		}
		return false
	})
	view := func() engine.GplusView {
		mu.Lock()
		defer mu.Unlock()
		return views[tab]
	}
	screens := func() bool { v := view(); return v.Model != nil && len(v.Packages) > 0 && v.Model.Place.Kind != "" }
	wait("screens on the relayed tab", screens)
	wait("the core package", func() bool {
		for _, p := range view().Packages {
			if p == "fspace/core" {
				return true
			}
		}
		return false
	})
	st, err := e.GplusState(tab)
	if err != nil || st.Model == nil {
		t.Fatal("state", err)
	}
	t.Logf("tab %s: place %+v, %d screens, %d widgets, packages %v", tab, st.Model.Place, len(st.Model.Screens), len(st.Model.Widgets), st.Packages)
	cat, err := e.GplusCatalogue(tab)
	t.Logf("catalogue: %d widgets (%v)", len(cat), err)

	// detach and attach again: a returning display gets the whole session back
	s.Suspend()
	wait("screens gone while suspended", func() bool { return view().Model == nil })
	if err := s.Resume(); err != nil {
		t.Fatal(err)
	}
	wait("screens back after resume", screens)
	ents, _ := os.ReadDir(data)
	for _, f := range ents {
		t.Log("display data: " + f.Name())
	}
}
