// SPDX-License-Identifier: GPL-3.0-or-later

package js

// wpmu.dialog: the system's file panels, for the client's own client-level extensions only
// (docs/design/28-client-level-packages.md, section "File panels"). A page in a sandbox has no
// filesystem; the extension asks the host for a native panel, the player chooses, and the engine
// reads or writes exactly what was chosen:
//
//	wpmu.dialog.available()                          -> bool    false in a client without panels (wpmu, the terminal)
//	wpmu.dialog.openFile({title, filters:[{name, extensions}], multiple, startKey, encoding})
//	      -> Promise<{files:[{path, name, size, text, encoding, tooLarge, binary}]} | null>  null: cancelled
//	wpmu.dialog.openFolder({title, startKey, maxFiles, extensions, encoding})
//	      -> Promise<{folder, files:[{path, relPath, size, text}], truncated} | null>
//	wpmu.dialog.saveFile({title, suggestedName, text, startKey, filters, encoding})
//	      -> Promise<{path, name, size} | null>
//	wpmu.dialog.readFile(path, {encoding})           -> Promise<{path, name, size, text, encoding}>
//	wpmu.dialog.readFolder(path, {maxFiles, extensions, encoding}) -> Promise<{folder, files, truncated}>
//	wpmu.dialog.writeFile(path, text, {encoding})    -> Promise<{path, name, size}>
//	wpmu.dialog.recent()                             -> [{path, name}]   the last 10 files, newest first
//	wpmu.dialog.clearRecent()
//
// Who may: a realm that is an official client-level extension (Principal.Official) and declared
// waypointmu-engine/dialog:files. Everything else gets a permission error. The player's own click
// in a native panel is the consent: no extra question is asked.
//
// The extension never names a path to the OS by itself. Per extension, in memory for this run of
// the app, the engine keeps what the player picked:
//   - a file chosen in an Open panel: readFile and writeFile (save in place), and its folder's
//     direct children (not hidden, not a link out) for readFile and readFolder: the include pool;
//   - a folder chosen in the Open Folder panel: everything under it (readFile, readFolder);
//   - a file chosen in a Save panel: readFile and writeFile.
//
// A file from the "recent" list that was picked in an earlier run may be read (readFile), which
// brings back its folder's visible files for readFile and readFolder, but it may not be written:
// writeFile there needs a Save panel again. Any other path is refused, as is a path that
// leaves a granted folder by "..", or by a symbolic link.
//
// The last folder per (extension, startKey) and the recent list live in <data>/dialog-state.json
// (0600). Panels run on their own goroutine (they block); results come back on the loop.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/waypointmu/waypointmu/core"
	"github.com/waypointmu/waypointmu/perm"
)

// Limits of wpmu.dialog.
const (
	DialogMaxFileBytes   = 2 << 20 // a file read through a panel; more: the entry says tooLarge, with no text
	DialogMaxFolderFile  = 1 << 20 // one file of a folder read
	DialogMaxFolderFiles = 2000
	DialogMaxSaveBytes   = 16 << 20
	DialogMaxRecent      = 10
	dialogMaxDepth       = 16
	dialogMaxStartKey    = 64
	dialogMaxFilters     = 16
)

// DialogFilter is one file type choice of a panel: "MUSHcode" with extensions mush, mc.
type DialogFilter struct {
	Name       string   `json:"name"`
	Extensions []string `json:"extensions"`
}

// DialogHost shows the native panels. Calls block until the player answers, on a goroutine of
// their own (not the loop). An empty result with a nil error is a cancel. startDir is "" when
// there is none to offer.
type DialogHost interface {
	OpenFiles(title string, filters []DialogFilter, multiple bool, startDir string) ([]string, error)
	OpenFolder(title, startDir string) (string, error)
	SaveFile(title, suggestedName string, filters []DialogFilter, startDir string) (string, error)
}

// DialogDeliverer is an optional part of a DialogHost for a client whose panels do not show the
// player's real files (the browser: the engine's own file system holds a copy of what was
// picked). After saveFile or writeFile has written path, Deliver hands the bytes to the player's
// own place (a download, a file the player chose). An error is the call's error. Hosts that do
// not implement it are unchanged.
type DialogDeliverer interface {
	Deliver(path string, data []byte) error
}

