// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// What the packaging standard's core API needs from the engine, once for Lua and JavaScript:
// api.panel (a small floating window headed with its package's name, its text literal) and
// api.read (a file of the calling package and nothing else).

import (
	"io"
	"io/fs"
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

// LibraryFiles is a package's link to the libraries it requires, as far as their files go.
type LibraryFiles interface {
	// LibraryDir is the folder of a required library's files: a package of kind library that the
	// calling package's manifest requires and is linked to now. false for anything else.
	LibraryDir(id string) (dir string, ok bool)
}

// ReadRequiredFile reads a file a package names: a path in its own folder dir, or
// "@<kind>/<owner>/<package>/<path>" for a file of a library it requires. libs may be nil or anything
// that is not LibraryFiles: then no library is readable. Both forms are confined as
// ReadPackageFile is.
func ReadRequiredFile(dir string, libs any, name string, limit int64) ([]byte, error) {
	rest, ok := strings.CutPrefix(name, "@")
	if !ok {
		return ReadPackageFile(dir, name, limit)
	}
	parts := strings.SplitN(rest, "/", 4)
	l, _ := libs.(LibraryFiles)
	if l == nil || len(parts) != 4 || parts[0] == "" || parts[1] == "" || parts[2] == "" || !fs.ValidPath(parts[3]) {
		return nil, os.ErrNotExist
	}
	lib, ok := l.LibraryDir(parts[0] + "/" + parts[1] + "/" + parts[2])
	if !ok {
		return nil, os.ErrNotExist
	}
	return ReadPackageFile(lib, parts[3], limit)
}
