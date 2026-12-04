// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"archive/zip"
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/head"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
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

// answerer answers every pkg.ask delivered to it on l.
type answerer struct {
	recorder
	l   *Link
	yes bool
}

func (a *answerer) Deliver(b []head.Message) error {
	for _, m := range b {
		if q, ok := m.Payload.(PkgAsk); ok {
			go a.l.AnswerPackage(q.Ask, a.yes)
		}
	}
	return a.recorder.Deliver(b)
}

func TestPackagesOverTheLink(t *testing.T) {
	r, tgt, m := pkgRig(t)
	op := &answerer{yes: true}
	l := r.link(t, op, wire.RoleOperator, nil)
	op.l = l
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	if !l.Has(FeatPkg) {
		t.Fatalf("pkg not agreed: %v", l.Info().Features)
	}
	viewer := &recorder{}
	lv := r.link(t, viewer, wire.RoleViewer, nil)
	if err := lv.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}

	// a dropped file travels in chunks and installs on the engine, after the operator's yes
	data := pkgZip(t, "dropped")
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	up, err := l.PackageUpload(ctx, "dropped.mpackage", data)
	if err != nil {
		t.Fatal(err)
	}
	res, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgInstall, Upload: up})
	if err != nil || res.World != "World" || !strings.Contains(res.Msg, "Installed the Mudlet package dropped") {
		t.Fatalf("install: %+v %v", res, err)
	}
	if !tgt.has("dropped") {
		t.Fatal("the package did not run in the engine's world")
	}
	var asked bool
	for _, x := range op.all() {
		if q, ok := x.Payload.(PkgAsk); ok && q.Name == "dropped" && q.Session == "s1" && q.Warn != "" {
			asked = true
		}
	}
	if !asked {
		t.Fatal("the consent question did not reach the display that asked")
	}
	eventually(t, "pkg.changed at the viewer", func() bool {
		for _, x := range viewer.all() {
			if c, ok := x.Payload.(PkgChanged); ok && c.World == "World" && c.Session == "s1" {
				return true
			}
		}
		return false
	})

	// every role lists
	res, err = lv.Package(ctx, PkgReq{Session: "s1", Op: PkgList})
	if err != nil || len(res.Packages) != 1 || res.Packages[0].Name != "dropped" || res.Packages[0].Running["scripts"] != 1 {
		t.Fatalf("viewer list: %+v %v", res, err)
	}
	// a viewer may not change packages, on the link or by speaking the protocol directly
	if _, err := lv.Package(ctx, PkgReq{Session: "s1", Op: PkgDisable, Name: "dropped"}); err == nil {
		t.Fatal("a viewer disabled a package")
	}
	lv.mu.Lock()
	c := lv.c
	lv.mu.Unlock()
	_, err = c.RawRequest(ctx, TPkgReq, fields(PkgReqMsg{PkgReq: PkgReq{Session: "s1", Op: PkgUninstall, Name: "dropped"}}))
	var pe *wire.ProtoError
	if !errors.As(err, &pe) || pe.Code != proto.ErrForbidden {
		t.Fatalf("viewer uninstall: %v", err)
	}
	_, err = c.RawRequest(ctx, TPkgPut, fields(PkgPutMsg{Upload: "x", Name: "a.mpackage", Size: 3, SHA256: "00", Data: "AAAA", Last: true}))
	if !errors.As(err, &pe) || pe.Code != proto.ErrForbidden {
		t.Fatalf("viewer upload: %v", err)
	}
	if !tgt.has("dropped") {
		t.Fatal("the viewer's requests changed something")
	}

	// the operator disables, enables and uninstalls
	if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgDisable, Name: "dropped"}); err != nil || tgt.has("dropped") {
		t.Fatalf("disable: %v", err)
	}
	if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgEnable, Name: "dropped"}); err != nil || !tgt.has("dropped") {
		t.Fatalf("enable: %v", err)
	}
	if res, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgUninstall, Name: "dropped"}); err != nil || len(res.Left) != 0 {
		t.Fatalf("uninstall: %+v %v", res, err)
	}
	var left []mpkg.Record
	r.e.on(func() { left = m.List("World") })
	if len(left) != 0 {
		t.Fatalf("still listed: %+v", left)
	}

	// a declined install installs nothing; an unknown session is an error
	op.yes = false
	up, err = l.PackageUpload(ctx, "dropped.mpackage", data)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgInstall, Upload: up}); err == nil || !strings.Contains(err.Error(), "declined") {
		t.Fatalf("declined install: %v", err)
	}
	if _, err := l.Package(ctx, PkgReq{Session: "nope", Op: PkgList}); err == nil {
		t.Fatal("a list of an unknown session")
	}
}

func TestPackageUploadChecks(t *testing.T) {
	r, _, _ := pkgRig(t)
	l := r.link(t, &recorder{}, wire.RoleOperator, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	ctx := ctx5(t)
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	var pe *wire.ProtoError
	for name, m := range map[string]PkgPutMsg{
		"not a package": {Upload: "a", Name: "evil.exe", Size: 3, SHA256: "x", Data: "AAAA", Last: true},
		"too large":     {Upload: "b", Name: "a.mpackage", Size: MaxPkgUpload + 1, SHA256: "x", Data: "AAAA"},
		"bad sum":       {Upload: "c", Name: "a.mpackage", Size: 3, SHA256: "00", Data: "AAAA", Last: true},
		"short":         {Upload: "d", Name: "a.mpackage", Size: 9, SHA256: "00", Data: "AAAA", Last: true},
	} {
		if _, err := c.RawRequest(ctx, TPkgPut, fields(m)); !errors.As(err, &pe) || pe.Code != proto.ErrBadRequest {
			t.Errorf("%s: %v", name, err)
		}
	}
	// an install naming an upload that never finished
	if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgInstall, Upload: "zzz"}); err == nil {
		t.Error("install from a missing upload")
	}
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
