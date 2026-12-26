// SPDX-License-Identifier: GPL-3.0-or-later

package abi

import (
	"encoding/json"
	"errors"
	"fmt"
	"hash/fnv"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/themes"
)

// theme.go: wpmu.theme, a package's colour themes. register puts a theme in the player's list,
// offer asks the player to use it, current reads the theme in effect. Nothing here changes what the
// player sees: only the player's answer to the window's question does.

// ThemeOffer is one "use this theme?" question.
type ThemeOffer struct {
	Owner string // the package or script asking
	World string // "" for a client-level extension
	// Client: the theme is offered as the regular theme (a client-level extension), else as the theme of World.
	Client bool
	ID     string
}

// ThemeHost is the window's themes. Calls come on the engine loop.
type ThemeHost interface {
	// ThemeRegister adds (or replaces) a theme of owner in the player's list.
	ThemeRegister(owner string, t themes.Theme) error
	// ThemeOffer asks the player; done is called once, on the loop, with whether the theme is in use now.
	ThemeOffer(o ThemeOffer, done func(bool)) error
	// ThemeCurrent is the theme world is shown in ("" the regular one), nil when the client has not said.
	ThemeCurrent(world string) any
}

const (
	maxThemeBytes = 32 << 10
	maxThemeID    = 64
)

var errNoThemes = errors.New("theme: this client has no themes")

func themeSlug(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9', r == '_', r == '-':
			b.WriteRune(r)
		case b.Len() > 0 && !strings.HasSuffix(b.String(), "-"):
			b.WriteByte('-')
		}
	}
	return strings.Trim(b.String(), "-")
}

// ThemeOwnerPrefix starts the ids of the themes owner registers: a package cannot replace the
// player's themes, a standard one or another package's.
func ThemeOwnerPrefix(owner string) string {
	name := strings.TrimPrefix(owner, "pkg:")
	slug := themeSlug(name)
	// the hash keeps "a-b" + "c" apart from "a" + "b-c", and names that slug alike
	h := fnv.New32a()
	h.Write([]byte(name))
	return fmt.Sprintf("pkg-%.24s-%06x-", slug, h.Sum32()&0xffffff)
}

// themeID is the stored id of the theme owner calls id.
func themeID(owner, id string) (string, error) {
	prefix := ThemeOwnerPrefix(owner)
	if strings.HasPrefix(id, prefix) {
		return id, nil
	}
	slug := themeSlug(id)
	if slug == "" {
		return "", errors.New("theme: id must have a letter or a digit")
	}
	if out := prefix + slug; len(out) <= maxThemeID {
		return out, nil
	}
	return "", errors.New("theme: id is too long")
}

// parsePackageTheme checks a script's theme: the theme file format, optionally on top of a standard
// theme ("base").
func parsePackageTheme(owner string, v map[string]any) (themes.Theme, error) {
	var none themes.Theme
	if base, ok := v["base"]; ok {
		id, _ := base.(string)
		i := slices.IndexFunc(themes.Standard(), func(t themes.Theme) bool { return t.ID == id })
		if i < 0 {
			return none, errors.New("theme: base must be the id of a standard theme")
		}
		b, err := json.Marshal(themes.Standard()[i])
		if err != nil {
			return none, err
		}
		var merged map[string]any
		if err := json.Unmarshal(b, &merged); err != nil {
			return none, err
		}
		for k, x := range v {
			if k == "chrome" {
				over, ok := x.(map[string]any)
				if !ok {
					return none, errors.New("theme: chrome must be an object")
				}
				chrome := merged["chrome"].(map[string]any)
				for ck, cv := range over {
					chrome[ck] = cv
				}
				continue
			}
			merged[k] = x
		}
		v = merged
	}
	data, err := json.Marshal(v)
	if err != nil || len(data) > maxThemeBytes {
		return none, fmt.Errorf("theme: more than %d KB of data", maxThemeBytes>>10)
	}
	t, err := themes.Parse(data)
	if err != nil {
		return none, err
	}
	given, _ := v["id"].(string)
	if t.ID, err = themeID(owner, given); err != nil {
		return none, err
	}
	if len(t.Name) > 80 {
		return none, errors.New("theme: name is longer than 80 bytes")
	}
	return t, nil
}

