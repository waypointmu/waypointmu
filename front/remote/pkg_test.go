// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"archive/zip"
	"bytes"
	"strings"
	"sync"
	"testing"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

// pkgTarget is a world runtime that records what it loads.
type pkgTarget struct {
	mu     sync.Mutex
	loaded map[string]bool
}

func (p *pkgTarget) Mudlet() bool { return true }
func (p *pkgTarget) LoadMudlet(r mpkg.Record, _ *mpkg.Archive, _ bool) error {
	p.mu.Lock()
	p.loaded[r.Name] = true
	p.mu.Unlock()
	return nil
}
func (p *pkgTarget) LoadWPK(mpkg.Record, []byte) error { return nil }
func (p *pkgTarget) Unload(r mpkg.Record, _ bool) {
	p.mu.Lock()
	delete(p.loaded, r.Name)
	p.mu.Unlock()
}
func (p *pkgTarget) Owned(owner string) map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.loaded[strings.TrimPrefix(owner, "pkg:")] {
		return map[string]int{"scripts": 1}
	}
	return nil
}
func (p *pkgTarget) has(name string) bool {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.loaded[name]
}

const pkgXML = `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE MudletPackage>
<MudletPackage version="1.001">
	<ScriptPackage><Script isActive="yes" isFolder="no"><name>s</name><script>x = 1</script><eventHandlerList/></Script></ScriptPackage>
</MudletPackage>`

func pkgZip(t *testing.T, name string) []byte {
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for n, c := range map[string]string{"config.lua": "mpackage = '" + name + "'\nversion = '1.0'", name + ".xml": pkgXML} {
		w, err := zw.Create(n)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = w.Write([]byte(c))
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// pkgRig is a rig whose engine serves packages for its sessions (session "s1" is world "World").
func pkgRig(t *testing.T) (*rig, *pkgTarget, *mpkg.Manager) {
	r := newRig(t, false, nil)
	tgt := &pkgTarget{loaded: map[string]bool{}}
	dir := t.TempDir()
	var m *mpkg.Manager
	r.e.on(func() {
		m = mpkg.NewManager(mpkg.Options{DataDir: dir, Loop: r.e.loop, Target: func(string) mpkg.Target { return tgt }})
	})
	r.e.srv.Pkg = &PkgHost{
		Manager: func() *mpkg.Manager { return m },
		World: func(s string) (string, bool) {
			if s == "s1" {
				return "World", true
			}
			return "", false
		},
		Session: func(w string) string {
			if w == "World" {
				return "s1"
			}
			return ""
		},
		Hub:     func() *head.Hub { return r.e.hub },
		TempDir: func() string { return t.TempDir() },
	}
	r.e.addSession("s1")
	return r, tgt, m
}

func TestPackagesNotServedWithoutAHost(t *testing.T) {
	r := newRig(t, false, nil)
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if l.Has(FeatPkg) {
		t.Fatal("pkg agreed by an engine that does not serve it")
	}
	if _, err := l.Package(ctx5(t), PkgReq{Session: "s1", Op: PkgList}); err == nil || !strings.Contains(err.Error(), "newer wpmu") {
		t.Fatalf("err %v", err)
	}
}
