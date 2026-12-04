// SPDX-License-Identifier: GPL-3.0-or-later

//go:build corpus

package mudlet

// The real-package corpus (docs/design/16-standard-library.md 2.9, layer 4; results in
// docs/design/21-package-corpus.md). Each package of testdata/corpus/packages.json is downloaded
// once into a cache outside the repository (pinned by sha256), installed through pkg/mpkg with
// consent answered yes, loaded into a fresh world Lua state with the pinned mudlet-lua, and driven
// by the synthetic session in testdata/corpus/session.txt. It records install errors, load-time and
// replay errors, calls to stubbed functions, likely-missing functions, the windows and Geyser
// objects made, whether the native window tree lays out at two head sizes, and limits hit.
//
//	make corpus                                  (or the go test line below)
//	go test -tags corpus -run TestCorpus -v -timeout 60m ./lang/lua/mudlet
//
// Environment: MUDLET_CORPUS=GUIFlex,MDK runs some packages; MUDLET_CORPUS_CACHE is the download
// cache (default <user cache>/waypointmu/mudlet-corpus); MUDLET_CORPUS_OUT is where results.json
// and results.md go (default the cache). -corpus.pin writes the sha256 of every download into the
// manifest (only for entries without one). Package content is untrusted: it runs only inside the
// sandboxed Lua state, never as a host script, and is never copied into the repository.

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"testing"
	"time"

	glua "github.com/itsnotyoutoday/gopher-lua"
	"github.com/itsnotyoutoday/waypointmu/core"
	"github.com/itsnotyoutoday/waypointmu/lang/lua"
	"github.com/itsnotyoutoday/waypointmu/pkg/mpkg"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
	"github.com/itsnotyoutoday/waypointmu/ui"
	"github.com/itsnotyoutoday/waypointmu/ui/wm"
	"github.com/itsnotyoutoday/waypointmu/vfs"
)

var corpusPin = flag.Bool("corpus.pin", false, "write the sha256 of downloads into testdata/corpus/packages.json where it is empty")

const corpusManifest = "testdata/corpus/packages.json"

type corpusEntry struct {
	Name    string `json:"name"`
	Version string `json:"version"`
	Kind    string `json:"kind"`
	URL     string `json:"url"`
	SHA256  string `json:"sha256"`
	Licence string `json:"licence"`
	Note    string `json:"note,omitempty"`
	// Drive is Lua run after the package loads, before the session: a library such as MDK makes
	// nothing by itself, so this builds its widgets (the package's own example code first). Each
	// chunk runs on its own, so one that fails does not stop the others.
	Drive []string `json:"drive,omitempty"`
}

type corpusList struct {
	Schema   int           `json:"schema"`
	Mudlet   string        `json:"mudlet"`
	Packages []corpusEntry `json:"packages"`
}

// counts is a message -> how many times.
type counts map[string]int

func (c counts) add(k string) { c[k]++ }

// top returns the n commonest keys as "key (count)".
func (c counts) top(n int) []string {
	keys := make([]string, 0, len(c))
	for k := range c {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if c[keys[i]] != c[keys[j]] {
			return c[keys[i]] > c[keys[j]]
		}
		return keys[i] < keys[j]
	})
	if n > 0 && len(keys) > n {
		keys = keys[:n]
	}
	out := make([]string, len(keys))
	for i, k := range keys {
		out[i] = fmt.Sprintf("%s (%d)", k, c[k])
	}
	return out
}

