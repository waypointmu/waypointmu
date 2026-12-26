// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// theme.go: the client side of wpmu.theme (abi/theme.go). The window keeps the player's themes and
// choices: a registered theme goes to it as a "package-theme" event (it saves it with the player's
// themes), an offer as "theme-offer" (it asks the player and applies the answer to the world's theme
// or the regular one). The window answers with activations on themeTree: {event: "answer", offer,
// used}, and {event: "sync"} when it starts, which sends both again.

import (
	"errors"
	"fmt"
	"slices"

	"github.com/waypointmu/waypointmu/abi"
	"github.com/waypointmu/waypointmu/themes"
)

// themeTree is the Activation.Tree of the window's messages about package themes.
const themeTree = "wpmu-theme"

const (
	maxThemesPerOwner = 16
	maxOffersPerOwner = 4
)

type themeOfferState struct {
	abi.ThemeOffer
	n    int
	done []func(bool)
}

// themeHost is abi.ThemeHost for the window.
type themeHost struct {
	e      *Engine
	owners map[string][]themes.Theme // what each package registered this session
	offers []*themeOfferState        // asked and not answered
	seq    int
}

// Themes is the host's package themes (lang/lua ThemeDialogs and js.Options.Theme).
func (e *Engine) Themes() abi.ThemeHost {
	if e.themes == nil {
		e.themes = &themeHost{e: e, owners: map[string][]themes.Theme{}}
	}
	return e.themes
}

func (h luaHost) Themes() abi.ThemeHost { return h.e.Themes() }

func (h *themeHost) ThemeRegister(owner string, t themes.Theme) error {
	list := h.owners[owner]
	i := slices.IndexFunc(list, func(x themes.Theme) bool { return x.ID == t.ID })
	switch {
	case i >= 0:
		list[i] = t
	case len(list) >= maxThemesPerOwner:
		return fmt.Errorf("theme: %s has %d themes already", owner, len(list))
	default:
		h.owners[owner] = append(list, t)
	}
	h.sendTheme(t)
	return nil
}

func (h *themeHost) sendTheme(t themes.Theme) {
	h.e.emitOnce("", "package-theme", map[string]any{"theme": t})
}

func (h *themeHost) ThemeOffer(o abi.ThemeOffer, done func(bool)) error {
	standard := slices.ContainsFunc(themes.Standard(), func(t themes.Theme) bool { return t.ID == o.ID })
	if !standard && !slices.ContainsFunc(h.owners[o.Owner], func(t themes.Theme) bool { return t.ID == o.ID }) {
		return errors.New("theme: register the theme before offering it")
	}
	n := 0
	for _, p := range h.offers {
		if p.ThemeOffer == o { // the same question is waiting: one answer serves both
			p.done = append(p.done, done)
			return nil
		}
		if p.Owner == o.Owner {
			n++
		}
	}
	if n >= maxOffersPerOwner {
		return fmt.Errorf("theme: %s has %d offers waiting already", o.Owner, n)
	}
	h.seq++
	p := &themeOfferState{ThemeOffer: o, n: h.seq, done: []func(bool){done}}
	h.offers = append(h.offers, p)
	h.sendOffer(p)
	return nil
}

func (h *themeHost) sendOffer(p *themeOfferState) {
	session := ""
	if !p.Client {
		session = h.e.attWin(p.World)
	}
	h.e.emitOnce("", "theme-offer", map[string]any{"offer": p.n, "owner": p.Owner, "session": session, "client": p.Client, "themeId": p.ID})
}

func (h *themeHost) ThemeCurrent(world string) any {
	c := h.e.clientTheme
	if c.def.ID == "" {
		return nil
	}
	if t, ok := c.byWorld[world]; ok {
		return t
	}
	return c.def
}

// themeMessage is an activation on themeTree.
func (e *Engine) themeMessage(v any) {
	m, ok := v.(map[string]any)
	if !ok || e.themes == nil {
		return
	}
	h := e.themes
	switch m["event"] {
	case "sync":
		for _, list := range h.owners {
			for _, t := range list {
				h.sendTheme(t)
			}
		}
		for _, p := range h.offers {
			h.sendOffer(p)
		}
	case "answer":
		n, _ := m["offer"].(float64)
		used, _ := m["used"].(bool)
		i := slices.IndexFunc(h.offers, func(p *themeOfferState) bool { return float64(p.n) == n })
		if i < 0 {
			return
		}
		p := h.offers[i]
		h.offers = slices.Delete(h.offers, i, i+1)
		for _, done := range p.done {
			done(used)
		}
	}
}
