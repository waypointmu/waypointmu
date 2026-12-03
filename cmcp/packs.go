// SPDX-License-Identifier: GPL-3.0-or-later

package cmcp

// Content delivery (spec 8, 10, 16.6, 19, 20.3): definitions, layout packs and theme packs. The
// SDK's fetch package does the hashing, origin pinning, inline reassembly, caching and signature
// checks; this file decides what to get, asks the player when the consent setting says so,
// remembers the answers and keeps verified content for the presentation and for scripts.

import (
	"context"
	"fmt"
	"net"
	"sort"
	"strconv"
	"strings"

	"github.com/itsnotyoutoday/cmcp/sdks/go/fetch"
	"github.com/itsnotyoutoday/cmcp/sdks/go/frame"
	"github.com/itsnotyoutoday/cmcp/sdks/go/msg"
	"github.com/itsnotyoutoday/cmcp/sdks/go/pack"
	sdk "github.com/itsnotyoutoday/cmcp/sdks/go/session"
	"github.com/itsnotyoutoday/cmcp/sdks/go/theme"

	"github.com/itsnotyoutoday/waypointmu/core"
)

// srcDownload is the Source downloads post their results with when Options.Src is zero.
const srcDownload core.Source = 0

// PolicyOptions are the player's settings for one connection's downloads.
type PolicyOptions struct {
	DevTLS          bool     // %cmcp_dev_tls: trust a loopback TLS certificate
	DevLoopbackHTTP bool     // %cmcp_dev_loopback_http: plain http from a loopback origin this connection announced
	Origins         []string // %cmcp_origins: further origins the player allows
}

// DefaultPolicy is the origin policy of a connection's downloads (packs and definitions). An http
// origin is accepted only when it is loopback, equal to one this connection's Welcome announced,
// and the game host is loopback too (or the player allowed it): without the definition such a
// local game would show no console at all.
func DefaultPolicy(host string, a *msg.Assets, o PolicyOptions) fetch.Policy {
	pol := fetch.Policy{GameHost: host, AllowedOrigins: map[string]bool{}, DevTrustLoopbackTLS: o.DevTLS,
		DevAllowLoopbackHTTP: o.DevLoopbackHTTP || LoopbackHost(host), AnnouncedMore: fetch.Routes(a)}
	if a != nil {
		pol.Announced = a.Origin
	}
	for _, x := range o.Origins {
		pol.AllowedOrigins[strings.ToLower(x)] = true
	}
	return pol
}

// LoopbackHost reports a game running on this machine.
func LoopbackHost(h string) bool {
	h = strings.ToLower(strings.Trim(h, "[]"))
	if h == "localhost" {
		return true
	}
	ip := net.ParseIP(h)
	return ip != nil && ip.IsLoopback()
}

func (s *Session) policy(a *msg.Assets) fetch.Policy {
	if s.o.Policy != nil {
		return s.o.Policy(a)
	}
	return DefaultPolicy(s.o.Host, a, PolicyOptions{})
}

func (s *Session) consentMode() string {
	if s.o.Consent != nil {
		switch v := s.o.Consent(); v {
		case "ask", "never":
			return v
		}
	}
	return "always"
}

// async runs a download off the loop and hands the result back on it.
func (s *Session) async(work func(context.Context) ([]byte, error), done func([]byte, error)) {
	if s.o.Async != nil {
		s.o.Async(work, done)
		return
	}
	if s.o.Loop == nil {
		done(nil, errNoLoop)
		return
	}
	src := s.o.Src
	if src == 0 {
		src = srcDownload
	}
	core.Async(s.o.Loop, src, work, done)
}

type coreErr string

func (e coreErr) Error() string { return string(e) }

const errNoLoop = coreErr("cmcp: no loop to download on")

// ---- what the host reads ----

// Jobs are the packs this connection wants, by sha256 (read only).
func (s *Session) Jobs() map[string]*Job { return s.jobs }

