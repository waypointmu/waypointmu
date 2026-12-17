// Package themes manages the player's themes folder for the window: reading (with the standard
// themes, through the engine's themes package), saving an imported file and deleting one.
package themes

import (
	"bytes"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"

	"github.com/waypointmu/waypointmu/themes"
)

var idRe = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,63}$`)

// Manager owns a themes folder.
type Manager struct{ dir string }

// New returns a Manager for dir (created when first needed).
func New(dir string) *Manager { return &Manager{dir: dir} }

// Dir is the themes folder.
func (m *Manager) Dir() string { return m.dir }

// ValidID reports whether id is usable as a file name.
func ValidID(id string) bool { return idRe.MatchString(id) }

// Load returns the standard themes plus the valid ones in the folder, and the files it skipped.
func (m *Manager) Load() themes.Set { return themes.Load(m.dir) }

// Save validates a theme and writes it as "<id>.json" (replacing an existing one).
func (m *Manager) Save(id, data string) error {
	if !ValidID(id) {
		return errors.New("theme id may use a-z, 0-9, - and _ only")
	}
	if _, err := themes.Parse([]byte(data)); err != nil {
		return err
	}
	if err := os.MkdirAll(m.dir, 0o755); err != nil {
		return err
	}
	// a link already under that name is replaced, never written through
	p := filepath.Join(m.dir, id+".json")
	if st, err := os.Lstat(p); err == nil && st.Mode()&os.ModeSymlink != 0 {
		if err := os.Remove(p); err != nil {
			return err
		}
	}
	return os.WriteFile(p, []byte(data), 0o644)
}

// Export is the theme with that id as the contents of a theme file.
func (m *Manager) Export(id string) ([]byte, error) {
	t, ok := m.Load().Find(id)
	if !ok {
		return nil, errors.New("there is no theme " + id)
	}
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetIndent("", "  ")
	if err := enc.Encode(t); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Delete removes a theme file (or its folder).
func (m *Manager) Delete(id string) error {
	if !ValidID(id) {
		return errors.New("bad theme id")
	}
	if err := os.Remove(filepath.Join(m.dir, id+".json")); err == nil || !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.RemoveAll(filepath.Join(m.dir, id))
}
