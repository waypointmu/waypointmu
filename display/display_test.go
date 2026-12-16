// SPDX-License-Identifier: GPL-3.0-or-later

package display

import (
	"bytes"
	"math"
	"math/rand"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

var t0 = time.Date(2026, 12, 2, 12, 0, 0, 0, time.UTC)

func newProber(t *testing.T, mux string) (*Prober, *core.FakeClock, *bytes.Buffer) {
	t.Helper()
	clk := core.NewFakeClock(t0)
	p := NewProber(ProbeOptions{Clock: clk, Mux: mux})
	var w bytes.Buffer
	if err := p.Start(&w); err != nil {
		t.Fatal(err)
	}
	return p, clk, &w
}

func TestQueriesEndWithDA1AndTmuxWrapsKitty(t *testing.T) {
	q := string(Queries("none"))
	if !strings.HasSuffix(q, "\x1b[c") {
		t.Fatalf("batch must end with DA1: %q", q[len(q)-8:])
	}
	if !strings.Contains(q, "\x1b_Gi=31,") || strings.Contains(q, "tmux;") {
		t.Fatal("plain batch should carry a bare kitty query")
	}
	tq := string(Queries("tmux"))
	if !strings.Contains(tq, "\x1bPtmux;\x1b\x1b_Gi=31,") {
		t.Fatal("inside tmux the kitty query must be wrapped in passthrough with ESC doubled")
	}
}

// Replies as real terminals send them.
var terminals = []struct {
	name    string
	replies string
	check   func(t *testing.T, r ProbeResult)
}{
	{"xterm", "\x1bP>|XTerm(388)\x1b\\\x1bP0+r524742\x1b\\\x1bP0+r5463\x1b\\\x1bP1$r0;38:2::1:2:3m\x1b\\" +
		"\x1b[?2026;0$y\x1b[?1004;2$y\x1b[?2004;2$y\x1b[?2031;0$y\x1b[?1016;2$y" +
		"\x1b]10;rgb:0000/0000/0000\x1b\\\x1b]11;rgb:ffff/ffff/ffff\x1b\\\x1b[6;17;8t\x1b[?64;1;2;4;6;9;15;16;17;18;21;22;28c",
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "XTerm" || r.TermVersion != "388" || !r.Truecolor || !r.Sixel || r.Kitty {
				t.Errorf("xterm: %+v", r)
			}
			if r.Modes[2026] || !r.Modes[1004] || !r.Modes[1016] || r.CellW != 8 || r.CellH != 17 || IsDark(r.BG) {
				t.Errorf("xterm modes/cell/bg: %+v", r)
			}
		}},
	{"kitty", "\x1bP>|kitty(0.35.2)\x1b\\\x1bP1+r524742=382F382F38\x1b\\\x1bP1$r0;38:2:1:2:3m\x1b\\\x1b_Gi=31;OK\x1b\\" +
		"\x1b[?2026;2$y\x1b[?1004;2$y\x1b]11;rgb:1e1e/1e1e/2e2e\x1b\\\x1b[?1u\x1b[?62;c",
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "kitty" || r.TermVersion != "0.35.2" || !r.Truecolor || !r.Kitty || r.Sixel {
				t.Errorf("kitty: %+v", r)
			}
			if !r.Modes[2026] || !r.KittyKeyboard || r.KittyKeys != 1 || !IsDark(r.BG) || r.BG != (RGB{0x1e, 0x1e, 0x2e}) {
				t.Errorf("kitty modes/bg: %+v", r)
			}
		}},
	{"wezterm", "\x1bP>|WezTerm 20240203-110809-5046fc22\x1b\\\x1bP1+r524742=382F382F38\x1b\\\x1b_Gi=31;OK\x1b\\\x1b[?65;4;6;18;22c",
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "WezTerm" || r.TermVersion != "20240203-110809-5046fc22" || !r.Kitty || !r.Sixel || !r.Truecolor {
				t.Errorf("wezterm: %+v", r)
			}
		}},
	{"iterm2", "\x1bP>|iTerm2 3.5.0\x1b\\\x1bP1$r38:2:1:2:3m\x1b\\\x1b]11;rgb:0000/0000/0000\x07\x1b[?62;4c",
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "iTerm2" || !r.Truecolor || !r.Sixel || !r.HaveBG {
				t.Errorf("iterm2: %+v", r)
			}
		}},
	{"tmux", "\x1bP>|tmux 3.5a\x1b\\\x1bP1+r5463=\x1b\\\x1b[?1;2c",
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "tmux" || r.TermVersion != "3.5a" || !r.Truecolor || r.Sixel || r.Kitty {
				t.Errorf("tmux: %+v", r)
			}
		}},
	{"apple-terminal", "\x1bP1$r0m\x1b\\\x1b[?1;2c", // keeps no RGB: answers a reset, not 38:2
		func(t *testing.T, r ProbeResult) {
			if r.TermName != "" || r.Truecolor || r.Sixel || r.Partial {
				t.Errorf("apple terminal: %+v", r)
			}
		}},
	{"screen", "\x1b[?1;2c",
		func(t *testing.T, r ProbeResult) {
			if r.Truecolor || r.Sixel || len(r.DA1) != 2 {
				t.Errorf("screen: %+v", r)
			}
		}},
}

