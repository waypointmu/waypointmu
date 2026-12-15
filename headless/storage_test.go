package headless

import (
	"strings"
	"testing"
	"time"
)

// With StorageDir a JavaScript package's wpmu.store.kv and db work natively, and without it they
// say storage is not available.
func TestJSStorageOption(t *testing.T) {
	const main = `export async function start(api) {
  let kv = "", db = "";
  try { await wpmu.store.kv.set("n", 42); kv = String(await wpmu.store.kv.get("n")); } catch (e) { kv = "kv-unavailable: " + e.message; }
  try {
    await wpmu.store.db.exec("CREATE TABLE t (x INTEGER)");
    await wpmu.store.db.exec("INSERT INTO t (x) VALUES (?)", 7);
    db = "db-rows=" + (await wpmu.store.db.query("SELECT x FROM t")).length;
  } catch (e) { db = "db-unavailable: " + e.message; }
  api.log("info", "kv=" + kv + " | " + db);
}`
	for _, tc := range []struct{ dir, want string }{{t.TempDir(), "kv=42 | db-rows=1"}, {"", "kv-unavailable"}} {
		r := &rec{}
		h, err := New(Options{Emit: r, Report: r.report, StorageDir: tc.dir})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := h.Load(Spec{Dir: folder(t, "1.0.0", map[string]string{"main.js": main}), Lang: "js"}); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(5 * time.Second)
		got := ""
		for time.Now().Before(deadline) && !strings.Contains(got, tc.want) {
			time.Sleep(50 * time.Millisecond)
			got += strings.Join(r.take(), "\n")
		}
		h.Close()
		if !strings.Contains(got, tc.want) {
			t.Errorf("StorageDir %q: want %q in %q", tc.dir, tc.want, got)
		}
	}
}
