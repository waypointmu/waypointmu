// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
)

// originPins keeps, in the client's data folder, the origin key each game address (host:port) was first seen with
// (L4). It is read at start and written each time a pin changes. Pins are never deleted by the client itself.
type originPins struct {
	mu   sync.Mutex
	path string
	m    map[string]string
}

const originPinsFile = "origin-pins.json"

// openOriginPins reads the pins of a data folder; a missing file is no pins yet.
func openOriginPins(dataDir string) (*originPins, error) {
	p := &originPins{path: filepath.Join(dataDir, originPinsFile), m: map[string]string{}}
	b, err := os.ReadFile(p.path)
	if errors.Is(err, os.ErrNotExist) {
		return p, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &p.m); err != nil {
		return nil, errors.New("the origin pins file is damaged: " + err.Error())
	}
	return p, nil
}

// Pin is the key id pinned for a host:port, or "".
func (p *originPins) Pin(origin string) string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return p.m[origin]
}

// SetPin pins a key id for a host:port and writes the file.
func (p *originPins) SetPin(origin, keyID string) error {
	p.mu.Lock()
	defer p.mu.Unlock()
	next := map[string]string{}
	for k, v := range p.m {
		next[k] = v
	}
	next[origin] = keyID
	b, err := json.MarshalIndent(next, "", "  ")
	if err != nil {
		return err
	}
	tmp := p.path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	if err := os.Rename(tmp, p.path); err != nil {
		return err
	}
	p.m = next
	return nil
}