func (d *Dialogs) deliver(path string, data []byte) error {
	if dl, ok := d.Host.(DialogDeliverer); ok {
		return dl.Deliver(path, data)
	}
	return nil
}

// Dialogs is the host and the memory of what the player picked (Options.Dialogs); nil: none.
type Dialogs struct {
	Host      DialogHost
	StateFile string // <data>/dialog-state.json; "": nothing is remembered between runs

	mu     sync.Mutex
	busy   bool
	grants map[string]*dialogGrants // per extension id
	state  *dialogState
}

type dialogGrants struct {
	read, write map[string]bool // exact files (cleaned, symlinks resolved)
	dirs        map[string]bool // folder -> recursive
}

type dialogState struct {
	Dirs   map[string]string   `json:"dirs"`   // "<ext>|<startKey>" -> folder
	Recent map[string][]string `json:"recent"` // ext -> files, newest first
}

// NewDialogs is a Dialogs over host remembering in file.
func NewDialogs(host DialogHost, file string) *Dialogs { return &Dialogs{Host: host, StateFile: file} }

var dialogAPI = []APIEntry{
	{"dialog.available", Sync, nil},
	{"dialog.openFile", Async, []string{"opts"}},
	{"dialog.openFolder", Async, []string{"opts"}},
	{"dialog.saveFile", Async, []string{"opts"}},
	{"dialog.readFile", Async, []string{"path", "opts"}},
	{"dialog.readFolder", Async, []string{"path", "opts"}},
	{"dialog.writeFile", Async, []string{"path", "text", "opts"}},
	{"dialog.recent", Sync, nil},
	{"dialog.clearRecent", Sync, nil},
}

// dialogGate is what every wpmu.dialog call needs: official, client-level, dialog:files declared.
func (r *Realm) dialogGate() (*Dialogs, error) {
	if !r.clientLevel() || !r.owner.Official {
		return nil, fmt.Errorf("%w: wpmu.dialog is only for the client's own client-level extensions", errPermission)
	}
	if err := r.check(perm.DialogFiles); err != nil {
		return nil, err
	}
	d := r.rt.rs.o.Dialogs
	if d == nil || d.Host == nil {
		return nil, errors.New("file panels are not available in this client")
	}
	return d, nil
}

// ---- state ----

// dialogRenames are the extension ids that changed, by old id: what was remembered under the old id
// (the last folders, the recent files) belongs to the new one. The object editor was
// c/waypointmu/object-editor until 1.1.5 (mpkg's shippedRenames).
var dialogRenames = map[string]string{"c/waypointmu/object-editor": "c/waypointmu/object-editor-client"}

// renamed moves what s remembers under an old id to its new one, keeping anything already
// remembered under the new id. It reports whether anything moved.
func (s *dialogState) renamed() bool {
	moved := false
	for old, id := range dialogRenames {
		if r, ok := s.Recent[old]; ok {
			if _, has := s.Recent[id]; !has {
				s.Recent[id] = r
			}
			delete(s.Recent, old)
			moved = true
		}
		for k, dir := range s.Dirs {
			if key, ok := strings.CutPrefix(k, old+"|"); ok {
				if _, has := s.Dirs[dialogKey(id, key)]; !has {
					s.Dirs[dialogKey(id, key)] = dir
				}
				delete(s.Dirs, k)
				moved = true
			}
		}
	}
	return moved
}

func (d *Dialogs) load() *dialogState { // d.mu held
	if d.state != nil {
		return d.state
	}
	d.state = &dialogState{Dirs: map[string]string{}, Recent: map[string][]string{}}
	if d.StateFile != "" {
		if b, err := os.ReadFile(d.StateFile); err == nil {
			var s dialogState
			if json.Unmarshal(b, &s) == nil {
				if s.Dirs != nil {
					d.state.Dirs = s.Dirs
				}
				if s.Recent != nil {
					d.state.Recent = s.Recent
				}
				if d.state.renamed() {
					d.save()
				}
			}
		}
	}
	return d.state
}

func (d *Dialogs) save() { // d.mu held; a failure is not worth failing the user's action
	if d.StateFile == "" {
		return
	}
	b, err := json.MarshalIndent(d.state, "", " ")
	if err == nil {
		_ = writeAtomic(d.StateFile, b, 0o600)
	}
}