type corpusResult struct {
	Name        string  `json:"name"`
	Version     string  `json:"version"`
	Kind        string  `json:"kind"`
	Licence     string  `json:"licence"`
	LicenceSeen string  `json:"licence_seen,omitempty"` // licence files or config fields found in the archive
	SHA256      string  `json:"sha256"`
	Size        int     `json:"size"`
	InstalledAs string  `json:"installed_as,omitempty"`
	Holds       string  `json:"holds,omitempty"`
	Depends     string  `json:"depends,omitempty"`
	Status      string  `json:"status"`
	Seconds     float64 `json:"seconds"`

	InstallErr   string `json:"install_error,omitempty"`
	LoadErrors   counts `json:"load_errors,omitempty"`
	ReplayErrors counts `json:"replay_errors,omitempty"`
	Warnings     counts `json:"warnings,omitempty"`
	Stubs        counts `json:"stubs,omitempty"`    // calls to stubbed functions
	Missing      counts `json:"missing,omitempty"`  // likely-missing functions (a nil global or library field read just before a call error)
	Windows      counts `json:"windows,omitempty"`  // Mudlet windows by kind, after the replay
	Geyser       counts `json:"geyser,omitempty"`   // Geyser objects made, by the class whose constructor was called
	Owned        counts `json:"owned,omitempty"`    // what the package owns after the replay
	Layout       counts `json:"layout,omitempty"`   // layout errors
	LaidOut      counts `json:"laid_out,omitempty"` // nodes the layout solver placed, by head
	Hidden       counts `json:"hidden,omitempty"`   // windows the window manager hid, by head and reason
	Limits       counts `json:"limits,omitempty"`   // limits and budgets hit
	Sent         int    `json:"sent,omitempty"`     // lines the package sent to the game
}

// corpusHost is the spec harness's fake host with every log line classified as it arrives.
type corpusHost struct {
	*fakeHost
	onLog func(level lua.LogLevel, plugin, text string)
}

func (h *corpusHost) Log(level lua.LogLevel, plugin, text string) {
	h.fakeHost.Log(level, plugin, text)
	if h.onLog != nil {
		h.onLog(level, plugin, text)
	}
}

func corpusCache() string {
	if d := os.Getenv("MUDLET_CORPUS_CACHE"); d != "" {
		return d
	}
	d, err := os.UserCacheDir()
	if err != nil {
		d = os.TempDir()
	}
	return filepath.Join(d, "waypointmu", "mudlet-corpus")
}

// fetchCorpus returns the package file, from the cache or downloaded into it. The cache keeps
// files as <cache>/files/<sha256>/<file name>, so the name mpkg sees is the original's.
func fetchCorpus(e corpusEntry) (string, []byte, error) {
	u, err := url.Parse(e.URL)
	if err != nil {
		return "", nil, err
	}
	name := path.Base(u.Path)
	if un, err := url.PathUnescape(name); err == nil {
		name = un
	}
	root := filepath.Join(corpusCache(), "files")
	if e.SHA256 != "" {
		p := filepath.Join(root, e.SHA256, name)
		if b, err := os.ReadFile(p); err == nil && sumHex(b) == e.SHA256 {
			return p, b, nil
		}
	}
	cl := &http.Client{Timeout: 2 * time.Minute}
	resp, err := cl.Get(e.URL)
	if err != nil {
		return "", nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return "", nil, fmt.Errorf("GET %s: %s", e.URL, resp.Status)
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, mpkg.MaxArchive+1))
	if err != nil {
		return "", nil, err
	}
	if len(b) > mpkg.MaxArchive {
		return "", nil, fmt.Errorf("%s is larger than %d bytes", e.URL, mpkg.MaxArchive)
	}
	sum := sumHex(b)
	if e.SHA256 != "" && sum != e.SHA256 {
		return "", nil, fmt.Errorf("sha256 %s, the manifest pins %s (the file changed upstream)", sum, e.SHA256)
	}
	p := filepath.Join(root, sum, name)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		return "", nil, err
	}
	if err := os.WriteFile(p, b, 0o644); err != nil {
		return "", nil, err
	}
	return p, b, nil
}

func sumHex(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }

// session step
type step struct{ op, arg string }

