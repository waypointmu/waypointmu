// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// libs.go: script libraries live outside the binary (waypointmu ruling R6). The client needs the
// same libraries as wpmu and shares its library folder, ~/.wpmu/libs (recorded in
// ~/.wpmu/libs.lock), so a library either program downloaded serves both. Each is a signed
// release of waypointmu-libs listed in the WaypointMU registry; waypointmu/pkg checks the registry
// signature and the sha256 before it installs one.
//
// The first start with a library missing shows the window's library dialog (wpmu's first-run
// prompt): a notice of what would be downloaded, with consent to download, not a licence
// agreement. "Not now" is remembered in ~/.wpmu/libs.declined, the file wpmu uses, so neither
// program asks again on every start; Help > Libraries and /fetch_libs still offer it.
//
// No environment variable is needed. For development, $TFLIBDIR (tf-lib) and $WPMU_SCRIPTLIBS
// (a waypointmu-libs checkout) are looked at first, as wpmu does.

import (
	"context"
	"errors"
	"fmt"
	"github.com/waypointmu/waypointmu/lang/tf/boot"
	"github.com/waypointmu/waypointmu/ledger"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/pkg"
)

// mudletLuaID is Mudlet's Lua library (lua_mode=mudlet).
const mudletLuaID = "mudlet-lua"

// libNeeds are the libraries the client works with, as wpmu's (tf-lib first): the TinyFugue
// library and cairn-tf, needed at start, and the on-demand ones (pkg.Need.OnDemand; waypointmu
// docs/design/25 4.5), fetched only when a feature first needs them, never offered at start:
// mudlet-lua when a Mudlet
// package chooses it (mpkg's lualib.go, through libsHost) or a world in Mudlet mode starts its Lua
// (mudlet.go offerMudletLua). The boot manages every one: /lib list, /lib install, the update
// check of the installed ones and the decisions Preferences shows.
var libNeeds = []pkg.Need{
	{ID: "tf-lib", Range: "^5.0.8"},
	{ID: boot.LibID, Range: "^0.1.3"},                  // cairn-tf: WaypointMU's TF library, the boot layer (boot.go); 0.1.2: /lconnect, /rconnect; 0.1.3: /addworld and /listworlds open the World manager (cairn-worlds.tf)
	{ID: mudletLuaID, Range: "^5.1.2", OnDemand: true}, // 5.1.2: Mudlet 5.1.2 with its translations
	// help: the help topics (helppkg.go). A floor, never a ceiling: the first help that documents every command of this client.
	{ID: HelpLibID, Range: ">=" + HelpMinVersion},
}

// startNeeds are the libNeeds the start-up offers (the Libraries dialog at start, Download).
func startNeeds() []pkg.Need {
	var out []pkg.Need
	for _, n := range libNeeds {
		if !n.OnDemand {
			out = append(out, n)
		}
	}
	return out
}

// libOfferHook, when set, answers on-demand offers and registry look-ups instead of the boot
// (tests: no registry, no questions). Production leaves it nil.
var libOfferHook func(id string) string

// offerLib asks for an on-demand library a feature needs now (boot.Offer): done gets one of the
// boot's Offer results on the loop; "ok" and "installed" mean it is usable.
func (e *Engine) offerLib(id, why string, done func(result string)) {
	if libOfferHook != nil {
		done(libOfferHook(id))
		return
	}
	if e.boot == nil || e.safeMode() {
		done(boot.OfferDeferred)
		return
	}
	e.boot.Offer(id, why, done)
}

// libsHost is the package manager's library store (mpkg.Libraries): the boot's, with the client's
// own idea of what is usable (the development overrides, $WPMU_MUDLET_LUA).
type libsHost struct{ e *Engine }

func (h libsHost) Usable(id string) bool {
	if id == mudletLuaID {
		_, ok := h.e.mudletLuaDir()
		return ok
	}
	_, ok := h.e.scriptLib(id)
	return ok
}

func (h libsHost) Lookup(id string, done func(m pkg.Missing, err error)) {
	if libOfferHook != nil || h.e.boot == nil {
		done(pkg.Missing{}, errors.New("the library registry is not available here"))
		return
	}
	h.e.boot.Lookup(id, done)
}

func (h libsHost) Fetch(m pkg.Missing, done func(f pkg.Found, err error)) {
	if libOfferHook != nil || h.e.boot == nil {
		done(pkg.Found{}, errors.New("the library registry is not available here"))
		return
	}
	h.e.boot.Fetch(m, done)
}