func TestReplyParsersPerTerminal(t *testing.T) {
	for _, tc := range terminals {
		t.Run(tc.name, func(t *testing.T) {
			p, _, _ := newProber(t, "none")
			if out := p.Feed([]byte(tc.replies)); len(out) != 0 {
				t.Fatalf("replies leaked into input: %q", out)
			}
			if !p.Done() || p.Active() {
				t.Fatal("DA1 must end the probe")
			}
			tc.check(t, p.Result())
		})
	}
}

func TestKeystrokesInterleavedAndSplitAreKept(t *testing.T) {
	replies := terminals[1].replies               // kitty
	keys := "ab\x1b[A\x1b[<0;10;5M"               // letters, an arrow, an SGR mouse click
	first := strings.Index(replies, "\x1b\\") + 2 // a key lands between two replies, never inside one
	stream := "a" + replies[:first] + "b" + replies[first:] + "\x1b[A\x1b[<0;10;5M"
	for split := 1; split < len(stream); split++ {
		p, _, _ := newProber(t, "none")
		var got []byte
		got = append(got, p.Feed([]byte(stream[:split]))...)
		got = append(got, p.Feed([]byte(stream[split:]))...)
		got = append(got, p.Flush()...)
		if string(got) != keys {
			t.Fatalf("split at %d: got %q, want %q", split, got, keys)
		}
		if !p.Result().Kitty || !p.Done() {
			t.Fatalf("split at %d: result lost", split)
		}
	}
	// byte by byte
	p, _, _ := newProber(t, "none")
	var got []byte
	for i := 0; i < len(stream); i++ {
		got = append(got, p.Feed([]byte{stream[i]})...)
	}
	if string(got) != keys {
		t.Fatalf("byte by byte: got %q", got)
	}
}

func TestTimeoutMarksPartialAndReleasesHeldKeys(t *testing.T) {
	p, clk, _ := newProber(t, "none")
	if out := p.Feed([]byte("x\x1bP")); string(out) != "x" { // Alt-P typed during the probe: held
		t.Fatalf("got %q", out)
	}
	if b := p.Poll(); b != nil {
		t.Fatal("poll before the cap must not end the probe")
	}
	clk.Advance(time.Second)
	if b := p.Poll(); string(b) != "\x1bP" {
		t.Fatalf("held keys not released: %q", b)
	}
	r := p.Result()
	if !r.Partial || !p.Done() || r.MS != 1000 {
		t.Fatalf("want partial after 1000 ms: %+v", r)
	}
	if out := p.Feed([]byte("\x1b[?62;4c")); len(out) != 0 || p.Result().Sixel {
		t.Fatalf("a late DA1 is dropped and changes nothing: %q %+v", out, p.Result())
	}
}

