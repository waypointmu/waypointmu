// SPDX-License-Identifier: GPL-3.0-or-later

package remote

import (
	"slices"
	"strings"
	"time"

	"github.com/itsnotyoutoday/waypointmu/line"
	"github.com/itsnotyoutoday/waypointmu/swp/proto"
)

// LineOf is an SWP entry line as the engine's line.Line: what an in-process head is posted.
// The echo and system kinds become the Local and Script origins.
func LineOf(l proto.Line) line.Line {
	out := line.Line{Seq: l.Seq, Session: l.Session, Prompt: l.Prompt, Spans: SpansOf(l.Spans), Gagged: l.Gag}
	if l.Ts > 0 {
		out.Time = time.UnixMilli(l.Ts)
	}
	switch l.Kind {
	case proto.KindEcho:
		out.Origin = line.Local
	case proto.KindSystem:
		out.Origin = line.Script
	default:
		out.Origin = line.Game
	}
	return out
}

var attrBits = []struct {
	a   line.Attr
	get func(*proto.Span) *bool
}{
	{line.Bold, func(s *proto.Span) *bool { return &s.B }},
	{line.Dim, func(s *proto.Span) *bool { return &s.Dim }},
	{line.Italic, func(s *proto.Span) *bool { return &s.I }},
	{line.Underline, func(s *proto.Span) *bool { return &s.U }},
	{line.Strike, func(s *proto.Span) *bool { return &s.St }},
	{line.Blink, func(s *proto.Span) *bool { return &s.Blink }},
	{line.Reverse, func(s *proto.Span) *bool { return &s.Rev }},
	{line.Overline, func(s *proto.Span) *bool { return &s.Ov }},
	{line.Hidden, func(s *proto.Span) *bool { return &s.Hid }},
}

// SpansOf converts SWP spans. A span with the whole link (lk) gets it exactly; one with only the
// classic link string gets a URL link when it looks like one, else a send link.
func SpansOf(in []proto.Span) []line.Span {
	out := make([]line.Span, 0, len(in))
	for _, s := range in {
		sp := line.Span{Text: s.S, Fg: colorOf(s.Fg), Bg: colorOf(s.Bg)}
		for _, a := range attrBits {
			if *a.get(&s) {
				sp.Attr |= a.a
			}
		}
		switch {
		case s.Lk != nil:
			sp.Link = LinkOf(*s.Lk)
		case s.Link != "":
			if strings.Contains(s.Link, "://") {
				sp.Link = &line.Link{Kind: line.LinkURL, URL: s.Link}
			} else {
				sp.Link = &line.Link{Kind: line.LinkSend, Action: s.Link, Hrefs: []string{s.Link}}
			}
		}
		if s.Tags != "" {
			sp.Tags = strings.Fields(s.Tags)
		}
		out = append(out, sp)
	}
	return out
}

// LinkOf is a wire link as the engine's.
func LinkOf(r proto.LinkRef) *line.Link {
	l := &line.Link{URL: r.URL, Hint: r.Hint, Expire: r.Expire, Source: r.Source, Hrefs: slices.Clone(r.Hrefs), Hints: slices.Clone(r.Hints)}
	switch r.Kind {
	case "url":
		l.Kind = line.LinkURL
	case "prompt":
		l.Kind = line.LinkPrompt
	default:
		l.Kind = line.LinkSend
	}
	if len(l.Hrefs) > 0 {
		l.Action = l.Hrefs[0]
	}
	return l
}

// LinkRefOf is the engine's link on the wire. Action travels as the first href (it is Hrefs[0]
// whenever there are hrefs).
func LinkRefOf(l line.Link) *proto.LinkRef {
	r := &proto.LinkRef{URL: l.URL, Hint: l.Hint, Expire: l.Expire, Source: l.Source, Hrefs: slices.Clone(l.Hrefs), Hints: slices.Clone(l.Hints)}
	switch l.Kind {
	case line.LinkURL:
		r.Kind = "url"
	case line.LinkPrompt:
		r.Kind = "prompt"
	default:
		r.Kind = "send"
	}
	if l.Action != "" && (len(r.Hrefs) == 0 || r.Hrefs[0] != l.Action) {
		r.Hrefs = append([]string{l.Action}, r.Hrefs...)
	}
	return r
}

// ProtoSpans converts the engine's spans to SWP spans with every optional member; the classic
// link string stays set for peers that only know it.
func ProtoSpans(in []line.Span) []proto.Span {
	out := make([]proto.Span, 0, len(in))
	for _, s := range in {
		sp := proto.Span{S: s.Text, Fg: protoColor(s.Fg), Bg: protoColor(s.Bg)}
		for _, a := range attrBits {
			*a.get(&sp) = s.Attr&a.a != 0
		}
		if s.Link != nil {
			sp.Lk = LinkRefOf(*s.Link)
			if s.Link.Kind == line.LinkURL {
				sp.Link = s.Link.URL
			} else if len(sp.Lk.Hrefs) > 0 {
				sp.Link = sp.Lk.Hrefs[0]
			}
		}
		if len(s.Tags) > 0 {
			sp.Tags = strings.Join(s.Tags, " ")
		}
		out = append(out, sp)
	}
	return out
}

func protoColor(c line.Color) *proto.Color {
	var out proto.Color
	switch c.Kind {
	case line.Indexed:
		out = proto.Palette(c.Index)
	case line.RGB:
		out = proto.RGB(uint8(c.RGB>>16), uint8(c.RGB>>8), uint8(c.RGB))
	default:
		return nil
	}
	return &out
}

func colorOf(c *proto.Color) line.Color {
	if c == nil {
		return line.Color{}
	}
	if c.IsTrueColor() {
		r, g, b := c.Components()
		return line.RGBColor(uint32(r)<<16 | uint32(g)<<8 | uint32(b))
	}
	return line.IndexColor(c.Index())
}
