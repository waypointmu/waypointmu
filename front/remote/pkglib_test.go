// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/pkg"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/swp/wire"
)

func TestPkgReadOnly(t *testing.T) {
	for op, want := range map[string]bool{
		PkgList: true, PkgInfo: true, PkgRepoOp: true, PkgRepoIcon: true, PkgLibrary: true, PkgGrants: true,
		PkgNeeds: true, PkgSettings: true, PkgScope: true, PkgAutoAdd: true,
		PkgInstall: false, PkgEnable: false, PkgDisable: false, PkgReload: false, PkgUninstall: false, PkgUpdate: false,
		PkgActivate: false, PkgDeactivate: false, PkgOrder: false, PkgSuspend: false, PkgResume: false, PkgRevoke: false, PkgExclude: false,
	} {
		if ro, known := PkgReadOnly(PkgReq{Op: op}); !known || ro != want {
			t.Errorf("%s: %v %v", op, ro, known)
		}
	}
	if _, known := PkgReadOnly(PkgReq{Op: "explode"}); known {
		t.Error("unknown op known")
	}
	if RelayRefusal("den") != "Runs on den: manage it there" {
		t.Error(RelayRefusal("den"))
	}
}

// installOnRelay installs a package on the relay itself, as its own /package would.
func installOnRelay(t *testing.T, r *rig, m *mpkg.Manager, name string) {
	t.Helper()
	p := t.TempDir() + "/" + name + ".mpackage"
	if err := os.WriteFile(p, pkgZip(t, name), 0o644); err != nil {
		t.Fatal(err)
	}
	r.e.on(func() {
		m.SetAsker(yesAsker{})
		m.Install(mpkg.Request{World: "World", Arg: p}, func(_ string, err error) {
			if err != nil {
				t.Error(err)
			}
		})
	})
}

type yesAsker struct{}

func (yesAsker) Confirm(_ mpkg.Consent, f func(bool)) { f(true) }

func TestRelayPackagesAreReadOnly(t *testing.T) {
	r, tgt, m := pkgRig(t)
	r.e.srv.Pkg.Relay = func() string { return "den" }
	installOnRelay(t, r, m, "relaypkg")
	eventually(t, "the relay runs its package", func() bool { return tgt.has("relaypkg") })
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for _, role := range []string{wire.RoleViewer, wire.RoleOperator, wire.RoleAdmin} {
		l := r.link(t, &recorder{}, role, nil)
		if err := l.Connect(ctx5(t)); err != nil {
			t.Fatal(err)
		}
		// every role reads
		res, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgList})
		if err != nil || len(res.Packages) != 1 || res.Packages[0].Name != "relaypkg" {
			t.Fatalf("%s list: %+v %v", role, res, err)
		}
		res, err = l.Package(ctx, PkgReq{Session: "s1", Op: PkgLibrary})
		if err != nil || len(res.Library) != 1 || res.Library[0].Here != mpkg.ActRunning {
			t.Fatalf("%s library: %+v %v", role, res, err)
		}
		if res, err := l.Package(ctx, PkgReq{Op: PkgLibrary}); err != nil || len(res.Library) != 1 {
			t.Fatalf("%s library without a session: %+v %v", role, res, err)
		}
		if res, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgGrants, Name: "relaypkg"}); err != nil || len(res.Grants) != 0 {
			t.Errorf("%s grants: %+v %v", role, res, err)
		}
		if res, err := l.Package(ctx, PkgReq{Op: PkgScope, Name: "relaypkg"}); err != nil || res.Scope != mpkg.ScopeWorld {
			t.Errorf("%s scope: %+v %v", role, res, err)
		}
		if _, err := l.Package(ctx, PkgReq{Op: PkgAutoAdd, Name: "relaypkg"}); err != nil {
			t.Errorf("%s autoadd: %v", role, err)
		}
		if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgNeeds, Name: "relaypkg"}); err != nil {
			t.Errorf("%s needs: %v", role, err)
		}
		if res, err := l.Package(ctx, PkgReq{Op: PkgSettings, Name: "relaypkg", Global: true}); err != nil || res.Settings == nil || res.Settings.Note != mpkg.NoSettingsNote {
			t.Errorf("%s settings: %+v %v", role, res, err)
		}
		// no role changes anything: refused on the link, and by the relay to a display that
		// speaks the protocol directly
		if _, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgDisable, Name: "relaypkg"}); !errors.Is(err, ErrRelayPackages) {
			t.Errorf("%s disable on the link: %v", role, err)
		}
		if _, err := l.PackageUpload(ctx, "a.mpackage", []byte("x")); !errors.Is(err, ErrRelayPackages) {
			t.Errorf("%s upload: %v", role, err)
		}
		l.mu.Lock()
		c := l.c
		l.mu.Unlock()
		var pe *wire.ProtoError
		for _, op := range []string{PkgInstall, PkgEnable, PkgDisable, PkgReload, PkgUninstall, PkgUpdate, PkgActivate, PkgDeactivate,
			PkgOrder, PkgSuspend, PkgResume, PkgRevoke, PkgExclude} {
			_, err := c.RawRequest(ctx, TPkgReq, fields(PkgReqMsg{PkgReq: PkgReq{Session: "s1", Op: op, Name: "relaypkg"}}))
			if !errors.As(err, &pe) || pe.Code != proto.ErrForbidden || !strings.Contains(pe.Error(), "Runs on den: manage it there") {
				t.Errorf("%s %s: %v", role, op, err)
			}
		}
		for _, f := range []struct {
			t string
			m any
		}{{TPkgPut, PkgPutMsg{Upload: "x", Name: "a.mpackage", Size: 3, SHA256: "00", Data: "AAAA", Last: true}}, {TPkgAnswer, PkgAnswerMsg{Ask: 1, Yes: true}}} {
			_, err := c.RawRequest(ctx, f.t, fields(f.m))
			if !errors.As(err, &pe) || pe.Code != proto.ErrForbidden {
				t.Errorf("%s %s: %v", role, f.t, err)
			}
		}
		// a read that needs a world without one is malformed
		if _, err := c.RawRequest(ctx, TPkgReq, fields(PkgReqMsg{PkgReq: PkgReq{Op: PkgList}})); !errors.As(err, &pe) || pe.Code != proto.ErrBadRequest {
			t.Errorf("%s list without a session: %v", role, err)
		}
	}
	if !tgt.has("relaypkg") {
		t.Error("a display's request changed the relay's packages")
	}
	// the relay's own changes reach displays as pkg.changed, the library's with library: true
	rec := &recorder{}
	l := r.link(t, rec, wire.RoleViewer, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	r.e.on(func() { r.e.srv.Pkg.LibraryChanged() })
	eventually(t, "pkg.changed library", func() bool {
		for _, x := range rec.all() {
			if c, ok := x.Payload.(PkgChanged); ok && c.Library {
				return true
			}
		}
		return false
	})
}

