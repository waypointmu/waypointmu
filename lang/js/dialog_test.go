//go:build !wpmu_nojs

// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/perm"
)

// fakePanels is a DialogHost: what the "player" answers next, and what the panel was asked.
type fakePanels struct {
	open     []string // answer of OpenFiles
	folder   string
	save     string
	asked    []string // "open|title|startDir|multiple|filters"
	cancel   bool
	failWith error
}

func (f *fakePanels) OpenFiles(title string, filters []DialogFilter, multiple bool, start string) ([]string, error) {
	b, _ := json.Marshal(filters)
	f.asked = append(f.asked, "open|"+title+"|"+start+"|"+string(b))
	if f.cancel {
		return nil, f.failWith
	}
	return f.open, f.failWith
}
func (f *fakePanels) OpenFolder(title, start string) (string, error) {
	f.asked = append(f.asked, "folder|"+title+"|"+start)
	if f.cancel {
		return "", f.failWith
	}
	return f.folder, f.failWith
}
func (f *fakePanels) SaveFile(title, name string, filters []DialogFilter, start string) (string, error) {
	f.asked = append(f.asked, "save|"+title+"|"+name+"|"+start)
	if f.cancel {
		return "", f.failWith
	}
	return f.save, f.failWith
}

var dialogCaps = []perm.Capability{perm.DialogFiles}

// realTemp is a temporary folder with symbolic links resolved (macOS /var -> /private/var).
func realTemp(t *testing.T) string {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func writeFiles(t *testing.T, dir string, files map[string]string) {
	t.Helper()
	for n, c := range files {
		p := filepath.Join(dir, n)
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(c), 0o644); err != nil {
			t.Fatal(err)
		}
	}
}

func jstr(s string) string { b, _ := json.Marshal(s); return string(b) }

// Only the client's own extension that declared dialog:files may use wpmu.dialog.
func TestDialogRefusals(t *testing.T) {
	c := newClientRig(t)
	dir := realTemp(t)
	writeFiles(t, dir, map[string]string{"a.mush": "x"})
	c.dialog.open = []string{filepath.Join(dir, "a.mush")}
	calls := []string{
		`wpmu.dialog.available()`, `wpmu.dialog.openFile({})`, `wpmu.dialog.openFolder({})`,
		`wpmu.dialog.saveFile({text: "x"})`, `wpmu.dialog.readFile(` + jstr(filepath.Join(dir, "a.mush")) + `)`,
		`wpmu.dialog.readFolder(` + jstr(dir) + `)`, `wpmu.dialog.writeFile(` + jstr(filepath.Join(dir, "a.mush")) + `, "x")`,
		`wpmu.dialog.recent()`, `wpmu.dialog.clearRecent()`,
	}
	theirs := c.extension(false, "dev/someone/ext", `export function start() {}`, dialogCaps...)
	undeclared := c.extension(true, "c/waypointmu/other", `export function start() {}`, perm.SessionSend)
	world := c.mustLoad("w", "c/waypointmu/inworld", `export function start() {}`)
	for name, r := range map[string]*Realm{"user-installed extension": theirs, "undeclared": undeclared, "world package": world} {
		for _, call := range calls {
			if got := c.run(r, call); !strings.Contains(got, "permission denied") {
				t.Errorf("%s: %s -> %s", name, call, got)
			}
		}
	}
	if len(c.dialog.asked) != 0 {
		t.Fatalf("a panel was shown: %v", c.dialog.asked)
	}
	if _, err := os.Stat(c.dlgs.StateFile); err == nil {
		t.Fatal("state written by a refused call")
	}
}

// Without a host (the terminal) the API reports unavailable and the calls fail plainly.
func TestDialogUnavailable(t *testing.T) {
	c := newClientRig(t)
	c.rs.o.Dialogs = nil
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	if got := c.run(r, `wpmu.dialog.available()`); got != "false" {
		t.Fatalf("available: %s", got)
	}
	if got := c.run(r, `wpmu.dialog.openFile({})`); !strings.Contains(got, "not available") {
		t.Fatalf("openFile: %s", got)
	}
	c.rs.o.Dialogs = c.dlgs
	if got := c.run(r, `wpmu.dialog.available()`); got != "true" {
		t.Fatalf("available with a host: %s", got)
	}
}

