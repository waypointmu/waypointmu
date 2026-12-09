// SPDX-License-Identifier: GPL-3.0-or-later

package display

import (
	"bytes"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/waypointmu/core"
)

// ProbeResult is what layer 2 found (04, section 10). Fields stay zero when the terminal did not answer.
type ProbeResult struct {
	TermName, TermVersion string
	Truecolor             bool // XTGETTCAP RGB/Tc, or the exact DECRQSS read-back
	Sixel                 bool // DA1 parameter 4
	Kitty                 bool // kitty graphics query answered OK
	DA1                   []int
	ScreenVersion         int          // DA2 of GNU screen: 40003 is 4.00.03, 40901 is 4.09.01
	Modes                 map[int]bool // DECRQM: mode -> recognised and settable
	FG, BG                RGB
	HaveFG, HaveBG        bool
	Palette16             [16]RGB
	HavePalette16         bool // all 16 answered
	CellW, CellH          int  // pixels per cell (CSI 16 t)
	KittyKeyboard         bool // CSI ? u answered: the kitty keyboard protocol is available
	KittyKeys             int  // the flags it reported
	ThemeReport           string
	Partial               bool // no DA1 reply before the cap
	MS                    int
}

// ProbeOptions configure a Prober.
type ProbeOptions struct {
	Clock    core.Clock
	Mux      string        // "tmux" wraps the image queries in tmux's passthrough
	Cap      time.Duration // wait for DA1 at most this long; default 1 s
	Throttle time.Duration // minimum time between probes; default 2 s
	// ThemeChanged is called when the terminal reports a light/dark switch (mode 2031) at any time.
	ThemeChanged func(theme string)
}

// Prober runs layer 2 without owning the terminal: Start writes the query batch to w, the TUI's input
// reader passes every read through Feed, which keeps the replies and returns everything else (user
// keystrokes, mouse) unchanged and in order. Poll ends a probe that got no DA1 reply within the cap.
// A Prober is used from the input goroutine only.
type Prober struct {
	opt      ProbeOptions
	active   bool
	started  time.Time
	lastRun  time.Time
	ran      bool
	held     []byte
	res      ProbeResult
	palette  int // OSC 4 answers seen
	finished bool
}

// NewProber returns a Prober.
func NewProber(opt ProbeOptions) *Prober {
	if opt.Clock == nil {
		opt.Clock = core.RealClock{}
	}
	if opt.Cap <= 0 {
		opt.Cap = time.Second
	}
	if opt.Throttle <= 0 {
		opt.Throttle = 2 * time.Second
	}
	return &Prober{opt: opt}
}

// Queries is the probe batch, DA1 last.
func Queries(mux string) []byte {
	var b strings.Builder
	b.WriteString("\x1b[>0q")                             // XTVERSION
	b.WriteString("\x1bP+q524742\x1b\\\x1bP+q5463\x1b\\") // XTGETTCAP RGB, Tc
	b.WriteString("\x1b[38;2;1;2;3m\x1bP$qm\x1b\\\x1b[m") // set an RGB colour, read it back, reset
	kitty := "\x1b_Gi=31,s=1,v=1,a=q,t=d,f=24;AAAA\x1b\\"
	if mux == "tmux" {
		kitty = "\x1bPtmux;" + strings.ReplaceAll(kitty, "\x1b", "\x1b\x1b") + "\x1b\\"
	}
	b.WriteString(kitty)
	for _, m := range []int{2026, 1004, 2004, 2031, 1016} {
		b.WriteString("\x1b[?" + strconv.Itoa(m) + "$p") // DECRQM
	}
	b.WriteString("\x1b]10;?\x1b\\\x1b]11;?\x1b\\") // foreground, background
	b.WriteString("\x1b]4")
	for i := range 16 {
		b.WriteString(";" + strconv.Itoa(i) + ";?")
	}
	b.WriteString("\x1b\\")
	b.WriteString("\x1b[16t") // cell size in pixels
	b.WriteString("\x1b[?u")  // kitty keyboard flags
	b.WriteString("\x1b[>c")  // DA2: GNU screen names its version
	b.WriteString("\x1b[c")   // DA1: every terminal answers; it ends the batch
	return []byte(b.String())
}

// Start writes the batch and begins waiting for the DA1 reply.
func (p *Prober) Start(w io.Writer) error {
	p.res = ProbeResult{Modes: map[int]bool{}}
	p.palette = 0
	p.active, p.finished, p.ran = true, false, true
	p.started = p.opt.Clock.Now()
	p.lastRun = p.started
	_, err := w.Write(Queries(p.opt.Mux))
	return err
}

// Active reports whether a probe is waiting for its DA1 reply.
func (p *Prober) Active() bool { return p.active }

// Done reports whether the last probe finished (with or without a DA1 reply).
func (p *Prober) Done() bool { return p.finished }

// Deadline is when an active probe gives up waiting.
func (p *Prober) Deadline() time.Time { return p.started.Add(p.opt.Cap) }

// Result is what the last probe found.
func (p *Prober) Result() ProbeResult { return p.res }

