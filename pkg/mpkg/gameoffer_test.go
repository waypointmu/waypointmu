// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/waypointmu/fetch"
	"github.com/waypointmu/waypointmu/perm"
	"github.com/waypointmu/waypointmu/pkg/stdtest"
)

func TestParseClientOffers(t *testing.T) {
	for name, c := range map[string]struct {
		msg, data string
		want      []string
	}{
		"one":   {"Client.Package", `{"url":"https://a/x.mfp","version":1}`, []string{"||1|https://a/x.mfp"}},
		"array": {"Client.Package", `[{"client":"Mudlet","name":"n","url":"https://a/x.mpackage"},{"client":"MudForge"}]`, []string{"Mudlet|n||https://a/x.mpackage"}},
		"keyed": {"Client.Package", `{"mudlet":{"url":"https://a/1"},"waypointmu":{"url":"https://a/2","client":"WaypointMU"}}`, []string{"mudlet|||https://a/1", "WaypointMU|||https://a/2"}},
		"gui":   {"Client.GUI", `"3\nhttps://a/x.mpackage"`, []string{"||3|https://a/x.mpackage"}},
		"junk":  {"Client.Package", "not json", nil},
		"clean": {"Client.Package", "{\"url\":\"https://a/\\u001b[2Jx\",\"name\":\"a\\nb\"}", []string{"|ab||https://a/[2Jx"}},
	} {
		var got []string
		for _, o := range ParseClientOffers(c.msg, []byte(c.data)) {
			got = append(got, o.Client+"|"+o.Name+"|"+o.Version+"|"+o.URL)
		}
		if fmt.Sprint(got) != fmt.Sprint(c.want) {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
}

// Under Never nothing is fetched; another client's package is only reported; a .mudcpk is fetched,
// checked against the game's sum and asked about, and installed only on a yes.
func TestGameOffered(t *testing.T) {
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
	pol := perm.PushNever
	var out []string
	m.o.PushPolicy = func(string) perm.PushPolicy { return pol }
	m.o.Output = func(_, s string) { out = append(out, s) }
	m.o.Fetch = func() *fetch.Client { return fetch.New(fetch.Config{HTTP: srv.Client()}) }
	said := func() string { return strings.Join(out, "\n") }
	sum := sha256.Sum256(body)
	offer := func(version, url, check string) {
		m.GameOffered(OfferContext{World: "W", Game: "mud.example:4000"}, "Client.Package",
			fmt.Appendf(nil, `[{"client":"Mudlet","url":"https://a/x.mpackage","version":"1"},{"client":"WaypointMU","name":"Vitals","version":%q,"url":%q,"sha256":%q}]`, version, url, check))
	}
	offer("1", srv.URL+"/v.mudcpk", hex.EncodeToString(sum[:]))
	if fetched != 0 || !strings.Contains(said(), "are off (Never)") {
		t.Fatalf("never: %d %s", fetched, said())
	}
	pol = perm.PushAsk
	offer("2", srv.URL+"/v.mudcpk", strings.Repeat("0", 64))
	if len(a.list) != 0 || ft.loaded["dev/someone/vitals"] != 0 {
		t.Fatalf("a wrong sum was asked about: %s", said())
	}
	a.yes = false
	offer("3", srv.URL+"/v.mudcpk", hex.EncodeToString(sum[:]))
	q := a.last()
	if !strings.Contains(q, "mud.example:4000") || !strings.Contains(q, srv.URL+"/v.mudcpk") || ft.loaded["dev/someone/vitals"] != 0 {
		t.Fatalf("question:\n%s\n%v\n%s", q, ft.loaded, said())
	}
	n := len(a.list)
	offer("3", srv.URL+"/v.mudcpk", hex.EncodeToString(sum[:]))
	if len(a.list) != n {
		t.Fatal("a refused offer was asked about again")
	}
	a.yes = true
	offer("4", srv.URL+"/v.mudcpk", "")
	if ft.loaded["dev/someone/vitals"] != 1 {
		t.Fatalf("not installed: %v\n%s\n%s", ft.loaded, a.last(), said())
	}
	out = nil
	m.GameOffered(OfferContext{World: "W", Game: "mud.example:4000"}, "Client.Package", []byte(`{"client":"MudForge","url":"https://a/x.mfp","version":"1"}`))
	if !strings.Contains(said(), "offers a package for MudForge") || !strings.Contains(said(), "not installed") {
		t.Fatalf("foreign: %s", said())
	}
}
