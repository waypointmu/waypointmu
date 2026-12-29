// SPDX-License-Identifier: GPL-3.0-or-later

package attach

import (
	"archive/zip"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/front/remote"
	"github.com/waypointmu/waypointmu/head"
	"github.com/waypointmu/waypointmu/pkg/mpkg"

	"github.com/waypointmu/waypointmu/app/engine"
)

// hostTarget is the engine's world runtime: it records what runs.
type hostTarget struct {
	mu     sync.Mutex
	loaded map[string]bool
}

func (h *hostTarget) Mudlet() bool { return true }
func (h *hostTarget) LoadMudlet(r mpkg.Record, _ *mpkg.Archive, _ bool) error {
	h.mu.Lock()
	h.loaded[r.Name] = true
	h.mu.Unlock()
	return nil
}
func (h *hostTarget) LoadWPK(mpkg.Record, []byte) error { return nil }
func (h *hostTarget) Unload(r mpkg.Record, _ bool) {
	h.mu.Lock()
	delete(h.loaded, r.Name)
	h.mu.Unlock()
}
func (h *hostTarget) Owned(owner string) map[string]int {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.loaded[strings.TrimPrefix(owner, "pkg:")] {
		return map[string]int{"windows": 3}
	}
	return nil
}
func (h *hostTarget) runs(name string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.loaded[name]
}

func mpackage(t *testing.T, name string) []byte {
	t.Helper()
	xml := `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001"><ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>x = 1</script><eventHandlerList/></Script></ScriptPackage></MudletPackage>`
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range map[string]string{"config.lua": "mpackage = '" + name + "'\nversion = '1.2'", name + ".xml": xml} {
		w, _ := zw.Create(n)
		_, _ = w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

type yes struct{}

func (yes) Confirm(_ mpkg.Consent, f func(bool)) { f(true) }

// pairedRig is an engine that serves packages for its session "live" (world "Live") and a
// service paired with it as operator.
func pairedRig(t *testing.T) (*rig, *mpkg.Manager, *hostTarget, *Service, *window, string) {
	t.Helper()
	r := newRig(t)
	r.e.addSession("live")
	tgt := &hostTarget{loaded: map[string]bool{}}
	dir := t.TempDir()
	var m *mpkg.Manager
	if err := r.e.loop.Do(t.Context(), func() {
		m = mpkg.NewManager(mpkg.Options{DataDir: dir, Loop: r.e.loop, Target: func(string) mpkg.Target { return tgt }})
	}); err != nil {
		t.Fatal(err)
	}
	r.e.srv.Pkg = &remote.PkgHost{
		Manager: func() *mpkg.Manager { return m },
		World: func(s string) (string, bool) {
			return "Live", s == "live"
		},
		Session: func(string) string { return "live" },
		Hub:     func() *head.Hub { return r.e.hub },
		TempDir: func() string { return t.TempDir() },
	}
	cfg := &memConfig{}
	w := &window{}
	s := newService(t, cfg, w)
	_, err := s.Pair(r.host, r.port, "Nexus", r.code(t), "")
	if err != nil {
		t.Fatal(err)
	}
	id := Join(cfg.Squatters()[0].ID, "live")
	eventually(t, "attached", func() bool { _, ok := w.session(id); return ok })
	return r, m, tgt, s, w, id
}

// A relay's own packages for an attached world are read only: the window lists them over
// ext.head pkg, says packages install on this computer, and has no call that changes the relay.
func TestRelayPackagesAreReadOnly(t *testing.T) {
	r, m, tgt, s, _, id := pairedRig(t)
	wh := s.WhereFor(id)
	if !wh.Remote || wh.Host != "Nexus" || !wh.Supported || !strings.Contains(wh.Text, "Installs on this computer for world") {
		t.Fatalf("where %+v", wh)
	}
	key, ok := s.PackageWorld(id)
	if !ok || !mpkg.IsRelayWorld(key) || !strings.HasSuffix(key, " @Nexus") || s.WindowFor(key) != id {
		t.Fatalf("package world %q %v (window %q)", key, ok, s.WindowFor(key))
	}
	src := filepath.Join(t.TempDir(), "GUIFlex.mpackage")
	if err := os.WriteFile(src, mpackage(t, "GUIFlex"), 0o644); err != nil {
		t.Fatal(err)
	}
	m.SetAsker(yes{})
	done := make(chan error, 1)
	if err := r.e.loop.Do(t.Context(), func() {
		m.Install(mpkg.Request{World: "Live", Arg: src}, func(_ string, err error) { done <- err })
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("install on the relay did not finish")
	}
	eventually(t, "running on the relay", func() bool { return tgt.runs("GUIFlex") })
	l, err := s.RelayPackages(id)
	if err != nil || len(l) != 1 || l[0].Name != "GUIFlex" || l[0].Origin != mpkg.OriginFile {
		t.Fatalf("relay packages %+v %v", l, err)
	}
	if _, _, err := LocalSource(l[0]); err == nil || !strings.Contains(err.Error(), "from that file") {
		t.Fatalf("a file package has no local source: %v", err)
	}
	if !tgt.runs("GUIFlex") {
		t.Fatal("listing changed the relay")
	}
}

func TestLocalSource(t *testing.T) {
	for _, c := range []struct {
		p           engine.PkgInfo
		arg, origin string
	}{
		{engine.PkgInfo{Name: "GUIFlex", Origin: mpkg.OriginRepo}, "GUIFlex", mpkg.OriginRepo},
		{engine.PkgInfo{Name: "x", Origin: mpkg.OriginURL, Source: "https://e.example/x.mpackage"}, "https://e.example/x.mpackage", mpkg.OriginURL},
		{engine.PkgInfo{Name: "map", Origin: mpkg.OriginRegistry, Source: "map@1.2"}, "map@1.2", mpkg.OriginRegistry},
	} {
		a, o, err := LocalSource(c.p)
		if err != nil || a != c.arg || o != c.origin {
			t.Errorf("%+v: %q %q %v", c.p, a, o, err)
		}
	}
	if _, _, err := LocalSource(engine.PkgInfo{Name: "x", Origin: mpkg.OriginURL, Source: "http://plain"}); err == nil {
		t.Error("a plain http source is not offered")
	}
}

func TestPackageCommandsAreRecognised(t *testing.T) {
	for _, l := range []string{"/package list", "/mudletrepo search x", "/pkg", " /PACKAGE install x"} {
		if !IsPackageCommand(l) {
			t.Errorf("%q", l)
		}
	}
	if IsPackageCommand("/packages") || IsPackageCommand("say /package") {
		t.Error("not a package command")
	}
}