// Pack is a verified layout pack by id (nil when not held).
func (s *Session) Pack(id string) *pack.Pack { return s.packs[id] }

// Packs are the verified layout packs by id (read only).
func (s *Session) Packs() map[string]*pack.Pack { return s.packs }

// PackText is a verified pack's bytes by id (layout or theme), for scripts.
func (s *Session) PackText(id string) ([]byte, bool) { b, ok := s.texts[id]; return b, ok }

// AddPack holds a layout pack the host verified itself (tests, built-in screens).
func (s *Session) AddPack(p *pack.Pack) { s.packs[p.ID] = p }

// Themes are the verified theme packs by id (read only).
func (s *Session) Themes() map[string]*theme.Pack { return s.themes }

// ThemeRegistry holds the downloaded theme versions, the override rule and the dev force flag (spec 19.9).
func (s *Session) ThemeRegistry() *theme.Registry { return s.reg }

// AskTheme asks once for an announced theme pack (the presentation chose a theme that is announced
// and beats the embedded copy).
func (s *Session) AskTheme(id string) {
	if s.asked[id] {
		return
	}
	s.asked[id] = true
	s.WantTheme(id)
	s.Pump()
}

// ThemeAsked reports whether a theme was asked for.
func (s *Session) ThemeAsked(id string) bool { return s.asked[id] }

// DropStale forgets consent questions asked for another ship than ship.
func (s *Session) DropStale(ship string) {
	for k, j := range s.jobs {
		if j.State == "asking" && j.Ship != "" && ship != "" && j.Ship != ship {
			delete(s.jobs, k)
		}
	}
}

// Asking is the pack waiting for an answer (nil when none).
func (s *Session) Asking() *Job {
	keys := make([]string, 0, len(s.jobs))
	for k := range s.jobs {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		if s.jobs[k].State == "asking" {
			return s.jobs[k]
		}
	}
	return nil
}

// Decide answers a consent question (id "" = the one pending). It reports whether one was waiting.
func (s *Session) Decide(id string, allow bool) bool {
	for _, j := range s.jobs {
		if j.State != "asking" || (id != "" && j.Ref.ID != id) {
			continue
		}
		if allow {
			s.store.SetConsent(s.o.Host, j.Ref.ID, "allow")
			s.packFetch(j)
		} else {
			s.store.SetConsent(s.o.Host, j.Ref.ID, "deny")
			j.State = "refused"
		}
		s.emit(Event{Kind: Changed})
		return true
	}
	return false
}

// ShipKey identifies the ship of the moment: its owner and epoch.
func ShipKey(u *sdk.UI) string {
	if u.V2 {
		if o := u.Owner("ship"); o != nil {
			return fmt.Sprintf("%s#%d", o.ID, o.Epoch)
		}
		return ""
	}
	return u.Ship.ID
}

// ---- layout and theme packs ----

// fullRef completes an announced identity with the entry the server listed (size, url, sig).
func fullRef(u *sdk.UI, id *msg.PackIdent) msg.PackRef {
	for _, p := range u.Ship.Packs {
		if p.SHA256 == id.SHA256 {
			return p
		}
	}
	for _, sv := range u.Scopes { // v2: the packs an owner brings (a ship's own pack)
		if sv.Owner != nil {
			for _, p := range sv.Owner.Packs {
				if p.SHA256 == id.SHA256 {
					return p
				}
			}
		}
	}
	if u.Welcome != nil {
		for _, p := range u.Welcome.Packs {
			if p.SHA256 == id.SHA256 {
				return p
			}
		}
	}
	return msg.PackRef{ID: id.ID, Version: id.Version, SHA256: id.SHA256, Kind: "layout"}
}

