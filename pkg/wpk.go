// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// WPKManifest is manifest.json, the first entry of every .wpk (docs/design/09, 11).
type WPKManifest struct {
	ID      string    `json:"id"`
	Version string    `json:"version"`
	Kind    string    `json:"kind"` // library, extension, world-package
	Lang    string    `json:"lang,omitempty"`
	Title   string    `json:"title,omitempty"`
	Entry   string    `json:"entry,omitempty"` // world-package: the file to run (lua, js or tf)
	Licence string    `json:"licence,omitempty"`
	Source  *Source   `json:"source,omitempty"`
	Files   []WPKFile `json:"files"`
	// Settings are the package's declared settings (settings.go, ParseSettings), checked at
	// install.
	Settings json.RawMessage `json:"settings,omitempty"`

	// Scope is where the package may run (scope.go; 25 2.1): a world-package defaults to world,
	// an extension to global.
	Scope Scopes `json:"scope,omitempty"`
	// Needs are the release's runtime needs (11 "manifest.json"; needs.lua: 16 2.5).
	Needs *WPKNeeds `json:"needs,omitempty"`
	// Deps are the packages it depends on, id -> version range (11; flat resolution).
	Deps map[string]string `json:"deps,omitempty"`
	// Permissions are the capabilities it may later ask for (09, 06 "Permissions"); a world
	// package may not declare a Client one (perm.CheckManifest, 25 7.1).
	Permissions []string `json:"permissions,omitempty"`

	// The fields below are set by a package.xml archive (packagexml.go, GMCP+ 3.3); a manifest.json
	// archive leaves them empty. package.xml populates this same model: Entry and Lang are the
	// entry that ReadPackage selected (3.3.4), Kind is "world-package" or "extension" by scope.
	Format            string            `json:"format,omitempty"`
	Publisher         *Publisher        `json:"publisher,omitempty"`
	Entries           []PackageEntry    `json:"entries,omitempty"`
	Subscribe         []string          `json:"subscribe,omitempty"`
	Widgets           string            `json:"widgets,omitempty"`
	Views             []PackageView     `json:"views,omitempty"`
	Routes            []PackageRoute    `json:"routes,omitempty"`
	Sounds            []SoundEvent      `json:"sounds,omitempty"`
	PermissionReasons map[string]string `json:"permission_reasons,omitempty"`
	// EntryNotRun is why no entry runs when the package still has layouts (3.3.4: not_implemented
	// or missing_library). Empty when an entry runs.
	EntryNotRun string `json:"entry_not_run,omitempty"`
	// Reports are the non-fatal problems a client shows (3.3.11), such as a sound file that is missing.
	Reports []string `json:"reports,omitempty"`
}

// Publisher is package.xml's <publisher> (3.3.3).
type Publisher struct {
	Name string `json:"name,omitempty"`
	Key  string `json:"key,omitempty"`
}

// PackageEntry is one <entry> of package.xml (3.3.4).
type PackageEntry struct {
	Lang      string           `json:"lang"`
	File      string           `json:"file"`
	Requires  []string         `json:"requires,omitempty"` // tokens: classes, colour tiers, feature sets (3.2.14)
	Priority  int              `json:"priority"`
	Libraries []LibraryRequire `json:"libraries,omitempty"`
}

// LibraryRequire is a <library> of an entry (3.3.10).
type LibraryRequire struct {
	ID       string           `json:"id"`
	Version  string           `json:"version"` // a semver range, as written
	Optional bool             `json:"optional,omitempty"`
	Features []LibraryFeature `json:"features,omitempty"`
}

// LibraryFeature is a <feature> of a <library> (3.3.10, 3.2.11).
type LibraryFeature struct {
	Name     string `json:"name"`
	Version  string `json:"version,omitempty"`
	Optional bool   `json:"optional,omitempty"`
}

// PackageView is a <view> of package.xml (3.3.3): its layout alternatives and the data packages its
// bindings read (3.2.18).
type PackageView struct {
	Name    string          `json:"name"`
	Kind    string          `json:"kind,omitempty"`
	Reads   []string        `json:"reads,omitempty"`
	Layouts []PackageLayout `json:"layouts"`
}

// PackageLayout is a <layout> alternative of a view (3.3.3).
type PackageLayout struct {
	File     string   `json:"file"`
	Audience string   `json:"audience"` // all or client
	For      string   `json:"for,omitempty"`
	Requires []string `json:"requires,omitempty"`
}

// PackageRoute is a <route> (3.2.18). Region is "main" when the route does not name one.
type PackageRoute struct {
	Kind     string `json:"kind"`
	ID       string `json:"id,omitempty"`
	View     string `json:"view"`
	Region   string `json:"region"`
	Priority int    `json:"priority"`
}

// SoundEvent is an <event> of sounds/map.xml (3.3.16). Priority and Volume are nil when not given.
type SoundEvent struct {
	Name     string   `json:"name"`
	File     string   `json:"file"`
	Priority *int     `json:"priority,omitempty"`
	Volume   *float64 `json:"volume,omitempty"`
	OnStop   string   `json:"on_stop,omitempty"`
}

// WPKNeeds are a manifest's needs. Lua maps a library module (mudlet-compat/abi, cairn,
// cairn.ui, or a Mudlet library module such as Geyser or DB) to the implementations the package
// accepts: wpmu, mudlet, any or a list (mudlet|wpmu), optionally @<version range>; for
// mudlet-compat/abi and cairn a version range (16 2.5). pkg/resolve reads it.
type WPKNeeds struct {
	Engine   string            `json:"engine,omitempty"`
	Features []string          `json:"features,omitempty"`
	Lua      map[string]string `json:"lua,omitempty"`
}