func readSession(t *testing.T) []step {
	b, err := os.ReadFile("testdata/corpus/session.txt")
	if err != nil {
		t.Fatal(err)
	}
	var out []step
	for _, l := range strings.Split(string(b), "\n") {
		l = strings.TrimRight(l, "\r")
		if strings.TrimSpace(l) == "" || strings.HasPrefix(l, "#") {
			continue
		}
		op, arg, _ := strings.Cut(l, " ")
		out = append(out, step{op, arg})
	}
	return out
}

var sgrRE = regexp.MustCompile(`\x1b\[([0-9;]*)m`)

// ansiSpans turns text with SGR colour codes into spans (enough for the session file).
func ansiSpans(s string) []proto.Span {
	s = strings.ReplaceAll(s, `\e`, "\x1b")
	var out []proto.Span
	var fg, bg *proto.Color
	bold := false
	emit := func(text string) {
		if text == "" {
			return
		}
		out = append(out, proto.Span{S: text, Fg: fg, Bg: bg, B: bold})
	}
	pos := 0
	for _, m := range sgrRE.FindAllStringSubmatchIndex(s, -1) {
		emit(s[pos:m[0]])
		pos = m[1]
		ps := strings.Split(s[m[2]:m[3]], ";")
		for i := 0; i < len(ps); i++ {
			n, _ := strconv.Atoi(ps[i])
			switch {
			case n == 0:
				fg, bg, bold = nil, nil, false
			case n == 1:
				bold = true
			case n >= 30 && n <= 37:
				c := proto.Palette(uint8(n - 30))
				fg = &c
			case n >= 90 && n <= 97:
				c := proto.Palette(uint8(n - 90 + 8))
				fg = &c
			case n >= 40 && n <= 47:
				c := proto.Palette(uint8(n - 40))
				bg = &c
			case (n == 38 || n == 48) && i+2 < len(ps) && ps[i+1] == "5":
				v, _ := strconv.Atoi(ps[i+2])
				c := proto.Palette(uint8(v))
				if n == 38 {
					fg = &c
				} else {
					bg = &c
				}
				i += 2
			case (n == 38 || n == 48) && i+4 < len(ps) && ps[i+1] == "2":
				r, _ := strconv.Atoi(ps[i+2])
				g, _ := strconv.Atoi(ps[i+3])
				b, _ := strconv.Atoi(ps[i+4])
				c := proto.RGB(uint8(r), uint8(g), uint8(b))
				if n == 38 {
					fg = &c
				} else {
					bg = &c
				}
				i += 4
			}
		}
	}
	emit(s[pos:])
	return out
}

// geyserProbe counts Geyser objects by the class whose constructor a script called (the outermost
// call only: a Gauge's own labels are not counted).
const geyserProbe = `
__corpus_geyser = {}
local depth = 0
local unpack = unpack or table.unpack
local function wrap(cls, cname)
  local orig = rawget(cls, "new")
  if type(orig) ~= "function" then return end
  rawset(cls, "new", function(...)
    if depth == 0 then __corpus_geyser[cname] = (__corpus_geyser[cname] or 0) + 1 end
    depth = depth + 1
    local res = {pcall(orig, ...)}
    depth = depth - 1
    if not res[1] then error(res[2], 0) end
    return unpack(res, 2, table.maxn(res))
  end)
end
if type(Geyser) == "table" then
  for k, v in pairs(Geyser) do
    if type(k) == "string" and type(v) == "table" and k ~= "windowList" and k ~= "parent" and k ~= "windows" then
      wrap(v, "Geyser." .. k)
    end
  end
end
if type(Adjustable) == "table" and type(Adjustable.Container) == "table" then wrap(Adjustable.Container, "Adjustable.Container") end
`

var limitWords = []struct{ key, word string }{
	{"mudlet_max_windows", "mudlet_max_windows"}, {"mudlet_max_nodes", "mudlet_max_nodes"},
	{"mudlet_ui_rate", "mudlet_ui_rate"}, {"timeout", "wall-clock timeout"}, {"instructions", "instruction budget"},
	{"heap", "heap growth limit"}, {"nested", "nested too deep"}, {"stack", "stack overflow"},
	{"callstack", "callstack overflow"}, {"max timers", "too many timers"},
}

