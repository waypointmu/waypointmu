// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

// manifestSum is the sum a game announces: of the archive's mudpackage.json.
func manifestSum(t *testing.T, archive []byte) string {
	t.Helper()
	z, err := zip.NewReader(bytes.NewReader(archive), int64(len(archive)))
	if err != nil {
		t.Fatal(err)
	}
	f, err := z.Open("mudpackage.json")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	b, err := io.ReadAll(f)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// The question whether the game's packages may run code comes after the download: answering it
// checks what was fetched again and fetches nothing.
func TestTrustQuestionDoesNotFetchAgain(t *testing.T) {
	m, ft, a, _ := stdSetup(t)
	author, err := gmcpkg.NewKey()
	if err != nil {
		t.Fatal(err)
	}
	man, files := worldPkg("dev/someone/vitals", "1.0.0", "")
	body, err := os.ReadFile(stdtest.File(t, author, "vitals.mudcpk", man, files))
	if err != nil {
		t.Fatal(err)
	}
	fetched := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		fetched++
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	m.o.Std.HTTP.Client = srv.Client()
	u, err := url.Parse(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(body)
	a.yes = true
	var got []OfferResult
	m.InstallOffers("W", u.Host, false, []gmcpkg.Offer{{ID: "dev/someone/vitals", Version: "1.0.0", Manifest: manifestSum(t, body), URL: srv.URL + "/v.mudcpk", SHA256: hex.EncodeToString(sum[:]), Size: len(body)}},
		perm.PushAsk, nil, func(r []OfferResult) { got = r })
	trust := false
	for _, c := range a.list {
		trust = trust || c.Question == QuestionTrustGame
	}
	if !trust || fetched != 1 || ft.loaded["dev/someone/vitals"] != 1 {
		t.Fatalf("asked %v (%d questions), fetched %d times, loaded %v, %+v", trust, len(a.list), fetched, ft.loaded, got)
	}
}
