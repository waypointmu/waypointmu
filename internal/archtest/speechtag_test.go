// SPDX-License-Identifier: GPL-3.0-or-later

package archtest

import (
	"os"
	"os/exec"
	"runtime"
	"strings"
	"testing"
)

// TestSpeechTag keeps speech to text opt-in (docs/design/18, B4): without the wpmu_speech tag the
// module builds (also with wpmu_nolua, the web profile's tag) and links no backend; with it, macOS
// links the Apple backend.
func TestSpeechTag(t *testing.T) {
	if testing.Short() {
		t.Skip("builds the module")
	}
	gobin, err := exec.LookPath("go")
	if err != nil {
		t.Skip("no go command")
	}
	run := func(args ...string) string {
		t.Helper()
		cmd := exec.Command(gobin, args...)
		cmd.Dir = "../.."
		cmd.Env = append(os.Environ(), "GOWORK=off")
		out, err := cmd.CombinedOutput()
		if err != nil {
			t.Fatalf("go %s: %v\n%s", strings.Join(args, " "), err, out)
		}
		return string(out)
	}
	for _, tags := range []string{"", "wpmu_nolua"} {
		args := []string{"build"}
		if tags != "" {
			args = append(args, "-tags", tags)
		}
		run(append(args, "./speech/...", "./lang/lua/...", "./display", "./perm")...)
	}
	deps := run("list", "-deps", "./speech/native")
	if strings.Contains(deps, mod+"speech/apple") {
		t.Error("speech/native links the Apple backend without the wpmu_speech tag")
	}
	if runtime.GOOS == "darwin" {
		deps = run("list", "-tags", "wpmu_speech", "-deps", "./speech/native")
		if !strings.Contains(deps, mod+"speech/apple") {
			t.Error("speech/native does not link the Apple backend with wpmu_speech on macOS")
		}
	}
}