func (h libsHost) Offer(id, why string, done func(result string)) { h.e.offerLib(id, why, done) }

func (h libsHost) Interactive() bool { return h.e.boot == nil || h.e.boot.Interactive() }

// libProbe is the file that marks a folder as the library.
func libProbe(id string) string {
	switch id {
	case "tf-lib":
		return "stdlib.tf"
	case mudletLuaID:
		return filepath.Join("lua", "LuaGlobal.lua")
	case boot.LibID:
		return boot.Common
	case HelpLibID:
		return helpProbe
	}
	return id + ".js"
}

// withheld are the libraries this program never fetches, installs or loads: TinyFugue's library
// is GPL, which a phone app cannot carry (docs/design/phones).
func (e *Engine) withheld() []string {
	if e.phone() {
		return []string{"tf-lib"}
	}
	return nil
}

// needs are libNeeds without the withheld ones.
func (e *Engine) needs() []pkg.Need {
	return slices.DeleteFunc(slices.Clone(libNeeds), func(n pkg.Need) bool { return pkg.IsWithheld(e.withheld(), n.ID) })
}

// libStore is newLibs as this program installs into it.
func (e *Engine) libStore() *pkg.Libs {
	l := newLibs(e.data, e.o.Version)
	l.Withheld = e.withheld()
	return l
}

// newLibs is the library store in the data folder.
func newLibs(data, version string) *pkg.Libs {
	return &pkg.Libs{Home: data, Layers: paths.System().SystemShares()}
}

// devLib is a library in $WPMU_SCRIPTLIBS: <dir>/<id> or a waypointmu-libs checkout's <dir>/<id>/files.
// Developer mode only (waypointmu pkg/developer.go).
func devLib(data, id, probe string) (string, bool) {
	d := pkg.Override(data, "WPMU_SCRIPTLIBS")
	if d == "" {
		return "", false
	}
	for _, c := range []string{filepath.Join(d, id), filepath.Join(d, id, "files")} {
		if fileExists(filepath.Join(c, probe)) {
			return c, true
		}
	}
	return "", false
}

// needKnown reports whether id is a library the client uses.
func needKnown(id string) bool {
	for _, n := range libNeeds {
		if n.ID == id {
			return true
		}
	}
	return false
}

// needFor is the client's need for a library (any version for one it does not list).
func needFor(id string) pkg.Need {
	for _, n := range libNeeds {
		if n.ID == id {
			return n
		}
	}
	return pkg.Need{ID: id, Range: "*"}
}

// findLib finds an installed library by id: the development overrides, then ~/.wpmu/libs (a
// version the client's range allows first, else any installed version).
func findLib(data, id string) (string, bool) {
	if d, ok := findLibIn(data, id, needFor(id)); ok {
		return d, true
	}
	return findLibIn(data, id, pkg.Need{ID: id, Range: "*"})
}

// findLibIn is findLib for the versions need allows. The development overrides always count.
func findLibIn(data, id string, need pkg.Need) (string, bool) {
	probe := libProbe(id)
	if id == "tf-lib" {
		if d := pkg.Override(data, "TFLIBDIR"); d != "" {
			return d, true
		}
	}
	if d, ok := devLib(data, id, probe); ok {
		return d, true
	}
	if f, ok := newLibs(data, "").Find(need); ok && fileExists(filepath.Join(f.Dir, probe)) {
		return f.Dir, true
	}
	return "", false
}

// FindTFLib returns the tf library folder (holding stdlib.tf) of a data folder, or "" when none is installed.
func FindTFLib(data string) string {
	d, _ := findLib(data, "tf-lib")
	return d
}

// scriptLib finds an installed script library by id (its folder holds <id>.js): an extension's
// development folder when one is set (Preferences > Extensions, /extensions dev), else findLib.
func (e *Engine) scriptLib(id string) (string, bool) {
	if e.safeMode() {
		return "", false // safe mode: no libraries
	}
	if d, ok := e.devLib(id); ok {
		return d, true
	}
	return findLib(e.data, id)
}

// ---- the window's library dialog ----

// LibInfo is one library to download (frontend contract: LibInfo).
type LibInfo struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	Size    int64  `json:"size"`
	Licence string `json:"licence"`
	URL     string `json:"url"`
}

