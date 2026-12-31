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

// Repo is a repository of c/waypointmu/* certified by a root of its own: the root certifies the community
// (c/ names are a community's) and the community its release signer.
type Repo struct {
	Dir      string // the published repository
	Root     gmcpkg.Object
	RootFile string

	t                 testing.TB
	rootKey, everyday gmcpkg.Key
	cert, repoCert    gmcpkg.Object
	community         gmcpkg.Object // the intermediate above cert
	archives          [][]byte
	seq               int
	now               time.Time

	author, listKey      gmcpkg.Key
	authorCert, listCert gmcpkg.Object
	revoked              []gmcpkg.Object
	trustDir             string
	extra                map[string][]byte // more files of the trust list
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
	ns := []string{"c/waypointmu/*"}
	r.Root = obj(gmcpkg.NewBootstrapRoot(r.rootKey, ns, r.now, r.now.AddDate(1, 0, 0)))
	until := r.now.AddDate(1, 0, 0)
	communityKey := key(gmcpkg.NewKey())
	r.community = obj(gmcpkg.Certify(r.rootKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleIntermediate, Public: communityKey.Public(), RootVersion: 1,
		ValidFrom: r.now, ValidUntil: until, Scope: gmcpkg.Scope{Namespaces: ns, Attestations: []string{gmcpkg.AttestSole}}}))
	r.cert = obj(gmcpkg.Certify(communityKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleSole, Public: r.everyday.Public(), RootVersion: 1,
		ValidFrom: r.now, ValidUntil: until, IssuerPath: []gmcpkg.Object{r.community},
		Scope: gmcpkg.Scope{Namespaces: ns, Attestations: []string{gmcpkg.AttestSole}}}))
	r.repoCert = obj(gmcpkg.CertifyRepository(r.rootKey, 1, r.everyday.Public(), ns, r.now, r.now.AddDate(1, 0, 0)))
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
	b := r.Archive(manifest, files)
	r.archives = append(r.archives, b)
	r.seq++
	err := gmcpkg.BuildRepo(r.Dir, gmcpkg.RepoOptions{ID: "c/waypointmu/main", Name: "Test", Role: "registry", Namespaces: []string{"c/waypointmu/*"},
		Sequence: r.seq, Now: r.now, Expires: r.now.AddDate(1, 0, 0), Signer: r.everyday, Cert: r.repoCert, Roots: []gmcpkg.Object{r.Root}}, r.archives)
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
	err := gmcpkg.BuildRepo(dir, gmcpkg.RepoOptions{ID: "dev/stranger/repo", Name: "Stranger", Role: "registry", Namespaces: []string{"c/waypointmu/*"},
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
	r.Add(`{"format":1,"id":"c/waypointmu/greet-`+lang+`","kind":"library","version":"1.0.0","title":"Greet",`+targets+`,
		"provides":[{"id":"greet","lang":"`+lang+`","module":"`+module+`","version":"1.0.0"}]}`, libFiles)
	r.Add(`{"format":1,"id":"c/waypointmu/user-`+lang+`","kind":"world","version":"1.0.0","title":"User","scope":"world",`+targets+`,
		"entries":[{"lang":"`+lang+`","file":"`+entry+`","priority":1,"libraries":[{"id":"greet","version":"^1.0"}]}]}`,
		map[string]string{entry: src})
}

// Archive packs a release with the repository's certified key and returns its bytes without
// publishing it: a package that came with a client.
func (r *Repo) Archive(manifest string, files map[string]string) []byte {
	r.t.Helper()
	return must[[]byte](r.t)(gmcpkg.PackFolder(Source(r.t, manifest, files), r.everyday, r.cert, r.now, nil,
		gmcpkg.BuildOptions{Parents: []gmcpkg.Object{r.community}}))
}

// AuthorFile is a package file signed by an author the root approved for names, and returns its
// path. There is one such author per repository; PublishTrust lists its certificate.
func (r *Repo) AuthorFile(names, name, manifest string, files map[string]string) string {
	r.t.Helper()
	obj := must[gmcpkg.Object](r.t)
	r.author = must[gmcpkg.Key](r.t)(gmcpkg.NewKey())
	r.authorCert = obj(gmcpkg.Certify(r.rootKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleAuthor, Public: r.author.Public(), RootVersion: 1,
		ValidFrom: r.now, ValidUntil: r.now.AddDate(0, 6, 0), Scope: gmcpkg.Scope{Namespaces: []string{names}, Rights: []string{gmcpkg.RightPublish}}}))
	b := must[[]byte](r.t)(gmcpkg.Pack(Source(r.t, manifest, files), r.author, r.authorCert, r.now))
	p := filepath.Join(r.t.TempDir(), name)
	if err := os.WriteFile(p, b, 0o644); err != nil {
		r.t.Fatal(err)
	}
	return p
}

