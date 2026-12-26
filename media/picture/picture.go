// SPDX-License-Identifier: GPL-3.0-or-later

// Package picture is the engine's one way to fetch a picture a game names (a Pueblo <img src=...>
// or an MXP <IMAGE>). The window never loads a game-supplied address itself: it asks for the
// picture, this package fetches it under strict rules, and the window gets bytes.
//
// Why not package fetch: fetch is for packages (hash-pinned, 16 MiB, five redirects, a cache keyed by
// content hash). A picture has no known hash, a far smaller cap, an address-level policy (the game's own
// host, private ranges checked on the dialled address) and per-world limits, so it shares nothing but
// the idea.
package picture

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"image"
	_ "image/gif"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"net"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	"github.com/waypointmu/waypointmu/net/certpin"
	_ "golang.org/x/image/webp"
)

// The modes of a world (or of the global setting).
const (
	Auto  = "auto"  // https; plain http only from the game's own host or a subdomain of it
	HTTPS = "https" // https only
	Off   = "off"   // never fetch
)

// Errors: short, and safe to show the player.
var (
	ErrOff         = errors.New("pictures are off for this world")
	ErrNotHTTPS    = errors.New("not an https address")
	ErrBadURL      = errors.New("not a usable address")
	ErrNotPic      = errors.New("not a picture")
	ErrTooLarge    = errors.New("too large")
	ErrBlocked     = errors.New("blocked address")
	ErrTimeout     = errors.New("timed out")
	ErrRedirects   = errors.New("too many redirects")
	ErrStatus      = errors.New("picture unavailable")
	ErrBusy        = errors.New("too many pictures, try again later")
	ErrCertificate = errors.New("the server's certificate needs accepting")
)

// Limits.
const (
	MaxBytes     = 2 << 20
	MaxRedirects = 3
	Timeout      = 8 * time.Second
	MaxInFlight  = 4  // per world
	MaxPerMinute = 64 // distinct pictures fetched from the network, per world
	MaxPixels    = 40_000_000
	CacheCap     = 64 << 20
	maxURL       = 2048
)

// Result is a picture ready for the window.
type Result struct {
	Data string `json:"data"` // data:<mime>;base64,...
	Mime string `json:"mime"`
	W    int    `json:"w"`
	H    int    `json:"h"`
}

// Policy is what one request is allowed: the world's mode and its own host.
type Policy struct {
	Mode    string // auto, https or off; "" = auto
	OwnHost string // the world's configured host
}

// Config of a Fetcher.
type Config struct {
	Dir string // cache folder; "" = no cache
	// Lookup resolves a host; nil = the system resolver. Dial connects to an address the policy has
	// already approved; nil = a plain net.Dialer. Both exist so tests run offline.
	Lookup func(ctx context.Context, host string) ([]net.IP, error)
	Dial   func(ctx context.Context, network, addr string) (net.Conn, error)
	// TLS overrides the client's TLS config (tests only).
	Client func(base *http.Transport)
	Now    func() time.Time
}

// Fetcher fetches pictures.
type Fetcher struct {
	c  Config
	tr *http.Transport

	mu     sync.Mutex
	worlds map[string]*worldState
	flight map[string]*call
}

type worldState struct {
	sem  chan struct{}
	seen map[string]time.Time // distinct URL -> when it was fetched, within the last minute
}

type call struct {
	done chan struct{}
	res  Result
	err  error
}

// New makes a Fetcher.
func New(c Config) *Fetcher {
	if c.Now == nil {
		c.Now = time.Now
	}
	f := &Fetcher{c: c, worlds: map[string]*worldState{}, flight: map[string]*call{}}
	f.tr = &http.Transport{
		Proxy:                  nil, // never the environment's proxy: the address check would be bypassed
		DialContext:            f.dialContext,
		DisableKeepAlives:      true,
		TLSHandshakeTimeout:    Timeout,
		ResponseHeaderTimeout:  Timeout,
		MaxResponseHeaderBytes: 32 << 10,
	}
	if c.Client != nil {
		c.Client(f.tr)
	}
	return f
}