func TestThemeReportsAnyTimeAndReprobeThrottle(t *testing.T) {
	clk := core.NewFakeClock(t0)
	var themes []string
	p := NewProber(ProbeOptions{Clock: clk, ThemeChanged: func(s string) { themes = append(themes, s) }})
	if !p.ShouldReprobe() {
		t.Fatal("first probe is allowed")
	}
	if out := p.Feed([]byte("k\x1b[?997;1n")); string(out) != "k" {
		t.Fatalf("got %q", out)
	}
	if out := p.Feed([]byte("\x1b[?99")); len(out) != 0 { // split report while idle is held
		t.Fatalf("got %q", out)
	}
	if out := p.Feed([]byte("7;2nq")); string(out) != "q" {
		t.Fatalf("got %q", out)
	}
	if strings.Join(themes, ",") != "dark,light" {
		t.Fatalf("themes %v", themes)
	}
	if out := p.Feed([]byte("\x1bOP\x1b[I")); string(out) != "\x1bOP\x1b[I" { // F1, focus-in pass through
		t.Fatalf("got %q", out)
	}
	var w bytes.Buffer
	p.Start(&w)
	p.Feed([]byte("\x1b[?1;2c"))
	if p.ShouldReprobe() {
		t.Fatal("re-probe within 2 s must wait")
	}
	clk.Advance(2 * time.Second)
	if !p.ShouldReprobe() {
		t.Fatal("re-probe allowed after 2 s")
	}
}

func env(kv ...string) Env {
	m := map[string]string{}
	for i := 0; i+1 < len(kv); i += 2 {
		m[kv[i]] = kv[i+1]
	}
	e := ParseEnv(func(k string) string { return m[k] })
	e.TTY = true
	return e
}

func TestResolvePrecedence(t *testing.T) {
	probeTrue := &ProbeResult{Truecolor: true, Modes: map[int]bool{}}
	cases := []struct {
		name string
		in   TerminalInput
		want int
		src  string
	}{
		{"colorterm", TerminalInput{Env: env("TERM", "xterm-256color", "COLORTERM", "truecolor")}, Depth24, "env"},
		{"ssh lost colorterm, probe proves it", TerminalInput{Env: env("TERM", "xterm-256color", "SSH_CONNECTION", "x"), Probe: probeTrue}, Depth24, "probe"},
		{"256 from TERM", TerminalInput{Env: env("TERM", "xterm-256color")}, Depth256, "env"},
		{"16 otherwise", TerminalInput{Env: env("TERM", "vt100")}, Depth16, "env"},
		{"direct", TerminalInput{Env: env("TERM", "xterm-direct")}, Depth24, "env"},
		{"no_color", TerminalInput{Env: env("TERM", "xterm-256color", "COLORTERM", "truecolor", "NO_COLOR", "1")}, DepthMono, "env"},
		{"override beats everything", TerminalInput{Env: env("NO_COLOR", "1", "COLORTERM", "truecolor"), Overrides: Overrides{ColorDepth: "256"}}, Depth256, "override"},
		{"WPMU_COLOR", TerminalInput{Env: env("WPMU_COLOR", "true", "TERM", "vt100")}, Depth24, "override"},
		{"partial probe ignored", TerminalInput{Env: env("TERM", "xterm-256color"), Probe: &ProbeResult{Truecolor: true, Partial: true}}, Depth256, "env"},
	}
	for _, c := range cases {
		got := ResolveTerminal(c.in)
		if got.Depth != c.want || got.Color.Source != c.src {
			t.Errorf("%s: depth %d source %s, want %d %s", c.name, got.Depth, got.Color.Source, c.want, c.src)
		}
	}
}

