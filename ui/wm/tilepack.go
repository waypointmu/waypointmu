// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// tilepack.go: reading a mapview's tile pack. A pack is a folder with a tilepack.json and pictures
// (PNG, WebP or .mudart). It comes from one of three places, named by the mapview's pack prop:
//
//	package:<folder>          a folder of the calling package
//	library:<id>[/<folder>]   a folder of an installed package (an art library), newest version
//	user:<name>               <data folder>/tilepacks/<name>/, the player's own
//
// The front end gets the manifest and the pictures the manifest names, as data URLs, in the node's
// tiles prop. A script never gets a path of the computer, and nothing outside the pack is read.

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/waypointmu/waypointmu/paths"
	"github.com/waypointmu/waypointmu/ui"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

// What a tile pack may hold.
const (
	MaxTilepackManifest = 256 << 10
	MaxTilepackFile     = 2 << 20
	MaxTilepackBytes    = 12 << 20
	MaxTilepackFiles    = 256
	MaxTilepackSide     = 4096
)

const tilepackManifest = "tilepack.json"

var (
	tilepackName = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._ -]{0,63}$`)
	tilepackFile = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._ -]*(/[A-Za-z0-9_][A-Za-z0-9._ -]*)*\.(png|webp|mudart)$`)
)

// tilepackFiles are the pictures a manifest names, each once.
func tilepackFiles(manifest map[string]any) ([]string, error) {
	seen := map[string]bool{}
	add := func(v any) error {
		f := ""
		switch t := v.(type) {
		case string:
			f = t
		case map[string]any:
			f, _ = t["file"].(string)
		}
		if f == "" {
			return nil // a cell of the atlas
		}
		if !tilepackFile.MatchString(f) || strings.Contains(f, "..") {
			return fmt.Errorf("tile pack: %q is not a picture inside the pack", f)
		}
		seen[f] = true
		return nil
	}
	if err := add(manifest["atlas"]); err != nil {
		return nil, err
	}
	for _, k := range []string{"terrain", "pieces", "sprites"} {
		m, _ := manifest[k].(map[string]any)
		for _, v := range m {
			if err := add(v); err != nil {
				return nil, err
			}
		}
	}
	if len(seen) > MaxTilepackFiles {
		return nil, fmt.Errorf("tile pack: %d pictures; at most %d", len(seen), MaxTilepackFiles)
	}
	out := make([]string, 0, len(seen))
	for f := range seen {
		out = append(out, f)
	}
	slices.Sort(out)
	return out, nil
}

// loadTilepack reads a pack through read, which is given slash paths inside the pack.
func loadTilepack(read func(name string, most int64) ([]byte, error)) (map[string]any, error) {
	b, err := read(tilepackManifest, MaxTilepackManifest)
	if err != nil {
		return nil, fmt.Errorf("tile pack: %s: %w", tilepackManifest, err)
	}
	var manifest map[string]any
	if err := json.Unmarshal(b, &manifest); err != nil {
		return nil, fmt.Errorf("tile pack: %s: %w", tilepackManifest, err)
	}
	if manifest["format"] != float64(1) {
		return nil, errors.New("tile pack: format must be 1")
	}
	names, err := tilepackFiles(manifest)
	if err != nil {
		return nil, err
	}
	files := map[string]any{}
	total := 0
	for _, name := range names {
		b, err := read(name, MaxTilepackFile)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue // a missing picture falls back to the built-in one
			}
			return nil, fmt.Errorf("tile pack: %s: %w", name, err)
		}
		url, err := tilepackURL(name, b)
		if err != nil {
			return nil, err
		}
		if total += len(url); total > MaxTilepackBytes {
			return nil, fmt.Errorf("tile pack: the pictures are over %d MiB", MaxTilepackBytes>>20)
		}
		files[name] = url
	}
	return map[string]any{"manifest": manifest, "files": files}, nil
}

func tilepackURL(name string, b []byte) (string, error) {
	bad := fmt.Errorf("tile pack: %s is not a picture of at most %d pixels a side", name, MaxTilepackSide)
	var mime string
	switch path.Ext(name) {
	case ".png":
		if len(b) < 24 || string(b[:8]) != "\x89PNG\r\n\x1a\n" || string(b[12:16]) != "IHDR" {
			return "", bad
		}
		for _, at := range []int{16, 20} {
			if n := int(b[at])<<24 | int(b[at+1])<<16 | int(b[at+2])<<8 | int(b[at+3]); n == 0 || n > MaxTilepackSide {
				return "", bad
			}
		}
		mime = "image/png"
	case ".webp":
		if len(b) < 16 || string(b[:4]) != "RIFF" || string(b[8:12]) != "WEBP" {
			return "", bad
		}
		mime = "image/webp"
	case ".mudart":
		d, err := mudart.ReadCached(b)
		if err != nil {
			return "", fmt.Errorf("tile pack: %s: %w", name, err)
		}
		syms, err := d.Symbols()
		if err != nil || len(syms) == 0 {
			return "", fmt.Errorf("tile pack: %s has no drawing", name)
		}
		ids := make([]string, 0, len(syms))
		for id := range syms {
			ids = append(ids, id)
		}
		slices.Sort(ids)
		s := syms[ids[0]]
		svg := s.SVG
		for _, c := range s.Colors {
			svg = strings.ReplaceAll(svg, c.Key, c.Default)
		}
		b, mime = []byte(svg), "image/svg+xml"
	}
	return "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(b), nil
}