var numRE = regexp.MustCompile(`\b\d{4,}\b`)

// shortErr keeps the first line of an error, without long ids, for grouping.
func shortErr(s string) string {
	s, _, _ = strings.Cut(s, "\nstack traceback:")
	s, _, _ = strings.Cut(s, "\n")
	s = numRE.ReplaceAllString(s, "N")
	if len(s) > 220 {
		s = s[:217] + "..."
	}
	return strings.TrimSpace(s)
}

// runCorpusPackage installs, loads and replays one package in a fresh world.
func runCorpusPackage(t *testing.T, e corpusEntry, file string, data []byte, session []step) *corpusResult {
	r := &corpusResult{Name: e.Name, Version: e.Version, Kind: e.Kind, Licence: e.Licence, SHA256: sumHex(data), Size: len(data),
		LoadErrors: counts{}, ReplayErrors: counts{}, Warnings: counts{}, Stubs: counts{}, Missing: counts{}, Windows: counts{},
		Geyser: counts{}, Owned: counts{}, Layout: counts{}, LaidOut: counts{}, Hidden: counts{}, Limits: counts{}}
	start := time.Now()
	defer func() { r.Seconds = time.Since(start).Seconds() }()
	if a, err := mpkg.ReadArchive(filepath.Base(file), data); err == nil {
		r.LicenceSeen = licenceOf(a)
	}

	phase := "load"
	lastNil := ""
	h := &corpusHost{fakeHost: newFakeHost()}
	h.onLog = func(level lua.LogLevel, plugin, text string) {
		for _, w := range limitWords {
			if strings.Contains(text, w.word) {
				r.Limits.add(w.key)
			}
		}
		if level == lua.LogWarn {
			r.Warnings.add(shortErr(text))
			return
		}
		if level != lua.LogError {
			return
		}
		if (strings.Contains(text, "non-function object") || strings.Contains(text, "attempt to call a nil value")) && lastNil != "" {
			r.Missing.add(lastNil)
		}
		lastNil = ""
		switch phase {
		case "load":
			r.LoadErrors.add(shortErr(text))
		case "drive":
			r.ReplayErrors.add("drive: " + shortErr(text))
		default:
			r.ReplayErrors.add(shortErr(text))
		}
	}

	homeDir := filepath.Join(t.TempDir(), "profile")
	home, err := vfs.NewDir(homeDir, vfs.Options{Create: true})
	if err != nil {
		t.Fatal(err)
	}
	defer home.Close()
	loop := core.NewLoop(core.LoopOptions{})
	defer func() { _ = loop.Close() }()

	var m *Layer
	trees := ui.NewTrees(ui.Options{Events: uiSink{&m}})
	w, err := wm.New(wm.Options{Trees: trees, Session: "w"})
	if err != nil {
		t.Fatal(err)
	}
	// a 1600x900 GUI (8x16 cells) and an 80x24 terminal
	w.AttachHead(wm.HeadInfo{ID: "gui", Front: "gui", W: 200, H: 56})
	w.AttachHead(wm.HeadInfo{ID: "tui", Front: "tui", W: 80, H: 24})

	// a world's own limits (core defaults), with the loop's watchdog: what a player's world gets
	rt := lua.New(h, lua.Options{Clock: h.clock, Watchdog: loop.Watchdog()})
	defer rt.Close()
	data0 := t.TempDir()
	pm := mpkg.NewManager(mpkg.Options{DataDir: data0, MudletHome: func(string) string { return homeDir },
		Asker: yesAsker{}, Output: func(_, text string) {
			if strings.Contains(strings.ToLower(text), "error") || strings.Contains(text, "failed") {
				r.LoadErrors.add("mpkg: " + shortErr(text))
			}
		},
		Target: func(string) mpkg.Target { return m }})
	winW, winH := 1600, 900
	opts := Options{World: "w", Dir: testLib, Home: home, UI: func() *wm.WM { return w }, Packages: pm,
		WindowSize: func() (int, int) { return winW, winH }}
	// MUDLET_CORPUS_LIMITS=off measures what a package would make without the Mudlet UI limits
	// (=windows lifts only the window and node counts, keeping the change rate)
	switch os.Getenv("MUDLET_CORPUS_LIMITS") {
	case "off":
		opts.Limits = func() UILimits { return UILimits{MaxWindows: 1 << 30, MaxNodes: 1 << 30, Rate: 1 << 30} }
	case "windows":
		opts.Limits = func() UILimits { return UILimits{MaxWindows: 1 << 30, MaxNodes: 1 << 30} }
	}
	m = New(opts)
	if err := rt.Use(m); err != nil {
		t.Fatalf("mudlet layer: %v", err)
	}
	probe(t, rt, m, r, &lastNil)

	// install (consent answered yes) and load
	var installErr error
	pm.Install(mpkg.Request{World: "w", Arg: file}, func(msg string, err error) { installErr = err })
	recs := pm.List("w")
	if installErr != nil && len(recs) == 0 {
		// installed but with failing scripts ("parts of X did not work") is not an install
		// error: those scripts' errors are the load errors
		r.InstallErr = shortErr(installErr.Error())
	}
	if len(recs) > 0 {
		rec := recs[0]
		r.InstalledAs = rec.Name
		r.Depends = strings.TrimSpace(rec.Info["dependencies"])
		if a, err := mpkg.ReadFolder(rec.Path); err == nil {
			r.Holds = holds(a)
		}
	}
	h.advance(10 * time.Millisecond) // timers a package starts at load with no delay
	m.SyncUI()

	if len(e.Drive) > 0 {
		phase = "drive"
		for i, src := range e.Drive {
			_ = rt.Run(m.env, "corpus-drive", fmt.Sprintf("=corpus-drive %d", i+1), src)
		}
		h.advance(10 * time.Millisecond)
		m.SyncUI()
	}

	// replay
	phase = "replay"
	for _, s := range session {
		switch s.op {
		case "connect":
			rt.FireEventFor("w", "connect", nil, true)
		case "line":
			rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: s.arg}}}, true)
		case "prompt":
			rt.OnLine("w", proto.Line{Spans: []proto.Span{{S: s.arg}}, Prompt: true}, true)
		case "ansi":
			rt.OnLine("w", proto.Line{Spans: ansiSpans(s.arg)}, true)
		case "gmcp":
			pkg, js, _ := strings.Cut(s.arg, " ")
			rt.FireEventFor("w", "gmcp", proto.GmcpMsg{Session: "w", Package: pkg, Data: json.RawMessage(js)}, true)
		case "input":
			rt.OnInput("w", s.arg)
		case "advance":
			d, err := time.ParseDuration(s.arg)
			if err != nil {
				t.Fatalf("session: %v", err)
			}
			h.advance(d)
		case "resize":
			f := strings.Fields(s.arg)
			winW, _ = strconv.Atoi(f[0])
			winH, _ = strconv.Atoi(f[1])
			m.Resized()
		default:
			t.Fatalf("session: unknown step %q", s.op)
		}
		h.advance(250 * time.Millisecond)
	}
	m.SyncUI()
	r.Sent = len(h.sent)

	// what it made
	for _, mw := range m.ws.wins {
		r.Windows.add(mw.kind)
	}
	if n := len(m.ws.toolbars); n > 0 {
		r.Windows["toolbar"] = n
	}
	if g, ok := m.env.RawGetString("__corpus_geyser").(*glua.LTable); ok {
		g.ForEach(func(k, v glua.LValue) {
			if n, ok := v.(glua.LNumber); ok {
				r.Geyser[k.String()] = int(n)
			}
		})
	}
	if r.InstalledAs != "" {
		for k, v := range m.Owned(mpkg.OwnerOf(r.InstalledAs)) {
			r.Owned[k] = v
		}
	}

	// the native window tree, laid out at both heads
	for _, head := range []string{"gui", "tui"} {
		a, views, _, err := w.Views(head)
		if err != nil {
			r.Layout.add(head + ": " + shortErr(err.Error()))
			continue
		}
		for _, p := range a.Windows {
			if p.Hidden && p.Reason != "" && p.Reason != "other-screen" {
				r.Hidden.add(head + " " + p.Reason)
			}
		}
		for _, v := range views {
			res, err := ui.Solve(v.Root, v.Box.W, v.Box.H, ui.Metrics{}, head)
			if err != nil {
				r.Layout.add(head + " " + v.Window + ": " + shortErr(err.Error()))
				continue
			}
			r.LaidOut[head] += len(res)
		}
		if head == "tui" {
			if _, err := w.RenderCells(head); err != nil {
				r.Layout.add("tui render: " + shortErr(err.Error()))
			}
		}
	}
	r.Status = corpusStatus(r)
	// every log line in full (tracebacks included), for looking into a failure
	logDir := filepath.Join(corpusOut(), "logs")
	if err := os.MkdirAll(logDir, 0o755); err == nil {
		_ = os.WriteFile(filepath.Join(logDir, safeFileName(e.Name)+".log"), []byte(strings.Join(h.logs, "\n")+"\n"), 0o644)
	}
	return r
}