// ShouldReprobe reports whether a re-probe (on resize, focus-in or a theme report) may run now:
// never while one runs, never more than once per Throttle.
func (p *Prober) ShouldReprobe() bool {
	return !p.active && (!p.ran || p.opt.Clock.Now().Sub(p.lastRun) >= p.opt.Throttle)
}

// Poll ends an active probe whose cap has passed, marking it partial, and returns any input bytes
// that were held back while it waited; the caller delivers them.
func (p *Prober) Poll() []byte {
	if p.active && !p.opt.Clock.Now().Before(p.Deadline()) {
		p.finish(true)
		return p.Flush()
	}
	return nil
}

// Flush returns and clears the input bytes held back as a possible start of a reply.
func (p *Prober) Flush() []byte {
	h := p.held
	p.held = nil
	return h
}

func (p *Prober) finish(partial bool) {
	p.active, p.finished = false, true
	p.res.Partial = partial
	p.res.MS = int(p.opt.Clock.Now().Sub(p.started) / time.Millisecond)
	p.res.HavePalette16 = p.palette >= 16
}

// Feed takes the next bytes read from the terminal and returns those that are not probe replies.
// A sequence split across reads is held until it completes, is recognised as not a reply, or the
// probe ends; it is then returned unchanged, so keystrokes are never lost or reordered.
func (p *Prober) Feed(in []byte) []byte {
	buf := in
	if len(p.held) > 0 {
		buf = append(p.held, in...)
		p.held = nil
	}
	var out []byte
	i := 0
	for i < len(buf) {
		j := bytes.IndexByte(buf[i:], 0x1b)
		if j < 0 {
			out = append(out, buf[i:]...)
			break
		}
		j += i
		out = append(out, buf[i:j]...)
		n, complete := seqLen(buf[j:])
		if !complete {
			if p.shouldHold(buf[j:]) {
				p.held = append([]byte(nil), buf[j:]...)
				return out
			}
			out = append(out, buf[j:]...)
			break
		}
		if n == 0 { // a lone ESC followed by an ordinary byte: Alt+key or Escape
			out = append(out, buf[j])
			i = j + 1
			continue
		}
		seq := buf[j : j+n]
		if !p.reply(seq) {
			out = append(out, seq...)
		}
		i = j + n
	}
	return out
}

// shouldHold decides whether an unfinished sequence may be the start of a reply. While probing, any
// unfinished escape is held (released by Flush/Poll at the latest); otherwise only "ESC [ ?", which no
// key produces, so an unsolicited theme report split across reads is still caught.
func (p *Prober) shouldHold(rest []byte) bool {
	if p.active {
		return true
	}
	return bytes.HasPrefix(rest, []byte("\x1b[?"))
}

// seqLen returns the length of the escape sequence at the start of b (b[0] is ESC). complete is false
// when b ends before the sequence does. n == 0 with complete means "not a sequence we parse".
func seqLen(b []byte) (n int, complete bool) {
	if len(b) < 2 {
		return 0, false
	}
	switch b[1] {
	case '[':
		k := 2
		for k < len(b) && b[k] >= 0x20 && b[k] <= 0x3f {
			k++
		}
		if k >= len(b) {
			return 0, false
		}
		if b[k] >= 0x40 && b[k] <= 0x7e {
			return k + 1, true
		}
		return 0, true
	case 'P', ']', '_':
		for k := 2; k < len(b); k++ {
			if b[k] == 0x07 && b[1] == ']' {
				return k + 1, true
			}
			if b[k] == 0x1b {
				if k+1 >= len(b) {
					return 0, false
				}
				if b[k+1] == '\\' {
					return k + 2, true
				}
			}
		}
		return 0, false
	}
	return 0, true
}

// reply handles seq if it is a probe reply (or a theme report) and reports whether it was one.
func (p *Prober) reply(seq []byte) bool {
	switch seq[1] {
	case '[':
		return p.csiReply(string(seq[2:]))
	case 'P':
		return p.dcsReply(strings.TrimSuffix(string(seq[2:]), "\x1b\\"))
	case ']':
		s := strings.TrimSuffix(strings.TrimSuffix(string(seq[2:]), "\x1b\\"), "\x07")
		return p.oscReply(s)
	case '_':
		s := strings.TrimSuffix(string(seq[2:]), "\x1b\\")
		if strings.HasPrefix(s, "Gi=31") {
			if p.active && strings.Contains(s, ";OK") {
				p.res.Kitty = true
			}
			return true
		}
	}
	return false
}

func ints(s string) []int {
	var out []int
	for _, f := range strings.FieldsFunc(s, func(r rune) bool { return r == ';' || r == ':' }) {
		v, err := strconv.Atoi(f)
		if err != nil {
			return nil
		}
		out = append(out, v)
	}
	return out
}

