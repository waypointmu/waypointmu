// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"fmt"
	"sync"
)

// SceneStore holds the viewscreen scenes the packs have opened. An id is a string that lives until its scene is closed.
// (Scenes are not yet scoped to the package that opened them: the host adds that with the model resolution.)
type SceneStore struct {
	mu sync.Mutex
	n  int
	m  map[string]*Scene
}

// Scenes is the store the engine uses.
var Scenes = &SceneStore{m: map[string]*Scene{}}

// Open makes a scene with the default horizontal field when fovH is 0.
func (st *SceneStore) Open(fovH float64) string {
	st.mu.Lock()
	defer st.mu.Unlock()
	st.n++
	id := fmt.Sprintf("vs%d", st.n)
	st.m[id] = NewScene(id, fovH)
	return id
}

// Set applies a patch to a scene; a refused patch changes nothing.
func (st *SceneStore) Set(id string, patch map[string]any) error {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.m[id]
	if !ok {
		return fmt.Errorf("scene: no scene %q", id)
	}
	return s.Apply(patch)
}

// Close frees a scene. A second close does nothing.
func (st *SceneStore) Close(id string) {
	st.mu.Lock()
	defer st.mu.Unlock()
	delete(st.m, id)
}

// Place is where the scene's contacts fall on a w by h picture.
func (st *SceneStore) Place(id string, w, h int) ([]Placed, error) {
	st.mu.Lock()
	defer st.mu.Unlock()
	s, ok := st.m[id]
	if !ok {
		return nil, fmt.Errorf("scene: no scene %q", id)
	}
	return s.Place(w, h), nil
}