// probe instruments the state: stub calls are counted, nil reads of globals and library fields are
// remembered (an error "attempt to call a non-function object" right after one names the likely
// missing function), and Geyser constructors are counted.
func probe(t *testing.T, rt *lua.Runtime, m *Layer, r *corpusResult, lastNil *string) {
	L := m.L
	for name := range m.stubs {
		tbl, key := m.env, name
		if tn, rest, ok := strings.Cut(name, "."); ok {
			tbl, _ = m.env.RawGetString(tn).(*glua.LTable)
			key = rest
		}
		if tbl == nil {
			continue
		}
		orig, ok := tbl.RawGetString(key).(*glua.LFunction)
		if !ok {
			continue
		}
		n := name
		tbl.RawSetString(key, L.NewFunction(func(L *glua.LState) int {
			r.Stubs.add(n)
			top := L.GetTop()
			L.Push(orig)
			for i := 1; i <= top; i++ {
				L.Push(L.Get(i))
			}
			L.Call(top, glua.MultRet)
			return L.GetTop() - top
		}))
	}
	watch := func(tbl *glua.LTable, prefix string) {
		if os.Getenv("MUDLET_CORPUS_WATCH") == "0" || L.GetMetatable(tbl) != glua.LNil {
			return
		}
		mt := L.NewTable()
		mt.RawSetString("__index", L.NewFunction(func(L *glua.LState) int {
			if k, ok := L.Get(2).(glua.LString); ok {
				*lastNil = prefix + string(k)
			}
			L.Push(glua.LNil)
			return 1
		}))
		L.SetMetatable(tbl, mt)
	}
	for _, lib := range []string{"string", "table", "math", "os", "io", "debug", "utf8", "lfs", "coroutine", "yajl", "rex", "bit32", "db"} {
		if tbl, ok := m.env.RawGetString(lib).(*glua.LTable); ok {
			watch(tbl, lib+".")
		}
	}
	if err := rt.Run(m.env, "corpus-probe", "=corpus-probe", geyserProbe); err != nil {
		t.Fatalf("probe: %v", err)
	}
	watch(m.env, "")
}