// ensurePacks starts getting the pack the console's screen names when it is not usable yet.
func (s *Session) ensurePacks() {
	u := s.UI()
	id := u.Screen.PackWanted
	if id == nil && u.V2 && u.Screen.Fallback && u.Screen.PackID != "" && u.Welcome != nil {
		// v2 names only the pack id in the layout ("<pack>/<screen>"); the Welcome has its identity
		for _, p := range u.Welcome.Packs {
			if p.ID == u.Screen.PackID && (p.Kind == "" || p.Kind == "layout") {
				id = &msg.PackIdent{ID: p.ID, Version: p.Version, SHA256: p.SHA256}
				break
			}
		}
	}
	if id == nil || !u.Screen.Fallback {
		return
	}
	if s.jobs[id.SHA256] != nil {
		return
	}
	ref := fullRef(u, id)
	if ref.Kind != "" && ref.Kind != "layout" {
		return
	}
	j := &Job{Ref: ref}
	s.jobs[ref.SHA256] = j
	s.packStart(j)
}

// packWanted starts getting a pack the session announced as wanted (the active ship, screen or
// context names it, or WantPack asked): layout and theme packs; sound packs are the media layer's.
func (s *Session) packWanted(ref msg.PackRef) {
	if ref.Kind != "" && ref.Kind != "layout" && ref.Kind != "theme" {
		return
	}
	if s.jobs[ref.SHA256] != nil {
		return
	}
	j := &Job{Ref: ref, Ship: ShipKey(s.UI())}
	s.jobs[ref.SHA256] = j
	s.packStart(j)
}

func (s *Session) packStart(j *Job) {
	st := s.store.open()
	host := s.o.Host
	trust := st.keyring.Check(host, j.Ref)
	if trust == fetch.TrustInvalid {
		s.packFailed(j, "invalid signature")
		return
	}
	mode := s.consentMode()
	dec := st.consent[consentKey(host, j.Ref.ID)]
	switch {
	case mode == "never" || dec == "deny":
		j.State, j.Why = "refused", "refused"
		s.debugf("pack %s refused", j.Ref.ID)
		return
	case mode == "always" || dec == "allow" || !fetch.NeedsPrompt(trust):
		if mode == "always" && dec != "allow" {
			s.emit(Event{Kind: PackAccepted, Job: j})
		}
		s.packFetch(j)
		return
	}
	j.State = "asking"
	s.emit(Event{Kind: PackAsk, Job: j})
}

func (s *Session) packFailed(j *Job, why string) {
	j.State, j.Why = "failed", why
	if j.Ref.Kind == "theme" {
		s.reg.NoteFailed(j.Ref.ID)
	}
	s.PackFailed(s.o.Now(), j.Ref, why)
	s.debugf("pack %s: %s (staying on the built-in screens)", j.Ref.ID, why)
	s.PackAvailable(j.Ref.ID, j.Ref.SHA256, false)
}

// packFetch gets the bytes: cache, then inline chunks, then https from the announced origin.
func (s *Session) packFetch(j *Job) {
	st := s.store.open()
	host := s.o.Host
	if raw, _, ok := st.cache.Get(host, j.Ref.SHA256); ok {
		s.packInstall(j, raw, false)
		return
	}
	j.State = "fetching"
	s.PackProgress(s.o.Now(), j.Ref, 0, int64(j.Ref.Size))
	u := s.UI()
	switch {
	case j.Ref.Inline && s.o.Send != nil:
		in, err := fetch.NewInline(j.Ref, s.o.Now(), 0)
		if err != nil {
			s.packFailed(j, err.Error())
			return
		}
		j.inline = in
		_ = s.o.Send(msg.PkgPackGet, msg.PackGet{ID: j.Ref.ID, Version: j.Ref.Version, SHA256: j.Ref.SHA256})
	case u.Welcome != nil && u.Welcome.Assets != nil && u.Welcome.Assets.Origin != "":
		a := u.Welcome.Assets
		f := fetch.NewFetcher(s.policy(a))
		blob := fetch.BlobFor(fetch.Origin{Origin: a.Origin, Base: a.Base}, j.Ref)
		s.async(func(ctx context.Context) ([]byte, error) {
			ctx, cancel := context.WithTimeout(ctx, fetch.PackTotal)
			defer cancel()
			return f.Fetch(ctx, blob)
		}, func(raw []byte, err error) {
			if s.closed {
				return
			}
			if err != nil {
				s.packFailed(j, err.Error())
			} else {
				s.packInstall(j, raw, true)
			}
		})
	default:
		s.packFailed(j, "no way to fetch (not inline, no origin)")
	}
}

