// SPDX-License-Identifier: GPL-3.0-or-later

package js

import (
	"bytes"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/waypointmu/waypointmu/core"
)

// CacheFormat is the layout version of a cached bytecode file. Bumping it gives every client a
// new cache folder: that is how a forced wipe is done.
const CacheFormat = 1

const cacheMagic = "WPBC"

// markerFile is touched in a fingerprint's folder each time a client uses it; folders whose
// marker is older than Cache.Keep are deleted.
const markerFile = "used"

// Fingerprint names everything that decides whether bytecode can be loaded
// (docs/design/09-cmcp-0.3.md, "Cache file header").
type Fingerprint struct {
	Engine        string // Go module of the engine
	EngineVersion string // its module version
	CVersion      string // QuickJS C release
	BCVersion     string // QuickJS bytecode format number
	Build         string // build options
}

// String is the full fingerprint, including the Client API version and the cache format.
func (f Fingerprint) String() string {
	return fmt.Sprintf("%s@%s qjs=%s bc=%s api=%d build=%s fmt=%d",
		f.Engine, f.EngineVersion, f.CVersion, f.BCVersion, core.APIVersion, f.Build, CacheFormat)
}

// Folder is the cache sub-folder for this fingerprint: one per engine generation, so two clients
// of different versions sharing a cache never write over each other.
func (f Fingerprint) Folder() string {
	h := sha256.Sum256([]byte(f.String()))
	return hex.EncodeToString(h[:8])
}

// Cache stores compiled bytecode, zstd-compressed, under Root/<fingerprint folder>/<sha256>.wpbc.
// It does file I/O: call it from a store worker (core.AsyncKind KindStore), never on the loop.
type Cache struct {
	Root    string        // ~/.wpmu/cache/js
	Clock   core.Clock    // for markers and eviction
	Keep    time.Duration // script_cache_keep; 0 = 30 days
	Version string        // waypointmu version, recorded for diagnostics only
	fp      Fingerprint
}

// NewCache returns a cache for this build's engine.
func NewCache(root string, clock core.Clock) *Cache {
	if clock == nil {
		clock = core.RealClock{}
	}
	return &Cache{Root: root, Clock: clock, Version: moduleVersion("github.com/waypointmu/waypointmu"), fp: defaultEngine().fingerprint()}
}

// Fingerprint is the fingerprint this cache reads and writes.
func (c *Cache) Fingerprint() Fingerprint { return c.fp }

func (c *Cache) dir() string { return filepath.Join(c.Root, c.fp.Folder()) }

func (c *Cache) path(src [32]byte) string {
	return filepath.Join(c.dir(), hex.EncodeToString(src[:])+".wpbc")
}

// ErrStale means a cached file did not match the running build or its source; it was removed.
var ErrStale = errors.New("js: cached bytecode does not match this build")

// Get returns the bytecode compiled from the source with hash src, if a matching file exists.
// A file whose header does not match the running build is removed and reported as a miss.
func (c *Cache) Get(src [32]byte) ([]byte, bool) {
	p := c.path(src)
	b, err := os.ReadFile(p)
	if err != nil {
		return nil, false
	}
	bc, err := c.decode(b, src)
	if err != nil {
		_ = os.Remove(p)
		return nil, false
	}
	return bc, true
}

// Put stores bytecode for src atomically (temp file, then rename) and touches the folder marker.
func (c *Cache) Put(src [32]byte, bc []byte) error {
	if err := os.MkdirAll(c.dir(), 0o700); err != nil {
		return err
	}
	enc, err := c.encode(src, bc)
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(c.dir(), ".tmp-*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(enc); err != nil {
		tmp.Close()
		os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(name)
		return err
	}
	if err := os.Rename(name, c.path(src)); err != nil {
		os.Remove(name)
		return err
	}
	return c.Touch()
}