// LibStatus is what the library dialog shows (frontend contract: LibStatus).
type LibStatus struct {
	Missing  []LibInfo `json:"missing"`  // what would be downloaded
	Absent   []string  `json:"absent"`   // ids not installed (including any the registry does not carry)
	Declined bool      `json:"declined"` // "Not now" was chosen at a first-run prompt (here or in wpmu)
	Cairn    bool      `json:"cairn"`    // cairn-tf, the boot layer, is missing (the start-up offers it here; it offers the rest)
	Error    string    `json:"error,omitempty"`
}

// missingNeeds are the start needs with no installed version the client's range allows (an older
// one still serves until the newer is downloaded): what the Libraries dialog offers. On-demand
// libraries are offered when their feature needs them, or fetched by name with /fetch_libs.
func (e *Engine) missingNeeds() []pkg.Need { return e.missingOf(pkg.StartNeeds(e.needs())) }

// missingOf are the needs with no installed version in range.
func (e *Engine) missingOf(needs []pkg.Need) []pkg.Need {
	var out []pkg.Need
	for _, n := range needs {
		if _, ok := findLibIn(e.data, n.ID, n); !ok {
			out = append(out, n)
		}
	}
	return out
}

func declinedFile(data string) string { return filepath.Join(data, "libs.declined") }

// resolveMissing asks the registry for each missing library: one it does not carry is skipped.
func (e *Engine) resolveMissing(ctx context.Context, needs []pkg.Need) ([]pkg.Missing, error) {
	l := e.libStore()
	var miss []pkg.Missing
	for _, n := range needs {
		m, err := l.Resolve(ctx, []pkg.Need{n})
		if errors.Is(err, pkg.ErrNotFound) {
			continue
		}
		if err != nil {
			return miss, err
		}
		miss = append(miss, m...)
	}
	return miss, nil
}

// LibraryStatus reports the libraries that are not installed and what downloading them means
// (the registry is asked when one is missing: this may take a few seconds). Not on the loop.
func (e *Engine) LibraryStatus() LibStatus {
	st := LibStatus{Missing: []LibInfo{}, Absent: []string{}}
	st.Declined = e.ledger().Lib(boot.LibID).Decision == ledger.Declined
	if !e.ledger().Exists() {
		if _, err := os.Stat(declinedFile(e.data)); err == nil {
			st.Declined = true // "Not now" from before the decisions file
		}
	}
	needs := e.missingNeeds()
	for _, n := range needs {
		st.Cairn = st.Cairn || n.ID == boot.LibID
	}
	if len(needs) == 0 {
		return st
	}
	for _, n := range needs {
		st.Absent = append(st.Absent, n.ID)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	miss, err := e.resolveMissing(ctx, needs)
	if err != nil {
		st.Error = "cannot reach the library registry: " + err.Error()
	}
	for _, m := range miss {
		st.Missing = append(st.Missing, LibInfo{ID: m.Need.ID, Version: m.Release.Version, Size: m.Release.Size, Licence: m.Release.Licence, URL: m.Release.URL})
	}
	return st
}

// DeclineLibraries records "Not now" for the missing libraries in the decisions file both clients
// share (~/.wpmu/state.json): neither program asks about them at start again.
func (e *Engine) DeclineLibraries() error {
	now := time.Now().Unix()
	for _, n := range e.missingNeeds() {
		if err := e.ledger().SetLib(n.ID, func(l *ledger.Lib) { l.Decision, l.LastOffered = ledger.Declined, now }); err != nil {
			return err
		}
	}
	_ = e.Do(func() { e.boot.Poll() })
	return nil
}

// FetchLibraries downloads and installs the missing start libraries, then uses them at once: TF's
// library is loaded. Not on the loop; it returns one
// line per library.
func (e *Engine) FetchLibraries() ([]string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Minute)
	defer cancel()
	done, err := e.fetchMissing(ctx)
	_ = e.Do(func() {
		for _, d := range done {
			e.echo("% " + d + ".")
		}
		if err != nil {
			e.echo("% libraries: " + err.Error())
		}
		e.useNewLibraries()
	})
	return done, err
}

func (e *Engine) fetchMissing(ctx context.Context) ([]string, error) {
	return e.fetchNeeds(ctx, e.missingNeeds())
}