// RevokeAuthor has the root revoke the approved author as compromised, in the next trust list.
func (r *Repo) RevokeAuthor() {
	r.t.Helper()
	o := must[gmcpkg.Object](r.t)(gmcpkg.Revoke(r.rootKey, r.author.ID(), "compromised", r.now, false))
	r.revoked = append(r.revoked, o)
}

// RevokeSole has the root revoke the certified publishing key as compromised, in the next trust list.
func (r *Repo) RevokeSole() {
	r.t.Helper()
	o := must[gmcpkg.Object](r.t)(gmcpkg.Revoke(r.rootKey, r.everyday.ID(), "compromised", r.now, false))
	r.revoked = append(r.revoked, o)
}

// PublishTrust signs a trust list made at now and puts trust.tar.zst beside the repository.
func (r *Repo) PublishTrust(now time.Time) {
	r.t.Helper()
	obj := must[gmcpkg.Object](r.t)
	if r.trustDir == "" {
		r.trustDir = r.t.TempDir()
		r.listKey = must[gmcpkg.Key](r.t)(gmcpkg.NewKey())
		r.listCert = obj(gmcpkg.Certify(r.rootKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleList, Public: r.listKey.Public(), RootVersion: 1,
			ValidFrom: r.now, ValidUntil: r.now.AddDate(0, 6, 0), Scope: gmcpkg.Scope{Rights: []string{gmcpkg.RightSignList}}}))
	}
	write := func(name string, b []byte, err error) {
		r.t.Helper()
		if err != nil {
			r.t.Fatal(err)
		}
		p := filepath.Join(r.trustDir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			r.t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			r.t.Fatal(err)
		}
	}
	for name, b := range r.extra {
		write(name, b, nil)
	}
	if r.authorCert != nil {
		name, err := gmcpkg.CertificateFileName(r.authorCert)
		if err != nil {
			r.t.Fatal(err)
		}
		b, err := gmcpkg.CertificateFile([]gmcpkg.Object{r.authorCert})
		write(name, b, err)
	}
	if len(r.revoked) > 0 {
		entries := make([]any, len(r.revoked))
		for i, o := range r.revoked {
			entries[i] = o
		}
		b, err := json.Marshal(gmcpkg.Object{"format": 1, "sequence": len(entries), "generated_at": now.UTC().Format(time.RFC3339), "entries": entries})
		write("revocations.json", b, err)
	}
	chain, err := gmcpkg.VerifyChain(r.Root)
	if err != nil {
		r.t.Fatal(err)
	}
	bundle, _, err := gmcpkg.BuildTrust(chain, r.trustDir, gmcpkg.TrustBuild{Key: r.listKey, Path: []gmcpkg.Object{r.listCert}, Now: now.UTC().Truncate(time.Second)})
	if err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(r.Dir, gmcpkg.TrustFile), bundle, 0o644); err != nil {
		r.t.Fatal(err)
	}
}