func TestResolveImagesMouseLinksMux(t *testing.T) {
	kitty := &ProbeResult{TermName: "kitty", Kitty: true, Truecolor: true, Modes: map[int]bool{1016: true, 1004: true}}
	c := ResolveTerminal(TerminalInput{Env: env("TERM", "xterm-kitty", "LANG", "en_US.UTF-8"), Probe: kitty})
	if c.Images != "kitty" || c.Mouse != "sgr-pixel" || c.Links != "osc8" || !c.Glyphs.Octants || c.Term.Via != "xtversion" || !c.Features.Focus {
		t.Errorf("kitty: %+v", c)
	}
	scr := ResolveTerminal(TerminalInput{Env: env("TERM", "screen", "STY", "1.pts", "COLORTERM", "truecolor")})
	if scr.Mux != "screen" || scr.Mouse != "off" || scr.Images != "halfblock" || scr.Links != "none" {
		t.Errorf("screen: %+v", scr)
	}
	tm := ResolveTerminal(TerminalInput{Env: env("TERM", "tmux-256color", "TMUX", "/tmp/x", "TERM_PROGRAM", "iTerm.app"),
		Probe: &ProbeResult{TermName: "tmux", Modes: map[int]bool{}}})
	if tm.Mux != "tmux" || tm.Images != "halfblock" || tm.Links != "none" || tm.Mouse != "sgr" {
		t.Errorf("tmux: %+v", tm)
	}
	rd := ResolveTerminal(TerminalInput{Env: env("TERM", "xterm-256color"), Reader: true})
	if rd.Mouse != "off" || rd.Images != "none" {
		t.Errorf("reader: %+v", rd)
	}
	ov := ResolveTerminal(TerminalInput{Env: env("TERM", "screen", "STY", "x"),
		Overrides: Overrides{Mouse: "on", Images: "sixel", Links: "on", Theme: "light", Glyphs: "on"}})
	if ov.Mouse != "sgr" || ov.Images != "sixel" || ov.Links != "osc8" || ov.Color.Theme != "light" || !ov.Glyphs.Octants || len(ov.Overrides) != 5 {
		t.Errorf("overrides: %+v", ov)
	}
	notty := env("TERM", "xterm-256color")
	notty.TTY = false
	if c := ResolveTerminal(TerminalInput{Env: notty}); c.Mouse != "off" || c.Workspace != "none" {
		t.Errorf("no tty: %+v", c)
	}
}

func TestOverridesValidate(t *testing.T) {
	if err := (Overrides{ColorDepth: "24", Mouse: "auto", Images: "kitty", TermProbe: "off"}).Validate(); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []Overrides{{ColorDepth: "17"}, {Mouse: "maybe"}, {Images: "png"}, {Theme: "blue"}} {
		if bad.Validate() == nil {
			t.Errorf("%+v should be refused", bad)
		}
	}
}

func TestSupports(t *testing.T) {
	tui := ResolveTerminal(TerminalInput{Env: env("TERM", "xterm-256color", "LANG", "C.UTF-8"), Probe: &ProbeResult{Modes: map[int]bool{2026: true}}})
	gui, head := GUICaps(120, 40, false), HeadlessCaps()
	o := SupportOptions{JS: true, Session: true}
	cases := []struct {
		c    Caps
		name string
		want Level
	}{
		{tui, "frontend.tui", Full}, {tui, "color.256", Full}, {tui, "color.truecolor", None}, {tui, "color.gradient", Degraded},
		{tui, "text.font", None}, {tui, "widget.image", Degraded}, {tui, "widget.button", Full}, {tui, "widget.nope", None},
		{tui, "ui.workspace.window", None}, {tui, "term.sync", Full}, {tui, "term.probed", Full},
		{gui, "widget.image", Full}, {gui, "text.font", Full}, {gui, "term.sync", None}, {gui, "image.native", Full},
		{head, "widget.button", None}, {head, "ui.workspace", None}, {head, "gmcp", Full}, {head, "unknown.name", None},
	}
	for _, c := range cases {
		if got := c.c.Supports(c.name, o); got != c.want {
			t.Errorf("%s %s = %s, want %s", c.c.Frontend, c.name, got, c.want)
		}
	}
	if (HeadlessCaps()).Supports("gmcp", SupportOptions{}) != None {
		t.Error("headless without a session has no gmcp")
	}
}

