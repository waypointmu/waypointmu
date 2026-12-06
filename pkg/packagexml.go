// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"archive/tar"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"

	"github.com/klauspost/compress/zstd"
)

// A package archive is a zstd-compressed tar (GMCP+ 3.3.1). It is one of two formats, decided by its
// file names: package.xml (3.3.3) or manifest.json (the .wpk format). Both fill the same WPKManifest.

// Archive file names.
const (
	PackageXMLName   = "package.xml"
	ManifestJSONName = "manifest.json"
	soundMapName     = "sounds/map.xml"
)

// Limits of a package archive (3.3.2). A client rejects the whole package when one is exceeded.
const (
	MaxPackageArchive  = 4 << 20  // the archive itself (the server may ask for less)
	MaxPackageUnpacked = 16 << 20 // everything in it, unpacked
	MaxPackageRatio    = 20       // unpacked bytes per archive byte
	MaxPackageFiles    = 512
	MaxScriptModule    = 2 << 20
	maxZstdWindow      = 8 << 20
)

var (
	packageIDRE   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	packageNameRE = regexp.MustCompile(`^[A-Za-z0-9._/-]{1,200}$`)
	semverRE      = regexp.MustCompile(`^(0|[1-9]\d*)\.(0|[1-9]\d*)\.(0|[1-9]\d*)(-[0-9A-Za-z.-]+)?(\+[0-9A-Za-z.-]+)?$`)
)

// ArchiveFormat is the format of a package archive.
type ArchiveFormat string

// The two formats.
const (
	FormatPackageXML   ArchiveFormat = PackageXMLName
	FormatManifestJSON ArchiveFormat = ManifestJSONName
)

// Host is what the client offers a package: the languages it runs, the tokens its profile reports
// (3.2.14), its edition and API (3.3.3), its feature names, and the libraries it has (3.3.10). A
// zero Edition or API, or a nil Library, is a check the client does not make or cannot pass.
type Host struct {
	Langs    []string // lua, js
	Tokens   []string // classes, colour tiers and feature sets the profile reports (3.2.14)
	Edition  int
	API      int
	Features []string // GNext features the client implements (3.3.3 requires)
	// Library reports whether an installed library meets a non-optional <library> requirement: its
	// id, a version in range, a host ABI it implements and its required features (3.3.10). Nil
	// means none is installed.
	Library func(LibraryRequire) bool
	// AnnouncedID and AnnouncedVersion are what the server announced for the package. When set,
	// package.xml must name the same values (3.3.3).
	AnnouncedID      string
	AnnouncedVersion string
}

// DetectFormat reads the format of an archive from its file names. An archive with both files, or
// neither, is refused.
func DetectFormat(names []string) (ArchiveFormat, error) {
	var hasXML, hasJSON bool
	for _, n := range names {
		switch n {
		case PackageXMLName:
			hasXML = true
		case ManifestJSONName:
			hasJSON = true
		}
	}
	switch {
	case hasXML && hasJSON:
		return "", errors.New("archive holds both package.xml and manifest.json; a package has one format")
	case hasXML:
		return FormatPackageXML, nil
	case hasJSON:
		return FormatManifestJSON, nil
	}
	return "", errors.New("archive holds neither package.xml nor manifest.json")
}

// IsPackageName reports whether a file name has a package extension: .gnpk (the standard) or .wpk
// (an alias of the same format, 3.3.1).
func IsPackageName(name string) bool {
	l := strings.ToLower(name)
	return strings.HasSuffix(l, ".gnpk") || strings.HasSuffix(l, ".wpk")
}

// packageFiles is an archive read into memory, in archive order.
type packageFiles struct {
	names []string
	data  map[string][]byte
}

