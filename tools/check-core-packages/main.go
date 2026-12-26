// SPDX-License-Identifier: GPL-3.0-or-later

// check-core-packages compares every package that is built into the engine, the web client and the
// desktop client with the newest release in the signed package repository (waypointmu-packages), and
// exits 1 when any of them has drifted. Run it before every release (docs/release-checklist.md).
//
//	go run ./tools/check-core-packages [-registry ../waypointmu-packages] [-engine .] [-web ../waypointmu-web] [-client ../waypointmu-client]
//
// An empty path skips that tree. What it checks:
//
//	engine   pkg/stdlib/cairn (cairn-lua, cairn-js): source.json versions and the sha256 of every file against the release
//	web      default/.../pkgs/<id>/<version> (help, cairn-tf, tf-lib): the newest version, and the files of a package that
//	         carries its manifest; the Object Editor page (webui/src/extensions) and the versions that name it;
//	         cmd/wpmu-web/pinned/<name> (the widgets): version and file sha256
//	client   the libs folders of a built client (build/**/libs/*.mudcpk): the newest release of each name
//	pins     the engine release each of web and client pin (go.mod): its cairn must be the newest too, so an engine tag
//	         cut before the registry's cairn release is reported
//
// It only reads. The registry checkout must be at the release being made (git pull it first).
package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
)

type manifest struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Files   []struct {
		Path   string `json:"path"`
		SHA256 string `json:"sha256"`
	} `json:"files"`
}

var (
	registry string
	latest   = map[string]string{} // short name -> newest version
	manifs   = map[string]*manifest{}
	problems []string
	notes    []string
)

func bad(format string, a ...any) { problems = append(problems, fmt.Sprintf(format, a...)) }
func ok(format string, a ...any)  { notes = append(notes, fmt.Sprintf(format, a...)) }

func main() {
	reg := flag.String("registry", "../waypointmu-packages", "the waypointmu-packages checkout")
	engine := flag.String("engine", ".", "the waypointmu (engine) checkout")
	web := flag.String("web", "../waypointmu-web", "the waypointmu-web checkout")
	client := flag.String("client", "../waypointmu-client", "the waypointmu-client checkout")
	flag.Parse()
	registry = *reg
	if err := loadRegistry(); err != nil {
		fmt.Fprintln(os.Stderr, "check-core-packages:", err)
		os.Exit(2)
	}
	if *engine != "" {
		checkEngine(*engine)
	}
	if *web != "" {
		checkWeb(*web, *engine)
	}
	if *client != "" {
		checkClient(*client, *engine)
	}
	for _, n := range notes {
		fmt.Println("ok     ", n)
	}
	for _, p := range problems {
		fmt.Println("DRIFT  ", p)
	}
	if len(problems) > 0 {
		fmt.Printf("%d drifted\n", len(problems))
		os.Exit(1)
	}
}

func loadRegistry() error {
	b, err := os.ReadFile(filepath.Join(registry, "index.json"))
	if err != nil {
		return err
	}
	var ix struct {
		Items []struct{ ID, Latest string } `json:"items"`
	}
	if err := json.Unmarshal(b, &ix); err != nil {
		return err
	}
	for _, it := range ix.Items {
		short := it.ID[strings.LastIndex(it.ID, "/")+1:]
		latest[short] = it.Latest
	}
	return nil
}

// release reads the manifest of a package's newest (or named) release.
func release(name string) *manifest {
	if m, ok := manifs[name]; ok {
		return m
	}
	v := latest[name]
	if v == "" {
		return nil
	}
	zr, err := zip.OpenReader(filepath.Join(registry, "packages", name+"-"+v+".mudcpk"))
	if err != nil {
		bad("%s: the repository has no archive for %s: %v", name, v, err)
		return nil
	}
	defer zr.Close()
	for _, f := range zr.File {
		if f.Name != "mudpackage.json" {
			continue
		}
		r, _ := f.Open()
		defer r.Close()
		var m manifest
		if err := json.NewDecoder(r).Decode(&m); err != nil {
			bad("%s %s: manifest: %v", name, v, err)
			return nil
		}
		manifs[name] = &m
		return &m
	}
	return nil
}

