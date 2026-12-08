// SPDX-License-Identifier: GPL-3.0-or-later

package gnext

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
)

// Welcome is the parsed GNext.Core.Welcome (SPEC.2 section 2.2.2). Optional fields are zero or nil
// when the server does not send them.
type Welcome struct {
	Edition  int            `json:"edition"`
	Server   *ServerInfo    `json:"server,omitempty"`
	Features map[string]int `json:"features,omitempty"`
	Limits   Limits         `json:"limits"`
	Commands []Command      `json:"commands,omitempty"`
	Packages []PackageOffer `json:"packages,omitempty"`
	Assets   *Assets        `json:"assets,omitempty"`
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

// Command is one entry of the command catalogue (SPEC.2 section 2.4.2).
type Command struct {
	Name     string             `json:"name"`
	Args     map[string]ArgSpec `json:"args,omitempty"`
	Mutating bool               `json:"mutating,omitempty"`
	Text     string             `json:"text,omitempty"`
	RatePerS float64            `json:"rate_per_s,omitempty"`
}

// ArgSpec describes one argument of a command.
type ArgSpec struct {
	Type     string   `json:"type"`
	Min      *float64 `json:"min,omitempty"`
	Max      *float64 `json:"max,omitempty"`
	MaxLen   *int     `json:"maxlen,omitempty"`
	Values   []string `json:"values,omitempty"`
	Pattern  string   `json:"pattern,omitempty"`
	Required bool     `json:"required,omitempty"`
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
	if fresh && len(s.wanted) > 0 {
		reqs := make([]SubReq, 0, len(s.wanted))
		for _, k := range sortedKeys(s.wanted) {
			reqs = append(reqs, s.wanted[k])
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

// sendClient sends GNext.Core.Client: the classes and widgets the client can draw, and max_body when
// it differs from the default (SPEC.2 section 2.2.2).
func (c *Client) sendClient(session string, s *session) error {
	body := map[string]any{"classes": c.o.Classes}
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
