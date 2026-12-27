// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Fetching a set of offered archives: each by the ways there are to it, one after the other; a
// transient failure is tried again after a short wait; a download that stops coming is given up; and
// two of those in a row end the set, so that a dead server is waited for twice and not once a package.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/waypointmu/gmcpkg"

	"github.com/waypointmu/waypointmu/fetch"
)

var (
	// how long a download may bring nothing: before its first byte, and between parts
	stallFirst = 20 * time.Second
	stallIdle  = 20 * time.Second
	// a relay has the whole archive before it passes on the first byte, and gives up at two minutes
	stallRelayFirst = 130 * time.Second
	// the waits before the second and third try
	retryWaits = []time.Duration{time.Second, 3 * time.Second}
)

var errStalled = errors.New("timed out: nothing came from the server")

// errMismatch marks bytes that are not what the game announced; it is never tried again.
var errMismatch = errors.New("not what the game offered")

type mismatch string

func (m mismatch) Error() string        { return string(m) }
func (m mismatch) Is(target error) bool { return target == errMismatch }

// way is one way to an offer's bytes.
type way struct {
	relay bool
	get   func(ctx context.Context) ([]byte, bool, error)
}

// wanted is one offer of a set with the ways to it; index is its place in the offers.
type wanted struct {
	index int
	ways  []way
}

// got is what a set's download brought.
type got struct {
	plain  bool // something came over plain http
	failed []error
	// stopped says why the whole set was given up ("" when it was not)
	stopped string
}

var httpStatus = regexp.MustCompile(`(?:: |answered )([45]\d\d)\b`)

// reason is why a download failed, in words with no address in them; transient that it is worth
// another try; timeout that the server did not answer in time.
func reason(err error) (why string, transient, timeout bool) {
	s := strings.ToLower(err.Error())
	has := func(words ...string) bool {
		return slices.ContainsFunc(words, func(w string) bool { return strings.Contains(s, w) })
	}
	// the text of a url.Error has the whole address in it, which must not be taken for the reason
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		s = strings.ToLower(ue.Err.Error())
	}
	var ne net.Error
	switch {
	case errors.Is(err, errMismatch) || has("differ", "more than was offered", "not the offered"):
		return "the file did not match what the game announced", false, false
	case has("certificate", "x509"):
		return "the server's certificate is not trusted", false, false
	case errors.Is(err, errStalled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.As(err, &ne) && ne.Timeout() || has("timed out", "deadline exceeded", "timeout"):
		return "the server timed out", true, true
	case has("busy"):
		return "the relay is busy", true, false
	case has("redirect", "not an https", "developer mode", "too large"):
		return "the address or the file is not allowed", false, false
	}
	if m := httpStatus.FindStringSubmatch(s); m != nil {
		n, _ := strconv.Atoi(m[1])
		return "the server answered " + m[1], n >= 500 || n == 429 || n == 408, false
	}
	if ne != nil || ue != nil || has("connection", "closed", "eof", "cannot be reached", "failed to fetch", "network", "sent less") {
		return "the connection failed", true, false
	}
	return "the download failed", false, false
}

// watched runs w, giving it up when nothing comes for too long or ctx ends. It returns at once
// then, whether or not the request has.
func watched(ctx context.Context, w way, report func(int)) ([]byte, bool, error) {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	first := stallFirst
	if w.relay {
		first = stallRelayFirst
	}
	idle := stallIdle
	timer := time.AfterFunc(first, func() { cancel(errStalled) })
	defer timer.Stop()
	var over atomic.Bool
	pctx := fetch.WithProgress(ctx, func(n int) {
		if !over.Load() {
			if n > 0 {
				timer.Reset(idle)
			}
			report(n)
		}
	})
	type answer struct {
		b     []byte
		plain bool
		err   error
	}
	ch := make(chan answer, 1)
	go func() {
		b, plain, err := w.get(pctx)
		ch <- answer{b, plain, err}
	}()
	select {
	case a := <-ch:
		over.Store(true)
		if a.err != nil && ctx.Err() != nil {
			a.err = context.Cause(ctx)
		}
		return a.b, a.plain, a.err
	case <-ctx.Done():
		over.Store(true)
		return nil, false, context.Cause(ctx)
	}
}