// TestRelaySettingsRead: a display reads a relay package's settings (schema and values in force)
// but never its secrets, and cannot change them (25 phase H, 5.3).
func TestRelaySettingsRead(t *testing.T) {
	r, _, m := pkgRig(t)
	r.e.srv.Pkg.Relay = func() string { return "den" }
	r.e.on(func() {
		specs, err := pkg.ParseSettings(json.RawMessage(`[{"key": "size", "type": "int", "default": 3},
		  {"key": "token", "type": "string", "secret": true}]`))
		if err != nil {
			t.Error(err)
			return
		}
		if _, err := m.Library().Add(mpkg.NewCopy{ID: "mapper", Kind: mpkg.KindWPK, Version: mpkg.LibVersion{Version: "1", SHA256: "aa", Settings: specs},
			Fill: func(d string) error { return os.MkdirAll(d, 0o755) }}); err != nil {
			t.Error(err)
		}
		if _, err := m.SetSetting("World", "mapper", "size", 5.0); err != nil {
			t.Error(err)
		}
		if _, err := m.SetSetting("World", "mapper", "token", "hunter2"); err != nil {
			t.Error(err)
		}
	})
	l := r.link(t, &recorder{}, wire.RoleAdmin, nil)
	if err := l.Connect(ctx5(t)); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	res, err := l.Package(ctx, PkgReq{Session: "s1", Op: PkgSettings, Name: "mapper"})
	if err != nil || res.Settings == nil || len(res.Settings.Fields) != 2 {
		t.Fatalf("settings: %+v %v", res, err)
	}
	if f := res.Settings.Fields[0]; f.Key != "size" || f.Value != 5.0 || !f.IsSet {
		t.Errorf("size: %+v", f)
	}
	if f := res.Settings.Fields[1]; !f.Secret || !f.IsSet || f.Value != nil {
		t.Errorf("token: %+v", f)
	}
	if b, _ := json.Marshal(res); strings.Contains(string(b), "hunter2") {
		t.Errorf("a secret crossed ext.head: %s", b)
	}
	// a display that speaks the protocol directly cannot set one: unknown change ops are malformed,
	// and settings itself only reads
	l.mu.Lock()
	c := l.c
	l.mu.Unlock()
	var pe *wire.ProtoError
	if _, err := c.RawRequest(ctx, TPkgReq, fields(PkgReqMsg{PkgReq: PkgReq{Session: "s1", Op: "setsetting", Name: "mapper"}})); !errors.As(err, &pe) {
		t.Errorf("set over ext.head: %v", err)
	}
	r.e.on(func() {
		if v, _, _ := m.Setting("World", "mapper", "size"); v != int64(5) {
			t.Errorf("relay value changed: %v", v)
		}
	})
}