// readPackageArchive reads a package archive. A lenient read (strict false) keeps the limits a
// manifest.json archive has always had: the file count and unpacked size of pkg's MaxFiles and
// MaxUnpacked, and safePath names. A strict read applies 3.3.1 and 3.3.2: the archive size, the
// 8 MiB zstd window, the file count, the ratio, the script limit and the name pattern. Both reject
// symbolic links, hard links and devices.
func readPackageArchive(data []byte, strict bool) (packageFiles, error) {
	pf := packageFiles{data: map[string][]byte{}}
	maxFiles, maxUnpacked := MaxFiles, int64(MaxUnpacked)
	var zopts []zstd.DOption
	if strict {
		if len(data) > MaxPackageArchive {
			return pf, fmt.Errorf("%w: archive is larger than %d bytes", errBadWPK, MaxPackageArchive)
		}
		maxFiles, maxUnpacked = MaxPackageFiles, MaxPackageUnpacked
		zopts = append(zopts, zstd.WithDecoderMaxWindow(maxZstdWindow))
	}
	zr, err := zstd.NewReader(bytes.NewReader(data), zopts...)
	if err != nil {
		return pf, fmt.Errorf("%w: %v", errBadWPK, err)
	}
	defer zr.Close()
	tr := tar.NewReader(zr)
	var total int64
	for {
		h, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			return pf, fmt.Errorf("%w: %v", errBadWPK, err)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if strict && !validPackageName(strings.TrimSuffix(h.Name, "/")) {
				return pf, fmt.Errorf("%w: bad directory name %q", errBadWPK, h.Name)
			}
			continue
		case tar.TypeReg:
		default:
			return pf, fmt.Errorf("%w: %q is not a regular file or directory", errBadWPK, h.Name)
		}
		name := h.Name
		if strict && !validPackageName(name) || !strict && !plainName(name) {
			return pf, fmt.Errorf("%w: bad file name %q", errBadWPK, name)
		}
		if _, dup := pf.data[name]; dup {
			return pf, fmt.Errorf("%w: %q is listed twice", errBadWPK, name)
		}
		if len(pf.names) >= maxFiles {
			return pf, fmt.Errorf("%w: more than %d files", errBadWPK, maxFiles)
		}
		b, err := io.ReadAll(io.LimitReader(tr, maxUnpacked-total+1))
		if err != nil {
			return pf, fmt.Errorf("%w: %s: %v", errBadWPK, name, err)
		}
		total += int64(len(b))
		if total > maxUnpacked {
			return pf, fmt.Errorf("%w: over %d bytes unpacked", errBadWPK, maxUnpacked)
		}
		if strict && isScriptName(name) && len(b) > MaxScriptModule {
			return pf, fmt.Errorf("%w: script %s is larger than %d bytes", errBadWPK, name, MaxScriptModule)
		}
		pf.names = append(pf.names, name)
		pf.data[name] = b
	}
	if strict && total > MaxPackageRatio*int64(len(data)) {
		return pf, fmt.Errorf("%w: unpacks at more than %d times its archive size", errBadWPK, MaxPackageRatio)
	}
	return pf, nil
}

