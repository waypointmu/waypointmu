// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"archive/tar"
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/klauspost/compress/zstd"
	"github.com/waypointmu/waypointmu/pkg"
)

// gnpkArchive builds a zstd tar of files, in order (package.xml first).
func gnpkArchive(t *testing.T, files [][2]string) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	tw := tar.NewWriter(zw)
	for _, f := range files {
		if err := tw.WriteHeader(&tar.Header{Name: f[0], Mode: 0o644, Size: int64(len(f[1])), Typeflag: tar.TypeReg}); err != nil {
			t.Fatal(err)
		}
		tw.Write([]byte(f[1]))
	}
	tw.Close()
	zw.Close()
	return buf.Bytes()
}

const xmlPkgDoc = `<?xml version="1.0" encoding="UTF-8"?>
<package id="xml-pkg" version="1.0.0" format="1" scope="world">
  <title>XML package</title>
  <requires edition="1" api="1"><feature>GNext.Layout</feature></requires>
  <entries>
    <entry lang="lua" file="scripts/lua/main.lua" priority="1"/>
  </entries>
  <views>
    <view name="console">
      <layout file="layouts/console.xml" requires="graphical widgets"/>
    </view>
  </views>
  %s
</package>
`

const xmlPkgLayout = `<?xml version="1.0" encoding="UTF-8"?>
<layout format="1" id="console" version="1.0.0">
  <screen id="main"><vbox><textport id="text"/></vbox></screen>
</layout>
`

// A package.xml archive installs through the Manager's path like a manifest.json one: its entry
// is selected by the client's profile and its files are unpacked into the package's folder.
func TestPackageXMLInstallsThroughManager(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	m.o.Host = pkg.Host{Langs: []string{"lua"}, Tokens: []string{"graphical", "widgets"}, Edition: 1, API: 1, Features: []string{"GNext.Layout"}}
	data := gnpkArchive(t, [][2]string{
		{"package.xml", strings.Replace(xmlPkgDoc, "%s", "", 1)},
		{"scripts/lua/main.lua", "x = 1\n"},
		{"layouts/console.xml", xmlPkgLayout},
	})
	wr := &wpkRelease{signer: "k1", rel: pkg.Release{Version: "1.0.0", URL: "https://x/xml-pkg.gnpk", SHA256: sumOf(data)}}
	wr.entry.ID = "xml-pkg"
	done, _, gotErr := finish(t)
	m.commitWPK(Request{World: "W"}, wr, data, done)
	if *gotErr != nil {
		t.Fatal(*gotErr)
	}
	rec := m.index("W").find("xml-pkg")
	if rec == nil {
		t.Fatal("not installed in W")
	}
	for _, f := range []string{"package.xml", filepath.Join("scripts", "lua", "main.lua"), filepath.Join("layouts", "console.xml")} {
		if _, err := os.Stat(filepath.Join(rec.Path, f)); err != nil {
			t.Errorf("%s not unpacked: %v", f, err)
		}
	}
}

// A world package.xml declaring Client reach is refused at install (3.1.3), as a manifest.json one is.
func TestPackageXMLClientReachRefusedAtInstall(t *testing.T) {
	m, _, _ := newTestManager(t, answer(true))
	m.o.Host = pkg.Host{Langs: []string{"lua"}, Tokens: []string{"graphical", "widgets"}, Edition: 1, API: 1, Features: []string{"GNext.Layout"}}
	doc := strings.Replace(xmlPkgDoc, "%s", `<permission name="worlds:all" reason="see every world"/>`, 1)
	data := gnpkArchive(t, [][2]string{
		{"package.xml", doc},
		{"scripts/lua/main.lua", "x = 1\n"},
		{"layouts/console.xml", xmlPkgLayout},
	})
	wr := &wpkRelease{signer: "k1", rel: pkg.Release{Version: "1.0.0", URL: "https://x/xml-pkg.gnpk", SHA256: sumOf(data)}}
	wr.entry.ID = "xml-pkg"
	done, _, gotErr := finish(t)
	m.commitWPK(Request{World: "W"}, wr, data, done)
	if *gotErr == nil || m.index("W").find("xml-pkg") != nil {
		t.Fatalf("world package declaring Client reach installed: %v", *gotErr)
	}
}