func dialogKey(ext, startKey string) string { return ext + "|" + startKey }

// cleanStartKey keeps a start key to a short word; anything else is "default".
func cleanStartKey(k string) string {
	if k == "" || len(k) > dialogMaxStartKey {
		return "default"
	}
	for _, c := range k {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return "default"
		}
	}
	return k
}

// startDir is where the panel for (ext, key) should open: the folder last used, if it is still there.
func (d *Dialogs) startDir(ext, key string) string {
	d.mu.Lock()
	defer d.mu.Unlock()
	dir := d.load().Dirs[dialogKey(ext, key)]
	if dir == "" {
		return ""
	}
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return ""
	}
	return dir
}

func (d *Dialogs) remember(ext, key, dir string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	d.load().Dirs[dialogKey(ext, key)] = dir
	d.save()
}

func (d *Dialogs) addRecent(ext, path string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	s := d.load()
	list := []string{path}
	for _, p := range s.Recent[ext] {
		if p != path && len(list) < DialogMaxRecent {
			list = append(list, p)
		}
	}
	s.Recent[ext] = list
	d.save()
}

func (d *Dialogs) recent(ext string) []map[string]any {
	d.mu.Lock()
	defer d.mu.Unlock()
	out := []map[string]any{}
	for _, p := range d.load().Recent[ext] {
		out = append(out, map[string]any{"path": p, "name": filepath.Base(p)})
	}
	return out
}

func (d *Dialogs) clearRecent(ext string) {
	d.mu.Lock()
	defer d.mu.Unlock()
	delete(d.load().Recent, ext)
	d.save()
}

func (d *Dialogs) isRecent(ext, path string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	for _, p := range d.load().Recent[ext] {
		if p == path {
			return true
		}
	}
	return false
}

// ---- grants ----

func (d *Dialogs) grantsOf(ext string) *dialogGrants { // d.mu held
	if d.grants == nil {
		d.grants = map[string]*dialogGrants{}
	}
	g := d.grants[ext]
	if g == nil {
		g = &dialogGrants{read: map[string]bool{}, write: map[string]bool{}, dirs: map[string]bool{}}
		d.grants[ext] = g
	}
	return g
}

// resolve is the real, cleaned absolute path of p (symbolic links followed); the file must exist
// unless allowMissing, then its folder must.
func resolve(p string, allowMissing bool) (string, error) {
	if p == "" || !filepath.IsAbs(p) || strings.ContainsRune(p, 0) {
		return "", errors.New("an absolute path expected")
	}
	p = filepath.Clean(p)
	r, err := filepath.EvalSymlinks(p)
	if err == nil {
		return r, nil
	}
	if !allowMissing || !errors.Is(err, fs.ErrNotExist) {
		return "", err
	}
	dir, err := filepath.EvalSymlinks(filepath.Dir(p))
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, filepath.Base(p)), nil
}

func (d *Dialogs) grantFile(ext, path string, write bool, siblings bool) {
	real, err := resolve(path, true)
	if err != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	g := d.grantsOf(ext)
	g.read[real] = true
	if write {
		g.write[real] = true
	}
	if siblings {
		dir := filepath.Dir(real)
		if _, ok := g.dirs[dir]; !ok {
			g.dirs[dir] = false
		}
	}
}

func (d *Dialogs) grantFolder(ext, folder string) {
	real, err := resolve(folder, false)
	if err != nil {
		return
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	d.grantsOf(ext).dirs[real] = true
}

func hiddenName(n string) bool { return strings.HasPrefix(n, ".") }

// canRead reports whether ext may read the (resolved) file real.
func (d *Dialogs) canRead(ext, real string) bool {
	d.mu.Lock()
	g := d.grantsOf(ext)
	ok := g.read[real]
	for dir, rec := range g.dirs {
		if ok {
			break
		}
		rel, err := filepath.Rel(dir, real)
		if err != nil || rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if (!rec && len(parts) > 1) || len(parts) > dialogMaxDepth {
			continue
		}
		// a granted folder is for visible files; a link that leads out of it was resolved above
		hidden := false
		for _, p := range parts {
			hidden = hidden || hiddenName(p)
		}
		ok = !hidden
	}
	d.mu.Unlock()
	if !ok && d.isRecent(ext, real) {
		// the player picked this file in an earlier run: reading it brings back what that pick
		// brought, its folder's visible files for #include, and no writing
		d.grantFile(ext, real, false, true)
		return true
	}
	return ok
}

func (d *Dialogs) canWrite(ext, real string) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.grantsOf(ext).write[real]
}