// holds counts the items in a package's documents.
func holds(a *mpkg.Archive) string {
	c := map[string]int{}
	for _, d := range a.Docs {
		for k, v := range d.Count() {
			c[k] += v
		}
	}
	var parts []string
	for _, k := range []string{mpkg.KindTrigger, mpkg.KindAlias, mpkg.KindTimer, mpkg.KindScript, mpkg.KindKey, mpkg.KindAction} {
		if c[k] > 0 {
			parts = append(parts, fmt.Sprintf("%d %s", c[k], k))
		}
	}
	lua := 0
	for p := range a.Files {
		if strings.HasSuffix(strings.ToLower(p), ".lua") && p != "config.lua" {
			lua++
		}
	}
	if lua > 0 {
		parts = append(parts, fmt.Sprintf("%d .lua files", lua))
	}
	return strings.Join(parts, ", ")
}

// licenceOf lists licence files and licence-like config fields in an archive.
func licenceOf(a *mpkg.Archive) string {
	var seen []string
	for p, b := range a.Files {
		base := strings.ToLower(path.Base(p))
		if strings.HasPrefix(base, "licen") || strings.HasPrefix(base, "copying") {
			first := strings.TrimSpace(string(b))
			first, _, _ = strings.Cut(first, "\n")
			if len(first) > 80 {
				first = first[:80]
			}
			seen = append(seen, p+": "+first)
		}
	}
	for _, k := range []string{"license", "licence"} {
		if v := strings.TrimSpace(a.Info[k]); v != "" {
			seen = append(seen, "config "+k+": "+v)
		}
	}
	sort.Strings(seen)
	return strings.Join(seen, "; ")
}

