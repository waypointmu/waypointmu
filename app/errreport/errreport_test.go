// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package errreport

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestStripKeepsNoPersonalData(t *testing.T) {
	for _, raw := range []string{
		`TypeError: bad line: "Alice pages: meet me at 10"`,
		`Error: cannot open /Users/alice/secret.txt`,
		`Error: Alice Smith is not defined at bob@example.com 192.168.1.4`,
		`main.js:12:5: Error: Zanzibar could not connect to mush.example.org:4201`,
		"Error: unexpected 'hunter2",
	} {
		_, msg, _ := Strip(raw, "js")
		for _, bad := range []string{"Alice", "alice", "Smith", "Zanzibar", "example", "hunter", "192", "10", "secret.txt"} {
			if strings.Contains(msg, bad) {
				t.Errorf("%q kept %q: %q", raw, bad, msg)
			}
		}
	}
	typ, msg, loc := Strip(`/x/main.js:12:5: TypeError: cannot read property of undefined`, "js")
	if typ != "TypeError" || loc != "main.js:12:5" || !strings.Contains(msg, "cannot read property of undefined") {
		t.Fatalf("%q %q %q", typ, msg, loc)
	}
}

func TestQueueAndSend(t *testing.T) {
	var mu sync.Mutex
	var got []map[string]any
	status := http.StatusInternalServerError
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		defer mu.Unlock()
		if strings.HasSuffix(r.URL.Path, "listed_game_hashes") {
			_, _ = io.WriteString(w, `[]`)
			return
		}
		if status == http.StatusOK {
			var body struct{ Report map[string]any }
			_ = json.NewDecoder(r.Body).Decode(&body)
			got = append(got, body.Report)
		}
		w.WriteHeader(status)
	}))
	defer srv.Close()
	o := Options{Dir: t.TempDir(), URL: srv.URL, Version: "1.0", OS: "ios", OSVersion: "18.2", Device: "phone"}
	c := New(o)
	c.Add(Error{Kind: Script, Lang: "js", Package: "c/someone/else", Message: "Error: x"})
	for range 2 {
		c.Add(Error{Kind: Script, Lang: "js", Package: "c/waypointmu/map", Message: "Error: failed", Address: "game.example.org:4201"})
	}
	c.Flush(context.Background())
	c.Close()
	// the server failed: the report is still there after a restart
	mu.Lock()
	status = http.StatusOK
	mu.Unlock()
	c = New(o)
	defer c.Close()
	c.Flush(context.Background())
	if len(got) != 1 || got[0]["count"] != float64(2) || got[0]["address"] != "unlisted" || got[0]["os_version"] != "18" {
		t.Fatalf("%+v", got)
	}
	if err := c.SetEnabled(false); err != nil {
		t.Fatal(err)
	}
	c.Add(Error{Kind: Crash, Message: "Error: x"})
	c.Flush(context.Background())
	if len(got) != 1 || c.Enabled() {
		t.Fatalf("sent while off: %+v", got)
	}
}