// packFrame takes the pack transfer messages (the session only notes them).
func (s *Session) packFrame(f frame.Frame) {
	switch f.Package {
	case msg.PkgPackData:
		v, err := msg.Decode(f.Package, f.Payload)
		d, ok := v.(*msg.PackData)
		if err != nil || !ok {
			return
		}
		j := s.jobs[d.SHA256]
		if j == nil || j.inline == nil {
			return
		}
		raw, err := j.inline.Add(s.o.Now(), d)
		if err != nil {
			if s.o.Send != nil {
				_ = s.o.Send(msg.PkgPackCancel, j.inline.Cancel())
			}
			s.packFailed(j, err.Error())
			return
		}
		if raw != nil {
			j.inline = nil
			s.packInstall(j, raw, true)
		}
	case msg.PkgPackFail:
		v, _ := msg.Decode(f.Package, f.Payload)
		if pf, ok := v.(*msg.PackFail); ok {
			if j := s.jobs[pf.SHA256]; j != nil {
				s.packFailed(j, "server: "+pf.Err)
			}
		}
	}
}

// packInstall validates (whole or nothing) and activates a pack whose bytes are verified.
func (s *Session) packInstall(j *Job, raw []byte, store bool) {
	st := s.store.open()
	host := s.o.Host
	if j.Ref.Kind == "theme" {
		s.themeInstall(j, raw, store)
		return
	}
	opt := pack.Options{}
	if u := s.UI(); u.Catalogue != nil {
		opt.Commands = map[string]struct{}{}
		for n := range u.Catalogue {
			opt.Commands[n] = struct{}{}
		}
	}
	p, err := pack.Parse(raw, opt)
	if err != nil {
		st.cache.Remove(host, j.Ref.SHA256)
		s.packFailed(j, err.Error())
		return
	}
	if store {
		_ = st.cache.Put(host, fetch.Meta{ID: j.Ref.ID, Version: j.Ref.Version, Kind: "layout", SHA256: j.Ref.SHA256, Size: len(raw), Fetched: s.o.Now(), Host: host}, raw)
	}
	st.keyring.Accept(host, j.Ref)
	st.save()
	s.packs[j.Ref.ID] = p
	s.texts[j.Ref.ID] = raw
	j.State = "ready"
	s.PackDownloaded(s.o.Now(), j.Ref)
	s.PackAvailable(j.Ref.ID, j.Ref.SHA256, true)
	s.Pump()
	s.emit(Event{Kind: Changed})
}

// themeInstall validates a downloaded theme pack (schema, limits, the render class's floors) and
// keeps it for the connection; a pack without this client's part is not selectable (spec 19.8).
func (s *Session) themeInstall(j *Job, raw []byte, store bool) {
	st := s.store.open()
	host := s.o.Host
	tp, err := theme.Parse(raw)
	if err != nil {
		st.cache.Remove(host, j.Ref.SHA256)
		s.packFailed(j, "theme: "+err.Error())
		return
	}
	if store {
		_ = st.cache.Put(host, fetch.Meta{ID: j.Ref.ID, Version: j.Ref.Version, Kind: "theme", SHA256: j.Ref.SHA256, Size: len(raw), Fetched: s.o.Now(), Host: host}, raw)
	}
	st.keyring.Accept(host, j.Ref)
	st.save()
	if old := s.themes[tp.ID]; old == nil || SemverGT(tp.Version, old.Version) {
		s.themes[tp.ID] = tp
		s.texts[tp.ID] = raw
	}
	s.reg.NoteVerified(tp.ID, tp.Version, tp.Parts)
	j.State = "ready"
	s.PackDownloaded(s.o.Now(), j.Ref)
	s.emit(Event{Kind: Changed})
}

