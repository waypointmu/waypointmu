// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package net

import (
	"context"
	"errors"
	"net"
	"strings"
	"syscall"
	"time"
)

// How a game is reached by name: every address the name resolves to is tried, with RFC 8305
// ("Happy Eyeballs v2") racing. The addresses are taken in the resolver's order (RFC 6724, which
// on most systems puts IPv6 first) with the two families interleaved; the first attempt starts at
// once, and each next one starts when the one before it fails or AttemptDelay has passed without
// an answer, whichever is first. The first connection made wins and the attempts still running
// are cancelled. So "localhost" reaches a game listening only on 127.0.0.1 even where the name
// resolves to ::1 first, and an IPv6 address that hangs costs a quarter of a second, not the
// whole timeout. The transport's timeout covers all the attempts together.

// AttemptDelay is RFC 8305's Connection Attempt Delay: how long an attempt runs before the next
// address is tried alongside it.
const AttemptDelay = 250 * time.Millisecond

// DefaultLookupWait is how long a name lookup may take before DialTrace.LookupSlow is called (tf's
// CONN_WAIT, after which it says "Hostname lookup for X in progress.").
const DefaultLookupWait = 400 * time.Millisecond

// DialTrace receives the progress of a dial; every field is optional. Attach it to the dial's
// context with WithDialTrace. The callbacks run on the dialing goroutines, never two at once.
type DialTrace struct {
	// LookupSlow is called once when the name lookup takes longer than LookupWait (0:
	// DefaultLookupWait). A literal address has no lookup.
	LookupSlow func()
	LookupWait time.Duration
	// Resolved lists the addresses that will be tried, in order ("ip", no port).
	Resolved func(addrs []string)
	// Try is called as an attempt to connect to addr ("ip port") starts.
	Try func(addr string)
	// Failed is called when the attempt to addr failed; another address may still connect.
	// Attempts cancelled because another one connected are not reported.
	Failed func(addr string, err error)
	// Connected names the address the connection was made to.
	Connected func(addr string)
}

type traceKey struct{}

// WithDialTrace returns ctx carrying tr for the transports' Dial.
func WithDialTrace(ctx context.Context, tr *DialTrace) context.Context {
	return context.WithValue(ctx, traceKey{}, tr)
}

func traceFrom(ctx context.Context) *DialTrace {
	tr, _ := ctx.Value(traceKey{}).(*DialTrace)
	return tr
}

// Attempt is one address tried and why it failed.
type Attempt struct {
	Addr string // "ip port"
	Err  error
}

// DialError is a dial in which no address connected: every attempt, in the order they started.
// errors.Is and errors.As see each attempt's error.
type DialError struct {
	Host, Port string
	Attempts   []Attempt
}

// Error is "localhost 4101: ::1 connection refused, 127.0.0.1 connection refused" (one attempt to
// a literal address: "127.0.0.1 4101: connection refused").
func (e *DialError) Error() string {
	if len(e.Attempts) == 1 && e.Attempts[0].Addr == e.Host+" "+e.Port {
		return e.Attempts[0].Addr + ": " + Reason(e.Attempts[0].Err)
	}
	var b strings.Builder
	b.WriteString(e.Host + " " + e.Port + ":")
	for i, a := range e.Attempts {
		if i > 0 {
			b.WriteByte(',')
		}
		ip, _, _ := strings.Cut(a.Addr, " ")
		b.WriteString(" " + ip + " " + Reason(a.Err))
	}
	if len(e.Attempts) == 0 {
		b.WriteString(" no address to try")
	}
	return b.String()
}

// Unwrap gives each attempt's error.
func (e *DialError) Unwrap() []error {
	out := make([]error, 0, len(e.Attempts))
	for _, a := range e.Attempts {
		out = append(out, a.Err)
	}
	return out
}

// Last is the attempt that failed last (the zero Attempt when none was made).
func (e *DialError) Last() Attempt {
	if len(e.Attempts) == 0 {
		return Attempt{}
	}
	return e.Attempts[len(e.Attempts)-1]
}

// Reason is a connection error in a few words, as strerror says it ("connection refused",
// "operation timed out").
func Reason(err error) string {
	if err == nil {
		return ""
	}
	if en, ok := errors.AsType[syscall.Errno](err); ok {
		return en.Error()
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return "operation timed out"
	}
	if errors.Is(err, context.Canceled) {
		return "cancelled"
	}
	var ne net.Error
	if errors.As(err, &ne) && ne.Timeout() {
		return "operation timed out"
	}
	msg := err.Error()
	if i := strings.LastIndex(msg, ": "); i >= 0 {
		msg = msg[i+2:]
	}
	return msg
}

