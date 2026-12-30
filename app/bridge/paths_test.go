// SPDX-License-Identifier: GPL-3.0-or-later

package bridge

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/waypointmu/waypointmu/app/config"
)

// What scripts and the player see of the phone is the virtual tree (app/fsview): no message, and nothing the
// interpreter holds, names the program's data folder or the player's folder by its real path.
func verbose(t *testing.T, data string) {
	t.Helper()
	cfg, err := config.Open(data)
	if err != nil {
		t.Fatal(err)
	}
	st := cfg.Settings()
	st.VerboseStartup = true
	if err := cfg.SaveSettings(st); err != nil {
		t.Fatal(err)
	}
}

func TestNoRealPaths(t *testing.T) {
	data, user, tree := t.TempDir(), t.TempDir(), t.TempDir()
	t.Setenv("HOME", user)
	t.Setenv("WPMU_HOME", data)
	t.Setenv("WPMU_SHIPPED", "")
	t.Chdir(user)
	verbose(t, data)
	lib := filepath.Join(data, "usr", "local", "share", "waypointmu", "lib")
	for _, d := range []string{filepath.Join(tree, "etc", "wpmu"), lib} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	loader := "/def -i -E\"wpmu_verbose_start\" -hLOAD ~wpmu_verbose = /echo %% Loading %{*}\n/load -q /usr/local/share/waypointmu/lib/first.tf\n/require second.tf\n"
	write := func(p, s string) {
		if err := os.WriteFile(p, []byte(s), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write(filepath.Join(tree, "etc", "wpmu", "mobile.rc"), loader)
	write(filepath.Join(lib, "first.tf"), "/def -i twice = /echo a\n/def twice = /echo b\n/nosuchthing\n/def -t\"(\" -mregexp bad\n")
	write(filepath.Join(lib, "second.tf"), "/echo second\n")
	write(filepath.Join(user, ".mobile.wpmurc"), strings.Join([]string{
		"/quote -S /echo '\"/usr/local/share/waypointmu/lib/second.tf\"", "/load /usr/local/share/waypointmu/lib/second.tf", "/eval /echo home=%{HOME} lib=%{TFLIBDIR} path=%{TFPATH} help=%{TFHELP} pwd=%{PWD}",
		"/eval /echo file=$[filename(\"~/x\")] resolve=$[file_resolve(\"first.tf\")] dir=$[lib_dir()]",
		"/save ~/s.tf", "/load ~/s.tf", "/load missing.tf", "/load /etc/nothing.tf", "/require second.tf", "/load -q first.tf",
		"/log a.log", "/log", "/log off", "/quote -S /echo '\"~/nothere\"", "/test tfopen(\"~/nothere\", \"r\")", "/loaded", "/listvar HOME", "/listvar TF*",
		"/lane -w twice", "/lib list", "/lib", "/help nothing", "/version", "/eval /echo $[1/0]", "/lua error('boom')", "/js throw new Error('boom')",
		"/loadlua ~/nothere.lua", "/loadjs ~/nothere.js", "/echo rc-done",
	}, "\n")+"\n")
	h := &heard{}
	b, err := StartWith(Options{DataDir: data, UserDir: user, SystemTree: tree, LibDirs: []string{"/usr/local/share/waypointmu/lib"},
		Version: "1.0.0", Platform: "ios", Device: "phone"}, &keychain{m: map[string]string{}}, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	eventually(t, "the player's file to finish", func() bool { return h.has("lines", "rc-done") })
	time.Sleep(time.Second)
	var real []string
	for _, d := range []string{data, user, tree} {
		real = append(real, d)
		if r, err := filepath.EvalSymlinks(d); err == nil && r != d {
			real = append(real, r)
		}
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if os.Getenv("PATHS_LOG") != "" {
		write(os.Getenv("PATHS_LOG"), strings.Join(h.events, "\n"))
	}
	for _, e := range h.events {
		for _, r := range real {
			// TempDir names end .../TestNoRealPathsNNN/00N: the parent is enough to know a leak
			if i := strings.Index(e, filepath.Dir(r)); i >= 0 {
				t.Errorf("a real path: %.300s", e[max(0, i-120):])
				break
			}
		}
	}
}
