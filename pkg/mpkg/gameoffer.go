// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// gameoffer.go: a game's package offers for any client, Client.Package (one entry per client) and,
// outside Mudlet mode, Client.GUI. What they say is untrusted: nothing is installed without the
// player's yes, and only a WaypointMU package (.mudcpk) is ever offered for install.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"

	"github.com/waypointmu/waypointmu/perm"
)

// ClientOffer is one entry of a game's offer.
type ClientOffer struct {
	Client  string // who it is for ("": any client)
	Name    string
	Version string
	URL     string
	SHA256  string
}

const (
	maxOfferData    = 64 << 10
	maxOfferEntries = 16
)

// ParseClientOffers reads a Client.Package message (one object, an array, or an object keyed by
// client) or a Client.GUI one ({url, version, sha256} or "version\nurl"). Entries without a url
// are dropped; control characters are removed and long values cut.
func ParseClientOffers(message string, data []byte) []ClientOffer {
	if len(data) > maxOfferData {
		return nil
	}
	clean := func(v any, max int) string {
		var s string
		switch x := v.(type) {
		case string:
			s = x
		case float64:
			s = fmt.Sprint(x)
		default:
			return ""
		}
		s = strings.TrimSpace(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) || unicode.Is(unicode.Cf, r) {
				return -1
			}
			return r
		}, s))
		if len(s) > max {
			return ""
		}
		return s
	}
	var out []ClientOffer
	add := func(client string, v any) {
		m, ok := v.(map[string]any)
		if !ok || len(out) >= maxOfferEntries {
			return
		}
		o := ClientOffer{Client: client, Name: clean(m["name"], 100), Version: clean(m["version"], 40),
			URL: clean(m["url"], 2000), SHA256: strings.ToLower(clean(m["sha256"], 64))}
		if c := clean(m["client"], 40); c != "" {
			o.Client = c
		}
		if o.URL != "" {
			out = append(out, o)
		}
	}
	var v any
	if json.Unmarshal(data, &v) != nil {
		v = string(data)
	}
	if strings.EqualFold(message, "Client.GUI") {
		if s, ok := v.(string); ok {
			version, u, _ := strings.Cut(strings.TrimSpace(s), "\n")
			v = map[string]any{"version": version, "url": strings.TrimSpace(u)}
		}
		add("", v)
		return out
	}
	switch x := v.(type) {
	case []any:
		for _, e := range x {
			add("", e)
		}
	case map[string]any:
		if _, one := x["url"]; one {
			add("", x)
			break
		}
		keys := make([]string, 0, len(x))
		for k := range x {
			keys = append(keys, k)
		}
		slices.Sort(keys)
		for _, k := range keys {
			add(clean(k, 40), x[k])
		}
	}
	return out
}

func (o ClientOffer) ours() bool {
	switch strings.ToLower(o.Client) {
	case "", "waypointmu", "waypoint", "waypointmu-client":
		return true
	}
	return false
}

// installable: WaypointMU's own package format.
func (o ClientOffer) installable() bool {
	u, err := url.Parse(o.URL)
	return err == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && IsStdFile(u.Path)
}

// OfferContext is what the client knows about the connection an offer came over.
type OfferContext struct {
	World string
	Game  string // host:port actually connected to
	// Mudlet: the world runs Mudlet mode, whose layer handles Client.GUI itself.
	Mudlet bool
}

// GameOffered handles a game's Client.Package or Client.GUI message. A WaypointMU package is
// offered to the player under the world's setting for packages a game offers (Never, the
// default: one notice and nothing fetched; Ask or Automatic: fetched and asked, never installed
// unasked). Packages for other clients are reported. On the loop.
func (m *Manager) GameOffered(c OfferContext, message string, data []byte) {
	gui := strings.EqualFold(message, "Client.GUI")
	if !gui && !strings.EqualFold(message, "Client.Package") || gui && c.Mudlet {
		return
	}
	offers := ParseClientOffers(message, data)
	var other []ClientOffer
	for _, o := range offers {
		if o.ours() && o.installable() {
			m.offerStd(c, o)
			return
		}
		other = append(other, o)
	}
	for _, o := range other {
		if !m.offerOnce("seen\x00" + c.World + "\x00" + o.URL + "\x00" + o.Version) {
			continue
		}
		for_ := o.Client
		if for_ == "" {
			for_ = "another client"
			if o.ours() {
				for_ = "WaypointMU, but not as a .mudcpk"
			}
		}
		if m.o.Convert != nil {
			m.o.Convert(c.World, o, func(u, sum string, err error) {
				if err != nil {
					m.logf(c.World, "%% The game's package %s could not be converted: %v", nz(o.Name, o.URL), err)
					return
				}
				n := ClientOffer{Name: o.Name, Version: o.Version, URL: u, SHA256: strings.ToLower(sum)}
				if n.installable() {
					m.offerStd(c, n)
				}
			})
			continue
		}
		note := ""
		if c.Mudlet {
			note = " (Mudlet mode takes a game's Client.GUI offers.)"
		}
		m.logf(c.World, "%% %s offers a package for %s: %s %s at %s. It is not a WaypointMU package and was not installed.%s",
			nz(c.Game, "The game"), for_, nz(o.Name, "(unnamed)"), nz(o.Version, "?"), o.URL, note)
	}
}

