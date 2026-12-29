// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strings"
	"sync"
	"testing"
	"time"
)

type heard struct {
	mu     sync.Mutex
	events []string
}

func (h *heard) Event(name, payload string) {
	h.mu.Lock()
	h.events = append(h.events, name+" "+payload)
	h.mu.Unlock()
}

func (h *heard) has(name, text string) bool {
	h.mu.Lock()
	defer h.mu.Unlock()
	for _, e := range h.events {
		if strings.HasPrefix(e, name+" ") && strings.Contains(e, text) {
			return true
		}
	}
	return false
}

type keychain struct {
	mu sync.Mutex
	m  map[string]string
}

func (k *keychain) Get(key string) (string, error) {
	k.mu.Lock()
	defer k.mu.Unlock()
	v, ok := k.m[key]
	if !ok {
		return "", errors.New("not kept")
	}
	return v, nil
}
func (k *keychain) Set(key, value string) error {
	k.mu.Lock()
	k.m[key] = value
	k.mu.Unlock()
	return nil
}
func (k *keychain) Delete(key string) error {
	k.mu.Lock()
	delete(k.m, key)
	k.mu.Unlock()
	return nil
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	for end := time.Now().Add(15 * time.Second); time.Now().Before(end); time.Sleep(20 * time.Millisecond) {
		if ok() {
			return
		}
	}
	t.Fatalf("timed out waiting for %s", what)
}

func call(t *testing.T, b *Bridge, method string, args any) json.RawMessage {
	t.Helper()
	raw, _ := json.Marshal(args)
	var out struct {
		OK    json.RawMessage `json:"ok"`
		Error string          `json:"error"`
	}
	if err := json.Unmarshal([]byte(b.Call(method, string(raw))), &out); err != nil {
		t.Fatal(err)
	}
	if out.Error != "" {
		t.Fatalf("%s: %s", method, out.Error)
	}
	return out.OK
}

// What a phone app does on an ordinary evening: save a world, connect to it, read the game, say
// something, see the answer, scroll back, leave. Against a real TCP game, through Call only.
func TestPlayThroughTheBridge(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()
	go func() {
		c, err := ln.Accept()
		if err != nil {
			return
		}
		defer c.Close()
		fmt.Fprintf(c, "The Lantern Inn\r\n")
		sc := bufio.NewScanner(c)
		for sc.Scan() {
			if strings.Contains(sc.Text(), "look") {
				fmt.Fprintf(c, "A fire crackles in the hearth.\r\n")
			}
		}
	}()

	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	h := &heard{}
	k := &keychain{m: map[string]string{}}
	b, err := Start(t.TempDir(), "test", k, h)
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()

	port := ln.Addr().(*net.TCPAddr).Port
	var w struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call(t, b, "saveWorld", map[string]any{"name": "Lantern", "host": "127.0.0.1", "port": port}), &w); err != nil || w.ID == "" {
		t.Fatalf("saveWorld: id %q, %v", w.ID, err)
	}
	call(t, b, "setWorldPassword", map[string]any{"id": w.ID, "password": "hunter2"})
	if v, err := k.Get("world:" + w.ID); err != nil || v != "hunter2" {
		t.Fatalf("the password is not in the shell's keychain: %q %v", v, err)
	}
	if strings.Contains(string(call(t, b, "listWorlds", nil)), "hunter2") {
		t.Fatal("listWorlds handed the password to the UI")
	}
	call(t, b, "setWorldPassword", map[string]any{"id": w.ID, "password": ""})

	var s struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(call(t, b, "connect", map[string]any{"worldId": w.ID}), &s); err != nil || s.ID == "" {
		t.Fatalf("connect: id %q, %v", s.ID, err)
	}
	eventually(t, "the game's first line", func() bool { return h.has("lines", "The Lantern Inn") })
	call(t, b, "inputTyped", map[string]any{"session": s.ID, "text": "look"})
	eventually(t, "the game's answer", func() bool { return h.has("lines", "A fire crackles") })
	if got := string(call(t, b, "scrollback", map[string]any{"session": s.ID, "limit": 100})); !strings.Contains(got, "A fire crackles") {
		t.Fatalf("scrollback does not hold the answer: %s", got)
	}
	call(t, b, "disconnect", map[string]any{"session": s.ID})
}

func TestUnknownMethodSaysSo(t *testing.T) {
	b := &Bridge{}
	if got := b.Call("launchRocket", ""); !strings.Contains(got, "not available in this app") {
		t.Fatal(got)
	}
}

func TestDiagnostics(t *testing.T) {
	t.Setenv("WPMU_HOME", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	b, err := Start(t.TempDir(), "test", &keychain{m: map[string]string{}}, &heard{})
	if err != nil {
		t.Fatal(err)
	}
	defer b.Close()
	var d Diagnostics
	if err := json.Unmarshal(call(t, b, "diagnostics", map[string]any{}), &d); err != nil {
		t.Fatal(err)
	}
	if d.Go == "" || d.System == "" || d.Packages == nil || d.BootLines == nil {
		t.Errorf("diagnostics: %+v", d)
	}
}
