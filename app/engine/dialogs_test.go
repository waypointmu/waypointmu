// SPDX-License-Identifier: GPL-3.0-or-later

package engine

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/waypointmu/waypointmu/lang/js"
)

type panelHost struct {
	open, save string
	asked      []string
}

func (p *panelHost) OpenFiles(title string, _ []js.DialogFilter, _ bool, start string) ([]string, error) {
	p.asked = append(p.asked, "open|"+start)
	return []string{p.open}, nil
}
func (p *panelHost) OpenFolder(string, string) (string, error) { return "", nil }
func (p *panelHost) SaveFile(_, name string, _ []js.DialogFilter, start string) (string, error) {
	p.asked = append(p.asked, "save|"+name+"|"+start)
	return p.save, nil
}

const dialogManifest = `{"format":1,"id":"dev/someone/dialogpkg","kind":"extension","version":"1.0.0","title":"Dialogs","scope":"global",
"targets":[{"platform":"waypointmu-client","versions":"*","sandbox":"enforced"}],
"permissions":[{"name":"waypointmu-engine/ui:screen","reason":"screen"},{"name":"waypointmu-engine/dialog:files","reason":"panels"}],
"entries":[{"lang":"js","file":"main.js","priority":1}]}`

const dialogMain = `export function start() {
  const post = (data) => wpmu.screen.post("ded", data);
  wpmu.screen.register({ id: "ded", title: "Dialogs", page: "page.html", command: "dlg", families: ["mush"],
    open: () => wpmu.screen.show("ded").then(() => post({ t: "ready" })),
    message: async (m) => {
      try {
        if (m.t === "ask") post({ t: "asked", ok: await wpmu.perm.request("dialog:files", "test") });
        else if (m.t === "avail") post({ t: "avail", v: wpmu.dialog.available() });
        else if (m.t === "open") post({ t: "open", r: await wpmu.dialog.openFile({startKey: "k"}) });
        else if (m.t === "save") post({ t: "save", r: await wpmu.dialog.saveFile({suggestedName: "o.txt", text: m.text, startKey: "k"}) });
        else if (m.t === "write") post({ t: "write", r: await wpmu.dialog.writeFile(m.path, m.text) });
      } catch (e) { post({ t: "error", message: e.message }); }
    } });
}`

// The client's own extension (a linked folder is official) drives the host's panels through the
// engine: the panel is shown with the remembered folder, the file is read and written by the
// engine, and the memory lands in <data>/dialog-state.json.
func TestDialogsThroughTheEngine(t *testing.T) {
	pkgDir, files := t.TempDir(), realDir(t)
	for name, text := range map[string]string{"mudpackage.json": dialogManifest, "main.js": dialogMain, "page.html": "<p>d</p>"} {
		if err := os.WriteFile(filepath.Join(pkgDir, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	in := filepath.Join(files, "in.mush")
	if err := os.WriteFile(in, []byte("hello"), 0o644); err != nil {
		t.Fatal(err)
	}
	host := &panelHost{open: in, save: filepath.Join(files, "out.mush")}
	s := newScreenEngineWith(t, true, func(o *Options) { o.Dialogs = host })
	const pkg, id = "dev/someone/dialogpkg", "ded"
	_, port := startLoginGame(t)
	if _, err := s.e.Connect(WorldSpec{Name: "mush", Host: "127.0.0.1", Port: port}); err != nil {
		t.Fatal(err)
	}
	eventually(t, s.r, "greeting", func() bool { return s.r.has("mush|game|Welcome to the test game") })
	if err := s.e.SetGameType("mush", "pennmush"); err != nil {
		t.Fatal(err)
	}
	s.link("mush", pkgDir)
	s.e.PlayerSend("mush", "/package -g -e "+pkg)
	eventually(t, s.r, "the offer", func() bool { return len(s.e.Screens()) == 1 })
	s.e.PlayerSend("mush", "/dlg")
	s.allow()
	s.answer("ready", 0)
	send := func(v map[string]any) { s.send(pkg, id, v) }
	// a linked folder is asked once; the shipped editor holds what its manifest declares
	send(map[string]any{"t": "ask"})
	s.permQuestion("dialog:files")
	if a := s.answer("asked", 0); a["ok"] != true {
		t.Fatalf("asked %v", a)
	}
	send(map[string]any{"t": "avail"})
	if a := s.answer("avail", 0); a["v"] != true {
		t.Fatalf("avail %v", a)
	}
	send(map[string]any{"t": "open"})
	r := s.answer("open", 0)
	if b := toJSON(r); !strings.Contains(b, `"text":"hello"`) || !strings.Contains(b, "in.mush") {
		t.Fatalf("open %v", r)
	}
	send(map[string]any{"t": "save", "text": "saved"})
	sv := s.answer("save", 0)
	if b, _ := os.ReadFile(host.save); string(b) != "saved" {
		t.Fatalf("save %v: %q", sv, b)
	}
	send(map[string]any{"t": "write", "path": in, "text": "again"})
	s.answer("write", 0)
	if b, _ := os.ReadFile(in); string(b) != "again" {
		t.Fatalf("write in place: %q", b)
	}
	send(map[string]any{"t": "write", "path": filepath.Join(files, "other.txt"), "text": "x"})
	if e := s.answer("error", 0); !strings.Contains(toJSON(e), "permission denied") {
		t.Fatalf("write elsewhere: %v", e)
	}
	// the second Open panel starts in the folder of the first
	send(map[string]any{"t": "open"})
	eventually(t, s.r, "second panel", func() bool { return len(host.asked) >= 3 })
	if !strings.HasPrefix(host.asked[2], "open|"+files) {
		t.Fatalf("panels: %v", host.asked)
	}
	if st, err := os.Stat(filepath.Join(s.e.data, "dialog-state.json")); err != nil || st.Mode().Perm() != 0o600 {
		t.Fatalf("state file %v %v", st, err)
	}
}

// Without a host the API is there and says it is unavailable.
func TestDialogsWithoutAHost(t *testing.T) {
	s := newScreenEngineWith(t, true, nil)
	if s.e.dialogs() != nil {
		t.Fatal("no host, no dialogs")
	}
}

func realDir(t *testing.T) string {
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func toJSON(v any) string { b, _ := json.Marshal(v); return string(b) }
