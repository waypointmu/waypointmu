// SPDX-License-Identifier: GPL-3.0-or-later

package fetch

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/klauspost/compress/zstd"

	"github.com/itsnotyoutoday/waypointmu/core"
)

var (
	ErrHTTP      = errors.New("fetch: plain http is not allowed for this world")
	ErrScheme    = errors.New("fetch: only https (and http where allowed)")
	ErrTooLarge  = errors.New("fetch: response over the size cap")
	ErrHash      = errors.New("fetch: sha256 does not match")
	ErrRedirects = errors.New("fetch: too many redirects")
	ErrStatus    = errors.New("fetch: server did not return 200")
)

// Defaults.
const (
	DefaultMaxSize      = 16 << 20 // a .wpk unpacked is capped at 16 MiB (C24)
	DefaultMaxRedirects = 5
	DefaultTimeout      = 60 * time.Second
)

type Options struct {
	SHA256  string // expected hash (hex); a mismatch is ErrHash and nothing is cached
	MaxSize int64  // 0 = the client's MaxSize
}

type Result struct {
	Body      []byte
	SHA256    string
	FromCache bool // served from CacheDir/<sha256>, zstd-compressed
}

// Config of a Client.
type Config struct {
	CacheDir     string       // "" = no cache
	AllowHTTP    bool         // the world's dev switch (devHttp); never for redirects from https
	MaxSize      int64        // default cap; 0 = DefaultMaxSize
	MaxRedirects int          // 0 = DefaultMaxRedirects
	HTTP         *http.Client // nil = a client with DefaultTimeout; its CheckRedirect is replaced
	UserAgent    string
	// Jar keeps cookies between requests (Do reports them in Response.Cookies); nil keeps none.
	// It replaces HTTP's jar.
	Jar http.CookieJar
}

// Client fetches for one owner.
type Client struct {
	c    Config
	http *http.Client
}

func New(c Config) *Client {
	if c.MaxSize <= 0 {
		c.MaxSize = DefaultMaxSize
	}
	if c.MaxRedirects <= 0 {
		c.MaxRedirects = DefaultMaxRedirects
	}
	hc := &http.Client{Timeout: DefaultTimeout}
	if c.HTTP != nil {
		cp := *c.HTTP
		hc = &cp
	}
	if c.Jar != nil {
		hc.Jar = c.Jar
	}
	cl := &Client{c: c, http: hc}
	hc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) > cl.c.MaxRedirects {
			return ErrRedirects
		}
		if err := cl.checkURL(req.URL); err != nil {
			return err
		}
		if req.URL.Scheme == "http" && via[0].URL.Scheme == "https" {
			return fmt.Errorf("%w: redirect from https to http", ErrScheme)
		}
		return nil
	}
	return cl
}

func (cl *Client) checkURL(u *url.URL) error {
	switch u.Scheme {
	case "https":
		return nil
	case "http":
		if cl.c.AllowHTTP {
			return nil
		}
		return ErrHTTP
	}
	return ErrScheme
}

// Get downloads rawURL. With o.SHA256 set, a cached copy is used when present, and the body
// must hash to it.
func (cl *Client) Get(ctx context.Context, rawURL string, o Options) (Result, error) {
	want := strings.ToLower(o.SHA256)
	if want != "" {
		if b, ok := cl.cached(want); ok {
			return Result{Body: b, SHA256: want, FromCache: true}, nil
		}
	}
	u, err := url.Parse(rawURL)
	if err != nil {
		return Result{}, err
	}
	if err := cl.checkURL(u); err != nil {
		return Result{}, err
	}
	max := o.MaxSize
	if max <= 0 {
		max = cl.c.MaxSize
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, err
	}
	if cl.c.UserAgent != "" {
		req.Header.Set("User-Agent", cl.c.UserAgent)
	}
	resp, err := cl.http.Do(req)
	if err != nil {
		var ue *url.Error
		if errors.As(err, &ue) && ue.Err != nil {
			for _, e := range []error{ErrRedirects, ErrHTTP, ErrScheme} {
				if errors.Is(ue.Err, e) {
					return Result{}, ue.Err
				}
			}
		}
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, fmt.Errorf("%w: %s", ErrStatus, resp.Status)
	}
	if resp.ContentLength > max {
		return Result{}, ErrTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return Result{}, err
	}
	if int64(len(body)) > max {
		return Result{}, ErrTooLarge
	}
	sum := sha256.Sum256(body)
	got := hex.EncodeToString(sum[:])
	if want != "" && got != want {
		return Result{}, fmt.Errorf("%w: got %s", ErrHash, got)
	}
	cl.store(got, body)
	return Result{Body: body, SHA256: got}, nil
}

func (cl *Client) path(sum string) (string, bool) {
	if cl.c.CacheDir == "" || len(sum) != 64 || strings.Trim(sum, "0123456789abcdef") != "" {
		return "", false
	}
	return filepath.Join(cl.c.CacheDir, sum), true
}

// cached returns a verified copy of sum from the cache; a corrupt entry is removed.
func (cl *Client) cached(sum string) ([]byte, bool) {
	p, ok := cl.path(sum)
	if !ok {
		return nil, false
	}
	f, err := os.Open(p)
	if err != nil {
		return nil, false
	}
	defer f.Close()
	dec, err := zstd.NewReader(f)
	if err != nil {
		return nil, false
	}
	defer dec.Close()
	b, err := io.ReadAll(io.LimitReader(dec, cl.c.MaxSize+1))
	if err != nil || int64(len(b)) > cl.c.MaxSize {
		os.Remove(p)
		return nil, false
	}
	h := sha256.Sum256(b)
	if hex.EncodeToString(h[:]) != sum {
		os.Remove(p)
		return nil, false
	}
	return b, true
}

// store writes body to the cache atomically; a failure only means no cache.
func (cl *Client) store(sum string, body []byte) {
	p, ok := cl.path(sum)
	if !ok {
		return
	}
	if err := os.MkdirAll(cl.c.CacheDir, 0o700); err != nil {
		return
	}
	var buf bytes.Buffer
	enc, err := zstd.NewWriter(&buf)
	if err != nil {
		return
	}
	enc.Write(body)
	if enc.Close() != nil {
		return
	}
	tmp, err := os.CreateTemp(cl.c.CacheDir, ".fetch-*")
	if err != nil {
		return
	}
	_, werr := tmp.Write(buf.Bytes())
	cerr := tmp.Close()
	if werr != nil || cerr != nil || os.Rename(tmp.Name(), p) != nil {
		os.Remove(tmp.Name())
	}
}

// Async runs Get on core's network workers; done runs on the loop.
func (cl *Client) Async(l *core.Loop, src core.Source, rawURL string, o Options, done func(Result, error)) {
	core.Async(l, src, func(ctx context.Context) (Result, error) { return cl.Get(ctx, rawURL, o) }, done)
}