// canReadDir reports whether ext may list folder real, and whether recursively.
func (d *Dialogs) canReadDir(ext, real string) (ok, recursive bool) {
	d.mu.Lock()
	defer d.mu.Unlock()
	g := d.grantsOf(ext)
	rec, found := g.dirs[real]
	if found {
		return true, rec
	}
	for dir, r := range g.dirs { // a folder below a recursively granted one
		if !r {
			continue
		}
		if rel, err := filepath.Rel(dir, real); err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return true, true
		}
	}
	return false, false
}

// ---- reading and writing ----

// decodeText turns bytes into text: UTF-8 (a BOM is dropped and noted), else Latin-1. want may
// force "utf-8" (invalid bytes become U+FFFD) or "latin1".
func decodeText(b []byte, want string) (text, enc string) {
	switch want {
	case "latin1", "latin-1", "iso-8859-1":
		return latin1ToString(b), "latin1"
	}
	bom := len(b) >= 3 && b[0] == 0xEF && b[1] == 0xBB && b[2] == 0xBF
	if bom {
		b = b[3:]
	}
	if utf8.Valid(b) || want == "utf-8" || want == "utf8" {
		enc = "utf-8"
		if bom {
			enc = "utf-8-bom"
		}
		return strings.ToValidUTF8(string(b), "�"), enc
	}
	return latin1ToString(b), "latin1"
}

func latin1ToString(b []byte) string {
	rs := make([]rune, len(b))
	for i, c := range b {
		rs[i] = rune(c)
	}
	return string(rs)
}

func encodeText(text, enc string) ([]byte, error) {
	switch enc {
	case "latin1", "latin-1", "iso-8859-1":
		out := make([]byte, 0, len(text))
		for _, r := range text {
			if r > 0xFF {
				return nil, fmt.Errorf("the text has a character (%q) that Latin-1 cannot hold", r)
			}
			out = append(out, byte(r))
		}
		return out, nil
	case "utf-8-bom":
		return append([]byte{0xEF, 0xBB, 0xBF}, text...), nil
	case "", "utf-8", "utf8":
		return []byte(text), nil
	}
	return nil, fmt.Errorf("encoding %q is not supported (utf-8, utf-8-bom, latin1)", enc)
}

