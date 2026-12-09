// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Welcome is the parsed GNext.Core.Welcome (SPEC.2 section 2.2.2). Optional fields are zero or nil
// when the server does not send them.
type Welcome struct {
	Edition  int            `json:"edition"`
	Server   *ServerInfo    `json:"server,omitempty"`
	Features map[string]int `json:"features,omitempty"`
	// Unsupported names the parts of the standard the server lacks (SPEC.2 section 2.2.1).
	Unsupported []string       `json:"unsupported,omitempty"`
	Limits      Limits         `json:"limits"`
	Packages    []PackageOffer `json:"packages,omitempty"`
	Assets      *Assets        `json:"assets,omitempty"`
}

// ServerInfo is the informative server name and version.
type ServerInfo struct {
	Name    string `json:"name,omitempty"`
	Version string `json:"version,omitempty"`
}

// Limits are the server's limits. A nil field was not announced.
type Limits struct {
	MaxBody    *int `json:"max_body,omitempty"`      // bytes in one body the client may send
	MaxSubs    *int `json:"max_subs,omitempty"`      // active subscriptions
	MaxCmdPerS *int `json:"max_cmd_per_s,omitempty"` // commands per second
}

// PackageOffer is a package the client may offer to install (SPEC.3 section 3.3.9).
type PackageOffer struct {
	ID       string `json:"id"`
	Version  string `json:"version"`
	Manifest string `json:"manifest_sha256,omitempty"` // the identity of the release
	SHA256   string `json:"sha256,omitempty"`          // of the archive's bytes
	Size     int64  `json:"size,omitempty"`
	URL      string `json:"url,omitempty"`
}

// Assets say where the server's packages are fetched: origin + base + "/blob/" + sha256 +
// ".mudcpk".
type Assets struct {
	Origin string `json:"origin"`
	Base   string `json:"base"`
}

// BlobURL is the address of a package archive by its hash (SPEC.3 section 3.3.9, base fetch).
func (a Assets) BlobURL(sha256 string) string {
	return a.Origin + a.Base + "/blob/" + sha256 + ".mudcpk"
}

// parseWelcome reads a welcome. The edition is a number; the specification's examples write it
// as a string ("1"), which is read the same.
func parseWelcome(data json.RawMessage) (Welcome, error) {
	var in struct {
		Welcome
		Edition json.RawMessage `json:"edition"`
	}
	if err := json.Unmarshal(data, &in); err != nil {
		return Welcome{}, err
	}
	w := in.Welcome
	if len(in.Edition) == 0 {
		return w, nil
	}
	var text string
	if json.Unmarshal(in.Edition, &text) != nil {
		text = string(in.Edition)
	}
	n, err := strconv.Atoi(text)
	if err != nil {
		return Welcome{}, fmt.Errorf("bad edition %s", in.Edition)
	}
	w.Edition = n
	return w, nil
}

// onWelcome stores the welcome and answers it with GNext.Core.Client. A welcome on a session with
// no earlier welcome is a fresh session, so the wanted subscriptions are sent again; a later welcome
// (a feature change, SPEC.2 section 2.2.3) replaces the old one and leaves the subscriptions alone.
func (c *Client) onWelcome(session string, s *session, data json.RawMessage) {
	w, err := parseWelcome(data)
	if err != nil {
		c.fail(session, fmt.Errorf("gnext: GNext.Core.Welcome: %w", err))
		return
	}
	// the server uses the lower of the client's revision and its own (SPEC.2 section 2.2.2)
	if w.Edition < 1 || w.Edition > Revision {
		c.fail(session, fmt.Errorf("gnext: welcome edition %d, this client speaks %d", w.Edition, Revision))
		return
	}
	fresh := s.welcome == nil
	s.welcome = &w
	if err := c.sendClient(session, s); err != nil {
		c.fail(session, err)
	}
	defer func() {
		for _, h := range slices.Clone(s.welcomeFns) {
			h.fn(w)
		}
	}()
	if fresh && len(s.wanted) > len(s.ordinary) && !c.ServerLacks(session, PartSubscribe) {
		reqs := make([]SubReq, 0, len(s.wanted))
		for _, k := range sortedKeys(s.wanted) {
			if !Ordinary(k) { // those are held in Core.Supports, not asked again
				reqs = append(reqs, s.wanted[k])
			}
		}
		if err := c.subscribe(session, s, reqs); err != nil {
			// one at a time, so that what cannot be had does not keep back the rest
			for _, r := range reqs {
				if err := c.subscribe(session, s, []SubReq{r}); err != nil {
					c.fail(session, fmt.Errorf("gnext: restoring subscriptions: %w", err))
				}
			}
		}
	}
}