// status: broken when it did not install, a script failed while loading, or a limit was hit;
// works with warnings when it loaded but raised errors while playing, called stubs or logged
// warnings, or the window manager could not lay it out; works otherwise.
func corpusStatus(r *corpusResult) string {
	switch {
	case r.InstallErr != "" || len(r.LoadErrors) > 0 || len(r.Limits) > 0:
		return "broken"
	case len(r.ReplayErrors) > 0 || len(r.Stubs) > 0 || len(r.Warnings) > 0 || len(r.Layout) > 0 || len(r.Missing) > 0:
		return "works with warnings"
	}
	return "works"
}

func TestCorpus(t *testing.T) {
	b, err := os.ReadFile(corpusManifest)
	if err != nil {
		t.Fatal(err)
	}
	var list corpusList
	if err := json.Unmarshal(b, &list); err != nil {
		t.Fatal(err)
	}
	keep := map[string]bool{}
	for _, n := range strings.Split(os.Getenv("MUDLET_CORPUS"), ",") {
		if n = strings.TrimSpace(n); n != "" {
			keep[strings.ToLower(n)] = true
		}
	}
	session := readSession(t)
	var results []*corpusResult
	pinned := false
	for i, e := range list.Packages {
		if len(keep) > 0 && !keep[strings.ToLower(e.Name)] {
			continue
		}
		file, data, err := fetchCorpus(e)
		if err != nil {
			results = append(results, &corpusResult{Name: e.Name, Version: e.Version, Kind: e.Kind, Licence: e.Licence,
				Status: "broken", InstallErr: "download: " + shortErr(err.Error())})
			continue
		}
		if e.SHA256 == "" && *corpusPin {
			list.Packages[i].SHA256 = sumHex(data)
			pinned = true
		}
		res := runPackageSafe(t, e, file, data, session)
		t.Logf("%-45s %-20s %5.1fs  load %d, replay %d, stubs %d, windows %d", e.Name, res.Status, res.Seconds,
			sum(res.LoadErrors), sum(res.ReplayErrors), sum(res.Stubs), sum(res.Windows))
		results = append(results, res)
	}
	if pinned {
		var out bytes.Buffer
		enc := json.NewEncoder(&out)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", " ")
		_ = enc.Encode(list)
		if err := os.WriteFile(corpusManifest, out.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	dir := corpusOut()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	js, _ := json.MarshalIndent(results, "", " ")
	if err := os.WriteFile(filepath.Join(dir, "results.json"), js, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "results.md"), []byte(corpusMarkdown(results)), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Logf("results: %s", filepath.Join(dir, "results.md"))
}

// corpusOut is where results.json, results.md and logs/ go ($MUDLET_CORPUS_OUT, else the cache).
func corpusOut() string {
	if d := os.Getenv("MUDLET_CORPUS_OUT"); d != "" {
		return d
	}
	return corpusCache()
}

var unsafeName = regexp.MustCompile(`[^A-Za-z0-9._-]+`)

func safeFileName(s string) string { return unsafeName.ReplaceAllString(s, "_") }

// runPackageSafe turns a panic in one package's run into a broken result.
func runPackageSafe(t *testing.T, e corpusEntry, file string, data []byte, session []step) (r *corpusResult) {
	defer func() {
		if p := recover(); p != nil {
			r = &corpusResult{Name: e.Name, Version: e.Version, Kind: e.Kind, Licence: e.Licence, Status: "broken",
				InstallErr: "harness panic: " + shortErr(fmt.Sprint(p))}
		}
	}()
	return runCorpusPackage(t, e, file, data, session)
}

func sum(c counts) int {
	n := 0
	for _, v := range c {
		n += v
	}
	return n
}

// corpusMarkdown is the per-package table and the aggregate rankings.
func corpusMarkdown(rs []*corpusResult) string {
	var b bytes.Buffer
	fmt.Fprintf(&b, "| Package | Version | Licence | Status | Top errors | Stubbed functions called |\n|---|---|---|---|---|---|\n")
	esc := func(s string) string { return strings.ReplaceAll(strings.ReplaceAll(s, "|", "\\|"), "\n", " ") }
	for _, r := range rs {
		var errs []string
		if r.InstallErr != "" {
			errs = append(errs, "install: "+r.InstallErr)
		}
		for _, e := range r.LoadErrors.top(2) {
			errs = append(errs, "load: "+e)
		}
		for _, e := range r.ReplayErrors.top(2) {
			errs = append(errs, "replay: "+e)
		}
		for _, e := range r.Limits.top(0) {
			errs = append(errs, "limit: "+e)
		}
		fmt.Fprintf(&b, "| %s | %s | %s | %s | %s | %s |\n", esc(r.Name), esc(r.Version), esc(r.Licence), r.Status,
			esc(strings.Join(errs, "; ")), esc(strings.Join(r.Stubs.top(5), ", ")))
	}
	agg := func(title string, get func(*corpusResult) counts) {
		tot, pkgs := counts{}, counts{}
		for _, r := range rs {
			for k, v := range get(r) {
				tot[k] += v
				pkgs[k]++
			}
		}
		fmt.Fprintf(&b, "\n### %s\n\n| What | Packages | Calls or hits |\n|---|---|---|\n", title)
		keys := make([]string, 0, len(tot))
		for k := range tot {
			keys = append(keys, k)
		}
		sort.Slice(keys, func(i, j int) bool {
			if pkgs[keys[i]] != pkgs[keys[j]] {
				return pkgs[keys[i]] > pkgs[keys[j]]
			}
			return tot[keys[i]] > tot[keys[j]]
		})
		for _, k := range keys {
			fmt.Fprintf(&b, "| %s | %d | %d |\n", esc(k), pkgs[k], tot[k])
		}
	}
	agg("Stubbed functions called", func(r *corpusResult) counts { return r.Stubs })
	agg("Likely missing functions", func(r *corpusResult) counts { return r.Missing })
	agg("Load errors", func(r *corpusResult) counts { return r.LoadErrors })
	agg("Replay errors", func(r *corpusResult) counts { return r.ReplayErrors })
	agg("Warnings", func(r *corpusResult) counts { return r.Warnings })
	agg("Limits", func(r *corpusResult) counts { return r.Limits })
	agg("Layout errors", func(r *corpusResult) counts { return r.Layout })
	agg("Hidden windows", func(r *corpusResult) counts { return r.Hidden })
	agg("Windows made", func(r *corpusResult) counts { return r.Windows })
	agg("Geyser classes used", func(r *corpusResult) counts { return r.Geyser })
	return b.String()
}