// readText reads a regular file of at most limit bytes.
func readText(path string, limit int64, want string) (map[string]any, error) {
	st, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, fmt.Errorf("%s is not a file", filepath.Base(path))
	}
	e := map[string]any{"path": path, "name": filepath.Base(path), "size": st.Size()}
	if st.Size() > limit {
		e["tooLarge"] = true
		return e, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	b, err := io.ReadAll(io.LimitReader(f, limit+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > limit {
		e["tooLarge"] = true
		return e, nil
	}
	for _, c := range b {
		if c == 0 {
			e["binary"] = true
			return e, nil
		}
	}
	e["text"], e["encoding"] = decodeText(b, want)
	return e, nil
}

// writeAtomic writes data to path through a temporary file in the same folder, then renames it
// (a link at path is written through, not replaced).
func writeAtomic(path string, data []byte, mode os.FileMode) error {
	if real, err := filepath.EvalSymlinks(path); err == nil {
		path = real
	}
	f, err := os.CreateTemp(filepath.Dir(path), ".wpmu-save-*")
	if err != nil {
		return err
	}
	tmp := f.Name()
	_, err = f.Write(data)
	if e := f.Close(); err == nil {
		err = e
	}
	if err == nil {
		err = os.Chmod(tmp, mode)
	}
	if err == nil {
		err = os.Rename(tmp, path)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// ---- options ----

func cleanFilters(in []DialogFilter) []DialogFilter {
	var out []DialogFilter
	for _, f := range in {
		if len(out) >= dialogMaxFilters {
			break
		}
		exts := cleanExts(f.Extensions)
		name := strings.Map(func(r rune) rune {
			if r < 32 || r == 127 {
				return -1
			}
			return r
		}, f.Name)
		if len(name) > 80 {
			name = name[:80]
		}
		if name == "" {
			name = strings.Join(exts, ", ")
		}
		if len(exts) > 0 {
			out = append(out, DialogFilter{Name: name, Extensions: exts})
		}
	}
	return out
}

func cleanExts(in []string) []string {
	var out []string
	for _, e := range in {
		e = strings.ToLower(strings.TrimLeft(strings.TrimSpace(e), "*."))
		ok := e != "" && len(e) <= 16
		for _, c := range e {
			ok = ok && (c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '_' || c == '-')
		}
		if ok {
			out = append(out, e)
		}
		if len(out) >= 32 {
			break
		}
	}
	return out
}

func cleanTitle(s string) string {
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 {
			return -1
		}
		return r
	}, s)
	if len(s) > 120 {
		s = s[:120]
	}
	return s
}

func cleanSuggested(s string) string {
	s = filepath.Base(strings.ReplaceAll(s, "\\", "/"))
	s = strings.Map(func(r rune) rune {
		if r < 32 || r == 127 || r == '/' || r == ':' {
			return -1
		}
		return r
	}, s)
	if s == "." || s == ".." || s == string(filepath.Separator) {
		return ""
	}
	if len(s) > 200 {
		s = s[:200]
	}
	return s
}

// ---- folder walk ----

var skipDirs = map[string]bool{"node_modules": true}

// walkFolder reads the visible files of folder (recursive or its direct children only) whose
// extension is in exts (empty: all), up to max files; links are not followed.
func walkFolder(folder string, recursive bool, exts []string, max int, enc string) (map[string]any, error) {
	if max <= 0 || max > DialogMaxFolderFiles {
		max = DialogMaxFolderFiles
	}
	want := map[string]bool{}
	for _, e := range exts {
		want[e] = true
	}
	files := []map[string]any{}
	truncated, skipped := false, 0
	var walk func(dir string, depth int) error
	walk = func(dir string, depth int) error {
		ents, err := os.ReadDir(dir)
		if err != nil {
			return err
		}
		sort.Slice(ents, func(i, j int) bool { return ents[i].Name() < ents[j].Name() })
		for _, e := range ents {
			n := e.Name()
			if hiddenName(n) {
				continue
			}
			full := filepath.Join(dir, n)
			t := e.Type()
			switch {
			case t&fs.ModeSymlink != 0:
				skipped++
			case t.IsDir():
				if recursive && !skipDirs[n] && depth < dialogMaxDepth {
					if err := walk(full, depth+1); err != nil {
						return err
					}
				}
			case t.IsRegular():
				if len(want) > 0 && !want[strings.ToLower(strings.TrimPrefix(filepath.Ext(n), "."))] {
					continue
				}
				if len(files) >= max {
					truncated = true
					continue
				}
				ent, err := readText(full, DialogMaxFolderFile, enc)
				if err != nil || ent["text"] == nil {
					skipped++
					continue
				}
				rel, _ := filepath.Rel(folder, full)
				files = append(files, map[string]any{"path": full, "relPath": filepath.ToSlash(rel), "size": ent["size"], "text": ent["text"]})
			}
		}
		return nil
	}
	if err := walk(folder, 0); err != nil {
		return nil, err
	}
	return map[string]any{"folder": folder, "files": files, "truncated": truncated, "skipped": skipped}, nil
}

// ---- the API ----

type dialogOpts struct {
	Title         string         `json:"title"`
	Filters       []DialogFilter `json:"filters"`
	Multiple      bool           `json:"multiple"`
	StartKey      string         `json:"startKey"`
	Encoding      string         `json:"encoding"`
	SuggestedName string         `json:"suggestedName"`
	Text          *string        `json:"text"`
	MaxFiles      int            `json:"maxFiles"`
	Extensions    []string       `json:"extensions"`
}

func optsAt(a args, i int) (dialogOpts, error) {
	var o dialogOpts
	if len(a) > i && string(a[i]) != "null" && string(a[i]) != "undefined" {
		if err := json.Unmarshal(a[i], &o); err != nil {
			return o, fmt.Errorf("options: %v", err)
		}
	}
	o.StartKey = cleanStartKey(o.StartKey)
	o.Title = cleanTitle(o.Title)
	o.Filters = cleanFilters(o.Filters)
	return o, nil
}

// runPanel runs a blocking panel on its own goroutine, one at a time, and answers on the loop.
func (r *Realm) runPanel(d *Dialogs, work func() (any, error), done func(any, error)) {
	d.mu.Lock()
	if d.busy {
		d.mu.Unlock()
		done(nil, errors.New("a file panel is already open"))
		return
	}
	d.busy = true
	d.mu.Unlock()
	// on a pool of the loop (inline in tests): one panel at a time, so one worker is held
	core.AsyncKind(r.rt.rs.o.Loop, core.KindNetwork, r.rt.rs.o.Src, func(context.Context) (any, error) {
		v, err := work()
		d.mu.Lock()
		d.busy = false
		d.mu.Unlock()
		return v, err
	}, done)
}

// runIO runs short file work off the loop.
func (r *Realm) runIO(work func() (any, error), done func(any, error)) {
	core.AsyncKind(r.rt.rs.o.Loop, core.KindStore, r.rt.rs.o.Src, func(context.Context) (any, error) { return work() }, done)
}

func (r *Realm) dialogOpenFile(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 0)
	if err != nil {
		done(nil, err)
		return
	}
	ext := r.owner.ID
	r.runPanel(d, func() (any, error) {
		paths, err := d.Host.OpenFiles(o.Title, o.Filters, o.Multiple, d.startDir(ext, o.StartKey))
		if err != nil || len(paths) == 0 {
			return nil, err
		}
		if !o.Multiple && len(paths) > 1 {
			paths = paths[:1]
		}
		if len(paths) > 64 {
			paths = paths[:64]
		}
		files := []map[string]any{}
		for _, p := range paths {
			real, err := resolve(p, false)
			if err != nil {
				return nil, err
			}
			e, err := readText(real, DialogMaxFileBytes, o.Encoding)
			if err != nil {
				return nil, err
			}
			e["path"] = real
			d.grantFile(ext, real, true, true)
			d.addRecent(ext, real)
			files = append(files, e)
		}
		d.remember(ext, o.StartKey, filepath.Dir(files[0]["path"].(string)))
		return map[string]any{"files": files}, nil
	}, done)
}

func (r *Realm) dialogOpenFolder(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 0)
	if err != nil {
		done(nil, err)
		return
	}
	ext := r.owner.ID
	r.runPanel(d, func() (any, error) {
		p, err := d.Host.OpenFolder(o.Title, d.startDir(ext, o.StartKey))
		if err != nil || p == "" {
			return nil, err
		}
		real, err := resolve(p, false)
		if err != nil {
			return nil, err
		}
		d.grantFolder(ext, real)
		d.remember(ext, o.StartKey, filepath.Dir(real))
		return walkFolder(real, true, cleanExts(o.Extensions), o.MaxFiles, o.Encoding)
	}, done)
}