// rootReader reads inside dir and nowhere else: os.Root refuses "..", absolute paths and links
// that leave it.
func rootReader(root *os.Root) func(string, int64) ([]byte, error) {
	return func(name string, most int64) ([]byte, error) {
		f, err := root.Open(filepath.FromSlash(name))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return nil, os.ErrNotExist
			}
			return nil, errors.New("cannot be read")
		}
		defer f.Close()
		if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
			return nil, errors.New("is not a file")
		}
		b, err := io.ReadAll(io.LimitReader(f, most+1))
		if err != nil {
			return nil, errors.New("cannot be read")
		}
		if int64(len(b)) > most {
			return nil, fmt.Errorf("is over %d KiB", most>>10)
		}
		return b, nil
	}
}

func dirTilepack(base string, parts ...string) (map[string]any, error) {
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, errors.New("tile pack: there is no such pack")
	}
	defer root.Close()
	for _, p := range parts {
		next, err := root.OpenRoot(p)
		if err != nil {
			return nil, errors.New("tile pack: there is no such pack")
		}
		defer next.Close()
		root = next
	}
	return loadTilepack(rootReader(root))
}

func readTilepack(h RawHost, ref string) (map[string]any, error) {
	kind, rest, _ := strings.Cut(ref, ":")
	switch kind {
	case "user":
		if !tilepackName.MatchString(rest) || strings.Contains(rest, "..") {
			return nil, fmt.Errorf("tile pack: %q is not a pack's name", rest)
		}
		return dirTilepack(filepath.Join(paths.DataDir(), "tilepacks"), rest)
	case "library":
		segs := strings.Split(rest, "/")
		for _, s := range segs {
			if !tilepackName.MatchString(s) || strings.Contains(s, "..") {
				return nil, fmt.Errorf("tile pack: %q is not library:<id>/<folder>", ref)
			}
		}
		base := filepath.Join(paths.PkgsDir(paths.DataDir()), segs[0])
		versions, err := os.ReadDir(base)
		if err != nil {
			return nil, fmt.Errorf("tile pack: %s is not installed", segs[0])
		}
		var newest os.DirEntry
		var when int64
		for _, v := range versions {
			if info, err := v.Info(); err == nil && v.IsDir() && !strings.HasPrefix(v.Name(), ".") && info.ModTime().UnixNano() >= when {
				newest, when = v, info.ModTime().UnixNano()
			}
		}
		if newest == nil {
			return nil, fmt.Errorf("tile pack: %s is not installed", segs[0])
		}
		return dirTilepack(base, append([]string{newest.Name()}, segs[1:]...)...)
	case "package":
		if rest == "" || strings.Contains(rest, "..") || strings.HasPrefix(rest, "/") || strings.Contains(rest, `\`) {
			return nil, fmt.Errorf("tile pack: %q is not a folder of the package", rest)
		}
		return loadTilepack(func(name string, most int64) ([]byte, error) {
			b, err := h.ReadFile(path.Join(rest, name))
			if err != nil {
				return nil, os.ErrNotExist
			}
			if int64(len(b)) > most {
				return nil, fmt.Errorf("is over %d KiB", most>>10)
			}
			return b, nil
		})
	}
	return nil, errors.New("tile pack: a pack is package:<folder>, library:<id>/<folder> or user:<name>")
}

// userTilepacks are the names of the player's own packs, read from the folder at each call, so a
// pack put there is there without a restart.
func userTilepacks() []any {
	out := []any{}
	entries, err := os.ReadDir(filepath.Join(paths.DataDir(), "tilepacks"))
	if err != nil {
		return out
	}
	for _, e := range entries {
		if e.IsDir() && tilepackName.MatchString(e.Name()) {
			if _, err := os.Stat(filepath.Join(paths.DataDir(), "tilepacks", e.Name(), tilepackManifest)); err == nil {
				out = append(out, e.Name())
			}
		}
	}
	return out
}

func init() {
	node := []string{"tree", "node"}
	rawOps["mapview.mode"] = mapviewOp(append(node, "mode"), func(_ RawHost, a rawArgs) ([]ui.Patch, error) {
		return []ui.Patch{{Op: ui.OpSetProp, Prop: "mode", Value: a.str(2)}}, nil
	})
	rawOps["mapview.effects"] = mapviewOp(append(node, "effects"), func(_ RawHost, a rawArgs) ([]ui.Patch, error) {
		v, ok := a.any(2).(map[string]any)
		if !ok {
			return nil, errors.New("mapview.effects(tree, node, effects): effects is {sight, weather, hour, animate}")
		}
		return []ui.Patch{{Op: ui.OpSetProp, Prop: "effects", Value: v}}, nil
	})
	rawOps["mapview.pack"] = mapviewOp(append(node, "pack"), func(h RawHost, a rawArgs) ([]ui.Patch, error) {
		ref := a.str(2)
		var tiles ui.Value
		if ref != "" {
			p, err := readTilepack(h, ref)
			if err != nil {
				return nil, err
			}
			tiles = p
		}
		return []ui.Patch{{Op: ui.OpSetProp, Prop: "pack", Value: ref}, {Op: ui.OpSetProp, Prop: "tiles", Value: tiles}}, nil
	})
	rawOps["mapview.packs"] = withWM(false, nil, func(RawHost, *WM, rawArgs) (any, error) {
		return userTilepacks(), nil
	})
}

// mapTiles gives a mapview node about to be shown its tile pack, whatever the script put in tiles.
// A pack that cannot be read leaves the built-in tiles.
func mapTiles(h RawHost, n *ui.Node) {
	delete(n.Props, "tiles")
	if ref, _ := n.Props["pack"].(string); ref != "" {
		if p, err := readTilepack(h, ref); err == nil {
			n.Props["tiles"] = p
		}
	}
}