// fetchNeeds downloads and installs needs (consent given: the dialog's Download, /fetch_libs).
func (e *Engine) fetchNeeds(ctx context.Context, needs []pkg.Need) ([]string, error) {
	l := e.libStore()
	miss, err := e.resolveMissing(ctx, needs)
	if err != nil {
		return nil, err
	}
	var done []string
	for _, m := range miss {
		f, err := l.Install(ctx, m)
		if err != nil {
			return done, fmt.Errorf("%s: %w", m.Need.ID, err)
		}
		done = append(done, fmt.Sprintf("Installed %s %s (%s) in %s", f.ID, f.Version, m.Release.Licence, f.Dir))
	}
	for _, n := range needs {
		found := false
		for _, m := range miss {
			found = found || m.Need.ID == n.ID
		}
		if !found {
			done = append(done, "Nothing for "+n.ID+": not in the registry yet")
		}
	}
	return done, nil
}

// useNewLibraries loads what was just installed (on the loop): TF's library when none was loaded.
func (e *Engine) useNewLibraries() {
	if e.libDir == "" {
		if dir := FindTFLib(e.data); dir != "" {
			e.useTFLib(dir)
			e.loadStdlib(dir)
		}
	}
}

// useTFLib makes dir TinyFugue's library folder. A person's own files of the library (~/.wpmu/lib/tf-lib/)
// are looked for before the installed ones, file by file; %TFLIBDIR stays the installed library.
func (e *Engine) useTFLib(dir string) {
	if pkg.IsWithheld(e.withheld(), "tf-lib") {
		return // one that is on the device by some other way is not loaded either
	}
	l := e.libStore()
	search := []string{dir}
	if f, ok := l.Find(pkg.Need{ID: "tf-lib", Range: "*"}); ok && f.Dir == dir {
		// the library's local.tf is the user's own, normally absent (stdlib.tf loads it): provide it
		// empty in a library installed in the user's own account, as wpmu does; never in $TFLIBDIR,
		// an administrator's or a packaged copy
		if f.Layer == paths.LayerUser {
			if lt := filepath.Join(dir, "local.tf"); !fileExists(lt) {
				_ = os.WriteFile(lt, nil, 0o644)
			}
		}
		search = l.SearchDirs("tf-lib", f)
		e.libFound, e.libShadows = f, l.Shadowed("tf-lib", f)
	}
	e.libDir = dir
	e.in.LibDirs = append(search, e.in.LibDirs...)
	e.in.LibHome = dir
	e.in.SetVar("TFLIBDIR", dir)
	e.in.SetVar("TFHELP", filepath.Join(dir, "tf-help"))
}

func (e *Engine) loadStdlib(dir string) {
	if pkg.IsWithheld(e.withheld(), "tf-lib") {
		return
	}
	std := filepath.Join(dir, "stdlib.tf")
	if _, err := os.Stat(std); err == nil {
		e.echo("% Loading commands from " + std + ".")
		if err := e.in.LoadFile(std); err != nil {
			e.echo("% " + err.Error())
		}
	}
}

// cmdFetchLibs is /fetch_libs [--all | <id>...]: download the missing start libraries, or the
// named ones, or all (on a network worker; the result is reported on the loop) and use them at once.
func (e *Engine) cmdFetchLibs(args string) {
	all := false
	var named []pkg.Need
	for _, a := range strings.Fields(args) {
		switch {
		case a == "--all" || a == "-a":
			all = true
		case needKnown(a):
			named = append(named, needFor(a))
		default:
			e.echo("% Usage: /fetch_libs [--all | <library>...]  (no library: what the client needs to start, tf-lib and cairn-tf)")
			return
		}
	}
	needs := e.missingNeeds()
	switch {
	case all:
		needs = e.missingOf(e.needs())
	case len(named) > 0:
		needs = e.missingOf(named)
	}
	e.echo("% Looking for missing libraries in the WaypointMU registry...")
	o := e.org // the results show where /fetch_libs was typed
	core.Async(e.loop, srcNet, func(ctx context.Context) ([]string, error) {
		ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
		defer cancel()
		return e.fetchNeeds(ctx, needs)
	}, func(done []string, err error) {
		old := e.org
		e.org = o
		defer func() { e.org = old }()
		for _, d := range done {
			e.echo("% " + d + ".")
		}
		switch {
		case err != nil:
			e.echo("% /fetch_libs: " + err.Error())
		case len(done) == 0:
			e.echo("% Every library is installed.")
		}
		e.useNewLibraries()
		e.afterTask()
	})
}