func sum(path string) (string, bool) {
	b, err := os.ReadFile(path)
	if err != nil {
		return "", false
	}
	h := sha256.Sum256(b)
	return hex.EncodeToString(h[:]), true
}

// files compares the files a release lists with the ones under dir (mapped through rename; a path it maps to "" is skipped).
func files(label, name, dir string, rename func(string) string) {
	m := release(name)
	if m == nil {
		return
	}
	n, diff := 0, 0
	for _, f := range m.Files {
		p := rename(f.Path)
		if p == "" {
			continue
		}
		h, found := sum(filepath.Join(dir, p))
		n++
		if !found {
			diff++
			bad("%s: %s %s: file %s is missing", label, name, m.Version, p)
		} else if h != f.SHA256 {
			diff++
			bad("%s: %s %s: file %s differs from the release", label, name, m.Version, p)
		}
	}
	if diff == 0 {
		ok("%s: %s %s (%d files identical to the release)", label, name, m.Version, n)
	}
}

// managedIDs are the only packages the web client manages (pinned to the build, locked, cannot be switched off): the
// two system libraries of the bundle and the engine's cairn. Everything else the build carries (help, layout-core,
// Art Kit, the widgets, the Object Editor) is baked: shipped as a default, kept current at build time by this check,
// and the user's like any package (they may update it). cmd/wpmu-web/managed.go keeps the same list.
var managedIDs = map[string]bool{"tf-lib": true, "cairn-tf": true, "cairn-js": true, "cairn-lua": true}

func class(name string) string {
	if managedIDs[name] {
		return "managed"
	}
	return "baked"
}

func version(label, name, have string) {
	label = label + " [" + class(name) + "]"
	if latest[name] == "" {
		bad("%s: %s is not in the repository", label, name)
	} else if have != latest[name] {
		bad("%s: %s is %s, the repository has %s", label, name, have, latest[name])
	} else {
		ok("%s: %s %s", label, name, have)
	}
}

func checkEngine(dir string) {
	base := filepath.Join(dir, "pkg", "stdlib", "cairn")
	var src map[string]struct{ Version, Commit string }
	b, err := os.ReadFile(filepath.Join(base, "source.json"))
	if err == nil {
		err = json.Unmarshal(b, &src)
	}
	if err != nil {
		bad("engine: %v", err)
		return
	}
	for _, lang := range []string{"lua", "js"} {
		name := "cairn-" + lang
		version("engine", name, src[lang].Version)
	}
	files("engine", "cairn-lua", base, func(p string) string {
		switch {
		case p == "LICENCE":
			return p
		case p == "cairn/host/mudlet.lua": // not vendored: only the wpmu host is
			return ""
		case strings.HasPrefix(p, "cairn/"):
			return "lua/" + strings.TrimPrefix(p, "cairn/")
		}
		return ""
	})
	files("engine", "cairn-js", base, func(p string) string {
		if p == "dist/cairn.wpmu.js" {
			return "js/cairn.js"
		}
		return ""
	})
}