func TestDialogOpenFileGrantsAndLimits(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	dir, other := realTemp(t), realTemp(t)
	writeFiles(t, dir, map[string]string{
		"main.mush": "@create héllo\n", "inc.minc": "inc", ".secret": "hidden", "sub/deep.minc": "deep",
		"latin.txt": "caf\xe9", "bin.dat": "a\x00b", "big.txt": strings.Repeat("x", DialogMaxFileBytes+1),
	})
	writeFiles(t, other, map[string]string{"private.txt": "no"})
	if err := os.Symlink(filepath.Join(other, "private.txt"), filepath.Join(dir, "link.txt")); err != nil {
		t.Skip("no symlinks")
	}
	main := filepath.Join(dir, "main.mush")
	c.dialog.open = []string{main}
	got := c.run(r, `wpmu.dialog.openFile({title: "Open\n", filters: [{name: "Code", extensions: ["*.mush", ".minc", "bad ext"]}], startKey: "src"})`)
	var res struct {
		Files []struct {
			Path, Name, Text, Encoding string
			Size                       int
		}
	}
	if err := json.Unmarshal([]byte(got), &res); err != nil || len(res.Files) != 1 || res.Files[0].Path != main || res.Files[0].Text != "@create héllo\n" || res.Files[0].Encoding != "utf-8" || res.Files[0].Name != "main.mush" {
		t.Fatalf("openFile: %s (%v)", got, err)
	}
	if !strings.Contains(c.dialog.asked[0], `|Open|`) || !strings.Contains(c.dialog.asked[0], `[{"name":"Code","extensions":["mush","minc"]}]`) {
		t.Fatalf("panel args not cleaned: %v", c.dialog.asked)
	}
	// read: the file, its siblings; not hidden files, subfolders, links out, other folders
	for _, ok := range []string{"main.mush", "inc.minc", "latin.txt"} {
		if got := c.run(r, `wpmu.dialog.readFile(`+jstr(filepath.Join(dir, ok))+`).then(f => f.text)`); strings.HasPrefix(got, "error") {
			t.Errorf("read %s: %s", ok, got)
		}
	}
	if got := c.run(r, `wpmu.dialog.readFile(`+jstr(filepath.Join(dir, "latin.txt"))+`)`); !strings.Contains(got, `"encoding":"latin1"`) || !strings.Contains(got, "café") {
		t.Errorf("latin1 detection: %s", got)
	}
	for _, bad := range []string{filepath.Join(dir, ".secret"), filepath.Join(dir, "sub", "deep.minc"), filepath.Join(dir, "link.txt"),
		filepath.Join(other, "private.txt"), filepath.Join(dir, "sub", "..", ".secret"), filepath.Join(dir, "..", filepath.Base(other), "private.txt"), "relative.txt", "/etc/hosts"} {
		if got := c.run(r, `wpmu.dialog.readFile(`+jstr(bad)+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("read %s must fail: %s", bad, got)
		}
	}
	if got := c.run(r, `wpmu.dialog.readFile(`+jstr(filepath.Join(dir, "big.txt"))+`)`); !strings.Contains(got, "too large") {
		t.Errorf("big: %s", got)
	}
	// readFolder of the file's folder: direct, visible, text files only
	got = c.run(r, `wpmu.dialog.readFolder(`+jstr(dir)+`, {extensions: ["minc", "mush"]})`)
	var fol struct {
		Files []struct{ RelPath string }
	}
	_ = json.Unmarshal([]byte(got), &fol)
	var names []string
	for _, f := range fol.Files {
		names = append(names, f.RelPath)
	}
	if strings.Join(names, ",") != "inc.minc,main.mush" {
		t.Errorf("readFolder: %v (%s)", names, got)
	}
	if got := c.run(r, `wpmu.dialog.readFolder(`+jstr(other)+`)`); !strings.Contains(got, "permission denied") {
		t.Errorf("another folder: %s", got)
	}
	if got := c.run(r, `wpmu.dialog.readFolder(`+jstr(filepath.Join(dir, "sub"))+`)`); !strings.Contains(got, "permission denied") {
		t.Errorf("a subfolder of an opened file's folder: %s", got)
	}
	// a too-large, a binary and a cancelled pick
	c.dialog.open = []string{filepath.Join(dir, "big.txt"), filepath.Join(dir, "bin.dat")}
	got = c.run(r, `wpmu.dialog.openFile({multiple: true})`)
	if !strings.Contains(got, `"tooLarge":true`) || !strings.Contains(got, `"binary":true`) || strings.Contains(got, `"text"`) {
		t.Errorf("limits: %s", got)
	}
	c.dialog.cancel = true
	if got := c.run(r, `wpmu.dialog.openFile({})`); got != "null" {
		t.Errorf("cancel: %s", got)
	}
}