// dialHost connects to port on host: a literal address, or every address the name resolves to,
// raced as RFC 8305 says. timeout (0: none) covers the lookup and all the attempts.
func dialHost(ctx context.Context, host, port string, timeout time.Duration) (net.Conn, error) {
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	tr := traceFrom(ctx)
	addrs, err := resolveHost(ctx, host, tr)
	if err != nil {
		return nil, err
	}
	if tr != nil && tr.Resolved != nil {
		tr.Resolved(append([]string(nil), addrs...))
	}
	return race(ctx, host, port, addrs, tr)
}

// resolveHost returns the addresses to try for host, in RFC 8305 order.
func resolveHost(ctx context.Context, host string, tr *DialTrace) ([]string, error) {
	h := strings.Trim(host, "[]")
	if ip := net.ParseIP(h); ip != nil {
		return []string{ip.String()}, nil
	}
	if strings.Contains(h, "%") { // fe80::1%en0
		if ip := net.ParseIP(h[:strings.IndexByte(h, '%')]); ip != nil {
			return []string{h}, nil
		}
	}
	type result struct {
		ips []net.IPAddr
		err error
	}
	ch := make(chan result, 1)
	go func() {
		ips, err := net.DefaultResolver.LookupIPAddr(ctx, h)
		ch <- result{ips, err}
	}()
	var r result
	if tr != nil && tr.LookupSlow != nil {
		wait := tr.LookupWait
		if wait <= 0 {
			wait = DefaultLookupWait
		}
		t := time.NewTimer(wait)
		select {
		case r = <-ch:
			t.Stop()
		case <-t.C:
			tr.LookupSlow()
			r = <-ch
		}
	} else {
		r = <-ch
	}
	if r.err != nil {
		return nil, r.err
	}
	addrs := interleave(r.ips)
	if len(addrs) == 0 {
		return nil, &net.DNSError{Err: "no such host", Name: h, IsNotFound: true}
	}
	return addrs, nil
}

// interleave orders the addresses as RFC 8305 section 4 says: duplicates dropped, then the
// families alternated, starting with the family of the resolver's first answer.
func interleave(ips []net.IPAddr) []string {
	var v4, v6 []string
	seen := map[string]bool{}
	firstV6 := false
	for i, a := range ips {
		s := a.String() // keeps a zone
		if seen[s] {
			continue
		}
		seen[s] = true
		if a.IP.To4() != nil {
			v4 = append(v4, s)
		} else {
			v6 = append(v6, s)
			if i == 0 {
				firstV6 = true
			}
		}
	}
	first, second := v4, v6
	if firstV6 {
		first, second = v6, v4
	}
	out := make([]string, 0, len(v4)+len(v6))
	for i := 0; i < len(first) || i < len(second); i++ {
		if i < len(first) {
			out = append(out, first[i])
		}
		if i < len(second) {
			out = append(out, second[i])
		}
	}
	return out
}

// race runs the connection attempts.
func race(ctx context.Context, host, port string, addrs []string, tr *DialTrace) (net.Conn, error) {
	type result struct {
		i    int
		conn net.Conn
		err  error
	}
	actx, cancel := context.WithCancel(ctx)
	defer cancel()
	results := make(chan result, len(addrs)) // never blocks a dialer: the losers drain into it
	d := net.Dialer{KeepAlive: 30 * time.Second}
	label := func(i int) string { return addrs[i] + " " + port }
	errs := make([]error, len(addrs))
	next, running := 0, 0
	start := func() {
		i := next
		next++
		running++
		if tr != nil && tr.Try != nil {
			tr.Try(label(i))
		}
		go func() {
			c, err := d.DialContext(actx, "tcp", net.JoinHostPort(addrs[i], port))
			results <- result{i, c, err}
		}()
	}
	start()
	timer := time.NewTimer(AttemptDelay)
	defer timer.Stop()
	for {
		select {
		case r := <-results:
			running--
			if r.err == nil {
				cancel()
				go func(n int) { // close any loser that connected after all
					for ; n > 0; n-- {
						if l := <-results; l.conn != nil {
							l.conn.Close()
						}
					}
				}(running)
				if tr != nil && tr.Connected != nil {
					tr.Connected(label(r.i))
				}
				return r.conn, nil
			}
			errs[r.i] = r.err
			if tr != nil && tr.Failed != nil {
				tr.Failed(label(r.i), r.err)
			}
			if next < len(addrs) && ctx.Err() == nil {
				start()
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					}
				}
				timer.Reset(AttemptDelay)
			} else if running == 0 {
				de := &DialError{Host: strings.Trim(host, "[]"), Port: port}
				for i := range next {
					de.Attempts = append(de.Attempts, Attempt{Addr: label(i), Err: errs[i]})
				}
				return nil, de
			}
		case <-timer.C:
			if next < len(addrs) && ctx.Err() == nil {
				start()
				timer.Reset(AttemptDelay)
			}
		}
	}
}
