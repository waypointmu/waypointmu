// SPDX-License-Identifier: GPL-3.0-or-later

package stdtest

import (
	"strconv"
	"time"

	"github.com/waypointmu/gmcpkg"
)

// GameNames is the namespace a Game's packages are published under.
const GameNames = "mu/typhon/*"

// Game is one game the repository's root approves at one address: it signs packages as the game's server would
// offer them, with the game's certificate and its origin vouch.
type Game struct {
	r       *Repo
	address string

	staff, origin    gmcpkg.Key
	root, originCert gmcpkg.Object
	path             []gmcpkg.Object // the game certificate and its issuers
	key              gmcpkg.Key
}

// Game approves a game at address (host:port). certUntil is when its certificate ends (zero: a month from now).
// It writes the trust list, which the client reads with the repository.
func (r *Repo) Game(address string, certUntil time.Time) *Game {
	r.t.Helper()
	key := must[gmcpkg.Key](r.t)
	obj := must[gmcpkg.Object](r.t)
	g := &Game{r: r, address: address, key: key(gmcpkg.NewKey()), origin: key(gmcpkg.NewKey())}
	mid, staffKey := key(gmcpkg.NewKey()), key(gmcpkg.NewKey())
	until := r.now.AddDate(0, 5, 0)
	start := r.now.AddDate(0, -1, 0)
	if start.Before(r.now) {
		start = r.now
	}
	if certUntil.IsZero() {
		certUntil = r.now.AddDate(0, 1, 0)
	}
	community := []string{"c/waypointmu/*"}
	rights := []string{gmcpkg.RightIssue, gmcpkg.RightApproveGames}
	cert := obj(gmcpkg.Certify(r.rootKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleIntermediate, Public: mid.Public(), RootVersion: 1,
		ValidFrom: start, ValidUntil: until, Scope: gmcpkg.Scope{Namespaces: community, Rights: rights, Origins: []string{address}}}))
	staff := obj(gmcpkg.Certify(mid, gmcpkg.CertificateSpec{Role: gmcpkg.RoleStaff, Public: staffKey.Public(), RootVersion: 1,
		ValidFrom: start, ValidUntil: until, IssuerPath: []gmcpkg.Object{cert},
		Scope: gmcpkg.Scope{Namespaces: community, Rights: rights[1:], Origins: []string{address}}}))
	approval := obj(gmcpkg.Certify(staffKey, gmcpkg.CertificateSpec{Role: gmcpkg.RoleGame, Public: g.key.Public(), IssuerPath: []gmcpkg.Object{staff, cert},
		ValidFrom: start, ValidUntil: certUntil, Trust: &gmcpkg.TrustSet{Names: map[string]string{GameNames: g.key.ID()}},
		Scope: gmcpkg.Scope{Namespaces: []string{GameNames}, Rights: []string{gmcpkg.RightPublish}, Origins: []string{address}}}))
	g.path = []gmcpkg.Object{approval, staff, cert}
	originUntil := start.AddDate(0, 11, 0)
	g.root = obj(gmcpkg.NewOriginRoot(g.key, start, originUntil, nil))
	g.originCert = obj(gmcpkg.CertifyOriginStaff(g.key, g.root, g.origin.Public(),
		gmcpkg.OriginScope{Origins: []string{address}, Namespaces: []string{GameNames}, Kinds: []string{"world"}}, false, start, until))
	if r.extra == nil {
		r.extra = map[string][]byte{}
	}
	r.extra["names.json"] = []byte(`{"format":1,"sequence":` + strconv.Itoa(1) + `,"names":[{"namespace":"` + GameNames + `","key_id":"` + g.key.ID() + `"}]}`)
	for _, path := range [][]gmcpkg.Object{{staff, cert}, g.path} {
		name := must[string](r.t)(gmcpkg.CertificateFileName(path[0]))
		r.extra[name] = must[[]byte](r.t)(gmcpkg.CertificateFile(path))
	}
	r.PublishTrust(time.Now().Add(-time.Minute))
	return g
}

// Release packs a release signed by author and approved by the game's certificate.
func (g *Game) Release(author gmcpkg.Key, manifest string, files map[string]string) []byte {
	g.r.t.Helper()
	b := must[[]byte](g.r.t)
	signed := b(gmcpkg.Pack(Source(g.r.t, manifest, files), author, nil, g.r.now))
	vouched := b(gmcpkg.VouchPackage(signed, g.origin, g.originCert, g.root, nil, g.r.now))
	return b(gmcpkg.VouchCertificate(vouched, g.path))
}

// Unapproved packs a release signed by author only.
func (g *Game) Unapproved(author gmcpkg.Key, manifest string, files map[string]string) []byte {
	g.r.t.Helper()
	return must[[]byte](g.r.t)(gmcpkg.Pack(Source(g.r.t, manifest, files), author, nil, g.r.now))
}

// Revoke has the root revoke the game's key, in the next trust list.
func (g *Game) Revoke() {
	g.r.t.Helper()
	o := must[gmcpkg.Object](g.r.t)(gmcpkg.Revoke(g.r.rootKey, g.key.ID(), "compromised", g.r.now, false))
	g.r.revoked = append(g.r.revoked, o)
	g.r.PublishTrust(time.Now())
}
