// SPDX-License-Identifier: GPL-3.0-or-later

// Package stdtest builds throwaway packages and certified repositories of the gmcpkg standard
// for the tests of the engine and the clients. Its keys are made fresh each time.
package stdtest

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// ManifestName is the manifest of a package source folder.
const ManifestName = "mudpackage.json"

// Repo is a repository of namespace waypointmu/* certified by a root of its own.
type Repo struct {
	Dir      string // the published repository
	Root     gmcpkg.Object
	RootFile string

	t                 testing.TB
	rootKey, everyday gmcpkg.Key
	cert              gmcpkg.Object
	archives          [][]byte
	seq               int
	now               time.Time
}

func must[T any](t testing.TB) func(T, error) T {
	return func(v T, err error) T {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
		return v
	}
}

// New is an empty repository.
func New(t testing.TB) *Repo {
	t.Helper()
	key := must[gmcpkg.Key](t)
	obj := must[gmcpkg.Object](t)
	r := &Repo{t: t, now: time.Now().Add(-time.Hour).UTC().Truncate(time.Second), Dir: t.TempDir()}
	r.rootKey, r.everyday = key(gmcpkg.NewKey()), key(gmcpkg.NewKey())
	ns := []string{"waypointmu/*"}
	r.Root = obj(gmcpkg.NewBootstrapRoot(r.rootKey, ns, r.now, r.now.AddDate(1, 0, 0)))
	r.cert = obj(gmcpkg.CertifySole(r.rootKey, 1, r.everyday.Public(), ns, r.now, r.now.AddDate(1, 0, 0)))
	b, err := json.Marshal(r.Root)
	if err != nil {
		t.Fatal(err)
	}
	r.RootFile = filepath.Join(t.TempDir(), "root.json")
	if err := os.WriteFile(r.RootFile, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return r
}

// Source writes a package source folder.
func Source(t testing.TB, manifest string, files map[string]string) string {
	t.Helper()
	dir := t.TempDir()
	all := map[string]string{ManifestName: manifest}
	for k, v := range files {
		all[k] = v
	}
	for name, body := range all {
		p := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// Add packs a release with the repository's certified key and publishes the repository again.
func (r *Repo) Add(manifest string, files map[string]string) {
	r.t.Helper()
	b := must[[]byte](r.t)(gmcpkg.Pack(Source(r.t, manifest, files), r.everyday, r.cert, r.now))
	r.archives = append(r.archives, b)
	r.seq++
	err := gmcpkg.BuildRepo(r.Dir, gmcpkg.RepoOptions{ID: "waypointmu/main", Name: "Test", Role: "registry", Namespaces: []string{"waypointmu/*"},
		Sequence: r.seq, Now: r.now, Expires: r.now.AddDate(1, 0, 0), Signer: r.everyday, Cert: r.cert, Roots: []gmcpkg.Object{r.Root}}, r.archives)
	if err != nil {
		r.t.Fatal(err)
	}
}

// File writes a package file signed by an author nobody certifies, and returns its path.
func File(t testing.TB, author gmcpkg.Key, name, manifest string, files map[string]string) string {
	t.Helper()
	b := must[[]byte](t)(gmcpkg.Pack(Source(t, manifest, files), author, nil, time.Now().Add(-time.Hour)))
	p := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		t.Fatal(err)
	}
	return p
}

// Uncertified is a repository no root vouches for, offering one release of any name: what a
// stranger could ask a player to add. It returns its folder and its key fingerprint.
func Uncertified(t testing.TB, manifest string, files map[string]string) (dir, fingerprint string) {
	t.Helper()
	key := must[gmcpkg.Key](t)(gmcpkg.NewKey())
	now := time.Now().Add(-time.Hour).UTC().Truncate(time.Second)
	b := must[[]byte](t)(gmcpkg.Pack(Source(t, manifest, files), key, nil, now))
	dir = t.TempDir()
	err := gmcpkg.BuildRepo(dir, gmcpkg.RepoOptions{ID: "stranger/repo", Name: "Stranger", Role: "registry", Namespaces: []string{"waypointmu/*"},
		Sequence: 1, Now: now, Expires: now.AddDate(1, 0, 0), Signer: key}, [][]byte{b})
	if err != nil {
		t.Fatal(err)
	}
	return dir, key.ID()
}

// DataDir is a client data folder configured to use the repository and trust its root.
func (r *Repo) DataDir() string {
	r.t.Helper()
	dir := r.t.TempDir()
	b, err := json.Marshal(map[string]any{"location": r.Dir, "roots": []string{r.RootFile}})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "repository.json"), b, 0o644); err != nil {
		r.t.Fatal(err)
	}
	return dir
}

// LibAndUser adds a library "greet" for lang, with module and extra files of its own, and a
// world package whose entry declares and uses it.
func (r *Repo) LibAndUser(lang, module string, libFiles map[string]string, entry, src string) {
	r.t.Helper()
	const targets = `"targets":[{"platform":"waypointmu-engine","versions":"*","sandbox":"enforced"}]`
	r.Add(`{"format":1,"id":"waypointmu/greet-`+lang+`","kind":"library","version":"1.0.0","title":"Greet",`+targets+`,
		"provides":[{"id":"greet","lang":"`+lang+`","module":"`+module+`","version":"1.0.0"}]}`, libFiles)
	r.Add(`{"format":1,"id":"waypointmu/user-`+lang+`","kind":"world","version":"1.0.0","title":"User","scope":"world",`+targets+`,
		"entries":[{"lang":"`+lang+`","file":"`+entry+`","priority":1,"libraries":[{"id":"greet","version":"^1.0"}]}]}`,
		map[string]string{entry: src})
}

// Archive packs a release with the repository's certified key and returns its bytes without
// publishing it: a package that came with a client.
func (r *Repo) Archive(manifest string, files map[string]string) []byte {
	r.t.Helper()
	return must[[]byte](r.t)(gmcpkg.Pack(Source(r.t, manifest, files), r.everyday, r.cert, r.now))
}
