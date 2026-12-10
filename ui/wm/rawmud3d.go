// SPDX-License-Identifier: GPL-3.0-or-later

package wm

// wpmu.ui._raw.mud3d: the host renderer of cairn.mud3d (experimental; cairn-lua docs/mud3d.md,
// "Host ABI"). A model is read once for the whole client (ui/mud3d); what an environment loaded is
// let go when it stops. A ship is a "mud3d" node, drawn by the front end from what the engine
// works out for it (ui.Trees).

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path"
	"strings"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
	"github.com/waypointmu/waypointmu/ui/mud3d"
)

// maxAhead bounds the models read ahead from the folder of the first one loaded.
const maxAhead = 64

// RawBytes is how a binding passes a string that is not UTF-8 (a .m3b's content) to a primitive:
// JSON cannot carry it as it is.
type RawBytes struct {
	B64 string `json:"$bytes"`
}

// NewRawBytes wraps b.
func NewRawBytes(b []byte) RawBytes { return RawBytes{base64.StdEncoding.EncodeToString(b)} }

// linkedDirs is a RawHost that knows the folders of the packages its package requires.
type linkedDirs interface{ LinkedDirs() []string }

// modelReader reads a model path: a file of the calling package, else of one it requires. Nothing outside those
// folders can be named. The folders are asked for now, and the reader is used later, so it holds only strings.
func modelReader(h RawHost) func(string) ([]byte, error) {
	var dirs []string
	if d := h.PackageDir(); d != "" {
		dirs = append(dirs, d)
	}
	if l, ok := h.(linkedDirs); ok {
		dirs = append(dirs, l.LinkedDirs()...)
	}
	return func(name string) ([]byte, error) {
		for _, dir := range dirs {
			if b, err := ReadPackageFile(dir, name, mud3d.MaxBytes); err == nil {
				return b, nil
			}
		}
		return nil, os.ErrNotExist
	}
}

// rawModelSource is load's argument: a path in the package, or the file's content (a .mud3d's
// text, or a .m3b's bytes).
func rawModelSource(h RawHost, a rawArgs) (b []byte, file string, err error) {
	var raw RawBytes
	if len(a) > 0 && json.Unmarshal(a[0], &raw) == nil && raw.B64 != "" {
		b, err = base64.StdEncoding.DecodeString(raw.B64)
		if err != nil {
			return nil, "", fmt.Errorf("mud3d: not a model")
		}
		return b, "", nil
	}
	source := a.str(0)
	if strings.HasPrefix(strings.TrimSpace(source), "{") {
		return []byte(source), "", nil
	}
	if b, err = h.ReadFile(source); err == nil {
		return b, source, nil
	}
	// a packed package ships <name>.m3b in place of <name>.mud3d
	if stem, ok := strings.CutSuffix(source, m3.SourceExt); ok {
		if b, err = h.ReadFile(stem + m3.Ext); err == nil {
			return b, stem + m3.Ext, nil
		}
	}
	return nil, "", fmt.Errorf("mud3d: cannot read %.200s", source)
}

func rawModelLoad(h RawHost, a rawArgs) (any, error) {
	b, file, err := rawModelSource(h, a)
	if err != nil {
		return nil, err
	}
	holder := h.Models()
	info, err := holder.Load(b)
	if err != nil {
		return nil, err
	}
	if dir := h.PackageDir(); dir != "" && file != "" {
		readAhead(holder, dir, file)
	}
	return info, nil
}

// readAhead reads the other models beside the first one a package loads, away from the engine
// loop (once for each holder).
func readAhead(h *mud3d.Holder, dir, first string) {
	var names []string
	listed := false
	h.ReadAhead(func() []byte {
		if !listed {
			listed = true
			names = modelFiles(dir, path.Dir(first), first)
		}
		for len(names) > 0 {
			name := names[0]
			names = names[1:]
			if b, err := ReadPackageFile(dir, name, mud3d.MaxBytes); err == nil {
				return b
			}
		}
		return nil
	})
}

func modelFiles(dir, sub, but string) []string {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil
	}
	defer root.Close()
	list, err := fs.ReadDir(root.FS(), sub)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range list {
		name := path.Join(sub, e.Name())
		if ext := path.Ext(name); (ext == m3.Ext || ext == m3.SourceExt) && name != but && len(out) < maxAhead {
			out = append(out, name)
		}
	}
	return out
}

func rawModelUnload(h RawHost, a rawArgs) (any, error) {
	h.Models().Unload(a.str(0))
	return nil, nil
}

// configure's budget and interval are for a renderer that works in the script's ticks; this one
// does not.
func rawModelConfigure(h RawHost, a rawArgs) (any, error) {
	var o struct {
		Limit *float64 `json:"limit"`
	}
	if len(a) > 0 && json.Unmarshal(a[0], &o) == nil && o.Limit != nil {
		h.Models().Limit(int(max(0, min(*o.Limit, 1<<40))))
	}
	return nil, nil
}
