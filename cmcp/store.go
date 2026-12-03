// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/itsnotyoutoday/cmcp/sdks/go/fetch"
	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
)

// Store is what every connection of one client shares: the content cache (definitions, layout and
// theme packs, by game host and sha256), the signer keys pinned on first use and the player's pack
// consent answers. It lives in one folder (the data folder's cmcp/, shared by wpmu and the
// WaypointMU Client) and is created only when the first pack or definition needs it, so a player
// who never met CMCP has no files.
type Store struct {
	dir     string
	opened  bool
	cache   *fetch.Cache
	keyring *fetch.Keyring
	consent map[string]string // "host\x00packid" -> "allow" | "deny"
}

// NewStore returns the store kept in dir ("" keeps everything in memory).
func NewStore(dir string) *Store { return &Store{dir: dir} }

func (st *Store) open() *Store {
	if st.opened {
		return st
	}
	st.opened = true
	st.keyring = fetch.NewKeyring()
	st.consent = map[string]string{}
	packs := ""
	if st.dir != "" {
		packs = filepath.Join(st.dir, "packs")
	}
	cache, err := fetch.OpenCache(packs, fetch.DefaultCacheBytes)
	if err != nil {
		cache, _ = fetch.OpenCache("", fetch.DefaultCacheBytes) // memory only: it still works
	}
	st.cache = cache
	if st.dir == "" {
		return st
	}
	var disk struct {
		Consent map[string]string `json:"consent"`
		TOFU    map[string]string `json:"tofu"`
	}
	if b, err := os.ReadFile(st.file()); err == nil && json.Unmarshal(b, &disk) == nil {
		if disk.Consent != nil {
			st.consent = disk.Consent
		}
		st.keyring.Load(disk.TOFU)
	}
	return st
}

func (st *Store) file() string { return filepath.Join(st.dir, "consent.json") }

// held reports whether the cache folder exists or the store is open: reading from it then cannot
// create files.
func (st *Store) held() bool {
	if st.opened {
		return true
	}
	if st.dir == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(st.dir, "packs"))
	return err == nil
}

func (st *Store) save() {
	if st.dir == "" {
		return
	}
	b, _ := json.MarshalIndent(map[string]any{"consent": st.consent, "tofu": st.keyring.Records()}, "", " ")
	_ = os.MkdirAll(st.dir, 0o700)
	_ = os.WriteFile(st.file(), b, 0o600)
}

// Cache is the content cache (opened on first use).
func (st *Store) Cache() *fetch.Cache { return st.open().cache }

// CachedPacks lists the packs held for a host (Cobra.Hello packs.cache) without creating anything.
func (st *Store) CachedPacks(host string) []msg.CacheEntry {
	if !st.held() {
		return nil
	}
	return st.open().cache.Recent(host, 16)
}

// Consent is the remembered answer for a pack of a host: "allow", "deny" or "".
func (st *Store) Consent(host, id string) string { return st.open().consent[consentKey(host, id)] }

// SetConsent remembers an answer and saves the store.
func (st *Store) SetConsent(host, id, answer string) {
	st.open().consent[consentKey(host, id)] = answer
	st.save()
}

func consentKey(host, id string) string { return strings.ToLower(host) + "\x00" + id }