func (r *Realm) dialogSaveFile(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 0)
	if err != nil {
		done(nil, err)
		return
	}
	text := ""
	if o.Text != nil {
		text = *o.Text
	}
	if len(text) > DialogMaxSaveBytes {
		done(nil, errors.New("saveFile: the text is too large"))
		return
	}
	data, err := encodeText(text, o.Encoding)
	if err != nil {
		done(nil, err)
		return
	}
	ext := r.owner.ID
	r.runPanel(d, func() (any, error) {
		p, err := d.Host.SaveFile(o.Title, cleanSuggested(o.SuggestedName), o.Filters, d.startDir(ext, o.StartKey))
		if err != nil || p == "" {
			return nil, err
		}
		if !filepath.IsAbs(p) {
			return nil, errors.New("the panel answered with a relative path")
		}
		p = filepath.Clean(p)
		if st, err := os.Stat(p); err == nil && !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file", filepath.Base(p))
		}
		if err := writeAtomic(p, data, 0o644); err != nil {
			return nil, err
		}
		if err := d.deliver(p, data); err != nil {
			return nil, err
		}
		real, err := resolve(p, false)
		if err != nil {
			real = p
		}
		d.grantFile(ext, real, true, true)
		d.addRecent(ext, real)
		d.remember(ext, o.StartKey, filepath.Dir(real))
		return map[string]any{"path": real, "name": filepath.Base(real), "size": len(data)}, nil
	}, done)
}