// plainName is the lenient name rule of a manifest.json archive: no empty, absolute or ".." name and
// no backslash or NUL. Unlike safePath it allows manifest.json itself.
func plainName(p string) bool {
	if p == "" || strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// validPackageName is a file name of 3.3.1: [A-Za-z0-9._/-], no empty, "." or ".." segment, no
// leading slash.
func validPackageName(name string) bool {
	if !packageNameRE.MatchString(name) || strings.HasPrefix(name, "/") {
		return false
	}
	for _, seg := range strings.Split(name, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

func isScriptName(name string) bool {
	ext := strings.ToLower(filepath.Ext(name))
	return strings.HasPrefix(name, "scripts/") && (ext == ".js" || ext == ".lua")
}

// openPackage checks an archive of either format and, for package.xml, runs entry selection.
func openPackage(data []byte, host Host) (ArchiveFormat, WPKManifest, packageFiles, error) {
	pf, err := readPackageArchive(data, false)
	if err != nil {
		return "", WPKManifest{}, pf, err
	}
	format, err := DetectFormat(pf.names)
	if err != nil {
		return "", WPKManifest{}, pf, fmt.Errorf("%w: %v", errBadWPK, err)
	}
	if pf.names[0] != string(format) {
		return "", WPKManifest{}, pf, fmt.Errorf("%w: %s must be the first entry", errBadWPK, format)
	}
	if format == FormatPackageXML {
		// a package.xml archive is checked against the package limits (3.3.2) as well
		if pf, err = readPackageArchive(data, true); err != nil {
			return "", WPKManifest{}, pf, err
		}
		m, err := parsePackageXML(pf, host)
		return format, m, pf, err
	}
	{
		var m WPKManifest
		if err := json.Unmarshal(pf.data[ManifestJSONName], &m); err != nil {
			return format, m, pf, fmt.Errorf("%w: unreadable manifest.json", errBadWPK)
		}
		return format, m, pf, nil
	}
}

// ReadPackage reads and checks a package archive of either format (3.3.1 to 3.3.4). For a package.xml
// archive it runs entry selection (3.3.4) against host: Entry and Lang are the entry that runs, or
// EntryNotRun says why none does while the package still has layouts. A manifest.json archive is
// read as before; host is not used. Files are not verified against hashes here (Unpack does that
// for manifest.json; 3.3.7 is the caller's).
func ReadPackage(data []byte, host Host) (WPKManifest, error) {
	_, m, _, err := openPackage(data, host)
	return m, err
}

// UnpackPackage reads a package archive of either format as ReadPackage does, and writes its files
// into dest (created; it must not exist or be empty). A manifest.json archive is unpacked by Unpack.
func UnpackPackage(data []byte, dest string, host Host) (WPKManifest, error) {
	format, m, pf, err := openPackage(data, host)
	if err != nil {
		return m, err
	}
	if format == FormatManifestJSON {
		return Unpack(data, dest)
	}
	tmp := dest + ".partial"
	os.RemoveAll(tmp)
	if err := os.MkdirAll(tmp, 0o755); err != nil {
		return m, err
	}
	for _, name := range pf.names {
		p := filepath.Join(tmp, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			os.RemoveAll(tmp)
			return m, err
		}
		if err := os.WriteFile(p, pf.data[name], 0o644); err != nil {
			os.RemoveAll(tmp)
			return m, err
		}
	}
	os.RemoveAll(dest)
	if err := os.MkdirAll(filepath.Dir(dest), 0o755); err != nil {
		os.RemoveAll(tmp)
		return m, err
	}
	if err := os.Rename(tmp, dest); err != nil {
		os.RemoveAll(tmp)
		return m, err
	}
	return m, nil
}

// xmlLibFeature is a <feature> of a <library> (3.3.10).
type xmlLibFeature struct {
	Name     string `xml:"name,attr"`
	Version  string `xml:"version,attr"`
	Optional string `xml:"optional,attr"`
}

// xmlPackage is package.xml (3.3.3). Unknown elements and attributes are ignored.
type xmlPackage struct {
	XMLName   xml.Name `xml:"package"`
	ID        string   `xml:"id,attr"`
	Version   string   `xml:"version,attr"`
	Format    string   `xml:"format,attr"`
	Scope     string   `xml:"scope,attr"`
	Title     string   `xml:"title"`
	Publisher *struct {
		Name string `xml:"name,attr"`
		Key  string `xml:"key,attr"`
	} `xml:"publisher"`
	Requires *struct {
		Edition  string   `xml:"edition,attr"`
		API      string   `xml:"api,attr"`
		Features []string `xml:"feature"`
	} `xml:"requires"`
	Entries []struct {
		Lang      string `xml:"lang,attr"`
		File      string `xml:"file,attr"`
		Requires  string `xml:"requires,attr"`
		Priority  string `xml:"priority,attr"`
		Libraries []struct {
			ID       string          `xml:"id,attr"`
			Version  string          `xml:"version,attr"`
			Optional string          `xml:"optional,attr"`
			Features []xmlLibFeature `xml:"feature"`
		} `xml:"library"`
	} `xml:"entries>entry"`
	Subscribe []struct {
		Pkg string `xml:"pkg,attr"`
	} `xml:"subscribe"`
	Widgets *struct {
		File string `xml:"file,attr"`
	} `xml:"widgets"`
	Views []struct {
		Name    string `xml:"name,attr"`
		Kind    string `xml:"kind,attr"`
		Reads   string `xml:"reads,attr"`
		Layouts []struct {
			File     string `xml:"file,attr"`
			Audience string `xml:"audience,attr"`
			For      string `xml:"for,attr"`
			Requires string `xml:"requires,attr"`
		} `xml:"layout"`
	} `xml:"views>view"`
	Routes []struct {
		Kind     string `xml:"kind,attr"`
		ID       string `xml:"id,attr"`
		View     string `xml:"view,attr"`
		Region   string `xml:"region,attr"`
		Priority string `xml:"priority,attr"`
	} `xml:"routes>route"`
	Permissions []struct {
		Name   string `xml:"name,attr"`
		Reason string `xml:"reason,attr"`
	} `xml:"permission"`
}

// clientReachPermissions are the permission names that are Client reach (3.1.3): a world package may
// not declare them.
var clientReachPermissions = map[string]bool{"ui:commands": true, "ui:client": true, "worlds:all": true}

// checkPermission refuses a name the format does not define (3.1.3) and a Client reach name in a
// world package.
func checkPermission(name, scope string) error {
	switch name {
	case "notify", "media", "process", "ui:menu":
	case "ui:commands", "ui:client", "worlds:all":
		if scope == ScopeWorld {
			return fmt.Errorf("permission %q is Client reach; a world package may not declare it", name)
		}
	default:
		switch {
		case strings.HasPrefix(name, "net:") && len(name) > len("net:"):
		case strings.HasPrefix(name, "fs:read:") && len(name) > len("fs:read:"):
		case strings.HasPrefix(name, "fs:write:") && len(name) > len("fs:write:"):
		default:
			return fmt.Errorf("unknown permission %q", name)
		}
	}
	return nil
}

// parseLibRange reads a library version range (3.3.10). Unlike ParseRange it takes "^1.0" and
// "^0.2" as the spec writes them, padding a missing patch with 0.
func parseLibRange(s string) (Range, error) {
	t := strings.TrimSpace(s)
	op := ""
	for _, p := range []string{">=", "^", "~", "="} {
		if strings.HasPrefix(t, p) {
			op, t = p, t[len(p):]
			break
		}
	}
	if t == "" {
		return Range{}, fmt.Errorf("empty version range %q", s)
	}
	if strings.Count(t, ".") == 1 {
		t += ".0"
	}
	return ParseRange(op + t)
}

// LibraryRange returns a library's version range in the form ParseRange reads: "^1.0" becomes "^1.0.0".
// A client that looks libraries up by ParseRange (Libs.Find) passes a requirement through it first.
func LibraryRange(s string) (string, error) {
	r, err := parseLibRange(s)
	if err != nil {
		return "", err
	}
	return r.String(), nil
}

// parseBool reads "true" or "false", and "" as false.
func parseBool(s string) (bool, error) {
	switch s {
	case "", "false":
		return false, nil
	case "true":
		return true, nil
	}
	return false, fmt.Errorf("%q is not true or false", s)
}

// parseTokens reads a space-separated token list.
func parseTokens(s string) []string { return strings.Fields(s) }

// tokensMet reports whether every required token is one the client offers.
func tokensMet(required, have []string) bool {
	for _, r := range required {
		found := false
		for _, h := range have {
			if h == r {
				found = true
				break
			}
		}
		if !found {
			return false
		}
	}
	return true
}

// parsePackageXML reads package.xml from pf and checks it (3.3.3, 3.3.4, 3.3.10, 3.3.16, 3.2.2,
// 3.2.18). It leaves Entry and Lang set to the entry that runs, as selectEntry chooses.
func parsePackageXML(pf packageFiles, host Host) (WPKManifest, error) {
	var m WPKManifest
	var x xmlPackage
	if err := xml.Unmarshal(pf.data[PackageXMLName], &x); err != nil {
		return m, fmt.Errorf("%w: package.xml: %v", errBadWPK, err)
	}
	fail := func(format string, args ...any) (WPKManifest, error) {
		return m, fmt.Errorf("%w: package.xml: "+format, append([]any{errBadWPK}, args...)...)
	}

	if !packageIDRE.MatchString(x.ID) {
		return fail("id %q does not match [a-z0-9][a-z0-9._-]{0,63}", x.ID)
	}
	if !semverRE.MatchString(x.Version) {
		return fail("version %q is not semver", x.Version)
	}
	if host.AnnouncedID != "" && x.ID != host.AnnouncedID {
		return fail("id %q is not the announced %q", x.ID, host.AnnouncedID)
	}
	if host.AnnouncedVersion != "" && x.Version != host.AnnouncedVersion {
		return fail("version %q is not the announced %q", x.Version, host.AnnouncedVersion)
	}
	if x.Format != "1" {
		return fail("format %q: this client reads format 1", x.Format)
	}
	scope := x.Scope
	if scope == "" {
		scope = ScopeWorld
	}
	if scope != ScopeWorld && scope != ScopeGlobal {
		return fail("scope %q: want %q or %q", scope, ScopeWorld, ScopeGlobal)
	}

	m.ID, m.Version, m.Format, m.Title = x.ID, x.Version, x.Format, strings.TrimSpace(x.Title)
	m.Scope = Scopes{scope}
	m.Kind = "world-package"
	if scope == ScopeGlobal {
		m.Kind = "extension"
	}
	if x.Publisher != nil {
		m.Publisher = &Publisher{Name: x.Publisher.Name, Key: x.Publisher.Key}
	}

	if r := x.Requires; r != nil {
		if r.Edition != "" {
			ed, err := strconv.Atoi(r.Edition)
			if err != nil {
				return fail("requires edition %q", r.Edition)
			}
			if host.Edition != 0 && ed != host.Edition {
				return fail("needs edition %d, this client is edition %d", ed, host.Edition)
			}
		}
		if r.API != "" {
			api, err := strconv.Atoi(r.API)
			if err != nil {
				return fail("requires api %q", r.API)
			}
			if host.API != 0 && api > host.API {
				return fail("needs API %d, this client is API %d", api, host.API)
			}
		}
		for _, f := range r.Features {
			f = strings.TrimSpace(f)
			if !tokensMet([]string{f}, host.Features) {
				return fail("requires feature %q, which this client does not have", f)
			}
		}
	}

	m.PermissionReasons = map[string]string{}
	for _, p := range x.Permissions {
		if err := checkPermission(p.Name, scope); err != nil {
			return fail("%v", err)
		}
		m.Permissions = append(m.Permissions, p.Name)
		if p.Reason != "" {
			m.PermissionReasons[p.Name] = p.Reason
		}
	}
	if len(m.PermissionReasons) == 0 {
		m.PermissionReasons = nil
	}

	for _, s := range x.Subscribe {
		if strings.TrimSpace(s.Pkg) == "" {
			return fail("subscribe without a pkg")
		}
		m.Subscribe = append(m.Subscribe, s.Pkg)
	}

	if x.Widgets != nil {
		if _, ok := pf.data[x.Widgets.File]; !ok || x.Widgets.File == "" {
			return fail("widgets file %q is not in the package", x.Widgets.File)
		}
		m.Widgets = x.Widgets.File
	}

	for _, e := range x.Entries {
		pe, err := parseEntry(e.Lang, e.File, e.Requires, e.Priority, pf)
		if err != nil {
			return fail("%v", err)
		}
		for _, l := range e.Libraries {
			lib, err := parseLibrary(l.ID, l.Version, l.Optional, l.Features, pf)
			if err != nil {
				return fail("%v", err)
			}
			pe.Libraries = append(pe.Libraries, lib)
		}
		m.Entries = append(m.Entries, pe)
	}

	seenView := map[string]bool{}
	for _, v := range x.Views {
		if v.Name == "" || seenView[v.Name] {
			return fail("view name %q is empty or listed twice", v.Name)
		}
		seenView[v.Name] = true
		view := PackageView{Name: v.Name, Kind: v.Kind, Reads: parseTokens(v.Reads)}
		if len(v.Layouts) == 0 {
			return fail("view %q has no layout", v.Name)
		}
		for _, l := range v.Layouts {
			lay, err := parseViewLayout(l.File, l.Audience, l.For, l.Requires, pf)
			if err != nil {
				return fail("view %q: %v", v.Name, err)
			}
			view.Layouts = append(view.Layouts, lay)
		}
		m.Views = append(m.Views, view)
	}

	for _, r := range x.Routes {
		if r.Kind == "" {
			return fail("route without a kind")
		}
		if !seenView[r.View] {
			return fail("route %q names view %q, which the package does not have", r.Kind, r.View)
		}
		pri := 0
		if r.Priority != "" {
			n, err := strconv.Atoi(r.Priority)
			if err != nil {
				return fail("route priority %q", r.Priority)
			}
			pri = n
		}
		region := r.Region
		if region == "" {
			region = "main"
		}
		m.Routes = append(m.Routes, PackageRoute{Kind: r.Kind, ID: r.ID, View: r.View, Region: region, Priority: pri})
	}

	if err := parseSounds(&m, pf); err != nil {
		return fail("%v", err)
	}

	// Files: the archive's own list, with the digests the archive holds.
	for _, name := range pf.names {
		sum := sha256.Sum256(pf.data[name])
		m.Files = append(m.Files, WPKFile{Path: name, Size: int64(len(pf.data[name])), SHA256: hex.EncodeToString(sum[:])})
	}

	entry, found, reason := selectEntry(m.Entries, host)
	switch {
	case found:
		m.Entry, m.Lang = entry.File, entry.Lang
	case len(m.Views) == 0:
		return fail("no entry runs and there are no layouts: %s", reason)
	default:
		m.EntryNotRun = reason
	}
	return m, nil
}

// parseEntry reads one <entry> (3.3.4). Its file must be in the archive; a missing entry file is a
// refused package.
func parseEntry(lang, file, requires, priority string, pf packageFiles) (PackageEntry, error) {
	pe := PackageEntry{Lang: lang, File: file, Requires: parseTokens(requires)}
	if lang != "lua" && lang != "js" {
		return pe, fmt.Errorf("entry %q: lang %q, want lua or js", file, lang)
	}
	if _, ok := pf.data[file]; !ok || file == "" {
		return pe, fmt.Errorf("entry file %q is not in the package", file)
	}
	if priority != "" {
		n, err := strconv.Atoi(priority)
		if err != nil {
			return pe, fmt.Errorf("entry %q: priority %q", file, priority)
		}
		pe.Priority = n
	}
	return pe, nil
}

// parseLibrary reads one <library> of an entry (3.3.10).
func parseLibrary(id, version, optional string, features []xmlLibFeature, pf packageFiles) (LibraryRequire, error) {
	lib := LibraryRequire{ID: id, Version: version}
	if id == "" {
		return lib, errors.New("library without an id")
	}
	if _, err := parseLibRange(version); err != nil {
		return lib, fmt.Errorf("library %q: %v", id, err)
	}
	opt, err := parseBool(optional)
	if err != nil {
		return lib, fmt.Errorf("library %q: optional %v", id, err)
	}
	lib.Optional = opt
	for _, f := range features {
		if f.Name == "" {
			return lib, fmt.Errorf("library %q: feature without a name", id)
		}
		fo, err := parseBool(f.Optional)
		if err != nil {
			return lib, fmt.Errorf("library %q feature %q: optional %v", id, f.Name, err)
		}
		lib.Features = append(lib.Features, LibraryFeature{Name: f.Name, Version: f.Version, Optional: fo})
	}
	return lib, nil
}

// parseViewLayout reads one <layout> of a view (3.3.3). The layout file must be in the package and
// must be a layout document of format 1 (3.2.2).
func parseViewLayout(file, audience, forClient, requires string, pf packageFiles) (PackageLayout, error) {
	lay := PackageLayout{File: file, Audience: audience, For: forClient, Requires: parseTokens(requires)}
	if lay.Audience == "" {
		lay.Audience = "all"
	}
	if lay.Audience != "all" && lay.Audience != "client" {
		return lay, fmt.Errorf("layout %q: audience %q, want all or client", file, audience)
	}
	if lay.Audience == "client" && forClient == "" {
		return lay, fmt.Errorf("layout %q: audience client needs for", file)
	}
	data, ok := pf.data[file]
	if !ok || file == "" {
		return lay, fmt.Errorf("layout file %q is not in the package", file)
	}
	if _, err := ParseLayout(data); err != nil {
		return lay, fmt.Errorf("layout %q: %v", file, err)
	}
	return lay, nil
}

// parseSounds reads sounds/map.xml when the package has one (3.3.16). A sound file that is not in the
// package is reported, not refused (3.3.16: the event falls back, 3.3.11).
func parseSounds(m *WPKManifest, pf packageFiles) error {
	data, ok := pf.data[soundMapName]
	if !ok {
		return nil
	}
	evs, err := ParseSoundMap(data)
	if err != nil {
		return fmt.Errorf("%s: %v", soundMapName, err)
	}
	for _, ev := range evs {
		if _, ok := pf.data[ev.File]; !ok {
			m.Reports = append(m.Reports, fmt.Sprintf("sound %s: file %s is not in the package", ev.Name, ev.File))
		}
	}
	m.Sounds = evs
	return nil
}

// selectEntry chooses the entry that runs (3.3.4): the entries whose language and tokens the client
// meets, then those whose required libraries resolve (3.3.10; optional libraries never block), then
// the lowest priority, ties to document order. It returns found false and a reason when none can run.
func selectEntry(entries []PackageEntry, host Host) (PackageEntry, bool, string) {
	missingLib := false
	var keep []PackageEntry
	for _, e := range entries {
		if !tokensMet([]string{e.Lang}, host.Langs) || !tokensMet(e.Requires, host.Tokens) {
			continue
		}
		ok := true
		for _, l := range e.Libraries {
			if l.Optional {
				continue
			}
			if host.Library == nil || !host.Library(l) {
				ok = false
				break
			}
		}
		if !ok {
			missingLib = true
			continue
		}
		keep = append(keep, e)
	}
	if len(keep) == 0 {
		if missingLib {
			return PackageEntry{}, false, "missing_library"
		}
		return PackageEntry{}, false, "not_implemented"
	}
	best := keep[0]
	for _, e := range keep[1:] {
		if e.Priority < best.Priority {
			best = e
		}
	}
	return best, true, ""
}