// download fills in the bytes of the offers that have ways to them (set). One that does not come is
// left without an address, so that nothing asks for it again.
func download(j *job, offers []gmcpkg.Offer, set []wanted) ([]gmcpkg.Offer, got) {
	ctx := j.context()
	out := slices.Clone(offers)
	var res got
	var before int64 // bytes of the packages that have come
	timeouts := 0
	noDirect := false // the direct way has timed out: what has another way takes that
	for n, w := range set {
		o := out[w.index]
		u, _ := url.Parse(o.URL)
		out[w.index].URL = ""
		if res.stopped != "" || ctx.Err() != nil {
			continue
		}
		if j != nil {
			j.offer(o, n+1)
		}
		var last error
		for try := 0; ; try++ {
			if try > 0 {
				why, _, _ := reason(last)
				j.stage(TransferRetrying, capitalize(why)+"; trying again…")
				select {
				case <-ctx.Done():
				case <-time.After(retryWaits[try-1]):
				}
			}
			if ctx.Err() != nil {
				break
			}
			var errs []error
			transient, permanent, timedOut := false, false, false
			for _, by := range w.ways {
				if !by.relay && noDirect && len(w.ways) > 1 {
					continue
				}
				if by.relay {
					j.stage(TransferConnecting, "Waiting for the relay…")
				} else {
					j.stage(TransferConnecting, "Connecting to the game's server…")
				}
				started := false
				b, plain, err := watched(ctx, by, func(have int) {
					if j == nil {
						return
					}
					if !started {
						started = true
						j.stage(TransferDownloading, "Downloading packages…")
					}
					j.bytes(before + int64(have))
				})
				if err == nil {
					err = CheckOffered(o, b)
				}
				if err == nil {
					out[w.index].Data, res.plain = b, res.plain || plain
					before += int64(len(b))
					if j != nil {
						j.bytes(before)
					}
					last, errs = nil, nil
					break
				}
				if u != nil {
					err = hideQuery(err, u)
				}
				if by.relay {
					err = fmt.Errorf("through the relay: %w", err)
				}
				errs = append(errs, err)
				_, t, to := reason(err)
				transient, timedOut = transient || t, timedOut || to
				permanent = permanent || errors.Is(err, errMismatch)
				noDirect = noDirect || to && !by.relay
			}
			if errs == nil {
				timeouts = 0
				break
			}
			last = errs[len(errs)-1]
			if len(errs) > 1 {
				last = fmt.Errorf("%v; %w", errs[0], last)
			}
			if ctx.Err() != nil {
				break
			}
			if timedOut {
				timeouts++
			} else {
				timeouts = 0
			}
			if timeouts >= 2 {
				res.stopped = "the server timed out twice in a row"
				break
			}
			if permanent || !transient || try >= len(retryWaits) {
				break
			}
		}
		if last != nil && ctx.Err() == nil {
			res.failed = append(res.failed, fmt.Errorf("%s: %w", o.ID, last))
			why, _, _ := reason(last)
			if res.stopped != "" {
				why = res.stopped
			}
			j.fail(why)
		}
	}
	return out, res
}

func capitalize(s string) string {
	if s == "" {
		return s
	}
	return strings.ToUpper(s[:1]) + s[1:]
}

// setHere is a direct connection's set: the offers on the game's own https server, each directly and,
// when there is a way through a relay, through it; and in developer mode those of this computer.
func setHere(developer bool, client *httpClient, origin string, f *Fallback, offers []gmcpkg.Offer) []wanted {
	var set []wanted
	host, _, _ := net.SplitHostPort(origin)
	for i, o := range offers {
		u, err := url.Parse(o.URL)
		if o.Data != nil || o.URL == "" || err != nil || u.User != nil {
			continue
		}
		switch {
		case developer && loopbackHTTP(origin, o.URL):
			set = append(set, wanted{i, []way{{get: func(ctx context.Context) ([]byte, bool, error) {
				b, err := fetchLoopback(ctx, o.URL, o.Size)
				return b, true, err
			}}}})
		case u.Scheme == "https" && strings.EqualFold(u.Hostname(), host):
			direct := way{get: func(ctx context.Context) ([]byte, bool, error) { return FetchOffer(ctx, client, host, o) }}
			if f == nil {
				set = append(set, wanted{i, []way{direct}})
				continue
			}
			relay := way{relay: true, get: func(ctx context.Context) ([]byte, bool, error) {
				b, _, err := f.Fetch(ctx, o)
				return b, false, err
			}}
			w := wanted{i, []way{direct, relay}}
			if f.Refused != nil {
				// a certificate this program cannot use: straight to the relay
				refused := f.Refused
				w.ways[0].get = func(ctx context.Context) ([]byte, bool, error) {
					if refused(ctx, o) {
						return nil, false, errors.New("this browser does not take the server's certificate")
					}
					return FetchOffer(ctx, client, host, o)
				}
			}
			set = append(set, w)
		}
	}
	return set
}

// setRelayed is a relay world's set. An address of "this computer" in such an offer means the
// relay's, so it is never fetched here; an offer with no way to it loses its address.
func setRelayed(developer bool, client *httpClient, origin string, relay RelayFetch, offers []gmcpkg.Offer) ([]gmcpkg.Offer, []wanted, []error) {
	var set []wanted
	var failed []error
	host, _, _ := net.SplitHostPort(origin)
	out := slices.Clone(offers)
	for i, o := range out {
		if o.Data != nil || o.URL == "" {
			continue
		}
		u, err := url.Parse(o.URL)
		if err != nil {
			continue
		}
		var ways []way
		if !loopbackName(u.Hostname()) && u.Scheme == "https" {
			ways = append(ways, way{get: func(ctx context.Context) ([]byte, bool, error) { return FetchOffer(ctx, client, host, o) }})
		}
		switch {
		case u.Scheme == "http" && !developer:
			failed = append(failed, fmt.Errorf("%s: its address is plain http; that is allowed only in developer mode", o.ID))
			out[i].URL = ""
			continue
		case relay == nil:
			if ways == nil {
				failed = append(failed, fmt.Errorf("%s: its address cannot be reached from this computer", o.ID))
				out[i].URL = ""
				continue
			}
		default:
			ways = append(ways, way{relay: true, get: func(ctx context.Context) ([]byte, bool, error) {
				b, plain, err := relay(ctx, o)
				if err == nil && plain && !developer {
					err = errors.New("fetched over plain http, which is allowed only in developer mode")
				}
				return b, plain, err
			}})
		}
		set = append(set, wanted{i, ways})
	}
	return out, set, failed
}
