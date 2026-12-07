// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// What the packaging standard's core API needs from the engine, once for Lua and JavaScript:
// api.panel (a small floating window headed with its package's name, its text literal) and
// api.read (a file of the calling package and nothing else).

import (
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/ui"
)

// Bounds of the core API.
const (
	MaxPanels      = 4
	maxPanelW      = 480
	maxPanelH      = 240
	maxPanelText   = 4096 // bytes
	MaxPackageRead = 4 << 20
)

func panelText(s string) string {
	if len(s) > maxPanelText {
		s = strings.ToValidUTF8(s[:maxPanelText], "")
	}
	return s
}

// OpenPanel is api.panel{x, y, w, h, text, align}. spec is JSON-shaped; positions and sizes are
// pixels, bounded. title says whose it is.
func (w *WM) OpenPanel(owner ui.Owner, id, title string, spec map[string]any) (*Window, error) {
	num := func(name string, def, limit int) string {
		v := def
		switch n := spec[name].(type) {
		case float64:
			v = int(min(max(n, 0), float64(limit)))
		case int:
			v = n
		case int64:
			v = int(n)
		}
		return strconv.Itoa(min(max(v, 0), limit)) + "px"
	}
	text, _ := spec["text"].(string)
	props := map[string]ui.Value{"value": panelText(text), "wrap": true}
	if a, _ := spec["align"].(string); a == "left" || a == "center" || a == "right" {
		props["align"] = a
	}
	return w.OpenWindow(owner, WindowSpec{ID: id, Title: title, Surface: Float,
		At:   &Point{X: num("x", 10, 4000), Y: num("y", 10, 4000)},
		Size: Size{W: num("w", 200, maxPanelW), H: num("h", 60, maxPanelH)}},
		&ui.Node{ID: "root", Widget: "stack", Children: []*ui.Node{{ID: "text", Widget: "text", Props: props}}})
}

// SetPanelText changes the text of a panel made by OpenPanel.
func (w *WM) SetPanelText(owner ui.Owner, tree, text string) error {
	return w.Patch(owner, tree, []ui.Patch{{Op: ui.OpSetProp, Node: "text", Prop: "value", Value: panelText(text)}})
}

// ReadPackageFile reads a regular file of the package folder dir by its slash path in it, at most
// limit bytes; nothing outside the folder is reachable, links included.
func ReadPackageFile(dir, name string, limit int64) ([]byte, error) {
	if dir == "" || name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "\\") {
		return nil, os.ErrNotExist
	}
	f, err := os.OpenInRoot(dir, filepath.FromSlash(name))
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() || st.Size() > limit {
		return nil, os.ErrNotExist
	}
	return io.ReadAll(io.LimitReader(f, limit))
}