var errNotPicked = fmt.Errorf("%w: that file was not picked in a file panel by this extension", errPermission)

func (r *Realm) dialogReadFile(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 1)
	if err != nil {
		done(nil, err)
		return
	}
	orig, ext := a.str(0), r.owner.ID
	r.runIO(func() (any, error) {
		real, err := resolve(orig, false)
		if err != nil {
			return nil, err
		}
		if !d.canRead(ext, real) {
			return nil, errNotPicked
		}
		e, err := readText(real, DialogMaxFileBytes, o.Encoding)
		if err != nil {
			return nil, err
		}
		if e["tooLarge"] == true {
			return nil, errors.New("the file is too large")
		}
		return e, nil
	}, done)
}

func (r *Realm) dialogReadFolder(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 1)
	if err != nil {
		done(nil, err)
		return
	}
	orig, ext := a.str(0), r.owner.ID
	r.runIO(func() (any, error) {
		real, err := resolve(orig, false)
		if err != nil {
			return nil, err
		}
		ok, rec := d.canReadDir(ext, real)
		if !ok {
			return nil, errNotPicked
		}
		return walkFolder(real, rec, cleanExts(o.Extensions), o.MaxFiles, o.Encoding)
	}, done)
}

func (r *Realm) dialogWriteFile(a args, done func(any, error)) {
	d, err := r.dialogGate()
	if err != nil {
		done(nil, err)
		return
	}
	o, err := optsAt(a, 2)
	if err != nil {
		done(nil, err)
		return
	}
	text := a.str(1)
	if len(text) > DialogMaxSaveBytes {
		done(nil, errors.New("writeFile: the text is too large"))
		return
	}
	data, err := encodeText(text, o.Encoding)
	if err != nil {
		done(nil, err)
		return
	}
	orig, ext := a.str(0), r.owner.ID
	r.runIO(func() (any, error) {
		real, err := resolve(orig, true)
		if err != nil {
			return nil, err
		}
		if !d.canWrite(ext, real) {
			return nil, fmt.Errorf("%w: that file was not chosen for writing in a file panel (use saveFile)", errPermission)
		}
		if st, err := os.Stat(real); err == nil && !st.Mode().IsRegular() {
			return nil, fmt.Errorf("%s is not a file", filepath.Base(real))
		}
		if err := writeAtomic(real, data, 0o644); err != nil {
			return nil, err
		}
		if err := d.deliver(real, data); err != nil {
			return nil, err
		}
		d.addRecent(ext, real)
		return map[string]any{"path": real, "name": filepath.Base(real), "size": len(data)}, nil
	}, done)
}

func init() {
	API = append(API, dialogAPI...)
	syncFns["dialog.available"] = func(r *Realm, _ args) (any, error) {
		if !r.clientLevel() || !r.owner.Official {
			return nil, fmt.Errorf("%w: wpmu.dialog is only for the client's own client-level extensions", errPermission)
		}
		if err := r.check(perm.DialogFiles); err != nil {
			return nil, err
		}
		d := r.rt.rs.o.Dialogs
		return d != nil && d.Host != nil, nil
	}
	syncFns["dialog.recent"] = func(r *Realm, _ args) (any, error) {
		d, err := r.dialogGate()
		if err != nil {
			return nil, err
		}
		return d.recent(r.owner.ID), nil
	}
	syncFns["dialog.clearRecent"] = func(r *Realm, _ args) (any, error) {
		d, err := r.dialogGate()
		if err != nil {
			return nil, err
		}
		d.clearRecent(r.owner.ID)
		return nil, nil
	}
	asyncFns["dialog.openFile"] = (*Realm).dialogOpenFile
	asyncFns["dialog.openFolder"] = (*Realm).dialogOpenFolder
	asyncFns["dialog.saveFile"] = (*Realm).dialogSaveFile
	asyncFns["dialog.readFile"] = (*Realm).dialogReadFile
	asyncFns["dialog.readFolder"] = (*Realm).dialogReadFolder
	asyncFns["dialog.writeFile"] = (*Realm).dialogWriteFile
}
