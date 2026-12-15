// SPDX-License-Identifier: GPL-3.0-or-later

package tui

// The ground of the tiles view: the world tileset's terrain (the art kit's world/terrain, the same
// pictures the graphical clients draw), and its figures, for the map drawn as an image.

import (
	"bytes"
	"embed"
	"image"
	"image/png"
	"sync"
)

//go:embed mapterrain/*.png mapterrain/tokens/*.png
var mapTerrainFiles embed.FS

// mapTerrain is the picture of a material and how it is tinted (per channel, 1 is as drawn).
var mapTerrain = map[string]struct {
	file    string
	r, g, b float64
}{
	"street": {"cobble", 1, 1, 1}, "ruins": {"cobble", 1.05, .98, .88}, "floor": {"flag", 1, 1, 1}, "wood": {"plank", 1, 1, 1},
	"dirt": {"dirt", 1, 1, 1}, "swamp": {"dirt", .8, 1, .7}, "grass": {"grass", 1, 1, 1}, "hills": {"grass", 1.2, 1.1, .8},
	"forest": {"grass", .6, .75, .6}, "water": {"water", 1, 1, 1}, "deep": {"water", .6, .65, .8}, "sky": {"water", 1.5, 1.4, 1.2},
	"sand": {"sand", 1, 1, 1}, "snow": {"sand", 1.15, 1.25, 1.55}, "rock": {"rock", 1, 1, 1}, "lava": {"rock", 2, .75, .4},
	"cave": {"cave", 1, 1, 1}, "sewer": {"cave", .9, 1.15, .9}, "catacomb": {"cave", 1.1, .95, 1.2},
}

var mapTerrainOnce = sync.OnceValue(func() map[string]image.Image {
	out := map[string]image.Image{}
	ents, _ := mapTerrainFiles.ReadDir("mapterrain")
	for _, e := range ents {
		b, err := mapTerrainFiles.ReadFile("mapterrain/" + e.Name())
		if err != nil {
			continue
		}
		if img, err := png.Decode(bytes.NewReader(b)); err == nil {
			out[e.Name()[:len(e.Name())-len(".png")]] = img
		}
	}
	return out
})

// The figures of the markers, by kind.
var mapTokens = map[string]string{"you": "ranger", "party": "mage", "npc": "shopkeeper", "shop": "shopkeeper", "hostile": "tide-crab"}

var mapTokensOnce = sync.OnceValue(func() map[string]image.Image {
	out := map[string]image.Image{}
	for _, name := range mapTokens {
		if b, err := mapTerrainFiles.ReadFile("mapterrain/tokens/" + name + ".png"); err == nil {
			if img, err := png.Decode(bytes.NewReader(b)); err == nil {
				out[name] = img
			}
		}
	}
	return out
})