// offerOnce reports whether key has not been seen since the client started.
func (m *Manager) offerOnce(key string) bool {
	if m.offerSeen == nil {
		m.offerSeen = map[string]bool{}
	}
	if m.offerSeen[key] || len(m.offerSeen) > 1000 {
		return false
	}
	m.offerSeen[key] = true
	return true
}

// offerStd fetches an offered .mudcpk (checksum-checked when the game gave one) and asks.
func (m *Manager) offerStd(c OfferContext, o ClientOffer) {
	world := m.canon(c.World)
	ix := m.index(world)
	key := o.URL + "\x00" + o.Version
	if slices.Contains(ix.Offered, key) {
		return
	}
	pol := perm.PushNever
	if m.o.PushPolicy != nil {
		pol = m.o.PushPolicy(world)
	}
	u, err := url.Parse(o.URL)
	if err != nil {
		return
	}
	switch {
	case pol == perm.PushNever:
		if m.offerOnce("never\x00" + world + "\x00" + key) {
			m.logf(world, "%% %s offers a WaypointMU package (%s %s) at %s. Packages a game offers are off (Never): "+
				"/set mudlet_push=ask (or the Security settings) lets it ask you, or install it yourself with /package install %s",
				nz(c.Game, "The game"), nz(o.Name, "(unnamed)"), nz(o.Version, "?"), o.URL, o.URL)
		}
		return
	case u.Scheme != "https" && !m.Developer():
		if m.offerOnce("http\x00" + world + "\x00" + key) {
			m.logf(world, "%% The game's package at %s was refused: it is not an https address. Plain http needs developer mode (/package developer on).", o.URL)
		}
		return
	case o.SHA256 != "" && !validSum(o.SHA256):
		m.logf(world, "%% The game's package at %s was refused: its sha256 is not 64 hex digits.", o.URL)
		return
	case !m.offerOnce("asking\x00" + world + "\x00" + key):
		return
	}
	fail := func(err error) {
		delete(m.offerSeen, "asking\x00"+world+"\x00"+key) // the next offer tries again
		m.logf(world, "%% The game's package %s: %v", o.URL, err)
	}
	m.download(o.URL, o.SHA256, func(b []byte, err error) {
		if err != nil {
			fail(err)
			return
		}
		sum := sumOf(b)
		dir := filepath.Join(m.o.DataDir, "cache", "offers", sum[:16])
		file := filepath.Join(dir, SanitizeName(path.Base(u.Path))+".mudcpk")
		run(m, func(context.Context) (struct{}, error) {
			if err := os.MkdirAll(dir, 0o700); err != nil {
				return struct{}{}, err
			}
			return struct{}{}, os.WriteFile(file, b, 0o600)
		}, func(_ struct{}, err error) {
			if err != nil {
				fail(err)
				return
			}
			lines := []string{"Offered by the game you are connected to: " + nz(c.Game, "(unknown)") + " (" + message(o) + ")",
				"Address: " + o.URL, "sha256 " + sum}
			if o.SHA256 == "" {
				lines = append(lines, "The game gave no checksum: the file could not be checked against one.")
			}
			answered := false
			asker := offerAsker{m: m, lines: lines, answered: func() {
				answered = true
				ix.Offered = append(ix.Offered, key)
				_ = m.save(world)
			}}
			m.stdInstall(Request{World: world, Arg: file, Origin: OriginGame, By: "the game", Asker: asker}, file, func(msg string, err error) {
				if err != nil {
					if !answered {
						fail(err)
						return
					}
					m.logf(world, "%% The game's package %s: %v", o.URL, err)
					return
				}
				m.logf(world, "%s", msg)
			})
		})
	})
}

func message(o ClientOffer) string {
	return strings.TrimSpace(nz(o.Name, "package") + " " + o.Version)
}

func validSum(s string) bool {
	return len(s) == 64 && strings.Trim(s, "0123456789abcdef") == ""
}

// offerAsker asks the player with where an offered package came from on top.
type offerAsker struct {
	m        *Manager
	lines    []string
	answered func()
}

func (a offerAsker) Confirm(c Consent, answer func(bool)) {
	inner := a.m.askerFor(nil)
	if inner == nil {
		a.m.logf(c.World, "%% %v", errors.New("this client cannot ask; nothing was installed"))
		answer(false)
		return
	}
	c.Offer = true
	c.Lines = append(slices.Clone(a.lines), c.Lines...)
	inner.Confirm(c, func(yes bool) {
		a.answered()
		answer(yes)
	})
}