// WPKFile is one file of a .wpk.
type WPKFile struct {
	Path   string `json:"path"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// Source records where a release was built from.
type Source struct {
	Repo   string `json:"repo,omitempty"`
	Commit string `json:"commit,omitempty"`
}

// Limits of an unpacked .wpk (C24).
const (
	MaxUnpacked = 16 << 20
	MaxFiles    = 4096
)

var errBadWPK = errors.New("pkg: not a valid .wpk")

// Pack builds a .wpk from every regular file under dir. m.Files is filled in.
func Pack(dir string, m WPKManifest) ([]byte, WPKManifest, error) {
	var names []string
	err := filepath.WalkDir(dir, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return fmt.Errorf("pkg: %s is not a regular file", p)
		}
		rel, _ := filepath.Rel(dir, p)
		names = append(names, filepath.ToSlash(rel))
		return nil
	})
	if err != nil {
		return nil, m, err
	}
	sort.Strings(names)
	m.Files = nil
	contents := make([][]byte, len(names))
	for i, n := range names {
		b, err := os.ReadFile(filepath.Join(dir, filepath.FromSlash(n)))
		if err != nil {
			return nil, m, err
		}
		contents[i] = b
		sum := sha256.Sum256(b)
		m.Files = append(m.Files, WPKFile{Path: n, Size: int64(len(b)), SHA256: hex.EncodeToString(sum[:])})
	}
	man, err := json.MarshalIndent(m, "", "  ")
	if err != nil {
		return nil, m, err
	}
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf, zstd.WithEncoderLevel(zstd.SpeedBestCompression))
	if err != nil {
		return nil, m, err
	}
	tw := tar.NewWriter(zw)
	add := func(name string, b []byte) error {
		if err := tw.WriteHeader(&tar.Header{Name: name, Mode: 0o644, Size: int64(len(b)), Typeflag: tar.TypeReg, Format: tar.FormatPAX}); err != nil {
			return err
		}
		_, err := tw.Write(b)
		return err
	}
	if err := add("manifest.json", append(man, '\n')); err != nil {
		return nil, m, err
	}
	for i, n := range names {
		if err := add(n, contents[i]); err != nil {
			return nil, m, err
		}
	}
	if err := tw.Close(); err != nil {
		return nil, m, err
	}
	if err := zw.Close(); err != nil {
		return nil, m, err
	}
	return buf.Bytes(), m, nil
}

// Unpack checks a .wpk and writes its files into dest (created; must not exist or be empty).
// Every file must be listed in manifest.json with its size and sha256; paths may not escape.
func Unpack(data []byte, dest string) (WPKManifest, error) {
	var m WPKManifest
	zr, err := zstd.NewReader(bytes.NewReader(data))
	if err != nil {
		return m, fmt.Errorf("%w: %v", errBadWPK, err)
	}
	defer zr.Close()
	tr := tar.NewReader(io.LimitReader(zr, MaxUnpacked+1<<20))
	hdr, err := tr.Next()
	if err != nil || hdr.Name != "manifest.json" {
		return m, fmt.Errorf("%w: manifest.json must come first", errBadWPK)
	}
	mb, err := io.ReadAll(io.LimitReader(tr, 1<<20))
	if err != nil || json.Unmarshal(mb, &m) != nil {
		return m, fmt.Errorf("%w: unreadable manifest.json", errBadWPK)
	}
	if len(m.Files) > MaxFiles {
		return m, fmt.Errorf("%w: too many files", errBadWPK)
	}
	want := map[string]WPKFile{}
	var total int64
	for _, f := range m.Files {
		if !safePath(f.Path) {
			return m, fmt.Errorf("%w: bad path %q", errBadWPK, f.Path)
		}
		total += f.Size
		want[f.Path] = f
	}
	if total > MaxUnpacked {
		return m, fmt.Errorf("%w: over %d bytes unpacked", errBadWPK, MaxUnpacked)
	}
	tmp := dest + ".partial"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return m, err
	}
	ok := false
	defer func() {
		if !ok {
			os.RemoveAll(tmp)
		}
	}()
	seen := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return m, fmt.Errorf("%w: %v", errBadWPK, err)
		}
		f, listed := want[hdr.Name]
		if !listed || hdr.Typeflag != tar.TypeReg || seen[hdr.Name] {
			return m, fmt.Errorf("%w: unexpected entry %q", errBadWPK, hdr.Name)
		}
		b, err := io.ReadAll(io.LimitReader(tr, f.Size+1))
		if err != nil {
			return m, err
		}
		sum := sha256.Sum256(b)
		if int64(len(b)) != f.Size || hex.EncodeToString(sum[:]) != strings.ToLower(f.SHA256) {
			return m, fmt.Errorf("%w: %s does not match its manifest entry", errBadWPK, hdr.Name)
		}
		p := filepath.Join(tmp, filepath.FromSlash(hdr.Name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return m, err
		}
		if err := os.WriteFile(p, b, 0o644); err != nil {
			return m, err
		}
		seen[hdr.Name] = true
	}
	if len(seen) != len(want) {
		return m, fmt.Errorf("%w: files listed in manifest.json are missing", errBadWPK)
	}
	os.RemoveAll(dest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		return m, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		return m, err
	}
	ok = true
	return m, nil
}

func safePath(p string) bool {
	if p == "" || p == "manifest.json" || strings.Contains(p, "\\") || strings.ContainsRune(p, 0) || path.IsAbs(p) {
		return false
	}
	c := path.Clean(p)
	return c == p && c != "." && !strings.HasPrefix(c, "../") && c != ".." && !strings.Contains(c, ":")
}