// Touch marks this fingerprint's folder as used now.
func (c *Cache) Touch() error {
	if err := os.MkdirAll(c.dir(), 0o700); err != nil {
		return err
	}
	m := filepath.Join(c.dir(), markerFile)
	if err := os.WriteFile(m, []byte(c.fp.String()+"\n"), 0o600); err != nil {
		return err
	}
	now := c.Clock.Now()
	return os.Chtimes(m, now, now)
}

// Evict deletes fingerprint folders (other than this one) unused for longer than Keep. It returns
// the folders removed.
func (c *Cache) Evict() ([]string, error) {
	keep := c.Keep
	if keep <= 0 {
		keep = 30 * 24 * time.Hour
	}
	ents, err := os.ReadDir(c.Root)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var gone []string
	now := c.Clock.Now()
	for _, e := range ents {
		if !e.IsDir() || e.Name() == c.fp.Folder() || e.Name() == CodeStoreDir { // the code store prunes itself
			continue
		}
		st, err := os.Stat(filepath.Join(c.Root, e.Name(), markerFile))
		if err == nil && now.Sub(st.ModTime()) <= keep {
			continue
		}
		if err := os.RemoveAll(filepath.Join(c.Root, e.Name())); err == nil {
			gone = append(gone, e.Name())
		}
	}
	return gone, nil
}

func putStr(b *bytes.Buffer, s string) {
	_ = binary.Write(b, binary.BigEndian, uint16(len(s)))
	b.WriteString(s)
}

func (c *Cache) encode(src [32]byte, bc []byte) ([]byte, error) {
	var b bytes.Buffer
	b.WriteString(cacheMagic)
	_ = binary.Write(&b, binary.BigEndian, uint16(CacheFormat))
	putStr(&b, c.fp.String())
	putStr(&b, c.Version)
	b.Write(src[:])
	w, err := zstd.NewWriter(&b)
	if err != nil {
		return nil, err
	}
	if _, err := w.Write(bc); err != nil {
		return nil, err
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return b.Bytes(), nil
}

// Header is the parsed header of a cached file.
type Header struct {
	Format      int
	Fingerprint string
	Version     string
	Source      [32]byte
}

// ReadHeader parses a cached file's header and returns it with the compressed payload.
func ReadHeader(b []byte) (Header, []byte, error) {
	var h Header
	if len(b) < 6 || string(b[:4]) != cacheMagic {
		return h, nil, errors.New("js: not a bytecode cache file")
	}
	h.Format = int(binary.BigEndian.Uint16(b[4:6]))
	b = b[6:]
	get := func() (string, error) {
		if len(b) < 2 {
			return "", errors.New("js: truncated header")
		}
		n := int(binary.BigEndian.Uint16(b))
		if len(b) < 2+n {
			return "", errors.New("js: truncated header")
		}
		s := string(b[2 : 2+n])
		b = b[2+n:]
		return s, nil
	}
	var err error
	if h.Fingerprint, err = get(); err != nil {
		return h, nil, err
	}
	if h.Version, err = get(); err != nil {
		return h, nil, err
	}
	if len(b) < 32 {
		return h, nil, errors.New("js: truncated header")
	}
	copy(h.Source[:], b[:32])
	return h, b[32:], nil
}

func (c *Cache) decode(b []byte, src [32]byte) ([]byte, error) {
	h, payload, err := ReadHeader(b)
	if err != nil {
		return nil, err
	}
	if h.Format != CacheFormat || h.Fingerprint != c.fp.String() || h.Source != src {
		return nil, fmt.Errorf("%w (format %s, fingerprint %q)", ErrStale, strconv.Itoa(h.Format), h.Fingerprint)
	}
	r, err := zstd.NewReader(bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	var out bytes.Buffer
	if _, err := out.ReadFrom(r); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// SourceHash is the cache key of a module's source.
func SourceHash(src string) [32]byte { return sha256.Sum256([]byte(src)) }