// ---- definitions ----

// holdCachedDefs hands the definitions cached for the host to the session (listed in Cobra.Hello
// defs and applied without a transfer when the server announces the same hash).
func (s *Session) holdCachedDefs() {
	if !s.store.held() {
		return
	}
	st := s.store.open()
	for _, d := range st.cache.RecentDefs(s.o.Host, 16) {
		if raw, _, ok := st.cache.Get(s.o.Host, d.SHA256); ok {
			if err := s.HoldDefinition(raw); err != nil {
				st.cache.Remove(s.o.Host, d.SHA256)
			}
		}
	}
}

// defFetch fetches a definition the server pointed to (Cobra.Defs.Ref; the session already checked
// the url against Welcome.assets.routes). A definition is data: there is no consent question.
func (s *Session) defFetch(b fetch.Blob) {
	var a *msg.Assets
	if w := s.UI().Welcome; w != nil {
		a = w.Assets
	}
	f := fetch.NewFetcher(s.policy(a))
	s.async(func(ctx context.Context) ([]byte, error) {
		ctx, cancel := context.WithTimeout(ctx, fetch.PackTotal)
		defer cancel()
		return f.Fetch(ctx, b)
	}, func(raw []byte, err error) {
		if s.closed {
			return
		}
		if err != nil {
			s.DefinitionFailed(s.o.Now(), err.Error())
		} else {
			_ = s.DefinitionAvailable(s.o.Now(), raw)
		}
		s.Pump()
	})
}

// defApplied caches a verified definition under its own kind and fetches the layout packs it lists.
func (s *Session) defApplied(n sdk.Note) {
	if n.Def != nil && n.DefBytes != nil {
		st := s.store.open()
		host := s.o.Host
		_ = st.cache.Put(host, fetch.Meta{ID: n.Def.ID, Version: n.Def.Version, Kind: fetch.KindDef, SHA256: n.Def.SHA256, Size: len(n.DefBytes), Fetched: s.o.Now(), Host: host}, n.DefBytes)
	}
	s.defPacks()
}

// defPacks asks for every layout pack of the definition that is announced and not held, when the
// active layout is a "by:" lookup (its screen is in one of them).
func (s *Session) defPacks() {
	u := s.UI()
	if !u.V2 || u.Definition == nil || !strings.HasPrefix(u.CtxLayout, "by:") {
		return
	}
	for _, lp := range u.Definition.Layouts {
		if s.packs[lp.ID] == nil {
			s.WantPack(lp.ID)
		}
	}
	s.Pump()
}

// ---- semver ----

func semverParts(v string) (nums [3]int, pre []string) {
	core, rest, _ := strings.Cut(v, "-")
	for i, x := range strings.SplitN(core, ".", 3) {
		n, _ := strconv.Atoi(x)
		nums[i] = n
	}
	if rest != "" {
		pre = strings.Split(rest, ".")
	}
	return
}

// SemverGT reports a > b by semver 2.0 precedence (spec 19.10): numeric major.minor.patch, a
// pre-release below its release, identifiers left to right (numeric below alphanumeric).
func SemverGT(a, b string) bool {
	an, ap := semverParts(a)
	bn, bp := semverParts(b)
	for i := range an {
		if an[i] != bn[i] {
			return an[i] > bn[i]
		}
	}
	switch {
	case len(ap) == 0 && len(bp) == 0:
		return false
	case len(ap) == 0:
		return true
	case len(bp) == 0:
		return false
	}
	for i := 0; i < len(ap) && i < len(bp); i++ {
		x, ex := strconv.Atoi(ap[i])
		y, ey := strconv.Atoi(bp[i])
		switch {
		case ex == nil && ey == nil && x != y:
			return x > y
		case ex == nil && ey != nil:
			return false
		case ex != nil && ey == nil:
			return true
		case ex != nil && ey != nil && ap[i] != bp[i]:
			return ap[i] > bp[i]
		}
	}
	return len(ap) > len(bp)
}
