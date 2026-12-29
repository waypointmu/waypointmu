// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

// Package errreport is the apps' anonymous error reporting: a report is stripped (Strip), kept in a
// queue on disk and posted to the site (api.report_client_error). No account, no token, nothing a
// player typed or was shown. The game's address goes only when it is a game in the public catalog.
package errreport

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Kinds of report. Script and install errors are reported only for the core packages
// (c/waypointmu/*); web, crash and hang are the app's own.
const (
	Script  = "script"
	Install = "install"
	Web     = "web"
	Crash   = "crash"
	Hang    = "hang"
)

const (
	maxQueued = 50
	maxSent   = 100 // for one start of the app
	sendAfter = 10 * time.Second
)

// Options says where reports are kept and go.
type Options struct {
	Dir string // the queue and the player's choice
	// URL is the site's REST base (".../rest/v1"). "" keeps reports queued and sends nothing.
	URL string
	// Version is the app's; OS is "ios" or "android"; Device "phone", "tablet" or "desktop".
	Version, OS, OSVersion, Device string
	Client                         *http.Client
}

// Error is what a shell, the page or the engine hands in, not yet stripped.
type Error struct {
	Kind    string `json:"kind"`
	Lang    string `json:"lang"` // "js", "lua" or ""
	Package string `json:"package"`
	Version string `json:"version"`
	Message string `json:"message"`
	Address string `json:"address"` // host:port of the game, or ""
}

type queued struct {
	Report  map[string]any `json:"report"`
	Address string         `json:"address"`
	Count   int            `json:"count"`
}

// Collector keeps and sends reports.
type Collector struct {
	o      Options
	mu     sync.Mutex
	queue  []*queued
	off    bool
	sent   int
	timer  *time.Timer
	closed bool

	sending sync.Mutex
	listed  map[string]bool
}

var (
	coreRe    = regexp.MustCompile(`^c/waypointmu/[a-z0-9][a-z0-9-]{0,50}$`)
	versionRe = regexp.MustCompile(`^[0-9A-Za-z.+_-]{0,60}$`)
	addressRe = regexp.MustCompile(`^(.+):(\d{1,5})$`)
	privateRe = regexp.MustCompile(`\.(local|localdomain|localhost|lan|home|internal|intranet|arpa|test|invalid|ts\.net)$`)
	declineRe = regexp.MustCompile(`(?i)declined|cancell?ed|said no|managed by the app`)
)

// New reads the queue kept in o.Dir.
func New(o Options) *Collector {
	if o.Client == nil {
		o.Client = &http.Client{Timeout: 20 * time.Second}
	}
	o.Version = regexp.MustCompile(`[^0-9A-Za-z.+_-]`).ReplaceAllString(o.Version, "-")
	if o.Version == "" || len(o.Version) > 60 {
		o.Version = "dev"
	}
	if o.Device != "phone" && o.Device != "tablet" {
		o.Device = "phone"
	}
	_ = os.MkdirAll(o.Dir, 0o700)
	c := &Collector{o: o}
	_, err := os.Stat(c.file("off"))
	c.off = err == nil
	if b, err := os.ReadFile(c.file("queue.json")); err == nil && !c.off {
		_ = json.Unmarshal(b, &c.queue)
		c.queue = slices.DeleteFunc(c.queue, func(q *queued) bool { return q == nil || q.Report == nil })
	}
	c.mu.Lock()
	c.arm()
	c.mu.Unlock()
	return c
}

func (c *Collector) file(name string) string { return filepath.Join(c.o.Dir, name) }

// Enabled is the player's choice; on unless switched off.
func (c *Collector) Enabled() bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return !c.off
}

// SetEnabled keeps the choice; off also drops what was queued.
func (c *Collector) SetEnabled(on bool) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if on {
		c.off = false
		if err := os.Remove(c.file("off")); err != nil && !os.IsNotExist(err) {
			return err
		}
		return nil
	}
	c.off, c.queue = true, nil
	_ = os.Remove(c.file("queue.json"))
	return os.WriteFile(c.file("off"), nil, 0o600)
}

// Add strips an error and queues it. It does nothing when reporting is off, or for a script or
// install error of a package that is not one of ours.
func (c *Collector) Add(e Error) {
	version := e.Version
	if !versionRe.MatchString(version) {
		version = ""
	}
	pkg, _, _ := strings.Cut(e.Package, "@")
	lang := e.Lang
	switch e.Kind {
	case Script, Install:
		if !coreRe.MatchString(pkg) || e.Kind == Install && declineRe.MatchString(e.Message) {
			return
		}
	case Web, Crash, Hang:
		pkg, version, lang = "", "", "js"
	default:
		return
	}
	if e.Kind == Install {
		lang = ""
	}
	errType, message, location := Strip(e.Message, lang)
	report := map[string]any{
		"client_build": c.o.OS, "client_version": c.o.Version, "device": c.o.Device,
		"os": map[string]string{"ios": "iOS", "android": "Android"}[c.o.OS], "os_version": major(c.o.OSVersion),
		"browser": "", "browser_version": "", "kind": e.Kind, "package": pkg, "package_version": version,
		"type": errType, "message": message, "location": location,
	}
	if c.o.OS == "ios" && c.o.Device == "tablet" {
		report["os"] = "iPadOS"
	}
	if report["os"] == "" {
		report["os"] = "other"
	}
	address := strings.ToLower(e.Address)
	key, _ := json.Marshal([]any{report, address})

	c.mu.Lock()
	defer c.mu.Unlock()
	if c.off || c.closed {
		return
	}
	for _, q := range c.queue {
		if k, _ := json.Marshal([]any{q.Report, q.Address}); bytes.Equal(k, key) {
			q.Count = min(q.Count+1, 1000)
			c.save()
			return
		}
	}
	if len(c.queue) >= maxQueued {
		return
	}
	c.queue = append(c.queue, &queued{Report: report, Address: address, Count: 1})
	c.save()
	c.arm()
}