func TestQuantiseReferenceValues(t *testing.T) {
	for i := 16; i < 256; i++ { // every standard colour maps to itself
		if got := Nearest256(Xterm256(i)); got != i {
			t.Fatalf("index %d %v -> %d", i, Xterm256(i), got)
		}
	}
	q := NewQuantizer(nil)
	for _, c := range []struct {
		rgb  RGB
		want uint8
	}{{RGB{255, 0, 0}, 196}, {RGB{0, 255, 0}, 46}, {RGB{0, 0, 255}, 21}, {RGB{255, 255, 255}, 231}, {RGB{0, 0, 0}, 16},
		{RGB{0xff, 0x8c, 0x1a}, 208}, {RGB{128, 128, 128}, 244}, {RGB{88, 88, 88}, 240}} {
		if got := Nearest256(c.rgb); got != int(c.want) {
			t.Errorf("Nearest256(%v) = %d, want %d", c.rgb, got, c.want)
		}
	}
	for _, c := range []struct {
		rgb  RGB
		want uint8
	}{{RGB{255, 0, 0}, 196}, {RGB{0, 255, 0}, 46}, {RGB{0, 0, 255}, 21}, {RGB{255, 255, 255}, 231}, {RGB{0, 0, 0}, 16},
		{RGB{0xff, 0x8c, 0x1a}, 208}} {
		if got := q.To256(c.rgb); got != c.want {
			t.Errorf("To256(%v) = %d, want %d", c.rgb, got, c.want)
		}
	}
	// the table agrees closely with the exact search everywhere
	r := rand.New(rand.NewSource(1))
	for range 5000 {
		c := RGB{uint8(r.Intn(256)), uint8(r.Intn(256)), uint8(r.Intn(256))}
		l := c.OKLab()
		if q.To256(c) != uint8(Nearest256(c)) {
			t.Fatalf("%v: To256 is not the exact nearest", c)
		}
		if d1, d2 := math.Sqrt(dist2(l, lab256[Fast256(c)])), math.Sqrt(dist2(l, lab256[Nearest256(c)])); d1-d2 > 0.05 {
			t.Fatalf("%v: table %.3f vs exact %.3f", c, d1, d2)
		}
	}
	// 16 colours keep hue
	if i := q.To16(RGB{0xff, 0x8c, 0x1a}); i != 1 && i != 9 && i != 3 && i != 11 {
		t.Errorf("orange at 16 -> %d, want a red or yellow, never grey", i)
	}
	if i := q.To16(RGB{90, 40, 40}); neutral16[i] { // dim saturated red
		t.Errorf("dim red -> neutral %d", i)
	}
	if i := q.To16(RGB{200, 200, 200}); !neutral16[i] {
		t.Errorf("light grey -> %d, want a neutral", i)
	}
}

func TestContrastGuardAndPalette16(t *testing.T) {
	q := NewQuantizer(nil)
	fg, bg := q.Pair(RGB{20, 20, 20}, RGB{0, 0, 0}, RGB{220, 220, 220}, Depth256)
	if math.Abs(lab256[fg].L-lab256[bg].L) < 0.25 {
		t.Fatalf("guard failed: fg %d bg %d", fg, bg)
	}
	if fg, _ := q.Pair(RGB{255, 255, 255}, RGB{0, 0, 0}, RGB{0, 0, 0}, Depth256); fg != 231 {
		t.Fatalf("readable pair changed: %d", fg)
	}
	// with the user's real 0-15 a match among them is used
	pal := Standard16
	pal[1] = RGB{0xe0, 0x6c, 0x75}
	qp := NewQuantizer(&pal)
	if got := qp.To256(RGB{0xe0, 0x6c, 0x75}); got != 1 {
		t.Fatalf("exact palette match -> %d, want 1", got)
	}
}

func TestParseRGBSpec(t *testing.T) {
	for s, want := range map[string]RGB{"rgb:ffff/0000/8080": {255, 0, 128}, "rgb:f/0/8": {255, 0, 136}, "rgb:1e1e/1e1e/2e2e": {30, 30, 46}, "rgb:ff/00/80": {255, 0, 128}} {
		if got, ok := parseRGBSpec(s); !ok || got != want {
			t.Errorf("%s -> %v %v", s, got, ok)
		}
	}
	if _, ok := parseRGBSpec("rgb:fffff/0/0"); ok {
		t.Error("5 digits accepted")
	}
}