// NormalizeMode maps a stored value to a mode.
func NormalizeMode(m string) string {
	switch strings.ToLower(strings.TrimSpace(m)) {
	case HTTPS:
		return HTTPS
	case Off:
		return Off
	}
	return Auto
}

// Fetch returns the picture src names, for the world key (a session) under the policy.
func (f *Fetcher) Fetch(ctx context.Context, world string, pol Policy, src string) (Result, error) {
	pol.Mode = NormalizeMode(pol.Mode)
	if pol.Mode == Off {
		return Result{}, ErrOff
	}
	u, err := parse(src)
	if err != nil {
		return Result{}, err
	}
	if err := pol.check(u); err != nil {
		return Result{}, err
	}
	canon := u.String()
	if r, ok := f.cacheGet(ctx, pol, canon); ok {
		return r, nil
	}
	key := strings.ToLower(pol.OwnHost) + "|" + pol.Mode + "|" + canon
	f.mu.Lock()
	if c, ok := f.flight[key]; ok {
		f.mu.Unlock()
		select {
		case <-c.done:
			return c.res, c.err
		case <-ctx.Done():
			return Result{}, ctxErr(ctx.Err())
		}
	}
	c := &call{done: make(chan struct{})}
	f.flight[key] = c
	f.mu.Unlock()
	c.res, c.err = f.fetch(ctx, world, pol, u)
	f.mu.Lock()
	delete(f.flight, key)
	f.mu.Unlock()
	close(c.done)
	return c.res, c.err
}

func ctxErr(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return ErrTimeout
	}
	return err
}

// parse is the shape check of an address: absolute http or https, no userinfo, bounded.
func parse(src string) (*url.URL, error) {
	src = strings.TrimSpace(src)
	if src == "" || len(src) > maxURL {
		return nil, ErrBadURL
	}
	u, err := url.Parse(src)
	if err != nil || !u.IsAbs() || u.Host == "" || u.Hostname() == "" {
		return nil, ErrBadURL
	}
	switch strings.ToLower(u.Scheme) {
	case "http", "https":
	default:
		return nil, ErrNotHTTPS
	}
	if u.User != nil || u.Opaque != "" {
		return nil, ErrBadURL
	}
	u.Scheme = strings.ToLower(u.Scheme)
	u.Host = strings.ToLower(u.Host)
	u.Fragment = ""
	u.RawFragment = ""
	if u.Path == "" {
		u.Path = "/"
	}
	return u, nil
}

// OwnHost reports whether host is the world's own host or a subdomain of it, label-boundary aware.
func OwnHost(host, own string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	own = strings.TrimSuffix(strings.ToLower(own), ".")
	if host == "" || own == "" {
		return false
	}
	if host == own {
		return true
	}
	if net.ParseIP(own) != nil || net.ParseIP(host) != nil {
		return false
	}
	return strings.HasSuffix(host, "."+own)
}

// check is the address-level policy of one hop (the first request or a redirect target).
func (p Policy) check(u *url.URL) error {
	if p.Mode == Off {
		return ErrOff
	}
	host, port := u.Hostname(), u.Port()
	own := OwnHost(host, p.OwnHost)
	switch u.Scheme {
	case "https":
	case "http":
		if p.Mode != Auto || !own {
			return ErrNotHTTPS
		}
	default:
		return ErrNotHTTPS
	}
	if port != "" && port != "80" && port != "443" {
		// a game on 4201 may serve pictures on 8080, but only from its own host (not a subdomain)
		if !strings.EqualFold(strings.TrimSuffix(host, "."), strings.TrimSuffix(p.OwnHost, ".")) {
			return ErrBlocked
		}
	}
	return nil
}

func (f *Fetcher) world(w string) *worldState {
	f.mu.Lock()
	defer f.mu.Unlock()
	s := f.worlds[w]
	if s == nil {
		s = &worldState{sem: make(chan struct{}, MaxInFlight), seen: map[string]time.Time{}}
		f.worlds[w] = s
	}
	return s
}

