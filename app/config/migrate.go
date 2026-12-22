package config

// migrate.go: the client's files moved into ~/.wpmu (store.go). Migrate reads the old places once:
// the folder the client used before (<config dir>/WaypointMU), else squatClient's
// (<config dir>/SquatClient), never changing either.

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/waypointmu/gtfparser"
)

// legacy files: worlds.json, settings.json, window.json, squatters.json, files.json (version 1).
type legacyData struct {
	worlds     []World
	squatters  []Squatter
	settings   *Settings
	window     *Window
	lastFolder string
	found      []string
}

func readLegacy(dir string) legacyData {
	var d legacyData
	read := func(name string, into any) bool {
		b, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil || json.Unmarshal(b, into) != nil {
			return false
		}
		d.found = append(d.found, name)
		return true
	}
	var wf struct {
		Worlds []World `json:"worlds"`
	}
	if read("worlds.json", &wf) {
		d.worlds = wf.Worlds
	}
	sf := struct {
		Settings Settings `json:"settings"`
	}{Settings: DefaultSettings()}
	if read("settings.json", &sf) {
		d.settings = &sf.Settings
	}
	var win struct {
		Window Window `json:"window"`
	}
	if read("window.json", &win) {
		d.window = &win.Window
	}
	var sq struct {
		Squatters []Squatter `json:"squatters"`
	}
	if read("squatters.json", &sq) {
		d.squatters = sq.Squatters
	}
	var ff struct {
		LastFolder string `json:"lastFolder"`
	}
	if read("files.json", &ff) {
		d.lastFolder = ff.LastFolder
	}
	return d
}

// Migrate fills dir (~/.wpmu) from the first source that has the client's files, once: only
// while dir has no client.json. Worlds join worlds.tf (a world wpmu already has keeps its record
// there and gains the client's fields); each world's command history is copied to
// client-history/ from every source. It returns what it took.
func Migrate(dir string, sources ...string) ([]string, error) {
	if fileExists(filepath.Join(dir, ClientFileName)) {
		return nil, nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("config: %w", err)
	}
	var took []string
	var from string
	var d legacyData
	for _, src := range sources {
		if src == "" {
			continue
		}
		if x := readLegacy(src); len(x.found) > 0 {
			d, from = x, src
			break
		}
	}
	for _, src := range sources {
		h, err := copyHistory(src, HistoryDir(dir))
		if err != nil {
			return took, err
		}
		took = append(took, h...)
	}
	cf := clientFile{Version: CurrentVersion, Settings: DefaultSettings(), Worlds: map[string]World{}}
	if from != "" {
		cf.MigratedFrom = []string{from}
		for _, f := range d.found {
			took = append(took, filepath.Join(from, f))
		}
		if d.settings != nil {
			cf.Settings = *d.settings
			cf.Settings.migrate()
		}
		if d.window != nil {
			cf.Window = *d.window
		}
		cf.Squatters, cf.LastFolder = d.squatters, d.lastFolder
		wp := filepath.Join(dir, WorldFileName)
		tfs, fids, err := readWorldFileIDs(wp)
		if err != nil {
			return took, fmt.Errorf("config: %s: %w", WorldFileName, err)
		}
		have := map[string]bool{}
		for _, t := range tfs {
			have[t.Name] = true
		}
		for _, w := range d.worlds {
			if w.Validate(cf.Settings.DefaultEncoding) != nil {
				continue
			}
			name := TFWorldName(w.Name)
			if _, dup := cf.Worlds[name]; dup {
				continue
			}
			if !have[name] {
				tfs = append(tfs, tfWorld(w, "", ""))
				have[name] = true
				if w.ID != "" {
					fids[strings.ToLower(name)] = w.ID
				}
			}
			cf.Worlds[name] = w
		}
		if len(d.worlds) > 0 {
			if err := writeWorldFile(wp, tfs, fids); err != nil {
				return took, err
			}
		}
	}
	b, err := json.MarshalIndent(cf, "", "  ")
	if err != nil {
		return took, fmt.Errorf("config: %w", err)
	}
	return took, atomicWrite(filepath.Join(dir, ClientFileName), append(b, '\n'))
}

// copyHistory copies src/history/*.ndjson into dst, keeping files already there.
func copyHistory(src, dst string) ([]string, error) {
	if src == "" {
		return nil, nil
	}
	var took []string
	ents, err := os.ReadDir(filepath.Join(src, "history"))
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	for _, en := range ents {
		if en.IsDir() || !strings.HasSuffix(en.Name(), ".ndjson") {
			continue
		}
		to := filepath.Join(dst, en.Name())
		if fileExists(to) {
			continue
		}
		b, err := os.ReadFile(filepath.Join(src, "history", en.Name()))
		if err != nil {
			continue
		}
		if err := atomicWrite(to, b); err != nil {
			return took, err
		}
		took = append(took, filepath.Join(src, "history", en.Name()))
	}
	return took, nil
}

var _ gtfparser.WorldInfo