// The parts of the standard that a side may name in "unsupported" (SPEC.2 section 2.2.1).
const (
	PartSubscribe = "GNext.Subscribe"
	PartCmd       = "GNext.Cmd"
	PartLayout    = "GNext.Layout"
	PartPackage   = "GNext.Package"
	PartUpload    = "GNext.Package.Upload"
	PartFrame     = "GNext.Frame"
	PartSound     = "GNext.Sound"
)

// isCore reports whether a part is core: every GMCP+ client supports it and it is never named in "unsupported".
func isCore(part string) bool { return part == PartLayout || part == PartPackage }

// Parts lists the names of the parts, in the order of SPEC.2 section 2.2.1.
var Parts = []string{PartSubscribe, PartCmd, PartLayout, PartPackage, PartUpload, PartFrame, PartSound}

// PartOf is the part a GNext message belongs to ("" when it belongs to none): the longest part name
// that is the message name or a prefix of it, so GNext.Package.Upload.Slot is of GNext.Package.Upload.
func PartOf(msg string) string {
	best := ""
	for _, p := range Parts {
		if len(p) > len(best) && (strings.EqualFold(msg, p) || len(msg) > len(p) && strings.EqualFold(msg[:len(p)+1], p+".")) {
			best = p
		}
	}
	return best
}

// UnsupportedParts is the parts of the standard the options do not provide, in the order of SPEC.2
// section 2.2.1: what a client names in GNext.Core.Client.
func (o Options) UnsupportedParts() []string {
	have := map[string]bool{
		PartSubscribe: true, PartCmd: true,
		PartUpload: o.Upload,
		PartFrame:  o.Frames, PartSound: o.Sound,
	}
	var out []string
	for _, p := range Parts {
		if !isCore(p) && !have[p] {
			out = append(out, p)
		}
	}
	return out
}

// Unsupported is the parts this client names in GNext.Core.Client: those its options do not
// provide, and those it has switched off or on for the session (SetPart).
func (c *Client) Unsupported(session string) []string {
	var over map[string]bool
	if s := c.sess[session]; s != nil {
		over = s.parts
	}
	var out []string
	for _, p := range Parts {
		if isCore(p) {
			continue
		}
		on, set := over[p]
		if !set {
			on = !slices.Contains(c.o.UnsupportedParts(), p)
		}
		if !on {
			out = append(out, p)
		}
	}
	return out
}

// SetPart says that a part of the standard is, or is no longer, supported on a session, as when
// the player turns the terminal bell on: it is a change of the client's unsupported parts, so
// GNext.Core.Client is sent again when the session has a welcome (SPEC.2 section 2.2.3).
func (c *Client) SetPart(session, part string, supported bool) error {
	if isCore(part) {
		return nil // GNext.Layout and GNext.Package are core: never named unsupported (ADR 0017)
	}
	s := c.get(session)
	if s.parts == nil {
		s.parts = map[string]bool{}
	}
	before := slices.Clone(c.Unsupported(session))
	s.parts[part] = supported
	if s.release == nil || s.welcome == nil || slices.Equal(before, c.Unsupported(session)) {
		return nil
	}
	return c.sendClient(session, s)
}

// Lacks reports whether the welcome names a part as unsupported.
func (w Welcome) Lacks(part string) bool {
	return slices.ContainsFunc(w.Unsupported, func(n string) bool { return strings.EqualFold(n, part) })
}

// ServerLacks reports whether the server named a part as unsupported in its welcome. Until a
// welcome has arrived the server is taken to have every part.
func (c *Client) ServerLacks(session, part string) bool {
	s := c.sess[session]
	return s != nil && s.welcome != nil && s.welcome.Lacks(part)
}

// sendClient sends GNext.Core.Client: the classes and widgets the client can draw, max_body when
// it differs from the default, and the parts it lacks (SPEC.2 section 2.2.2).
func (c *Client) sendClient(session string, s *session) error {
	body := map[string]any{"classes": c.o.Classes}
	if u := c.Unsupported(session); len(u) > 0 {
		body["unsupported"] = u
	}
	if len(c.o.Widgets) > 0 {
		body["widgets"] = c.o.Widgets
	}
	if c.o.MaxBody != 0 && c.o.MaxBody != DefaultMaxBody {
		body["max_body"] = c.o.MaxBody
	}
	return c.sendJSON(session, s, "GNext.Core.Client", body)
}

// marshal encodes v as compact JSON.
func marshal(v any) (json.RawMessage, error) {
	b, err := json.Marshal(v)
	if err != nil {
		return nil, err
	}
	return b, nil
}