func init() {
	Register(
		&Entry{Path: "theme.register", Kind: Sync, Params: []Param{{Name: "theme", Type: "object", Doc: "The theme: the theme file format {id, name, kind, fg, bg, cursor, selection, link, ansi[16], chrome{...}, shape?, widgets?, layout?, effects?}, and optionally base (a standard theme's id) to take what is left out from.", TS: "ThemeSpec"}},
			Result: "string", ResultDoc: "The id the theme is kept under, unique to the caller.", Needs: []string{"ui:theme"}, PermDoc: "ui:theme", Effects: true,
			Doc:    "Adds a colour theme to the player's list without applying it; registering the same id again replaces it.",
			Detail: "Data only: colours are #rgb or #rrggbb, unknown fields are dropped. At most 16 themes per caller and 32 KB each.",
			Examples: []Example{{JS: `const id = wpmu.theme.register({id: "night", name: "Night", kind: "dark", base: "dark", bg: "#101418"});`,
				Lua: `local id = wpmu.theme.register({id = "night", name = "Night", kind = "dark", base = "dark", bg = "#101418"})`}},
			Handler: func(c Ctx, a Args) (any, error) {
				h := c.Hosts().Theme
				if h == nil {
					return nil, errNoThemes
				}
				v, ok := a.at(0).(map[string]any)
				if !ok {
					return nil, &ArgError{Arg: 0, Msg: "a theme object expected"}
				}
				t, err := parsePackageTheme(c.Owner(), v)
				if err != nil {
					return nil, err
				}
				if err := h.ThemeRegister(c.Owner(), t); err != nil {
					return nil, err
				}
				return t.ID, nil
			}},
		&Entry{Path: "theme.offer", Kind: Async, Params: []Param{{Name: "id", Type: "string", Doc: "A theme the caller registered (the id as given or as returned), or a standard theme's."}},
			Result: "boolean", ResultDoc: "true when the theme is in use now for the world (or as the regular theme).", Needs: []string{"ui:theme"}, PermDoc: "ui:theme (the player is asked)", Effects: true,
			Doc:    "Asks the player to use a theme: a world package's for its world only, a client-level extension's as the regular theme.",
			Detail: "The player is asked once per theme and place; a refusal is remembered. A world with a theme of its own keeps it when the regular theme changes. The player can switch back in Settings.",
			Examples: []Example{{JS: `if (await wpmu.theme.offer("night")) wpmu.echo("thanks");`,
				Lua: `wpmu.theme.offer("night", function(used) end)`}},
			Notes: map[string]string{"lua": "wpmu.theme.offer(id, fn): fn(used) is called with the answer; without fn, a coroutine that can wait gets it as the result."},
			AsyncHandler: func(c Ctx, a Args, done func(any, error)) {
				h := c.Hosts().Theme
				if h == nil {
					done(nil, errNoThemes)
					return
				}
				id := a.Str(0)
				if !slices.ContainsFunc(themes.Standard(), func(t themes.Theme) bool { return t.ID == id }) {
					var err error
					if id, err = themeID(c.Owner(), id); err != nil {
						done(nil, err)
						return
					}
				}
				if err := h.ThemeOffer(ThemeOffer{Owner: c.Owner(), World: c.World(), Client: c.ClientLevel(), ID: id}, func(ok bool) { done(ok, nil) }); err != nil {
					done(nil, err)
				}
			}},
		&Entry{Path: "theme.current", Kind: Sync, Result: "object", ResultDoc: "{id, name, kind, colors, ansi, themeAnsi, outputColours}, or null where the client publishes none.",
			Needs: []string{"ui:theme"}, PermDoc: "ui:theme",
			Doc: "Returns the theme in effect for the caller's world (the regular theme for a client-level extension).",
			Handler: func(c Ctx, _ Args) (any, error) {
				h := c.Hosts().Theme
				if h == nil {
					return nil, nil
				}
				return h.ThemeCurrent(c.World()), nil
			}},
	)
}
