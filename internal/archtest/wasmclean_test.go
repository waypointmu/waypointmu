// SPDX-License-Identifier: GPL-3.0-or-later

package archtest

import (
	"bufio"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// wasmList reads wasmclean.txt: class -> packages (as "./dir").
func wasmList(t *testing.T) map[string][]string {
	t.Helper()
	f, err := os.Open("wasmclean.txt")
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	out := map[string][]string{}
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		fields := strings.Fields(sc.Text())
		if len(fields) < 2 || strings.HasPrefix(fields[0], "#") {
			continue
		}
		switch fields[0] {
		case "clean", "stub", "skip":
			out[fields[0]] = append(out[fields[0]], fields[1])
		default:
			t.Fatalf("wasmclean.txt: unknown class %q", fields[0])
		}
	}
	if err := sc.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// TestWasmClean keeps the browser seams open (docs/design/15-web.md): no package in the clean
// set may depend, for js/wasm, on a package that needs a browser backend (stub) or is left
// out of web builds (skip), nor on a module with no js/wasm port.
func TestWasmClean(t *testing.T) {
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	list := wasmList(t)
	if len(list["clean"]) == 0 {
		t.Fatal("wasmclean.txt lists no clean packages")
	}
	banned := map[string]string{}
	for _, class := range []string{"stub", "skip"} {
		for _, p := range list[class] {
			banned[mod+strings.TrimPrefix(p, "./")] = class
		}
	}
	bannedMods := []string{"modernc.org/libc", "modernc.org/sqlite", "modernc.org/quickjs", "modernc.org/libquickjs"}

	args := append([]string{"list", "-deps", "-f", `{{.ImportPath}} {{join .Deps " "}}`}, list["clean"]...)
	cmd := exec.Command(gobin, args...)
	cmd.Dir = "../.."
	cmd.Env = append(os.Environ(), "GOOS=js", "GOARCH=wasm", "CGO_ENABLED=0")
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("go list for js/wasm: %v\n%s", err, out)
	}
	clean := map[string]bool{}
	for _, p := range list["clean"] {
		clean[mod+strings.TrimPrefix(p, "./")] = true
	}
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		fields := strings.Fields(line)
		if len(fields) == 0 || !clean[fields[0]] {
			continue
		}
		for _, dep := range fields[1:] {
			if class, ok := banned[dep]; ok {
				t.Errorf("%s depends on %s, which wasmclean.txt marks %s", strings.TrimPrefix(fields[0], mod), strings.TrimPrefix(dep, mod), class)
			}
			for _, m := range bannedMods {
				if dep == m || strings.HasPrefix(dep, m+"/") {
					t.Errorf("%s depends on %s, which has no js/wasm port", strings.TrimPrefix(fields[0], mod), dep)
				}
			}
		}
	}
}