func BenchmarkTo256(b *testing.B) {
	q := NewQuantizer(nil)
	for i := 0; i < b.N; i++ {
		q.To256(RGB{uint8(i), uint8(i >> 8), uint8(i >> 16)})
	}
}

func BenchmarkFast256(b *testing.B) {
	for i := 0; i < b.N; i++ {
		Fast256(RGB{uint8(i), uint8(i >> 8), uint8(i >> 16)})
	}
}

func BenchmarkTo256Cached(b *testing.B) {
	q := NewQuantizer(nil)
	for i := 0; i < b.N; i++ {
		q.To256(RGB{uint8(i % 64), 128, 200})
	}
}

func BenchmarkTo16(b *testing.B) {
	q := NewQuantizer(nil)
	for i := 0; i < b.N; i++ {
		q.To16(RGB{uint8(i), uint8(i >> 8), uint8(i >> 16)})
	}
}

// GNU screen passes the outer terminal's COLORTERM on, and screen 4 misreads 24-bit colour. macOS's
// 4.00.03 has 16 colours only; the version comes from the probe, or the environment after a restart.
func TestDepthUnderScreen(t *testing.T) {
	scr := func(kv ...string) Env {
		return env(append([]string{"TERM", "screen.xterm-256color", "STY", "1.pts", "COLORTERM", "truecolor"}, kv...)...)
	}
	for _, tc := range []struct {
		name string
		in   TerminalInput
		want int
	}{
		{"not asked yet", TerminalInput{Env: scr()}, Depth256},
		{"4.09", TerminalInput{Env: scr(), Probe: &ProbeResult{ScreenVersion: 40901}}, Depth256},
		{"macOS", TerminalInput{Env: scr(), Probe: &ProbeResult{ScreenVersion: 40003}}, Depth16},
		{"macOS, after a restart", TerminalInput{Env: scr("WPMU_SCREEN_VERSION", "40003")}, Depth16},
		{"the player's choice", TerminalInput{Env: scr("WPMU_SCREEN_VERSION", "40003"), Overrides: Overrides{ColorDepth: "24"}}, Depth24},
	} {
		if got := ResolveTerminal(tc.in).Depth; got != tc.want {
			t.Errorf("%s: depth %d, want %d", tc.name, got, tc.want)
		}
	}
}

// tmux 3.4+ built with sixel answers DA1 with 4 itself; a picture there would blank what it covers.
func TestTmuxSixelAnswerDoesNotTurnOnPictures(t *testing.T) {
	p := &ProbeResult{TermName: "tmux", Sixel: true, Modes: map[int]bool{}}
	env := func(tmux string) Env {
		return ParseEnv(func(k string) string {
			return map[string]string{"TERM": "xterm-256color", "COLORTERM": "truecolor", "TMUX": tmux}[k]
		})
	}
	if c := ResolveTerminal(TerminalInput{Env: env("/tmp/x"), Probe: p}); c.Images != "halfblock" {
		t.Errorf("tmux: images %q, want halfblock", c.Images)
	}
	// TMUX is not passed on by ssh or env -i; XTVERSION still names tmux
	if c := ResolveTerminal(TerminalInput{Env: env(""), Probe: p}); c.Images != "halfblock" {
		t.Errorf("tmux without TMUX: images %q, want halfblock", c.Images)
	}
	if c := ResolveTerminal(TerminalInput{Env: env(""), Probe: &ProbeResult{Sixel: true, Modes: map[int]bool{}}}); c.Images != "sixel" {
		t.Errorf("no tmux: images %q, want sixel", c.Images)
	}
	if c := ResolveTerminal(TerminalInput{Env: env("/tmp/x"), Probe: p, Overrides: Overrides{Images: "sixel"}}); c.Images != "sixel" {
		t.Errorf("tmux, /set images=sixel: images %q", c.Images)
	}
}
