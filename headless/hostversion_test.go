package headless

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func waitFor(r *rec, want string) string {
	deadline := time.Now().Add(5 * time.Second)
	got := ""
	for time.Now().Before(deadline) && !strings.Contains(got, want) {
		time.Sleep(50 * time.Millisecond)
		got += strings.Join(r.take(), "\n")
	}
	return got
}

// navigator.userAgent carries a version in headless too ("WaypointMU/<version> (gui)").
func TestNavigatorUserAgentHasAVersion(t *testing.T) {
	r := &rec{}
	h, err := New(Options{Emit: r, Report: r.report})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	main := `export function start(api) { api.log("info", "ua=" + navigator.userAgent + "|"); }`
	if _, err := h.Load(Spec{Dir: folder(t, "1.0.0", map[string]string{"main.js": main}), Lang: "js"}); err != nil {
		t.Fatal(err)
	}
	got := waitFor(r, "|")
	i := strings.Index(got, "ua=WaypointMU")
	if i < 0 {
		t.Fatalf("no user agent in %q", got)
	}
	ua := got[i+len("ua="):]
	ua = ua[:strings.Index(ua, "|")]
	if !strings.HasPrefix(ua, "WaypointMU/") || strings.HasPrefix(ua, "WaypointMU/ ") || strings.HasPrefix(ua, "WaypointMU (") {
		t.Errorf("user agent %q has no version", ua)
	}
}

// Two packages of one host registering the same command: the warning names both.
func TestDuplicateCommandAcrossPackagesInOneHost(t *testing.T) {
	r := &rec{}
	h, err := New(Options{Emit: r, Report: r.report})
	if err != nil {
		t.Fatal(err)
	}
	defer h.Close()
	main := `export function start(api) { api.log("info", "up"); api.on("command", "dupcmd", () => {}); }`
	pack := func(id string) string {
		dir := folder(t, "1.0.0", map[string]string{"main.js": main})
		mf := filepath.Join(dir, ManifestName)
		b, err := os.ReadFile(mf)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(mf, []byte(strings.ReplaceAll(string(b), "dev/demo/widget", id)), 0o644); err != nil {
			t.Fatal(err)
		}
		return dir
	}
	// the second package comes with the first (headless hosts the main package and the ones it links)
	if _, err := h.Load(Spec{Dir: pack("demo/second"), Lang: "js", Allow: []string{"input"}, With: []Spec{{Dir: pack("demo/first"), Lang: "js", Allow: []string{"input"}}}}); err != nil {
		t.Fatal(err)
	}
	got := waitFor(r, "already registered")
	if !strings.Contains(got, `command "dupcmd" is already registered by package demo/`) || !strings.Contains(got, "demo/first") || !strings.Contains(got, "demo/second") {
		t.Fatalf("no warning naming both packages in %q", got)
	}
}
