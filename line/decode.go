// SPDX-License-Identifier: GPL-3.0-or-later

package line

import (
	"fmt"
	"html"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Setting is a protocol switch: auto negotiates, on forces, off refuses.
type Setting uint8

const (
	Auto Setting = iota
	On
	Off
)

// Limits bound what a game can make the decoder hold (docs/design/10-mxp-pueblo.md, Security).
type Limits struct {
	Entities    int // entity table size
	EntityBytes int // bytes per entity value
	Elements    int // custom element definitions
	Depth       int // element expansion nesting
	Stack       int // open tags kept at once
}

// DefaultLimits are the spec's caps.
var DefaultLimits = Limits{Entities: 1000, EntityBytes: 4096, Elements: 500, Depth: 16, Stack: 256}

// Options configure a Decoder.
type Options struct {
	Client  string  // VERSION reply CLIENT= ("WaypointMU" or "wpmu")
	Version string  // VERSION reply VERSION=
	MXP     Setting // mxp=auto|on|off
	Pueblo  Setting // pueblo=auto|on|off
	Limits  Limits  // zero means DefaultLimits
}

// Result is what one game line decodes to. Lines holds more than one Line when the markup breaks
// lines (<br>, <p>, <hr>). Replies are sent to the world by the caller, each as one line.
type Result struct {
	Lines   []Line
	Events  []Event
	Replies []string
}

// MXP line modes (ESC [ n z).
const (
	modeOpen   = 0
	modeSecure = 1
	modeLocked = 2
)

// Decoder turns one session's raw game lines (ANSI SGR, MXP, Pueblo) into spans.
// It is loop-owned: one per session, no locks.
type Decoder struct {
	o Options

	mxpOn, forced bool            // forced: parsing without negotiation (mxp=on), open mode only
	puebloOn      bool            // handshake answered
	pmode         pmode           // Pueblo's text mode now (pueblo.go)
	htmlKind      pmode           // the HTML mode </xch_mudtext> goes back to: html until a game says purehtml
	nobr          bool            // MXP <NOBR>: the next newline from the game is not shown
	cellOnRow     bool            // Pueblo: a table cell has been written on this row
	tagged        bool            // a tag was handled in the raw line being decoded
	style         string          // MXP <VERSION n>: the style sheet version the game says it uses
	warnedTags    map[string]bool // unknown or refused things already reported once
	lineNo        int

	defMode, mode int
	tempSecure    bool

	st    style
	stack []*entry

	ents     map[string]string
	entOrder []string
	elems    map[string]*element
	elOrder  []string
	lists    []int // Pueblo list counters: -1 for ul

	// per Decode call
	res         *Result
	stackWarned bool

	// cur is the line being built. A line normally ends with the raw line that began it; with
	// Pueblo's purehtml mode, or after an MXP <NOBR>, it carries over to the next raw line (the
	// newline is not a break there), so it can be non-empty between calls: see Pending.
	cur []Span
}

type style struct {
	fg, bg Color
	attr   Attr
	tags   []string
	link   *Link
}

type entry struct {
	tag     string
	saved   style
	secure  bool
	collect bool
	buf     strings.Builder
	link    *Link
	attrs   map[string]string
	elem    *element
	varName string
	varArgs *tagArgs
	para    bool
}

type element struct {
	name  string
	def   string
	atts  []attDef
	flag  string
	open  bool
	empty bool
}

type attDef struct{ name, def string }

// NewDecoder returns a decoder in the state a fresh connection starts in.
func NewDecoder(o Options) *Decoder {
	if o.Limits == (Limits{}) {
		o.Limits = DefaultLimits
	}
	if o.Client == "" {
		o.Client = "WaypointMU"
	}
	d := &Decoder{o: o, ents: map[string]string{}, elems: map[string]*element{}, htmlKind: pmHTML}
	if o.MXP == On {
		d.mxpOn, d.forced = true, true
	}
	return d
}

// EnableMXP is called when telnet option 91 is negotiated on (or the server's empty subnegotiation
// arrives) and off. With mxp=off it does nothing. MXP wins over Pueblo when both are on.
func (d *Decoder) EnableMXP(on bool) {
	if d.o.MXP == Off {
		return
	}
	if !on {
		d.closeAll()
		d.mxpOn, d.forced = d.o.MXP == On, d.o.MXP == On
		d.mode, d.defMode = modeOpen, modeOpen
		return
	}
	d.mxpOn, d.forced = true, false
	d.mode, d.defMode = modeOpen, modeOpen
	d.puebloOn, d.pmode, d.htmlKind = false, pmText, pmHTML
}

// MXP reports whether MXP markup is being parsed.
func (d *Decoder) MXP() bool { return d.mxpOn }

// Pueblo reports whether the Pueblo handshake was answered.
func (d *Decoder) Pueblo() bool { return d.puebloOn }

// Entity returns an MXP entity's value.
func (d *Decoder) Entity(name string) (string, bool) {
	v, ok := d.ents[strings.ToLower(name)]
	return v, ok
}

// Entities returns a copy of the entity table.
func (d *Decoder) Entities() map[string]string {
	m := make(map[string]string, len(d.ents))
	for k, v := range d.ents {
		m[k] = v
	}
	return m
}

// Disconnect resets everything a connection set up (mode 3 plus the tables).
func (d *Decoder) Disconnect() {
	d.closeAll()
	d.mode, d.defMode, d.tempSecure = modeOpen, modeOpen, false
	d.ents, d.entOrder = map[string]string{}, nil
	d.elems, d.elOrder = map[string]*element{}, nil
	d.puebloOn, d.pmode, d.htmlKind, d.lineNo, d.lists = false, pmText, pmHTML, 0, nil
	d.nobr, d.cellOnRow, d.cur = false, false, nil
	d.mxpOn, d.forced = d.o.MXP == On, d.o.MXP == On
}

var puebloBanner = regexp.MustCompile(`(?i)this world is pueblo (\d+(?:\.\d+)?) enhanced`)

// Decode decodes one game line (without its line ending). The line normally ends here; in Pueblo's
// purehtml mode (where a newline is only white space and <br> is the break) and after an MXP
// <NOBR> the text carries over to the next call and Result.Lines holds only what was completed.
// Pending says whether something is carried over, Flush ends it.
func (d *Decoder) Decode(raw string) Result { return d.decode(raw, false) }

// DecodePrompt decodes text that was not ended by a newline (a prompt: the game ended it with GA or
// EOR, or went quiet). It ends the line whatever the mode, so what was carried over from earlier
// lines and this text come back as lines, the last of them the prompt.
func (d *Decoder) DecodePrompt(raw string) Result { return d.decode(raw, true) }

func (d *Decoder) decode(raw string, force bool) Result {
	res := Result{}
	d.res = &res
	if !d.puebloOn && !d.mxpOn && d.o.Pueblo != Off && d.lineNo < 50 {
		if m := puebloBanner.FindStringSubmatch(raw); m != nil {
			d.puebloOn = true
			res.Replies = append(res.Replies, "PUEBLOCLIENT 1.10")
			res.Events = append(res.Events, PuebloStartEvent{Version: m[1]})
		}
	}
	d.lineNo++
	d.tagged = false
	d.run(raw, 0)
	d.endLine(force)
	d.res = nil
	return res
}

// Pending reports whether a line is being carried over to the next call (purehtml text, or the
// line a <NOBR> joined to the next). The caller shows it with Flush when nothing more arrives for
// a moment, when a prompt ends, and when the connection closes.
func (d *Decoder) Pending() bool { return len(d.cur) > 0 }

// Flush ends the line being carried over, if any, and returns it.
func (d *Decoder) Flush() Result {
	res := Result{}
	d.res = &res
	d.nobr = false
	if len(d.cur) > 0 {
		d.flushLine()
	}
	d.res = nil
	return res
}

func (d *Decoder) limits() Limits { return d.o.Limits }

// tagsOn reports whether '<' and '&' are markup at this point.
func (d *Decoder) tagsOn() bool {
	if d.mxpOn {
		return d.mode != modeLocked
	}
	return d.puebloOn
}

func (d *Decoder) secureNow() bool {
	return d.mxpOn && !d.forced && (d.mode == modeSecure || d.tempSecure)
}

func (d *Decoder) run(s string, depth int) {
	for i := 0; i < len(s); {
		c := s[i]
		switch {
		case c == 0x1b:
			i = d.escape(s, i)
		case c == '\r':
			i++
		case c == '<' && d.tagsOn():
			j := tagEnd(s, i)
			if j < 0 {
				d.text("<")
				i++
				continue
			}
			if !d.tag(s[i+1:j], depth) {
				d.text(s[i : j+1])
			}
			i = j + 1
		case c == '&' && d.tagsOn() && (d.mxpOn || d.htmlOn()):
			if v, n, ok := d.entityRef(s[i:]); ok {
				d.text(v)
				i += n
				continue
			}
			d.text("&")
			i++
		default:
			j := i + 1
			for j < len(s) && s[j] != 0x1b && s[j] != '\r' && s[j] != '<' && s[j] != '&' {
				j++
			}
			d.text(s[i:j])
			i = j
		}
	}
}

// escape handles an ESC sequence at s[i] and returns where the text resumes, the way Mudlet's
// TBuffer reads them (ECMA-48): a CSI is applied when it is SGR ('m'), an MXP line mode ('z') or a
// cursor forward ('C', as spaces); every other CSI, a private one ('<', '=', '>' or '?' first), one
// with intermediate bytes, OSC, DCS, SOS, PM and APC strings (to BEL or ST), character set
// designations (ESC ( B) and ESC 7, 8, c and \ are consumed. A byte that cannot continue a
// sequence (a line end, another ESC, a multibyte character) is never swallowed: it is read as
// usual. After an ESC Mudlet does not know, the next byte is text. A sequence the line leaves
// open ends with it.
func (d *Decoder) escape(s string, i int) int {
	if i+1 >= len(s) {
		return len(s)
	}
	ch := s[i+1]
	switch {
	case ch == '[':
		return d.csi(s, i+2)
	case ch == ']', ch == 'P', ch == 'X', ch == '^', ch == '_':
		// OSC, DCS, SOS, PM, APC: up to BEL or ST (ESC \), else the end of the line
		for j := i + 2; j < len(s); j++ {
			if s[j] == 0x07 {
				return j + 1
			}
			if s[j] == 0x1b && j+1 < len(s) && s[j+1] == '\\' {
				return j + 2
			}
		}
		return len(s)
	case ch == '(', ch == ')', ch == '*', ch == '+':
		// a character set designation: the next byte names the set when it can be a final byte
		if j := i + 2; j < len(s) && s[j] >= 0x30 && s[j] <= 0x7e {
			return j + 1
		}
		return i + 2
	case ch == '7', ch == '8', ch == 'c', ch == '\\':
		return i + 2
	}
	return i + 1 // a stray ESC: the byte after it is text
}

// maxCSI is the longest parameter string a CSI is acted on with (Mudlet's MAX_CSI_SEQUENCE_LENGTH).
const maxCSI = 4096

// csi handles a CSI sequence whose parameter string starts at s[p].
func (d *Decoder) csi(s string, p int) int {
	j := p
	for j < len(s) && s[j]&0xf0 == 0x30 { // parameter bytes 0-9:;<=>?
		j++
	}
	params := j
	for j < len(s) && (s[j]&0xf0 == 0x20 || s[j]&0xf0 == 0x30) { // intermediate bytes, and parameters after them
		j++
	}
	intermediate := j != params
	if j >= len(s) {
		return len(s) // open at the end of the line: ends with it
	}
	final := s[j] >= 0x40 && s[j] <= 0x7e
	end := j
	if final {
		end = j + 1
	}
	// private, intermediate, cut short, or far longer than any real one (TBuffer's 4096-byte cap):
	// consumed, not acted on
	if s[p] >= 0x3c && s[p] <= 0x3f || intermediate || !final || j-p >= maxCSI {
		return end
	}
	arg := s[p:j]
	switch s[j] {
	case 'm':
		d.sgr(arg)
	case 'z':
		if d.mxpOn {
			if n, err := strconv.Atoi(arg); err == nil {
				d.setMode(n)
			}
		}
	case 'C':
		// cursor forward: spaces in the background colour (both colours), up to column 1000
		n, err := strconv.Atoi(arg)
		if err == nil && n > 0 {
			width := 0
			for _, sp := range d.cur {
				width += utf8.RuneCountInString(sp.Text)
			}
			if room := 1000 - 1 - width; n > room {
				n = max(room, 0)
			}
			saved := d.st
			d.st.fg = d.st.bg
			d.text(strings.Repeat(" ", n))
			d.st = saved
		}
	}
	return end
}

func (d *Decoder) setMode(n int) {
	switch {
	case n == 0, n == 2:
		d.mode = n
	case n == 1:
		if !d.forced {
			d.mode = modeSecure
		}
	case n == 3:
		d.closeAll()
		d.mode, d.defMode = modeOpen, modeOpen
	case n == 4:
		if !d.forced {
			d.tempSecure = true
		}
	case n >= 5 && n <= 7:
		m := n - 5
		if m == modeSecure && d.forced {
			return
		}
		d.defMode, d.mode = m, m
	case n >= 10 && n <= 99:
		d.res.Events = append(d.res.Events, ModeEvent{Mode: n})
	}
}

// endLine ends the raw line. force (a prompt) always ends the line; otherwise the line carries over
// when the newline is not a break: after an MXP <NOBR> (the newline is dropped, as Mudlet does),
// or in Pueblo's purehtml mode (the newline is white space, <br> and the block tags break).
func (d *Decoder) endLine(force bool) {
	// MXP: on a line in open mode, the tags opened in open mode close at its end (a game that forgets
	// </B> does not leave the client bold for ever); tags opened on a secure line stay open until
	// the game closes them, so a <SEND> goes on across newlines (Mudlet resetToDefaultMode,
	// MUSHclient MXP_CloseOpenTags). Pueblo's HTML tags are not closed by a newline.
	if d.mxpOn && d.mode == modeOpen {
		for n := len(d.stack); n > 0 && !d.stack[n-1].secure; n = len(d.stack) {
			d.closeTo(n - 1)
		}
	}
	if d.mode != d.defMode {
		d.mode = d.defMode
	}
	d.tempSecure = false
	nobr := d.nobr
	d.nobr = false
	switch {
	case force:
	case nobr:
		return
	case d.pmode == pmPure && !d.inPre():
		if len(d.cur) > 0 && !d.atSpace() {
			d.text(" ")
		}
		return
	case d.pmode != pmText && len(d.cur) == 0 && (len(d.res.Lines) > 0 || d.tagged):
		// a newline after a break the tags already made (a game that ends "<BR>\n" in html mode), or
		// a line of nothing but tags (the switch into HTML itself), is not a second break
		return
	}
	d.flushLine()
}

func (d *Decoder) flushLine() {
	if d.pmode == pmPure {
		d.trimTrailing()
	}
	d.res.Lines = append(d.res.Lines, Line{Spans: d.cur, Origin: Game})
	d.cur = nil
}

// trimTrailing drops the white space a purehtml line ends with (the space a newline joined on).
func (d *Decoder) trimTrailing() {
	for len(d.cur) > 0 {
		last := &d.cur[len(d.cur)-1]
		if last.Image != nil || last.Text == "" {
			return
		}
		last.Text = strings.TrimRight(last.Text, " \t")
		if last.Text != "" {
			return
		}
		d.cur = d.cur[:len(d.cur)-1]
	}
}

// atSpace reports whether the line being built is empty or ends in white space: purehtml text
// does not start a line with a space or put two in a row at a join.
func (d *Decoder) atSpace() bool {
	if len(d.cur) == 0 {
		return true
	}
	last := d.cur[len(d.cur)-1]
	if last.Image != nil || last.Text == "" {
		return false
	}
	c := last.Text[len(last.Text)-1]
	return c == ' ' || c == '\t'
}

// inPre reports whether a Pueblo <pre> is open, where white space is kept as the game wrote it.
func (d *Decoder) inPre() bool {
	for _, e := range d.stack {
		if e.tag == "pre" {
			return true
		}
	}
	return false
}

func (d *Decoder) breakLine() { d.flushLine() }

// text appends to the current line in the current style and to every collecting tag.
func (d *Decoder) text(t string) {
	if t == "" {
		return
	}
	for _, e := range d.stack {
		if e.collect && e.buf.Len() < d.limits().EntityBytes*4 {
			e.buf.WriteString(t)
		}
	}
	if d.pmode == pmPure && !d.inPre() && d.atSpace() {
		if t = strings.TrimLeft(t, " \t"); t == "" {
			return
		}
	}
	if n := len(d.cur); n > 0 {
		last := &d.cur[n-1]
		if last.Image == nil && last.Fg == d.st.fg && last.Bg == d.st.bg && last.Attr == d.st.attr && last.Link == d.st.link && slices.Equal(last.Tags, d.st.tags) {
			last.Text += t
			return
		}
	}
	d.cur = append(d.cur, Span{Text: t, Fg: d.st.fg, Bg: d.st.bg, Attr: d.st.attr, Link: d.st.link, Tags: slices.Clone(d.st.tags)})
}

// tagEnd finds the '>' closing the tag at s[i] ('<'), honouring quotes; -1 if none on this line.
func tagEnd(s string, i int) int {
	var q byte
	for j := i + 1; j < len(s) && j-i <= maxTag; j++ {
		c := s[j]
		switch {
		case q != 0:
			if c == q {
				q = 0
			}
		case c == '"' || c == '\'':
			q = c
		case c == '>':
			return j
		case c == '<' || c == '\n':
			return -1
		}
	}
	return -1
}

// maxTag is the longest tag acted on: a longer one is shown as the text it is.
const maxTag = 4096

// warnOnce raises a WarningEvent the first time key is seen on this connection.
func (d *Decoder) warnOnce(key, msg string) {
	if d.warnedTags[key] || len(d.warnedTags) >= 64 {
		return
	}
	if d.warnedTags == nil {
		d.warnedTags = map[string]bool{}
	}
	d.warnedTags[key] = true
	d.res.Events = append(d.res.Events, WarningEvent{Message: msg})
}

// linkSchemes are the address schemes a link may open: a game cannot make a link run a script or
// open a local file.
var linkSchemes = []string{"http:", "https:", "mailto:", "telnet:"}

// linkURLOK reports whether a game's link address may become a link.
func linkURLOK(u string) bool {
	u = strings.ToLower(strings.TrimSpace(u))
	for _, p := range linkSchemes {
		if strings.HasPrefix(u, p) {
			return true
		}
	}
	return false
}

// urlLink makes a URL link, or nil (the text stays) when the address is not one a link may open.
func (d *Decoder) urlLink(url, hint, expire, source string) *Link {
	if url == "" {
		return nil
	}
	if !linkURLOK(url) {
		d.warnOnce("href:"+strings.ToLower(clip(url, 24)), "a link to "+strconv.Quote(clip(url, 60))+" was not made: only http, https, mailto and telnet addresses open")
		return nil
	}
	return &Link{Kind: LinkURL, URL: url, Hint: hint, Expire: expire, Source: source}
}

// expandArgs expands entities in a tag's attribute values and words before the tag is acted on, as
// the specification has it (<SEND "get &quot;sword&quot;"> sends get "sword"). &text; is left: SEND
// and custom elements fill it in when the element ends. The result is a literal string: it is not
// expanded again and never split.
func (d *Decoder) expandArgs(a *tagArgs) *tagArgs {
	for k, v := range a.kv {
		a.kv[k] = d.expandAttr(v)
	}
	for i, v := range a.pos {
		a.pos[i] = d.expandAttr(v)
	}
	return a
}

func (d *Decoder) expandAttr(v string) string {
	if !strings.Contains(v, "&") {
		return v
	}
	var b strings.Builder
	for i := 0; i < len(v); {
		if v[i] == '&' {
			if len(v)-i >= 6 && strings.EqualFold(v[i:i+6], "&text;") {
				b.WriteString(v[i : i+6])
				i += 6
				continue
			}
			if r, n, ok := d.entityRef(v[i:]); ok {
				b.WriteString(r)
				i += n
				continue
			}
		}
		b.WriteByte(v[i])
		i++
	}
	return b.String()
}

// tagArgs is a parsed tag: positional words in order and name=value pairs (lower-case keys).
type tagArgs struct {
	pos []string
	kv  map[string]string
}

func (a *tagArgs) get(key string, posIdx int) string {
	if v, ok := a.kv[key]; ok {
		return v
	}
	if posIdx >= 0 && posIdx < len(a.pos) {
		return a.pos[posIdx]
	}
	return ""
}

func (a *tagArgs) flag(name string) bool {
	for _, p := range a.pos {
		if strings.EqualFold(p, name) {
			return true
		}
	}
	return false
}

func parseArgs(s string) *tagArgs {
	a := &tagArgs{kv: map[string]string{}}
	for i := 0; i < len(s); {
		for i < len(s) && isSpace(s[i]) {
			i++
		}
		if i >= len(s) {
			break
		}
		start := i
		var key string
		if s[i] != '"' && s[i] != '\'' {
			for i < len(s) && !isSpace(s[i]) && s[i] != '=' {
				i++
			}
			if i < len(s) && s[i] == '=' {
				key = strings.ToLower(s[start:i])
				i++
			} else {
				a.pos = append(a.pos, s[start:i])
				continue
			}
		}
		var val string
		if i < len(s) && (s[i] == '"' || s[i] == '\'') {
			q := s[i]
			j := strings.IndexByte(s[i+1:], q)
			if j < 0 {
				val, i = s[i+1:], len(s)
			} else {
				val, i = s[i+1:i+1+j], i+2+j
			}
		} else {
			j := i
			for i < len(s) && !isSpace(s[i]) {
				i++
			}
			val = s[j:i]
		}
		if key == "" {
			a.pos = append(a.pos, val)
		} else {
			a.kv[key] = val
		}
	}
	return a
}

func isSpace(c byte) bool { return c == ' ' || c == '\t' }

func splitName(body string) (name, rest string) {
	body = strings.TrimSpace(body)
	i := 0
	for i < len(body) && !isSpace(body[i]) {
		i++
	}
	return strings.ToLower(body[:i]), body[i:]
}

// tag handles one tag body (between < and >). It reports false when the tag is to be shown as text.
func (d *Decoder) tag(body string, depth int) bool {
	if strings.HasPrefix(body, "!--") {
		d.tagged = true
		return true
	}
	name, rest := splitName(body)
	if name == "" {
		return false
	}
	var ok bool
	if d.mxpOn {
		ok = d.mxpTag(name, rest, depth)
	} else {
		ok = d.puebloTag(name, rest)
	}
	if ok {
		d.tagged = true
	}
	return ok
}

// mxpOpenTags are the tags allowed on a line in open mode. Mudlet also allows the headings and the
// rule there (MUSHclient makes them secure); they only style, so they are open here.
var mxpOpenTags = map[string]bool{
	"b": true, "bold": true, "strong": true, "i": true, "italic": true, "em": true,
	"u": true, "underline": true, "s": true, "strikeout": true, "strike": true,
	"c": true, "color": true, "h": true, "high": true, "font": true,
	"nobr": true, "p": true, "br": true, "sbr": true, "small": true, "tt": true,
	"h1": true, "h2": true, "h3": true, "h4": true, "h5": true, "h6": true, "hr": true,
}

var mxpWave2 = map[string]bool{
	"image": true, "sound": true, "music": true, "frame": true, "dest": true, "gauge": true,
	"stat": true, "relocate": true, "user": true, "password": true, "filter": true,
}

var mxpSecureTags = map[string]bool{
	"send": true, "a": true, "!element": true, "!el": true, "!entity": true, "!en": true,
	"!attlist": true, "!at": true, "!tag": true, "var": true, "v": true, "expire": true,
	"version": true, "support": true, "reset": true,
}

func (d *Decoder) mxpTag(name, rest string, depth int) bool {
	closing := strings.HasPrefix(name, "/")
	base := strings.TrimPrefix(name, "/")
	el := d.elems[base]
	secureTag := mxpSecureTags[base] || mxpWave2[base] || (el != nil && !el.open)
	known := mxpOpenTags[base] || mxpSecureTags[base] || mxpWave2[base] || el != nil
	secure := d.secureNow()
	if d.tempSecure {
		d.tempSecure = false
	}
	if closing {
		for i := len(d.stack) - 1; i >= 0; i-- {
			if d.stack[i].tag == base {
				d.closeTo(i)
				return true
			}
		}
		if secureTag && !secure || !known {
			return false // refused on an open line, or not a tag we know: shown as the text it is
		}
		return true
	}
	if secureTag && !secure {
		return false
	}
	if !known {
		// shown as text, on a secure line too (Mudlet), so a mistake in the game is visible; said once
		if secure {
			d.warnOnce("tag:"+base, "unknown MXP tag <"+clip(base, 40)+"> shown as text")
		}
		return false
	}
	a := parseArgs(rest)
	switch base {
	case "!element", "!el", "!attlist", "!at", "!entity", "!en":
		// definitions keep their entities until the element or entity is used
	default:
		d.expandArgs(a)
	}
	switch base {
	case "b", "bold", "strong", "h", "high":
		d.push(base, secure, func(st *style) { st.attr |= Bold })
	case "i", "italic", "em":
		d.push(base, secure, func(st *style) { st.attr |= Italic })
	case "u", "underline":
		d.push(base, secure, func(st *style) { st.attr |= Underline })
	case "s", "strikeout", "strike":
		d.push(base, secure, func(st *style) { st.attr |= Strike })
	case "small", "tt":
		d.push(base, secure, func(st *style) { st.tags = append(st.tags, "mxp:"+base) })
	case "c", "color":
		fg, bg := a.get("fore", 0), a.get("back", 1)
		d.push(base, secure, func(st *style) { applyColors(st, fg, bg) })
	case "font": // face and size never override the user's font
		fg, bg := a.get("color", 2), a.get("back", 3)
		if fg == "" {
			fg = a.get("fore", -1)
		}
		d.push(base, secure, func(st *style) { applyColors(st, fg, bg) })
	case "h1", "h2", "h3", "h4", "h5", "h6":
		d.push(base, secure, func(st *style) {
			st.attr |= Bold
			if base == "h1" || base == "h2" {
				st.attr |= Underline
			}
			st.tags = append(st.tags, "mxp:"+base)
		})
	case "nobr":
		d.nobr = true // the next newline from the game is not shown: the next line joins this one
	case "image":
		d.mxpImage(a)
	case "br":
		d.breakLine()
	case "sbr":
		d.text(" ")
	case "p":
		if e := d.push(base, secure, nil); e != nil {
			e.para = true
		}
	case "hr":
		if len(d.cur) > 0 {
			d.breakLine()
		}
		d.cur = append(d.cur, Span{Tags: []string{"hr"}})
		d.breakLine()
	case "reset":
		d.closeAll()
	case "send":
		d.openSend(a, secure)
	case "a":
		l := d.urlLink(a.get("href", 0), a.get("hint", 1), a.get("expire", -1), "mxp")
		d.push(base, secure, func(st *style) { st.link = l })
	case "expire":
		d.expire(a.get("name", 0))
	case "var", "v":
		if e := d.push(base, secure, nil); e != nil {
			e.collect, e.varName, e.varArgs = true, strings.ToLower(a.get("name", 0)), a
		}
	case "!entity", "!en":
		d.defineEntity(a)
	case "!element", "!el":
		d.defineElement(a)
	case "!attlist", "!at":
		if el := d.elems[strings.ToLower(a.get("name", 0))]; el != nil {
			el.atts = parseAtts(a.get("att", 1))
		}
	case "!tag":
		// tag numbers for room/user modes: parsed, nothing to do yet
	case "version":
		if len(a.pos) > 0 || a.kv["style"] != "" {
			// <VERSION n> tells us the game's style sheet version: noted, and not answered
			d.style = a.kv["style"]
			if d.style == "" {
				d.style = a.pos[0]
			}
			return true
		}
		reply := fmt.Sprintf("\x1b[1z<VERSION MXP=1.0 CLIENT=%s VERSION=%s", d.o.Client, nz(d.o.Version, "0"))
		if d.style != "" {
			reply += " STYLE=" + d.style
		}
		d.res.Replies = append(d.res.Replies, reply+">")
	case "support":
		d.res.Replies = append(d.res.Replies, "\x1b[1z"+supports(a.pos))
	default:
		if mxpWave2[base] {
			d.res.Events = append(d.res.Events, IgnoredEvent{Tag: base})
			return true
		}
		if el != nil {
			d.expandElement(el, a, secure, depth)
		}
	}
	return true
}

func nz(s, def string) string {
	if s == "" {
		return def
	}
	return s
}

// push opens a tag: saves the style, applies f, and returns the entry (nil when the stack is full).
func (d *Decoder) push(tag string, secure bool, f func(*style)) *entry {
	if len(d.stack) >= d.limits().Stack {
		if !d.stackWarned {
			d.stackWarned = true
			d.res.Events = append(d.res.Events, WarningEvent{Message: "too many open tags; further tags ignored"})
		}
		return nil
	}
	e := &entry{tag: tag, saved: d.st, secure: secure}
	e.saved.tags = slices.Clone(d.st.tags)
	if f != nil {
		f(&d.st)
	}
	d.stack = append(d.stack, e)
	return e
}

// closeTo closes stack[i] and everything above it, innermost first.
func (d *Decoder) closeTo(i int) {
	for len(d.stack) > i {
		e := d.stack[len(d.stack)-1]
		d.stack = d.stack[:len(d.stack)-1]
		d.st = e.saved
		d.finish(e)
	}
}

func (d *Decoder) closeAll() {
	if len(d.stack) > 0 && d.res != nil {
		d.closeTo(0)
	}
	d.stack = nil
	d.st = style{}
}

func (d *Decoder) finish(e *entry) {
	text := e.buf.String()
	switch {
	case e.link != nil:
		finishSend(e.link, e.attrs, text)
		d.res.Events = append(d.res.Events, TagEvent{Tag: "send", Attrs: e.attrs, Actions: slices.Clone(e.link.Hrefs), Text: text})
	case e.elem != nil:
		el := e.elem
		if f := strings.TrimSpace(el.flag); f != "" {
			name := strings.TrimSpace(strings.TrimPrefix(strings.ToLower(f), "set "))
			d.setEntity(name, text, false, false)
		}
		d.res.Events = append(d.res.Events,
			ElementEvent{Name: el.name, Attrs: e.attrs, Text: text},
			TagEvent{Tag: el.name, Attrs: e.attrs, Text: text})
	case e.varName != "":
		d.setEntity(e.varName, text, e.varArgs.flag("publish"), e.varArgs.flag("private"))
	case e.para:
		d.breakLine()
	}
}

func (d *Decoder) openSend(a *tagArgs, secure bool) {
	kind := LinkSend
	if a.flag("prompt") {
		kind = LinkPrompt
	}
	l := &Link{Kind: kind, Expire: a.get("expire", -1), Source: "mxp"}
	attrs := map[string]string{"href": a.get("href", 0), "hint": a.get("hint", 1)}
	if l.Expire != "" {
		attrs["expire"] = l.Expire
	}
	if e := d.push("send", secure, func(st *style) { st.link = l }); e != nil {
		e.link, e.attrs, e.collect = l, attrs, true
	}
}

// finishSend fills a SEND link once its text is known. Hrefs split on '|' into a menu; a hint list
// one longer than the hrefs starts with the tooltip. Commands are never split any other way: a
// "%;" or newline stays literal inside its command.
func finishSend(l *Link, attrs map[string]string, text string) {
	href := attrs["href"]
	if href == "" {
		href = text
	}
	href = strings.ReplaceAll(href, "&text;", text)
	l.Hrefs = strings.Split(href, "|")
	l.Action = l.Hrefs[0]
	if h := attrs["hint"]; h != "" {
		hints := strings.Split(strings.ReplaceAll(h, "&text;", text), "|")
		switch {
		case len(hints) == len(l.Hrefs)+1:
			l.Hint, l.Hints = hints[0], hints[1:]
		case len(hints) == len(l.Hrefs):
			l.Hint, l.Hints = hints[0], hints
		default:
			l.Hint = hints[0]
		}
	}
}

func (d *Decoder) expire(name string) {
	// <EXPIRE> with no name expires every named link; with a name, the links of that name
	strip := func(spans []Span) {
		for i := range spans {
			if l := spans[i].Link; l != nil && l.Expire != "" && (name == "" || strings.EqualFold(l.Expire, name)) {
				spans[i].Link = nil
			}
		}
	}
	for i := range d.res.Lines {
		strip(d.res.Lines[i].Spans)
	}
	strip(d.cur)
	d.res.Events = append(d.res.Events, ExpireEvent{Name: name})
}

func (d *Decoder) setEntity(name, value string, publish, private bool) {
	if name == "" {
		return
	}
	lim := d.limits()
	if len(value) > lim.EntityBytes {
		value = value[:lim.EntityBytes]
		d.res.Events = append(d.res.Events, WarningEvent{Message: "entity " + name + " truncated"})
	}
	if _, ok := d.ents[name]; !ok {
		if len(d.entOrder) >= lim.Entities {
			oldest := d.entOrder[0]
			d.entOrder = d.entOrder[1:]
			delete(d.ents, oldest)
			d.res.Events = append(d.res.Events, WarningEvent{Message: "entity table full; dropped " + oldest})
		}
		d.entOrder = append(d.entOrder, name)
	}
	d.ents[name] = value
	d.res.Events = append(d.res.Events, EntityEvent{Name: name, Value: value, Publish: publish, Private: private})
}

func (d *Decoder) deleteEntity(name string) {
	if _, ok := d.ents[name]; !ok {
		return
	}
	delete(d.ents, name)
	d.entOrder = slices.DeleteFunc(d.entOrder, func(s string) bool { return s == name })
	d.res.Events = append(d.res.Events, EntityEvent{Name: name, Deleted: true})
}

func (d *Decoder) defineEntity(a *tagArgs) {
	name := strings.ToLower(a.get("name", 0))
	if name == "" {
		return
	}
	value := a.get("value", 1)
	switch {
	case a.flag("delete"):
		d.deleteEntity(name)
		return
	case a.flag("add"):
		if old, ok := d.ents[name]; ok && old != "" {
			value = old + "|" + value
		}
	case a.flag("remove"):
		old := strings.Split(d.ents[name], "|")
		old = slices.DeleteFunc(old, func(s string) bool { return s == value })
		value = strings.Join(old, "|")
	}
	d.setEntity(name, value, a.flag("publish"), a.flag("private"))
}

func (d *Decoder) defineElement(a *tagArgs) {
	name := strings.ToLower(a.get("name", 0))
	if name == "" || mxpOpenTags[name] || mxpSecureTags[name] {
		return
	}
	if a.flag("delete") {
		delete(d.elems, name)
		d.elOrder = slices.DeleteFunc(d.elOrder, func(s string) bool { return s == name })
		return
	}
	def := a.get("definition", -1)
	if def == "" && len(a.pos) > 1 && !isElementKeyword(a.pos[1]) {
		def = a.pos[1]
	}
	if len(def) > d.limits().EntityBytes {
		def = def[:d.limits().EntityBytes]
	}
	el := &element{name: name, def: def, atts: parseAtts(a.get("att", -1)), flag: a.get("flag", -1), open: a.flag("open"), empty: a.flag("empty")}
	if _, ok := d.elems[name]; !ok {
		if len(d.elOrder) >= d.limits().Elements {
			oldest := d.elOrder[0]
			d.elOrder = d.elOrder[1:]
			delete(d.elems, oldest)
			d.res.Events = append(d.res.Events, WarningEvent{Message: "element table full; dropped " + oldest})
		}
		d.elOrder = append(d.elOrder, name)
	}
	d.elems[name] = el
}

// isElementKeyword reports whether a word of <!ELEMENT> is one of its keywords, not a definition.
func isElementKeyword(w string) bool {
	switch strings.ToLower(w) {
	case "open", "empty", "delete":
		return true
	}
	return false
}

func parseAtts(s string) []attDef {
	var out []attDef
	a := parseArgs(s)
	for _, p := range a.pos {
		out = append(out, attDef{name: strings.ToLower(p)})
	}
	for k, v := range a.kv {
		out = append(out, attDef{name: k, def: v})
	}
	slices.SortStableFunc(out, func(x, y attDef) int { return strings.Compare(x.name, y.name) })
	// keep declaration order for positional mapping: positional names first, as written
	order := map[string]int{}
	for i, p := range a.pos {
		order[strings.ToLower(p)] = i
	}
	slices.SortStableFunc(out, func(x, y attDef) int {
		xi, xok := order[x.name]
		yi, yok := order[y.name]
		switch {
		case xok && yok:
			return xi - yi
		case xok:
			return -1
		case yok:
			return 1
		}
		return 0
	})
	return out
}

// expandElement opens a custom element: its definition's tags run in its place, with &att;
// replaced by the use's attribute values.
func (d *Decoder) expandElement(el *element, a *tagArgs, secure bool, depth int) {
	if depth >= d.limits().Depth {
		d.res.Events = append(d.res.Events, WarningEvent{Message: "element nesting too deep: " + el.name})
		return
	}
	attrs := map[string]string{}
	for i, at := range el.atts {
		v, ok := a.kv[at.name]
		if !ok && i < len(a.pos) {
			v, ok = a.pos[i], true
		}
		if !ok {
			v = at.def
		}
		attrs[at.name] = v
	}
	def := el.def
	for k, v := range attrs {
		def = strings.ReplaceAll(def, "&"+k+";", v)
	}
	e := d.push(el.name, secure, nil)
	if e == nil {
		return
	}
	e.elem, e.attrs, e.collect = el, attrs, true
	d.run(def, depth+1)
	if el.empty {
		for i := len(d.stack) - 1; i >= 0; i-- {
			if d.stack[i] == e {
				d.closeTo(i)
				break
			}
		}
	}
}

var stdEntities = map[string]string{"lt": "<", "gt": ">", "amp": "&", "quot": "\"", "apos": "'", "nbsp": " "}

// entityRef decodes "&name;" or "&#NN;" at the start of s.
func (d *Decoder) entityRef(s string) (string, int, bool) {
	end := strings.IndexByte(s, ';')
	if end < 2 || end > 64 {
		return "", 0, false
	}
	name := s[1:end]
	if name[0] == '#' {
		var n int64
		var err error
		if len(name) > 1 && (name[1] == 'x' || name[1] == 'X') {
			n, err = strconv.ParseInt(name[2:], 16, 32)
		} else {
			n, err = strconv.ParseInt(name[1:], 10, 32)
		}
		if err != nil || n <= 0 || n > 0x10FFFF {
			return "", 0, false
		}
		if n >= 0xD800 && n <= 0xDFFF || n >= 0x80 && n <= 0x9F {
			return "\uFFFD", end + 1, true // a surrogate or a C1 control is not a character
		}
		return string(rune(n)), end + 1, true
	}
	for _, c := range name {
		if !(c == '_' || c == '-' || c == '.' || c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z') {
			return "", 0, false
		}
	}
	key := strings.ToLower(name)
	if v, ok := stdEntities[key]; ok {
		if key == "nbsp" && !d.mxpOn {
			return "\u00a0", end + 1, true // Pueblo keeps it: white space collapsing leaves it alone
		}
		return v, end + 1, true
	}
	if d.mxpOn {
		if v, ok := d.ents[key]; ok {
			return v, end + 1, true
		}
	}
	// the HTML names (the Latin-1 letters and symbols, &hellip; &mdash; ...), case-sensitive
	if v := html.UnescapeString("&" + name + ";"); v != "&"+name+";" {
		return v, end + 1, true
	}
	return "", 0, false
}

// supported lists the MXP elements answered "+".
var supported = []string{"a", "b", "bold", "br", "c", "color", "em", "expire", "font", "h", "h1", "h2", "h3", "h4", "h5", "h6", "high", "hr", "i", "image", "italic", "nobr", "p", "reset", "s", "sbr", "send", "small", "strikeout", "strong", "support", "tt", "u", "underline", "v", "var", "version", "!attlist", "!element", "!entity"}

// supportedAttrs are the attributes of the elements we act on. A request for tag.attribute is
// answered "+" only for these (an unknown attribute is "-").
var supportedAttrs = map[string][]string{
	"send":  {"href", "hint", "prompt", "expire"},
	"a":     {"href", "hint", "expire"},
	"image": {"fname", "url", "t", "h", "w", "align"},
	"color": {"fore", "back"},
	"c":     {"fore", "back"},
	"font":  {"color", "back"},
	"var":   {"publish", "private", "delete", "add", "remove"},
	"v":     {"publish", "private", "delete", "add", "remove"},
}

func supports(asked []string) string {
	var b strings.Builder
	b.WriteString("<SUPPORTS")
	if len(asked) == 0 {
		for _, s := range supported {
			b.WriteString(" +" + s)
			for _, at := range supportedAttrs[s] {
				b.WriteString(" +" + s + "." + at)
			}
		}
	} else {
		for _, q := range asked {
			q = strings.ToLower(q)
			tag, attr, hasAttr := strings.Cut(q, ".")
			ok := slices.Contains(supported, tag)
			if ok && hasAttr && attr != "*" {
				ok = slices.Contains(supportedAttrs[tag], attr)
			}
			if ok {
				b.WriteString(" +" + q)
			} else {
				b.WriteString(" -" + q)
			}
		}
	}
	b.WriteString(">")
	return b.String()
}
