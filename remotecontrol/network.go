// SPDX-License-Identifier: GPL-3.0-or-later

package remotecontrol

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/waypointmu/waypointmu/devtools"
	"github.com/waypointmu/waypointmu/diaglog"
)

const maxFrameText = 1500 // of one frame's rendering

// Negotiated is what a host can say about a session beyond its telnet option states.
type Negotiated struct {
	Charset string `json:"charset"`
	UTF8    bool   `json:"utf8"`
	MXP     bool   `json:"mxp"`
	Pueblo  bool   `json:"pueblo"`
}

// Negotiator is a Host that can say what a world has negotiated (session_info uses it if present).
type Negotiator interface {
	Negotiated(world string) (Negotiated, error)
}

type networkIn struct {
	World  string `json:"world,omitempty" jsonschema:"the world's name (may be left out when there is only one)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"how many frames (default 60, at most 500)"`
	Before uint64 `json:"before,omitempty" jsonschema:"only frames older than this seq (page back); the newest limit of them"`
	After  uint64 `json:"after,omitempty" jsonschema:"only frames newer than this seq (page forward); the oldest limit of them"`
	Dir    string `json:"dir,omitempty" jsonschema:"in (from the game), out (to the game) or both (default)"`
	Kind   string `json:"kind,omitempty" jsonschema:"text, neg, sb, cmd, note, mccp, or a protocol: gmcp, msdp, mssp, ttype, naws, charset, mxp ...; default all"`
	Match  string `json:"match,omitempty" jsonschema:"only frames whose rendering contains this (case-insensitive)"`
}

type sessionInfoIn struct {
	World string `json:"world,omitempty" jsonschema:"the world's name (may be left out when there is only one)"`
}

// pick names the world: the one given, or the only one.
func (s *Server) pick(name string) (string, error) {
	if name != "" {
		_, err := s.world(name)
		return name, err
	}
	ws, err := s.cfg.Host.Worlds()
	if err != nil {
		return "", err
	}
	if len(ws) == 1 {
		return ws[0].Name, nil
	}
	return "", fmt.Errorf("say which world: there are %d", len(ws))
}

// renderFrame is one line: seq, time, direction, then what the Developer Tools Network tab shows
// (control characters as \r \n \e \xNN, unknown subnegotiations as hex).
func renderFrame(sc *Scrubber, f devtools.Frame) string {
	arrow := "→"
	if f.Dir == "in" {
		arrow = "←"
	}
	text := devtools.Summary(f)
	if strings.Contains(strings.ToLower(f.Name), ".login") {
		text = "SB " + f.OptName + " " + f.Name + " " + diaglog.Hidden
	}
	via := ""
	if f.Via != "" {
		via = "via " + f.Via + " " // a world a relay holds: what this client received from the relay
	}
	return fmt.Sprintf("%d %s %s %s%s", f.Seq, time.UnixMilli(f.T).Format("15:04:05.000"), arrow, via, clip(sc.Text(text), maxFrameText))
}

func (s *Server) network(_ context.Context, in networkIn) (*mcp.CallToolResult, error) {
	world, err := s.pick(in.World)
	if err != nil {
		return nil, err
	}
	switch in.Dir {
	case "", "both", "in", "out":
	default:
		return nil, fmt.Errorf("dir is in, out or both, not %q", in.Dir)
	}
	hub := s.cfg.Host.DevTools()
	if hub == nil {
		return done("(this client records no network traffic)")
	}
	sc := s.scrub()
	kind := strings.ToLower(in.Kind)
	match := strings.ToLower(in.Match)
	var hits []devtools.Frame
	for _, f := range hub.Frames(world) {
		if (in.Before > 0 && f.Seq >= in.Before) || f.Seq <= in.After {
			continue
		}
		if in.Dir == "in" || in.Dir == "out" {
			if f.Dir != in.Dir {
				continue
			}
		}
		if kind != "" && kind != "all" && f.Kind != kind && f.Proto != kind && strings.ToLower(f.OptName) != kind {
			continue
		}
		if match != "" && !strings.Contains(strings.ToLower(renderFrame(sc, f)), match) {
			continue
		}
		hits = append(hits, f)
	}
	limit := bounded(in.Limit, 60, 500)
	more := 0
	if len(hits) > limit {
		more = len(hits) - limit
		if in.After > 0 && in.Before == 0 {
			hits = hits[:limit]
		} else {
			hits = hits[more:]
		}
	}
	if len(hits) == 0 {
		return done("(no frames; the client records the network while remote control is on, so earlier traffic may be missing)")
	}
	var b strings.Builder
	for _, f := range hits {
		b.WriteString(renderFrame(sc, f))
		b.WriteByte('\n')
	}
	switch {
	case more > 0 && in.After > 0 && in.Before == 0:
		fmt.Fprintf(&b, "(%d more newer: after=%d)\n", more, hits[len(hits)-1].Seq)
	case more > 0:
		fmt.Fprintf(&b, "(%d more older: before=%d)\n", more, hits[0].Seq)
	}
	out := b.String()
	if len(out) > maxOut {
		out = out[len(out)-maxOut:]
	}
	return done("%s", out)
}

func (s *Server) sessionInfo(_ context.Context, in sessionInfoIn) (*mcp.CallToolResult, error) {
	world, err := s.pick(in.World)
	if err != nil {
		return nil, err
	}
	out := map[string]any{"world": world}
	if n, ok := s.cfg.Host.(Negotiator); ok {
		if v, err := n.Negotiated(world); err == nil {
			out["negotiated"] = v
		}
	}
	if hub := s.cfg.Host.DevTools(); hub != nil {
		for _, si := range hub.Snapshot(world).Sessions {
			if si.Name != world {
				continue
			}
			var us, them []string
			for _, o := range si.Options {
				if o.Us {
					us = append(us, o.OptName)
				}
				if o.Them {
					them = append(them, o.OptName)
				}
			}
			out["optionsWeDo"] = us       // WILL, sent by us and accepted
			out["optionsGameDoes"] = them // WILL, sent by the game and accepted
			out["bytes"] = map[string]int64{"in": si.Bytes[0], "out": si.Bytes[1], "wire": si.Wire}
		}
	}
	out["note"] = "the TTYPE/MTTS and NAWS values sent are in `network` (kind ttype, naws)"
	return jsonResult(s.scrub().Value(out))
}