func (p *Prober) csiReply(body string) bool {
	final := body[len(body)-1]
	params := body[:len(body)-1]
	switch {
	case strings.HasPrefix(params, "?997;") && final == 'n': // theme report (mode 2031), any time
		theme := ""
		switch strings.TrimPrefix(params, "?997;") {
		case "1":
			theme = "dark"
		case "2":
			theme = "light"
		}
		if theme != "" {
			p.res.ThemeReport = theme
			if p.opt.ThemeChanged != nil {
				p.opt.ThemeChanged(theme)
			}
		}
		return true
	case strings.HasPrefix(params, ">") && final == 'c': // DA2, 83 ("S") for GNU screen
		if v := ints(params[1:]); p.active && len(v) >= 2 && v[0] == 83 {
			p.res.ScreenVersion = v[1]
		}
		return true
	case strings.HasPrefix(params, "?") && final == 'c': // DA1 (a late one after the cap is dropped)
		if !p.active {
			return true
		}
		p.res.DA1 = ints(params[1:])
		for _, v := range p.res.DA1[min(1, len(p.res.DA1)):] {
			if v == 4 {
				p.res.Sixel = true
			}
		}
		p.finish(false)
		return true
	case strings.HasPrefix(params, "?") && strings.HasSuffix(params, "$") && final == 'y': // DECRPM
		v := ints(strings.TrimSuffix(params[1:], "$"))
		if len(v) == 2 && p.active {
			p.res.Modes[v[0]] = v[1] >= 1 && v[1] <= 4
		}
		return true
	case strings.HasPrefix(params, "?") && final == 'u': // kitty keyboard flags
		if v := ints(params[1:]); len(v) == 1 && p.active {
			p.res.KittyKeyboard, p.res.KittyKeys = true, v[0]
		}
		return true
	case final == 't': // CSI 6 ; h ; w t
		if v := ints(params); len(v) == 3 && v[0] == 6 {
			if p.active {
				p.res.CellH, p.res.CellW = v[1], v[2]
			}
			return true
		}
	}
	return false
}

func (p *Prober) dcsReply(s string) bool {
	switch {
	case strings.HasPrefix(s, ">|"): // XTVERSION
		if p.active {
			name, ver := splitVersion(s[2:])
			p.res.TermName, p.res.TermVersion = name, ver
		}
		return true
	case strings.HasPrefix(s, "1+r") || strings.HasPrefix(s, "0+r"): // XTGETTCAP
		if p.active && s[0] == '1' {
			cap, _, _ := strings.Cut(s[3:], "=")
			if strings.EqualFold(cap, "524742") || strings.EqualFold(cap, "5463") {
				p.res.Truecolor = true
			}
		}
		return true
	case strings.HasPrefix(s, "1$r") || strings.HasPrefix(s, "0$r"): // DECRQSS
		if p.active && s[0] == '1' && strings.HasSuffix(s, "m") {
			var nums []string
			for _, f := range strings.FieldsFunc(strings.TrimSuffix(s[3:], "m"), func(r rune) bool { return r == ';' || r == ':' }) {
				nums = append(nums, f)
			}
			if strings.Contains(";"+strings.Join(nums, ";")+";", ";38;2;1;2;3;") {
				p.res.Truecolor = true
			}
		}
		return true
	}
	return false
}

func splitVersion(s string) (name, ver string) {
	s = strings.TrimSpace(s)
	if k := strings.IndexByte(s, '('); k > 0 {
		return strings.TrimSpace(s[:k]), strings.TrimSuffix(s[k+1:], ")")
	}
	if k := strings.IndexByte(s, ' '); k > 0 {
		return s[:k], strings.TrimSpace(s[k+1:])
	}
	return s, ""
}

func (p *Prober) oscReply(s string) bool {
	parts := strings.Split(s, ";")
	switch parts[0] {
	case "10", "11":
		if len(parts) != 2 || !strings.HasPrefix(parts[1], "rgb:") {
			return false
		}
		if c, ok := parseRGBSpec(parts[1]); ok && p.active {
			if parts[0] == "10" {
				p.res.FG, p.res.HaveFG = c, true
			} else {
				p.res.BG, p.res.HaveBG = c, true
			}
		}
		return true
	case "4":
		for k := 1; k+1 < len(parts); k += 2 {
			idx, err := strconv.Atoi(parts[k])
			if err != nil || idx < 0 || idx > 15 {
				continue
			}
			if c, ok := parseRGBSpec(parts[k+1]); ok && p.active {
				p.res.Palette16[idx] = c
				p.palette++
			}
		}
		return true
	}
	return false
}

// parseRGBSpec parses X11 "rgb:r/g/b" with 1-4 hex digits per channel.
func parseRGBSpec(s string) (RGB, bool) {
	if !strings.HasPrefix(s, "rgb:") {
		return RGB{}, false
	}
	f := strings.Split(s[4:], "/")
	if len(f) != 3 {
		return RGB{}, false
	}
	var v [3]uint8
	for i, h := range f {
		if len(h) < 1 || len(h) > 4 {
			return RGB{}, false
		}
		n, err := strconv.ParseUint(h, 16, 16)
		if err != nil {
			return RGB{}, false
		}
		max := uint64(1)<<(4*len(h)) - 1
		v[i] = uint8((n*255 + max/2) / max)
	}
	return RGB{v[0], v[1], v[2]}, true
}