func checkWeb(dir, engine string) {
	pkgs := filepath.Join(dir, "default", "usr", "local", "share", "waypointmu", "pkgs")
	ents, _ := os.ReadDir(pkgs)
	for _, e := range ents {
		vs, _ := os.ReadDir(filepath.Join(pkgs, e.Name()))
		var names []string
		for _, v := range vs {
			names = append(names, v.Name())
		}
		sort.Strings(names)
		if len(names) == 0 {
			continue
		}
		if len(names) > 1 {
			bad("web: %s has several versions %v (only one is shipped)", e.Name(), names)
		}
		v := names[len(names)-1]
		version("web", e.Name(), v)
		if _, found := sum(filepath.Join(pkgs, e.Name(), v, "files", "mudpackage.json")); found {
			files("web", e.Name(), filepath.Join(pkgs, e.Name(), v, "files"), func(p string) string { return p })
		}
	}
	// the Object Editor page
	ed := filepath.Join(dir, "webui", "src", "extensions", "pkgs", "object-editor")
	files("web", "object-editor-client", ed, func(p string) string {
		if p == "editor.html" || p == "object-editor.js" {
			return p
		}
		return ""
	})
	for _, f := range []struct{ path, re string }{
		{"webui/src/extensions/catalog.ts", `id: 'c/waypointmu/object-editor-client',\s*version: '([^']+)'`},
		{"cmd/wpmu-web/registry.go", `\{"c/waypointmu/object-editor-client", "[^"]*", "([^"]+)"\}`},
	} {
		b, err := os.ReadFile(filepath.Join(dir, f.path))
		m := regexp.MustCompile(f.re).FindSubmatch(b)
		if err != nil || m == nil {
			bad("web: %s: no object-editor-client version found", f.path)
			continue
		}
		version("web "+f.path, "object-editor-client", string(m[1]))
	}
	// the widgets compiled in
	pin := filepath.Join(dir, "cmd", "wpmu-web", "pinned")
	pe, _ := os.ReadDir(pin)
	for _, e := range pe {
		if !e.IsDir() {
			continue
		}
		var m manifest
		b, err := os.ReadFile(filepath.Join(pin, e.Name(), "mudpackage.json"))
		if err != nil || json.Unmarshal(b, &m) != nil {
			bad("web: pinned/%s has no readable mudpackage.json", e.Name())
			continue
		}
		version("web pinned", e.Name(), m.Version)
		r := release(e.Name())
		if r == nil {
			continue
		}
		listed := map[string]string{}
		for _, f := range r.Files {
			listed[f.Path] = f.SHA256
		}
		_ = filepath.WalkDir(filepath.Join(pin, e.Name()), func(p string, d fs.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return nil
			}
			rel, _ := filepath.Rel(filepath.Join(pin, e.Name()), p)
			if want, in := listed[rel]; in {
				if h, _ := sum(p); h != want {
					bad("web pinned: %s: %s differs from release %s", e.Name(), rel, r.Version)
				}
			}
			return nil
		})
	}
	pinnedEngine("web", dir, engine)
}

func checkClient(dir, engine string) {
	var libs []string
	for _, pat := range []string{"build/bin/*.app/Contents/Resources/libs", "build/bin/*/libs", "build/windows/libs", "build/linux/libs"} {
		m, _ := filepath.Glob(filepath.Join(dir, pat))
		libs = append(libs, m...)
	}
	re := regexp.MustCompile(`^(.+)-(\d[^-]*)\.mudcpk$`)
	for _, l := range libs {
		ents, _ := os.ReadDir(l)
		for _, e := range ents {
			if m := re.FindStringSubmatch(e.Name()); m != nil {
				version("client "+filepath.Base(filepath.Dir(l)), m[1], m[2])
			}
		}
	}
	if len(libs) == 0 {
		ok("client: no built libs folder in %s (a release build copies the newest of each package from the repository)", dir)
	}
	pinnedEngine("client", dir, engine)
}

// pinnedEngine checks the cairn of the engine release a program pins in its go.mod.
func pinnedEngine(label, dir, engine string) {
	b, err := os.ReadFile(filepath.Join(dir, "go.mod"))
	m := regexp.MustCompile(`github.com/waypointmu/waypointmu (v\S+)`).FindSubmatch(b)
	if err != nil || m == nil || engine == "" {
		return
	}
	tag := string(m[1])
	out, err := exec.Command("git", "-C", engine, "show", tag+":pkg/stdlib/cairn/source.json").Output()
	if err != nil {
		ok("%s: engine %s is not a tag of %s (skipped)", label, tag, engine)
		return
	}
	var src map[string]struct{ Version string }
	if json.Unmarshal(out, &src) != nil {
		return
	}
	for _, lang := range []string{"lua", "js"} {
		version(label+" pins engine "+tag, "cairn-"+lang, src[lang].Version)
	}
}
