// SPDX-License-Identifier: GPL-3.0-or-later

package bufstore

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/line"
)

// Kind is what produced a line.
type Kind uint8

const (
	Game   Kind = iota // text the world sent
	Prompt             // a prompt the world sent (shown in the input window, not the scrollback)
	Echo               // what the player typed, echoed locally
	Script             // what a trigger, hook or script printed
	System             // the client's own notices
)

var kindNames = []string{"game", "prompt", "echo", "script", "system"}

func (k Kind) String() string {
	if int(k) < len(kindNames) {
		return kindNames[k]
	}
	return fmt.Sprintf("kind%d", k)
}

// ParseKind is the inverse of Kind.String.
func ParseKind(s string) (Kind, bool) {
	i := slices.Index(kindNames, s)
	return Kind(i), i >= 0
}

// Record is one line of a world's buffer, as it was displayed.
type Record struct {
	World   string
	Seq     uint64 // the line's number in its world's buffer, set by Append (gapless, never reused)
	Time    time.Time
	Kind    Kind
	Spans   []line.Span // as displayed (after hilites and substitutions)
	Raw     []line.Span // as the game sent it, when that differs from Spans (nil otherwise)
	Gagged  bool        // received but not shown (a gag): kept for the record, skipped when drawn
	Author  string      // who typed an echoed line: a device name, or "" for this client
	Session string      // the engine's session id at the time (informational)
	Private bool        // never written (see the package comment)
}

// Text is the record's plain text.
func (r Record) Text() string {
	var b strings.Builder
	for _, s := range r.Spans {
		b.WriteString(s.Text)
	}
	return b.String()
}

// Line is the record as the engine's line.Line (Gagged and the origin carried over).
func (r Record) Line() line.Line {
	l := line.Line{Seq: r.Seq, Session: r.Session, Spans: r.Spans, Prompt: r.Kind == Prompt, Time: r.Time, Gagged: r.Gagged}
	switch r.Kind {
	case Echo:
		l.Origin = line.Local
	case Script, System:
		l.Origin = line.Script
	default:
		l.Origin = line.Game
	}
	return l
}

// The stored form: short, stable names (a schema change adds members, never renames them).

type recJSON struct {
	T    int64      `json:"t"` // unix microseconds
	K    Kind       `json:"k,omitempty"`
	S    []spanJSON `json:"s,omitempty"`
	R    []spanJSON `json:"r,omitempty"`
	G    bool       `json:"g,omitempty"`
	A    string     `json:"a,omitempty"`
	Sess string     `json:"x,omitempty"`
}

type spanJSON struct {
	T    string    `json:"t,omitempty"`
	F    uint32    `json:"f,omitempty"` // colour: kind<<24 | index or 0xRRGGBB; 0 the default
	B    uint32    `json:"b,omitempty"`
	A    line.Attr `json:"a,omitempty"`
	L    *linkJSON `json:"l,omitempty"`
	Tags []string  `json:"g,omitempty"`
}

type linkJSON struct {
	K  line.LinkKind `json:"k,omitempty"`
	U  string        `json:"u,omitempty"`
	A  string        `json:"a,omitempty"`
	H  string        `json:"h,omitempty"`
	Hr []string      `json:"hr,omitempty"`
	Hn []string      `json:"hn,omitempty"`
	E  string        `json:"e,omitempty"`
	S  string        `json:"s,omitempty"`
}

func colorOut(c line.Color) uint32 {
	switch c.Kind {
	case line.Indexed:
		return 1<<24 | uint32(c.Index)
	case line.RGB:
		return 2<<24 | c.RGB&0xFFFFFF
	}
	return 0
}

func colorIn(v uint32) (line.Color, error) {
	switch v >> 24 {
	case 0:
		if v != 0 {
			return line.Color{}, errors.New("bufstore: bad colour")
		}
		return line.Color{}, nil
	case 1:
		return line.IndexColor(uint8(v)), nil
	case 2:
		return line.RGBColor(v & 0xFFFFFF), nil
	}
	return line.Color{}, errors.New("bufstore: bad colour")
}

func spansOut(in []line.Span) []spanJSON {
	if in == nil {
		return nil
	}
	out := make([]spanJSON, len(in))
	for i, s := range in {
		o := spanJSON{T: s.Text, F: colorOut(s.Fg), B: colorOut(s.Bg), A: s.Attr, Tags: s.Tags}
		if l := s.Link; l != nil {
			o.L = &linkJSON{K: l.Kind, U: l.URL, A: l.Action, H: l.Hint, Hr: l.Hrefs, Hn: l.Hints, E: l.Expire, S: l.Source}
		}
		out[i] = o
	}
	return out
}

func spansIn(in []spanJSON) ([]line.Span, error) {
	if in == nil {
		return nil, nil
	}
	out := make([]line.Span, len(in))
	for i, s := range in {
		fg, err := colorIn(s.F)
		if err != nil {
			return nil, err
		}
		bg, err := colorIn(s.B)
		if err != nil {
			return nil, err
		}
		o := line.Span{Text: s.T, Fg: fg, Bg: bg, Attr: s.A, Tags: s.Tags}
		if l := s.L; l != nil {
			o.Link = &line.Link{Kind: l.K, URL: l.U, Action: l.A, Hint: l.H, Hrefs: l.Hr, Hints: l.Hn, Expire: l.E, Source: l.S}
		}
		out[i] = o
	}
	return out, nil
}

func encodeRecord(r *Record) ([]byte, error) {
	return json.Marshal(recJSON{T: r.Time.UnixMicro(), K: r.Kind, S: spansOut(r.Spans), R: spansOut(r.Raw), G: r.Gagged, A: r.Author, Sess: r.Session})
}

func decodeRecord(b []byte, r *Record) error {
	var j recJSON
	if err := json.Unmarshal(b, &j); err != nil {
		return err
	}
	var err error
	if r.Spans, err = spansIn(j.S); err != nil {
		return err
	}
	if r.Raw, err = spansIn(j.R); err != nil {
		return err
	}
	r.Time, r.Kind, r.Gagged, r.Author, r.Session = time.UnixMicro(j.T), j.K, j.G, j.A, j.Sess
	return nil
}