// admit counts a network fetch of canon against the world's per-minute budget.
func (f *Fetcher) admit(s *worldState, canon string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := f.c.Now()
	for k, t := range s.seen {
		if now.Sub(t) >= time.Minute {
			delete(s.seen, k)
		}
	}
	if _, ok := s.seen[canon]; !ok && len(s.seen) >= MaxPerMinute {
		return ErrBusy
	}
	s.seen[canon] = now
	return nil
}

func (f *Fetcher) fetch(ctx context.Context, world string, pol Policy, u *url.URL) (Result, error) {
	ctx, cancel := context.WithTimeout(ctx, Timeout)
	defer cancel()
	ws := f.world(world)
	if err := f.admit(ws, u.String()); err != nil {
		return Result{}, err
	}
	select {
	case ws.sem <- struct{}{}:
		defer func() { <-ws.sem }()
	case <-ctx.Done():
		return Result{}, ctxErr(ctx.Err())
	}
	priv := f.ownPrivate(ctx, pol)
	var usedPrivate bool
	cl := &http.Client{
		Transport: f.tr,
		Jar:       nil,
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) > MaxRedirects {
				return ErrRedirects
			}
			nu, err := parse(req.URL.String())
			if err != nil {
				return err
			}
			return pol.check(nu)
		},
	}
	req, err := http.NewRequestWithContext(withPolicy(ctx, &dialPolicy{pol: pol, ownPrivate: priv, used: &usedPrivate}), http.MethodGet, u.String(), nil)
	if err != nil {
		return Result{}, ErrBadURL
	}
	req.Header.Set("User-Agent", "WaypointMU")
	req.Header.Set("Accept", "image/png,image/jpeg,image/gif,image/webp")
	resp, err := cl.Do(req)
	if err != nil {
		return Result{}, mapErr(ctx, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return Result{}, ErrStatus
	}
	if resp.ContentLength > MaxBytes {
		return Result{}, ErrTooLarge
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxBytes+1))
	if err != nil {
		return Result{}, mapErr(ctx, err)
	}
	if len(body) > MaxBytes {
		return Result{}, ErrTooLarge
	}
	mime, w, h, err := sniff(body)
	if err != nil {
		return Result{}, err
	}
	final := resp.Request.URL.String()
	f.cachePut(u.String(), final, mime, usedPrivate, body)
	return result(mime, w, h, body), nil
}

func mapErr(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctxErr(ctx.Err())
	}
	for _, e := range []error{ErrBlocked, ErrRedirects, ErrNotHTTPS, ErrOff, ErrBadURL, ErrTooLarge} {
		if errors.Is(err, e) {
			return e
		}
	}
	if _, ok := certpin.AsError(err); ok {
		return ErrCertificate
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return ErrTimeout
	}
	return ErrStatus
}

func result(mime string, w, h int, body []byte) Result {
	return Result{Data: "data:" + mime + ";base64," + base64.StdEncoding.EncodeToString(body), Mime: mime, W: w, H: h}
}

// sniff decides the type from the first bytes only and reads the pixel size.
func sniff(b []byte) (mime string, w, h int, err error) {
	switch {
	case bytes.HasPrefix(b, []byte("\x89PNG\r\n\x1a\n")):
		mime = "image/png"
	case bytes.HasPrefix(b, []byte("\xff\xd8\xff")):
		mime = "image/jpeg"
	case bytes.HasPrefix(b, []byte("GIF87a")), bytes.HasPrefix(b, []byte("GIF89a")):
		mime = "image/gif"
	case len(b) >= 12 && string(b[:4]) == "RIFF" && string(b[8:12]) == "WEBP":
		mime = "image/webp"
	default:
		return "", 0, 0, ErrNotPic
	}
	cfg, _, derr := image.DecodeConfig(bytes.NewReader(b))
	if derr != nil || cfg.Width <= 0 || cfg.Height <= 0 {
		return "", 0, 0, ErrNotPic
	}
	if cfg.Width*cfg.Height > MaxPixels {
		return "", 0, 0, ErrTooLarge
	}
	return mime, cfg.Width, cfg.Height, nil
}

func cacheKey(canon string) string {
	h := sha256.Sum256([]byte(canon))
	return hex.EncodeToString(h[:])
}
