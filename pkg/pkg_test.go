// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/itsnotyoutoday/waypointmu/fetch"
)

func TestRanges(t *testing.T) {
	for _, c := range []struct {
		r, v string
		ok   bool
	}{
		{"^5.0.8", "5.0.8", true}, {"^5.0.8", "5.3.0", true}, {"^5.0.8", "6.0.0", false}, {"^5.0.8", "5.0.7", false},
		{"^0.2.0", "0.2.9", true}, {"^0.2.0", "0.3.0", false}, {"~1.2.0", "1.2.5", true}, {"~1.2.0", "1.3.0", false},
		{"=1.0.0", "1.0.0", true}, {"1.0.0", "1.0.1", false}, {">=1.0.0", "2.0.0", true}, {"*", "9.9.9", true},
		{"^1.0.0", "1.1.0-rc1", false}, {"=1.1.0-rc1", "1.1.0-rc1", true},
	} {
		r, err := ParseRange(c.r)
		if err != nil {
			t.Fatal(err)
		}
		v, _ := ParseVersion(c.v)
		if r.Allows(v) != c.ok {
			t.Errorf("%s allows %s = %v, want %v", c.r, c.v, !c.ok, c.ok)
		}
	}
}

func TestPackUnpackAndTamper(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "stdlib.tf"), []byte("/def x = y\n"), 0o644)
	os.MkdirAll(filepath.Join(src, "sub"), 0o755)
	os.WriteFile(filepath.Join(src, "sub", "a.tf"), []byte("a"), 0o644)
	data, m, err := Pack(src, WPKManifest{ID: "tf-lib", Version: "5.0.8", Kind: "library"})
	if err != nil || len(m.Files) != 2 {
		t.Fatal(err, m.Files)
	}
	dst := filepath.Join(t.TempDir(), "out")
	got, err := Unpack(data, dst)
	if err != nil || got.ID != "tf-lib" {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dst, "sub", "a.tf")); string(b) != "a" {
		t.Fatal("content")
	}
	bad := append([]byte(nil), data...)
	bad[len(bad)/2] ^= 0xff
	if _, err := Unpack(bad, filepath.Join(t.TempDir(), "x")); err == nil {
		t.Fatal("tampered .wpk unpacked")
	}
	for _, p := range []string{"../x", "/etc/x", "a/../../x", "c:x", `a\b`, "manifest.json", ""} {
		if safePath(p) {
			t.Errorf("safePath(%q) = true", p)
		}
	}
}

type testKey struct {
	priv ed25519.PrivateKey
	key  Key
}

func newKey(id string) testKey {
	p, k, _ := ed25519.GenerateKey(rand.Reader)
	return testKey{k, Key{ID: id, Ed25519: base64.StdEncoding.EncodeToString(p)}}
}

// a registry, owner manifest and .wpk served over TLS
func serve(t *testing.T, reg, owner testKey, wpk []byte, version string) (*httptest.Server, string) {
	sum := sha256.Sum256(wpk)
	files := map[string][]byte{}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, ok := files[r.URL.Path]
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Write(b)
	}))
	om, _ := json.Marshal(OwnerManifest{ID: "tf-lib", Releases: []Release{{Version: version, URL: srv.URL + "/tf-lib.wpk", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(wpk))}}})
	e := Entry{ID: "tf-lib", Kind: "library", Lang: "tf", Keys: []Key{owner.key}, Status: "active"}
	e.Source.Manifest = srv.URL + "/owner.json"
	rb, _ := json.Marshal(Registry{Schema: 1, Packages: []Entry{e}})
	files["/manifest.json"] = rb
	files["/manifest.json.sig"] = Sign(reg.priv, reg.key.ID, rb)
	files["/owner.json"] = om
	files["/owner.json.sig"] = Sign(owner.priv, owner.key.ID, om)
	files["/tf-lib.wpk"] = wpk
	return srv, srv.URL + "/manifest.json"
}

func TestResolveInstallLockCheck(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "stdlib.tf"), []byte("/def x = y\n"), 0o644)
	wpk, _, _ := Pack(src, WPKManifest{ID: "tf-lib", Version: "5.0.8", Kind: "library"})
	reg, owner := newKey("reg"), newKey("owner")
	srv, url := serve(t, reg, owner, wpk, "5.0.8")
	defer srv.Close()
	home := t.TempDir()
	l := &Libs{Home: home, Fetch: fetch.New(fetch.Config{HTTP: srv.Client()}), RegistryURL: url, RegistryKeys: []Key{reg.key}}
	need := Need{ID: "tf-lib", Range: "^5.0.8"}
	if _, ok := l.Find(need); ok {
		t.Fatal("found before install")
	}
	miss, err := l.Resolve(context.Background(), []Need{need})
	if err != nil || len(miss) != 1 || miss[0].Release.Version != "5.0.8" {
		t.Fatal(err, miss)
	}
	f, err := l.Install(context.Background(), miss[0])
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := l.Find(need); !ok || got.Dir != f.Dir {
		t.Fatal("not found after install")
	}
	if p, err := l.Check(); err != nil || len(p) != 0 {
		t.Fatal(err, p)
	}
	// touched but unchanged: accepted
	later := time.Now().Add(time.Hour)
	os.Chtimes(filepath.Join(f.Dir, "stdlib.tf"), later, later)
	if p, _ := l.Check(); len(p) != 0 {
		t.Fatal("touched file reported", p)
	}
	// changed: reported
	os.WriteFile(filepath.Join(f.Dir, "stdlib.tf"), []byte("/def x = z\n"), 0o644)
	if p, _ := l.Check(); len(p) != 1 || p[0].Why != "changed" {
		t.Fatal("change not reported", p)
	}
	// a range the installed version does not meet is not found
	if _, ok := l.Find(Need{ID: "tf-lib", Range: "^6.0.0"}); ok {
		t.Fatal("range ignored")
	}
}

func TestBadSignaturesRefused(t *testing.T) {
	src := t.TempDir()
	os.WriteFile(filepath.Join(src, "a.tf"), []byte("a"), 0o644)
	wpk, _, _ := Pack(src, WPKManifest{ID: "tf-lib", Version: "5.0.8", Kind: "library"})
	reg, owner, other := newKey("reg"), newKey("owner"), newKey("other")
	srv, url := serve(t, reg, owner, wpk, "5.0.8")
	defer srv.Close()
	l := &Libs{Home: t.TempDir(), Fetch: fetch.New(fetch.Config{HTTP: srv.Client()}), RegistryURL: url, RegistryKeys: []Key{other.key}}
	if _, err := l.Resolve(context.Background(), []Need{{ID: "tf-lib", Range: "^5.0.0"}}); err == nil {
		t.Fatal("registry signed by an unpinned key accepted")
	}
}

func TestBundledFirst(t *testing.T) {
	b := t.TempDir()
	os.MkdirAll(filepath.Join(b, "tf-lib"), 0o755)
	l := &Libs{Home: t.TempDir(), Bundled: []string{b}}
	f, ok := l.Find(Need{ID: "tf-lib", Range: "^5.0.8"})
	if !ok || !f.Bundled {
		t.Fatal("bundled copy not found")
	}
}