func major(v string) string {
	v, _, _ = strings.Cut(v, ".")
	if _, err := strconv.Atoi(v); err != nil || len(v) > 4 {
		return ""
	}
	return v
}

// save writes the queue (mu held).
func (c *Collector) save() {
	b, err := json.Marshal(c.queue)
	if err != nil {
		return
	}
	tmp := c.file("queue.json.tmp")
	if os.WriteFile(tmp, b, 0o600) == nil {
		_ = os.Rename(tmp, c.file("queue.json"))
	}
}

// arm starts the send timer when there is something to send (mu held).
func (c *Collector) arm() {
	if c.timer != nil || c.closed || c.o.URL == "" || len(c.queue) == 0 || c.sent >= maxSent {
		return
	}
	c.timer = time.AfterFunc(sendAfter, func() {
		ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		c.Flush(ctx)
	})
}

// Flush sends what is queued. What the site refuses is dropped; what could not be sent stays.
func (c *Collector) Flush(ctx context.Context) {
	c.sending.Lock()
	defer c.sending.Unlock()
	c.mu.Lock()
	if c.timer != nil {
		c.timer.Stop()
		c.timer = nil
	}
	batch := slices.Clone(c.queue)
	c.mu.Unlock()
	for _, q := range batch {
		c.mu.Lock()
		stop := c.off || c.closed || c.o.URL == "" || c.sent >= maxSent
		address, count := q.Address, q.Count
		c.mu.Unlock()
		if stop {
			return
		}
		body := map[string]any{"count": count, "address": c.publicAddress(ctx, address)}
		for k, v := range q.Report {
			body[k] = v
		}
		res, err := c.post(ctx, "report_client_error", map[string]any{"report": body})
		if err != nil {
			return // no network: the next start or the next report tries again
		}
		res.Body.Close()
		if res.StatusCode == http.StatusTooManyRequests || res.StatusCode >= 500 {
			return
		}
		c.mu.Lock()
		c.sent++
		c.queue = slices.DeleteFunc(c.queue, func(x *queued) bool { return x == q })
		if !c.off {
			c.save()
		}
		c.mu.Unlock()
	}
}

func (c *Collector) post(ctx context.Context, fn string, body any) (*http.Response, error) {
	b, err := json.Marshal(body)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, strings.TrimRight(c.o.URL, "/")+"/rpc/"+fn, bytes.NewReader(b))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "wpmu-app")
	return c.o.Client.Do(req)
}

func private(host string) bool {
	h := strings.TrimSuffix(strings.Trim(host, "[]"), ".")
	if a, err := netip.ParseAddr(h); err == nil {
		cgnat := netip.MustParsePrefix("100.64.0.0/10")
		return a.IsPrivate() || a.IsLoopback() || a.IsLinkLocalUnicast() || a.IsUnspecified() || a.IsMulticast() || cgnat.Contains(a)
	}
	return !strings.Contains(h, ".") || privateRe.MatchString(h)
}

// publicAddress is "" for no game, a listed game's address, else "unlisted". The listed games' hashes
// come here, so the address in question is never sent to find out.
func (c *Collector) publicAddress(ctx context.Context, address string) string {
	if address == "" {
		return ""
	}
	m := addressRe.FindStringSubmatch(address)
	if m == nil || private(m[1]) {
		return "unlisted"
	}
	if c.listed == nil {
		res, err := c.post(ctx, "listed_game_hashes", struct{}{})
		if err != nil {
			return "unlisted"
		}
		defer res.Body.Close()
		var hashes []string
		if res.StatusCode != http.StatusOK || json.NewDecoder(res.Body).Decode(&hashes) != nil {
			return "unlisted"
		}
		c.listed = map[string]bool{}
		for _, h := range hashes {
			c.listed[h] = true
		}
	}
	a := net.JoinHostPort(strings.Trim(m[1], "[]"), m[2])
	if !strings.Contains(m[1], ":") {
		a = m[1] + ":" + m[2]
	}
	sum := sha256.Sum256([]byte(a))
	if c.listed[hex.EncodeToString(sum[:8])] {
		return a
	}
	return "unlisted"
}

// Close stops sending; the queue stays on disk.
func (c *Collector) Close() {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.closed = true
	if c.timer != nil {
		c.timer.Stop()
	}
}
