// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

import (
	"context"
	"encoding/json"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/waypointmu/waypointmu/fetch"
)

// Mudlet's public package repository: the index Mudlet's package manager reads, and where the
// package files and icons are (dlgPackageManager.cpp).
const (
	RepoIndexURL = "https://raw.githubusercontent.com/Mudlet/mudlet-package-repository/refs/heads/main/packages/mpkg.packages.json"
	RepoFileURL  = "https://github.com/Mudlet/mudlet-package-repository/raw/refs/heads/main/packages/"
	RepoIconURL  = "https://github.com/Mudlet/mudlet-package-repository/raw/refs/heads/main/"
	RepoSiteURL  = "https://packages.mudlet.org/packages/"
)

// RepoMaxAge is how long a world's cached index is used before it is fetched again.
const RepoMaxAge = 24 * time.Hour

// RepoEntry is one package of Mudlet's repository (mpkg.packages.json).
type RepoEntry struct {
	Name        string `json:"mpackage"`
	Title       string `json:"title"`
	Author      string `json:"author"`
	Version     string `json:"version"`
	Description string `json:"description"`
	Filename    string `json:"filename"`
	Created     string `json:"created"`
	Uploaded    int64  `json:"uploaded"`
	Icon        string `json:"icon,omitempty"` // a path in the repository (packages/icons/...)
}

// RepoIndex is Mudlet's repository index.
type RepoIndex struct {
	Name     string      `json:"name"`
	Updated  string      `json:"updated"`
	Packages []RepoEntry `json:"packages"`
	Fetched  time.Time   `json:"-"`
}

// Find returns the entry named name (case-insensitive).
func (ix *RepoIndex) Find(name string) (RepoEntry, bool) {
	for _, e := range ix.Packages {
		if strings.EqualFold(e.Name, name) {
			return e, true
		}
	}
	return RepoEntry{}, false
}

// Search returns the entries whose name, title, author or description holds every word, the
// ones matching in the name or title first.
func (ix *RepoIndex) Search(words string) []RepoEntry {
	ws := strings.Fields(strings.ToLower(words))
	type hit struct {
		e     RepoEntry
		score int
	}
	var hits []hit
	for _, e := range ix.Packages {
		head := strings.ToLower(e.Name + " " + e.Title)
		all := head + " " + strings.ToLower(e.Author+" "+e.Description)
		ok, score := true, 0
		for _, w := range ws {
			if !strings.Contains(all, w) {
				ok = false
				break
			}
			if strings.Contains(head, w) {
				score++
			}
		}
		if ok {
			hits = append(hits, hit{e, score})
		}
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return strings.ToLower(hits[i].e.Name) < strings.ToLower(hits[j].e.Name)
	})
	out := make([]RepoEntry, len(hits))
	for i, h := range hits {
		out[i] = h.e
	}
	return out
}

// Slug is the package's page name on packages.mudlet.org (dlgPackageManager::packageWebsiteUrl):
// lower-case letters and digits, runs of anything else as one hyphen.
func Slug(name string) string {
	var b strings.Builder
	pending := false
	for _, c := range strings.ToLower(name) {
		if unicode.IsLetter(c) || unicode.IsDigit(c) {
			if pending && b.Len() > 0 {
				b.WriteByte('-')
			}
			pending = false
			b.WriteRune(c)
		} else {
			pending = true
		}
	}
	return b.String()
}

// SiteURL is the package's page on packages.mudlet.org.
func SiteURL(name string) string { return RepoSiteURL + Slug(name) }

func (m *Manager) repoFileURL(file string) string {
	base := m.o.RepoFileURL
	if base == "" {
		base = RepoFileURL
	}
	return base + url.PathEscape(file)
}

// RepoIconURL is where an entry's icon is ("" when it has none).
func (m *Manager) RepoIconURL(e RepoEntry) string {
	if e.Icon == "" {
		return ""
	}
	base := m.o.RepoIconURL
	if base == "" {
		base = RepoIconURL
	}
	parts := strings.Split(e.Icon, "/")
	for i, p := range parts {
		parts[i] = url.PathEscape(p)
	}
	return base + strings.Join(parts, "/")
}

type repoCache struct {
	ix      *RepoIndex
	waiting []func(*RepoIndex, error)
}

func (m *Manager) repoPath(world string) string {
	return filepath.Join(m.o.DataDir, "packages", SafeWorld(world), "mpkg.packages.json")
}

// RepoIndex returns a world's copy of Mudlet's repository index: the cached one when it is
// younger than RepoMaxAge (and refresh is false), else a fresh download, kept per world.
func (m *Manager) RepoIndex(world string, refresh bool, done func(*RepoIndex, error)) {
	key := SafeWorld(world)
	c := m.repo[key]
	if c == nil {
		c = &repoCache{}
		m.repo[key] = c
	}
	if c.ix == nil && !refresh {
		if b, err := os.ReadFile(m.repoPath(world)); err == nil {
			var ix RepoIndex
			if json.Unmarshal(b, &ix) == nil {
				if st, err := os.Stat(m.repoPath(world)); err == nil {
					ix.Fetched = st.ModTime()
				}
				c.ix = &ix
			}
		}
	}
	if c.ix != nil && !refresh && m.o.Now().Sub(c.ix.Fetched) < RepoMaxAge {
		done(c.ix, nil)
		return
	}
	c.waiting = append(c.waiting, done)
	if len(c.waiting) > 1 {
		return
	}
	u := m.o.RepoIndexURL
	if u == "" {
		u = RepoIndexURL
	}
	stale := c.ix
	path := m.repoPath(world)
	if m.o.Fetch == nil {
		m.finishRepo(c, stale, fmt.Errorf("this client cannot download"))
		return
	}
	cl := m.o.Fetch()
	run(m, func(ctx context.Context) (*RepoIndex, error) {
		res, err := cl.Get(ctx, u, fetchOpts())
		if err != nil {
			return nil, err
		}
		var ix RepoIndex
		if err := json.Unmarshal(res.Body, &ix); err != nil {
			return nil, fmt.Errorf("Mudlet's repository index is unreadable: %w", err)
		}
		_ = os.MkdirAll(filepath.Dir(path), 0o755)
		_ = os.WriteFile(path, res.Body, 0o644)
		ix.Fetched = time.Now()
		return &ix, nil
	}, func(ix *RepoIndex, err error) {
		if err != nil && stale != nil {
			// offline: the stale copy is better than nothing
			m.finishRepo(c, stale, nil)
			return
		}
		m.finishRepo(c, ix, err)
	})
}

func (m *Manager) finishRepo(c *repoCache, ix *RepoIndex, err error) {
	if err == nil {
		c.ix = ix
	}
	w := c.waiting
	c.waiting = nil
	for _, f := range w {
		f(ix, err)
	}
}

// RepoIcon downloads an entry's icon (cached by the fetch layer).
func (m *Manager) RepoIcon(e RepoEntry, done func([]byte, error)) {
	u := m.RepoIconURL(e)
	if u == "" {
		done(nil, fmt.Errorf("%s has no icon", e.Name))
		return
	}
	m.download(u, "", done)
}

func fetchOpts() fetch.Options { return fetch.Options{MaxSize: 8 << 20} }
