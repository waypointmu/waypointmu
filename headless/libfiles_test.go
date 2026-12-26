// SPDX-License-Identifier: GPL-3.0-or-later

package headless

import (
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/waypointmu/waypointmu/front/gui"
)

// A package reads the files of a library it requires as "@<id>/<path>", and of no other package.
func TestRequiredLibraryFiles(t *testing.T) {
	scripts := map[string]string{
		"lua": `function start(api)
  local function say(label, f, ...)
    local ok, v = pcall(f, ...)
    api:log("info", label .. "=" .. (ok and v ~= nil and "yes" or "no"))
  end
  api:log("info", "text=" .. tostring(api:read("@dev/t/kit/art/note.txt")))
  api:log("info", "raw=" .. tostring(wpmu.ui._raw.read("@dev/t/kit/art/note.txt")))
  say("art", wpmu.ui._raw.mudart.info, "@dev/t/kit/art/lamp.mudart")
  for _, p in ipairs({ "@dev/t/kit/../other/secret.txt", "@dev/t/kit/art/../../other/secret.txt", "@dev/t/other/secret.txt", "@dev/t/kit", "@dev/t/kit/", "@dev/t/kit//etc/hosts", "@dev/t/kit/missing" }) do
    api:log("info", p .. " -> " .. tostring(api:read(p)) .. " " .. tostring(wpmu.ui._raw.read(p)))
  end
end`,
		"js": `export function start(api) {
  api.log("info", "text=" + api.read("@dev/t/kit/art/note.txt"));
  api.log("info", "raw=" + wpmu.ui._raw.read("@dev/t/kit/art/note.txt"));
  let art = "no";
  try { if (wpmu.ui._raw.mudart.info("@dev/t/kit/art/lamp.mudart")) art = "yes"; } catch (e) { api.log("info", String(e)); }
  api.log("info", "art=" + art);
  const nil = (v) => v === null || v === undefined ? "nil" : v;
  for (const p of ["@dev/t/kit/../other/secret.txt", "@dev/t/kit/art/../../other/secret.txt", "@dev/t/other/secret.txt", "@dev/t/kit", "@dev/t/kit/", "@dev/t/kit//etc/hosts", "@dev/t/kit/missing"])
    api.log("info", p + " -> " + nil(api.read(p)) + " " + nil(wpmu.ui._raw.read(p)));
}`,
	}
	for lang, src := range scripts {
		t.Run(lang, func(t *testing.T) {
			root := t.TempDir()
			write := func(name, text string) {
				p := filepath.Join(root, filepath.FromSlash(name))
				if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(p, []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			write("kit/mudpackage.json", `{"format":1,"id":"dev/t/kit","kind":"library","version":"1.2.0","title":"kit"}`)
			write("kit/art/note.txt", "from the kit")
			write("kit/art/lamp.mudart", lampArt)
			write("other/mudpackage.json", `{"format":1,"id":"dev/t/other","kind":"library","version":"1.2.0","title":"not required"}`)
			write("other/secret.txt", "secret")
			write("app/mudpackage.json", `{"format":1,"id":"dev/t/app","kind":"world","version":"1.0.0","title":"app","scope":"world",
			  "requires":[{"id":"dev/t/kit","version":"^1.0"}],
			  "entries":[{"lang":"`+lang+`","file":"main.`+lang+`","priority":1}]}`)
			write("app/main."+lang, src)
			var mu sync.Mutex
			var logs []string
			h, err := New(Options{Emit: gui.EmitFunc(func(string, any) {}), Report: func(r Report) {
				mu.Lock()
				defer mu.Unlock()
				logs = append(logs, r.Text)
			}})
			if err != nil {
				t.Fatal(err)
			}
			defer h.Close()
			// dev/t/other is loaded too, and still not readable: it is not required
			if _, err := h.Load(Spec{Dir: filepath.Join(root, "app"), With: []Spec{{Dir: filepath.Join(root, "kit")}, {Dir: filepath.Join(root, "other")}}}); err != nil {
				t.Fatal(err)
			}
			mu.Lock()
			all := strings.Join(logs, "\n")
			mu.Unlock()
			for _, want := range []string{"text=from the kit", "raw=from the kit", "art=yes"} {
				if !strings.Contains(all, want) {
					t.Errorf("no %q in:\n%s", want, all)
				}
			}
			if n := strings.Count(all, " -> nil nil"); n != 7 || strings.Contains(all, "secret\n") {
				t.Errorf("%d of 7 paths refused:\n%s", n, all)
			}
		})
	}
}