func TestDialogSaveAndWriteGrants(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	dir, other := realTemp(t), realTemp(t)
	target := filepath.Join(dir, "out.mush")
	c.dialog.save = target
	got := c.run(r, `wpmu.dialog.saveFile({suggestedName: "../../etc/x.mush", text: "line1\nhé", startKey: "save"})`)
	if !strings.Contains(got, `"path":`+jstr(target)) || !strings.Contains(got, `"size":9`) {
		t.Fatalf("saveFile: %s", got)
	}
	if !strings.HasSuffix(c.dialog.asked[0], "|x.mush|") {
		t.Errorf("suggested name must be a bare name: %v", c.dialog.asked)
	}
	b, _ := os.ReadFile(target)
	st, _ := os.Stat(target)
	if string(b) != "line1\nhé" || st.Mode().Perm() != 0o644 {
		t.Fatalf("content %q mode %v", b, st.Mode())
	}
	// save in place without a panel, atomically, and no stray temp files
	if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(target)+`, "v2")`); !strings.Contains(got, `"size":2`) {
		t.Fatalf("writeFile: %s", got)
	}
	if b, _ := os.ReadFile(target); string(b) != "v2" {
		t.Fatalf("written %q", b)
	}
	if ents, _ := os.ReadDir(dir); len(ents) != 1 {
		t.Fatalf("leftovers: %v", ents)
	}
	if len(c.dialog.asked) != 1 {
		t.Fatalf("writeFile showed a panel: %v", c.dialog.asked)
	}
	// never anywhere else: not an unpicked path, not "..", not a sibling, not a link out
	writeFiles(t, other, map[string]string{"victim.txt": "keep"})
	writeFiles(t, dir, map[string]string{"sibling.txt": "keep"})
	_ = os.Symlink(filepath.Join(other, "victim.txt"), filepath.Join(dir, "lnk.mush"))
	for _, bad := range []string{filepath.Join(other, "victim.txt"), filepath.Join(dir, "sibling.txt"), filepath.Join(dir, "x", "..", "..", filepath.Base(other), "victim.txt"),
		filepath.Join(dir, "new.mush"), "rel.txt", filepath.Join(dir, "lnk.mush")} {
		if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(bad)+`, "pwn")`); !strings.HasPrefix(got, "error") {
			t.Errorf("write %s must fail: %s", bad, got)
		}
	}
	for p, want := range map[string]string{filepath.Join(other, "victim.txt"): "keep", filepath.Join(dir, "sibling.txt"): "keep"} {
		if b, _ := os.ReadFile(p); string(b) != want {
			t.Errorf("%s was changed: %q", p, b)
		}
	}
	// a file opened in an Open panel can be saved in place; a Latin-1 file keeps its encoding
	lat := filepath.Join(dir, "l.txt")
	writeFiles(t, dir, map[string]string{"l.txt": "caf\xe9"})
	c.dialog.open = []string{lat}
	c.run(r, `wpmu.dialog.openFile({})`)
	if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(lat)+`, "café!", {encoding: "latin1"})`); strings.HasPrefix(got, "error") {
		t.Fatalf("write opened file: %s", got)
	}
	if b, _ := os.ReadFile(lat); string(b) != "caf\xe9!" {
		t.Fatalf("latin1 %q", b)
	}
	if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(lat)+`, "€", {encoding: "latin1"})`); !strings.Contains(got, "Latin-1") {
		t.Fatalf("unencodable: %s", got)
	}
	// a cancelled Save writes nothing
	c.dialog.cancel = true
	if got := c.run(r, `wpmu.dialog.saveFile({text: "x"})`); got != "null" {
		t.Fatalf("cancel: %s", got)
	}
	// a panel that answers a directory or a relative path is refused
	c.dialog.cancel = false
	c.dialog.save = dir
	if got := c.run(r, `wpmu.dialog.saveFile({text: "x"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("directory: %s", got)
	}
	c.dialog.save = "rel.txt"
	if got := c.run(r, `wpmu.dialog.saveFile({text: "x"})`); !strings.HasPrefix(got, "error") {
		t.Fatalf("relative: %s", got)
	}
}

func TestDialogOpenFolder(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	root := realTemp(t)
	writeFiles(t, root, map[string]string{
		"a.mush": "a", "inc/b.minc": "b", "inc/deep/c.minc": "c", ".git/x.mush": "no", "node_modules/m/y.mush": "no",
		".hidden.mush": "no", "huge.mush": strings.Repeat("y", DialogMaxFolderFile+1), "bin.mush": "a\x00", "notes.md": "n",
	})
	c.dialog.folder = root
	got := c.run(r, `wpmu.dialog.openFolder({extensions: ["mush", ".minc"], startKey: "f"})`)
	var res struct {
		Folder string
		Files  []struct{ Path, RelPath, Text string }
	}
	if err := json.Unmarshal([]byte(got), &res); err != nil || res.Folder != root {
		t.Fatalf("openFolder: %s (%v)", got, err)
	}
	var rel []string
	for _, f := range res.Files {
		rel = append(rel, f.RelPath+"="+f.Text)
	}
	if strings.Join(rel, ",") != "a.mush=a,inc/b.minc=b,inc/deep/c.minc=c" {
		t.Fatalf("files: %v", rel)
	}
	// the whole tree is now readable, hidden things and the outside are not
	if got := c.run(r, `wpmu.dialog.readFile(`+jstr(filepath.Join(root, "inc/deep/c.minc"))+`)`); strings.HasPrefix(got, "error") {
		t.Errorf("read in tree: %s", got)
	}
	for _, bad := range []string{filepath.Join(root, ".git/x.mush"), filepath.Join(root, "..", "x")} {
		if got := c.run(r, `wpmu.dialog.readFile(`+jstr(bad)+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("read %s must fail: %s", bad, got)
		}
	}
	if got := c.run(r, `wpmu.dialog.readFolder(`+jstr(filepath.Join(root, "inc"))+`, {})`); !strings.Contains(got, "b.minc") || !strings.Contains(got, "c.minc") {
		t.Errorf("readFolder below the picked folder: %s", got)
	}
	// maxFiles
	if got := c.run(r, `wpmu.dialog.openFolder({extensions: ["mush", "minc"], maxFiles: 1})`); !strings.Contains(got, `"truncated":true`) {
		t.Errorf("maxFiles: %s", got)
	}
}

func TestDialogStartKeyAndRecent(t *testing.T) {
	c := newClientRig(t)
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	dirA, dirB := realTemp(t), realTemp(t)
	var files []string
	for i := 0; i < 12; i++ {
		n := string(rune('a'+i)) + ".txt"
		writeFiles(t, dirA, map[string]string{n: "x"})
		files = append(files, filepath.Join(dirA, n))
	}
	writeFiles(t, dirB, map[string]string{"z.txt": "z"})
	c.dialog.open = files[:1]
	c.run(r, `wpmu.dialog.openFile({startKey: "k1"})`)
	c.dialog.open = []string{filepath.Join(dirB, "z.txt")}
	c.run(r, `wpmu.dialog.openFile({startKey: "k2"})`)
	c.run(r, `wpmu.dialog.openFile({startKey: "k1"})`)
	c.run(r, `wpmu.dialog.openFile({startKey: "bad key!"})`)
	starts := []string{}
	for _, a := range c.dialog.asked {
		starts = append(starts, strings.Split(a, "|")[2])
	}
	// k1 first: none; k2: none yet; k1 again: dirA (its own last pick, not k2's); a bad key is "default": none
	if starts[0] != "" || starts[1] != "" || starts[2] != dirA || starts[3] != "" {
		t.Fatalf("start folders %q", starts)
	}
	// a state file survives a restart: a new Dialogs over the same file starts where the old one ended
	st, err := os.Stat(c.dlgs.StateFile)
	if err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("state file: %v %v", st, err)
	}
	again := NewDialogs(c.dialog, c.dlgs.StateFile)
	if got := again.startDir("c/waypointmu/object-editor-client", "k2"); got != dirB {
		t.Fatalf("persisted start for k2 = %q", got)
	}
	// a folder that is gone is not offered
	if err := os.RemoveAll(dirB); err != nil {
		t.Fatal(err)
	}
	if got := again.startDir("c/waypointmu/object-editor-client", "k2"); got != "" {
		t.Fatalf("missing folder offered: %q", got)
	}
	// recent: 10 newest first, no duplicates
	c.dialog.open = nil
	for _, f := range files {
		c.dialog.open = []string{f}
		c.run(r, `wpmu.dialog.openFile({})`)
	}
	c.dialog.open = []string{files[3]}
	c.run(r, `wpmu.dialog.openFile({})`)
	var rec []struct{ Path, Name string }
	if err := json.Unmarshal([]byte(c.run(r, `wpmu.dialog.recent()`)), &rec); err != nil || len(rec) != DialogMaxRecent {
		t.Fatalf("recent: %v %v", rec, err)
	}
	if rec[0].Path != files[3] || rec[1].Path != files[11] || rec[0].Name != "d.txt" {
		t.Fatalf("recent order: %v", rec)
	}
	seen := map[string]bool{}
	for _, e := range rec {
		if seen[e.Path] {
			t.Fatalf("duplicate %s", e.Path)
		}
		seen[e.Path] = true
	}
	// a new run: the recent files may be read (the user picked them before) but not written; other paths still not
	c2 := NewDialogs(c.dialog, c.dlgs.StateFile)
	c.rs.o.Dialogs = c2
	if got := c.run(r, `wpmu.dialog.readFolder(`+jstr(dirA)+`, {extensions: ["txt"]})`); !strings.Contains(got, "permission denied") {
		t.Errorf("a recent entry's folder before the entry is read: %s", got)
	}
	if got := c.run(r, `wpmu.dialog.readFile(`+jstr(files[3])+`)`); strings.HasPrefix(got, "error") {
		t.Errorf("recent read: %s", got)
	}
	if got := c.run(r, `wpmu.dialog.readFolder(`+jstr(dirA)+`, {extensions: ["txt"]})`); !strings.Contains(got, "d.txt") {
		t.Errorf("reading a recent entry brings back its folder's files: %s", got)
	}
	if got := c.run(r, `wpmu.dialog.writeFile(`+jstr(files[3])+`, "x")`); !strings.Contains(got, "permission denied") {
		t.Errorf("recent write must need a Save panel: %s", got)
	}
	// a recent entry whose file became a link out is not followed
	secret := filepath.Join(realTemp(t), "s.txt")
	writeFiles(t, filepath.Dir(secret), map[string]string{"s.txt": "secret"})
	_ = os.Remove(files[3])
	if os.Symlink(secret, files[3]) == nil {
		if got := c.run(r, `wpmu.dialog.readFile(`+jstr(files[3])+`)`); !strings.HasPrefix(got, "error") {
			t.Errorf("link swapped into recent: %s", got)
		}
	}
	// extensions have their own memory
	other := c.extension(true, "c/waypointmu/other-editor", `export function start() {}`, dialogCaps...)
	if got := c.run(other, `wpmu.dialog.recent()`); got != "[]" {
		t.Errorf("another extension's recent: %s", got)
	}
	if got := c.run(other, `wpmu.dialog.readFile(`+jstr(files[3])+`)`); !strings.HasPrefix(got, "error") {
		t.Errorf("another extension's read: %s", got)
	}
	c.run(r, `wpmu.dialog.clearRecent()`)
	if got := c.run(r, `wpmu.dialog.recent()`); got != "[]" {
		t.Errorf("clearRecent: %s", got)
	}
}

func TestDialogOnePanelAtATime(t *testing.T) {
	c := newClientRig(t)
	c.dlgs.busy = true
	r := c.extension(true, "c/waypointmu/object-editor-client", `export function start() {}`, dialogCaps...)
	if got := c.run(r, `wpmu.dialog.openFile({})`); !strings.Contains(got, "already open") {
		t.Fatalf("second panel: %s", got)
	}
}

func TestDialogAPIIsNotWorldNaming(t *testing.T) {
	for _, e := range API {
		if strings.HasPrefix(e.Path, "dialog.") {
			for _, p := range e.Params {
				if strings.HasPrefix(p, "world") {
					t.Errorf("%s takes %s", e.Path, p)
				}
			}
		}
	}
}

// What was remembered under an extension's old id is found under its new one, and the file is
// rewritten so the old id is gone.
func TestDialogStateFollowsARenamedExtension(t *testing.T) {
	file := filepath.Join(t.TempDir(), "dialog-state.json")
	dir := t.TempDir()
	old := `{"dirs":{"c/waypointmu/object-editor|umpp":` + strconv.Quote(dir) + `},"recent":{"c/waypointmu/object-editor":["/a/b.mush"]}}`
	if err := os.WriteFile(file, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	d := NewDialogs(nil, file)
	if got := d.startDir("c/waypointmu/object-editor-client", "umpp"); got != dir {
		t.Fatalf("start folder = %q, want %q", got, dir)
	}
	if got := d.recent("c/waypointmu/object-editor-client"); len(got) != 1 {
		t.Fatalf("recent = %v", got)
	}
	b, _ := os.ReadFile(file)
	if strings.Contains(string(b), `"c/waypointmu/object-editor"`) || strings.Contains(string(b), `object-editor|`) {
		t.Fatalf("the old id is still in the file: %s", b)
	}
}
