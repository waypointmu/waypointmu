// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// Packages a game delivers (gmcpkg document 07 and part V section 4B; GMCP+ SPEC.3 3.3.9),
// and calls into a running package's exported functions.

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/waypointmu/gmcpkg"
	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/perm"
)

// The outcomes of GNext.Package.State. The first three are the client's report of a package it was
// offered. OfferStored is a server's: it has checked and kept an upload (SPEC.3 3.3.14, ADR 0015). A
// client never sends it, and a message that carries it is read, not an offer's outcome.
const (
	OfferRunning = "running"
	OfferRefused = "refused"
	OfferFailed  = "failed"
	OfferStored  = "stored"
)

// ClientOutcome reports whether state is one a client may send in GNext.Package.State: running,
// refused or failed. "stored" is only ever a server's.
func ClientOutcome(state string) bool {
	return state == OfferRunning || state == OfferRefused || state == OfferFailed
}

// ServerOutcome reports whether state is one a server may send in GNext.Package.State: "stored".
func ServerOutcome(state string) bool { return state == OfferStored }

// OfferResult is what became of one offered package (State is a client outcome).
type OfferResult struct {
	ID, Version string
	State       string // OfferRunning, OfferRefused or OfferFailed
	Reason      string // a reason code: denied, missing_feature, missing_dependency, ...
	Detail      string // for the player or the log
	// Line, when set, is what the player is told, as it is: one line for several results.
	Line string
	// Loaded is the installed package when State is OfferRunning, or when its code failed but
	// its data is there.
	Loaded *gmcpkg.Loaded
	// Retry is set when the download failed or was called off: asking again may succeed.
	Retry bool
}

// QuestionTrustGame is the Consent.Question of "may this game's packages run their code".
const QuestionTrustGame = "trust-game"

type offerPlan struct {
	p    *gmcpkg.Pending
	have []gmcpkg.Offer // installed already
	want []gmcpkg.Offer
}

// InstallOffers installs and starts what a connected game offers for a world. origin is the
// host:port actually connected to, never anything the game says. A release already installed
// is only started; anything new is shown to the player (asker nil: the manager's), unless the
// game signed all of it and Options.AutoInstallSigned says so (offers_signed.go), or the
// policy is PushAutomatic and it needs no more than data. PushNever refuses everything. done
// runs on the loop, once, with one result per offer.
func (m *Manager) InstallOffers(world, origin string, connRelayed bool, offers []gmcpkg.Offer, policy perm.PushPolicy, asker Asker, done func([]OfferResult)) {
	refuse := func(list []gmcpkg.Offer, state, reason, detail string) []OfferResult {
		var out []OfferResult
		for _, o := range list {
			out = append(out, OfferResult{ID: o.ID, Version: o.Version, State: state, Reason: reason, Detail: detail})
		}
		return out
	}
	if len(offers) > 64 {
		offers = offers[:64]
	}
	if m.o.Record != nil {
		reply := done
		done = func(res []OfferResult) {
			for _, r := range res {
				m.record(world, r.State != OfferRunning, "offer %s %s: %s %s %s", r.ID, r.Version, r.State, r.Reason, r.Detail)
			}
			reply(res)
		}
	}
	// a game cannot offer a package that is part of the app
	var managed []OfferResult
	offers = slices.DeleteFunc(slices.Clone(offers), func(o gmcpkg.Offer) bool {
		if !m.IsManaged(o.ID) {
			return false
		}
		managed = append(managed, OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: "denied", Detail: "managed by the app"})
		return true
	})
	if len(managed) > 0 {
		inner := done
		done = func(res []OfferResult) { inner(append(managed, res...)) }
	}
	if policy == perm.PushNever {
		done(refuse(offers, OfferRefused, "denied", "this world does not take the game's packages"))
		return
	}
	g, err := m.Std()
	if err != nil {
		done(refuse(offers, OfferFailed, "not_implemented", err.Error()))
		return
	}
	var plan offerPlan
	var results []OfferResult
	for _, o := range offers {
		r, ok := m.stdGet(world, o.ID)
		// Without asking only what the player already uses here: this game's own installed
		// release, or a library package switched on in this world. A game cannot switch on
		// anything else by naming it.
		mine := r.World == world && world != "" && r.Origin == "game:"+origin
		using := r.World == "" && r.ActiveIn(world)
		// Nothing to ask when the player already has this release, or one the game offers an older version of
		// (the game re-offers what it had; that is not an update). A declined release is not asked again.
		switch {
		case ok && o.Manifest != "" && (mine || using) && (r.Manifest == o.Manifest || gmcpkg.Newer(r.Version, o.Version)):
			results = append(results, m.startOffered(world, o))
		case m.autoSigned(world) && m.playerSaidNo(world, origin, o.ID):
			// what the player removed, switched off or declined is left alone, and holds nothing else up
			results = append(results, OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: "denied", Detail: "you removed, switched off or declined it"})
		case stdDeclined(m.index(world), origin, o):
			results = append(results, OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: "denied", Detail: "declined"})
		default:
			plan.want = append(plan.want, o)
		}
	}
	// Outside developer mode a plain http address is never fetched: one line says so for them
	// all, not one for each.
	if !m.Developer() {
		plain := 0
		plan.want = slices.DeleteFunc(plan.want, func(o gmcpkg.Offer) bool {
			u, err := url.Parse(o.URL)
			if o.Data != nil || err != nil || u.Scheme != "http" {
				return false
			}
			r := OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: "denied"}
			if plain == 0 {
				r.Line = "% The game's packages were" + " " + OfferRefused + ": their address is not an https address. Plain http needs developer mode (/package developer on)."
			}
			plain++
			results = append(results, r)
			return true
		})
	}
	if len(plan.want) == 0 {
		done(results)
		return
	}
	key := "\x00offers\x00" + world
	if m.busy[key] {
		done(append(results, refuse(plan.want, OfferRefused, "denied", "the game's packages are already being asked about")...))
		return
	}
	m.busy[key] = true
	var j *job // nil until there is something to download
	finish := func(more []OfferResult) {
		m.progress(world, "")
		delete(m.busy, key)
		j.end(more)
		done(append(results, more...))
	}
	developer := m.Developer()
	_, _, _, relayed := ParseRelayWorld(world)
	var relay RelayFetch
	if relayed && m.OfferFetch != nil {
		relay = m.OfferFetch(world) // on the loop; the fetch itself runs off it
	}
	auto := m.autoSigned(world)
	var fallback *Fallback
	if !relayed && m.o.RelayFallback != nil {
		fallback = m.o.RelayFallback(world) // on the loop; the fetch itself runs off it
	}
	var plain bool // something was fetched over http (loopback.go, relayfetch.go)
	var failed []error
	// what has been downloaded is kept: the set is checked again after a question, not fetched again
	var fetched []gmcpkg.Offer
	var prepare func(askedTrust bool)
	prepare = func(askedTrust bool) {
		if fetched == nil {
			m.progress(world, fmt.Sprintf("Fetching %d packages from %s…", len(plan.want), origin))
		}
		run(m, func(context.Context) (*gmcpkg.Pending, error) {
			ctx := j.context()
			offers, used := fetched, plain
			var errs []error
			if offers == nil {
				client := offerClient(m.o.Std.HTTP)
				set := []wanted(nil)
				offers = plan.want
				if relayed {
					offers, set, errs = setRelayed(developer, client, origin, relay, offers)
				} else {
					set = setHere(developer, client, origin, fallback, offers)
				}
				var res got
				offers, res = download(j, offers, set)
				errs = append(errs, res.failed...)
				used = res.plain
				if ctx.Err() != nil || res.stopped != "" {
					failed = errs
					return nil, errStopped
				}
				fetched = offers
			} else if ctx.Err() != nil {
				return nil, errStopped
			}
			j.stage(TransferChecking, "Checking packages…")
			// a server that stops answering during the check is not waited for past this
			ctx, cancel := context.WithTimeout(ctx, checkWithin)
			defer cancel()
			// the libraries an offered package asks for come from the configured repository, as
			// for any install; without it the offer is still taken as far as it goes
			if err := m.connectRepository(ctx); err != nil {
				errs = append(errs, err)
			}
			plain, failed = used, errs
			// a relayed world's game address is the one the relay recorded and connected to (its world key, from the
			// relay's own world book), never the relay's address and never anything the game says
			// through a relay that records no game address the origin is "": a game-bound release then refuses (update
			// the relay); it must never fall back to the relay's own address
			gameAddr := origin
			_, _, _, isRelayWorld := ParseRelayWorld(world)
			if isRelayWorld || connRelayed {
				gameAddr = ""
				if h, port, _, ok := ParseRelayWorld(world); ok {
					gameAddr = net.JoinHostPort(h, strconv.Itoa(port))
				}
			}
			return g.PrepareOffersVia(ctx, world, gameAddr, connRelayed || relayed, offers)
		},
			func(p *gmcpkg.Pending, err error) {
				m.progress(world, "") // a question or the install that follows says what is next
				for _, e := range failed {
					m.record(world, true, "download: %v", e)
					m.logf(world, "%% %v", e)
				}
				if j.cancelled() || errors.Is(err, errStopped) {
					why, state := "the download was cancelled", OfferRefused
					if !j.cancelled() {
						why, state = "the download timed out", OfferFailed
						m.logf(world, "%% The game's packages were not downloaded: the server timed out twice in a row.")
					}
					finish(refuse(plan.want, state, "denied", why))
					return
				}
				if err != nil {
					j.fail("they could not be checked")
					if auto {
						m.logf(world, "%% The game's packages were not installed: %v", err)
					}
					finish(refuse(plan.want, OfferRefused, "denied", err.Error()))
					return
				}
				trust := slices.IndexFunc(p.Plan.Changes, func(c gmcpkg.Change) bool { return c.CanTrustGame != "" && c.HasCode })
				if trust >= 0 && !askedTrust {
					// a separate question: installing never grants trust by itself
					c := Consent{World: world, Kind: KindStd, Name: p.Plan.Changes[trust].ID, Offer: true, Question: QuestionTrustGame,
						Title: fmt.Sprintf("Let the packages %s delivers run their code?", origin),
						Lines: []string{"The game's packages run sandboxed, in this world.", "No leaves their layouts and data, without their scripts."},
						Yes:   "trust this game's packages", No: "no scripts"}
					// the player is told who vouches for each release (L4): "vouched by game:host:port"
					for _, ch := range p.Plan.Changes {
						if ch.Vouch != "" {
							c.Lines = append(c.Lines, ch.ID+" "+ch.Version+": "+ch.Vouch)
						}
					}
					if why := m.whyAsk(world, origin, p.Plan.Changes); auto && why != "" {
						c.Lines = append([]string{"You are asked because " + why + "."}, c.Lines...)
					}
					if plain {
						c.Lines = append(c.Lines, plainNote(world))
					}
					j.stage(TransferWaiting, "Waiting for your answer…")
					m.record(world, false, "asked: may the packages of %s run code", origin)
					m.askerFor(asker).Confirm(c, func(yes bool) {
						m.record(world, false, "answered: run code %t", yes)
						if yes {
							if err := g.TrustGame(origin, true); err != nil {
								m.logf(world, "%% %v", err)
							}
						}
						j.stage(TransferChecking, "Checking packages…")
						prepare(true)
					})
					return
				}
				m.commitOffers(world, origin, p, plan.want, policy, asker, plain, auto, j, finish)
			})
	}
	j = m.newJob(world, plan.want)
	m.askCertificates(j, world, origin, relayed, plan.want, asker, func(keep []gmcpkg.Offer, refused []OfferResult) {
		plan.want = keep
		results = append(results, refused...)
		if len(plan.want) == 0 {
			finish(nil)
			return
		}
		if auto {
			m.logf(world, "%s", downloadLine(origin, plan.want))
		}
		if j.cancelled() {
			finish(refuse(plan.want, OfferRefused, "denied", "the download was cancelled"))
			return
		}
		prepare(false)
	})
}

var errStopped = errors.New("the download was given up")

// checkWithin bounds the check of a set, which may read the package repository for what it needs.
const checkWithin = 5 * time.Minute

func (m *Manager) commitOffers(world, origin string, p *gmcpkg.Pending, offers []gmcpkg.Offer, policy perm.PushPolicy, asker Asker, plain, auto bool, j *job, done func([]OfferResult)) {
	var results []OfferResult
	refused := map[string]bool{}
	for _, c := range p.Plan.Changes {
		if m.o.Record != nil {
			signature := "approved by this game's certificate"
			switch {
			case c.Action == gmcpkg.ActionRefused:
				signature = "not looked at"
			case c.GameSigned:
			case c.ListProblem != "":
				signature = "not checked: " + c.ListProblem
			case c.Signer == "":
				signature = "not signed"
			default:
				signature = "signed, not approved by a current certificate of this game"
			}
			m.record(world, c.Error != "", "checked %s %s (%s): %s %s", c.ID, c.Version, c.Action, signature, c.Error)
		}
		if c.Action == gmcpkg.ActionRefused {
			refused[c.ID] = true
			reason := "denied"
			switch {
			case strings.Contains(c.Error, "needs "):
				reason = "missing_dependency"
			case c.Code != "":
				reason = "missing_feature"
			}
			results = append(results, OfferResult{ID: c.ID, Version: c.Version, State: OfferRefused, Reason: reason, Detail: c.Error})
		}
	}
	var pending []gmcpkg.Offer
	for _, o := range offers {
		if !refused[o.ID] {
			pending = append(pending, o)
		}
	}
	decline := func(reason, detail string) {
		for _, o := range pending {
			results = append(results, OfferResult{ID: o.ID, Version: o.Version, State: OfferRefused, Reason: reason, Detail: detail})
		}
		done(results)
	}
	if len(p.Plan.Changes) == 0 { // the world has these very releases already
		for _, o := range pending {
			results = append(results, m.startOffered(world, o))
		}
		done(results)
		return
	}
	i := slices.IndexFunc(p.Plan.Changes, func(c gmcpkg.Change) bool { return !c.Dependency && c.Action != gmcpkg.ActionRefused })
	if i < 0 {
		if auto {
			for _, c := range p.Plan.Changes {
				m.logf(world, "%% %s was not installed: %s", c.ID, c.Error)
			}
		}
		j.fail("the packages were refused")
		decline("denied", "nothing can be installed")
		return
	}
	signed := false // installing on the game's signature, with no question
	commit := func() {
		approve := gmcpkg.Approval{Grant: map[string][]string{}}
		for _, c := range p.Plan.Changes {
			if c.NeedsRun {
				approve.Run = append(approve.Run, c.ID)
			}
			for _, ask := range c.Permissions {
				// on the game's signature everything the package declares inside the sandbox is allowed
				if signed || ask.Name == "send" || ask.Name == "lines" {
					approve.Grant[c.ID] = append(approve.Grant[c.ID], ask.Name)
				}
			}
			m.stdStop(world, c.ID, false)
		}
		// Putting the files in place and checking them is disk work: it runs off the loop, and the
		// loop only switches the packages on afterwards.
		g, _ := m.Std()
		j.stage(TransferInstalling, "Installing packages…")
		m.progress(world, "Installing packages…")
		p.Progress = func(n, total int, id string) {
			m.progress(world, fmt.Sprintf("Installing %s %d/%d…", id, n, total))
		}
		run(m, func(ctx context.Context) (struct{}, error) {
			if err := m.withheld(p.Plan.Changes); err != nil {
				return struct{}{}, err
			}
			_, err := p.Commit(approve)
			if err == nil && g != nil {
				m.progress(world, "Checking packages…")
				g.Warm()
			}
			return struct{}{}, err
		}, func(_ struct{}, err error) {
			m.stdChanged()
			if err != nil {
				if auto {
					m.logf(world, "%% The game's packages were not installed: %v", err)
				}
				j.fail("they could not be installed")
				decline("denied", err.Error())
				return
			}
			if signed {
				m.logf(world, "%s", installedLine(origin, p.Plan.Changes))
			}
			m.progress(world, "Starting packages…")
			for _, o := range pending {
				r := m.startOffered(world, o)
				if signed && r.State != OfferRunning {
					m.logf(world, "%% %s was not started: %s", r.ID, r.Detail)
				}
				results = append(results, r)
			}
			m.libraryChanged()
			j.installed()
			done(results)
		})
	}
	main := p.Plan.Changes[i]
	needs := slices.ContainsFunc(p.Plan.Changes, func(c gmcpkg.Change) bool {
		return c.NeedsRun || c.HasCode && c.Trust.RunsCode() || len(c.Permissions) > 0 || c.Takeover != nil ||
			len(c.UsesCodeOf) > 0
	})
	why := "installing this game's signed packages automatically is turned off"
	if auto {
		why = m.whyAsk(world, origin, p.Plan.Changes)
		if why == "" {
			// the certificate and signature vouch for the bytes, however they travelled
			signed = true
			m.record(world, false, "installing on the game's signature, without a question")
			for _, c := range p.Plan.Changes {
				if c.Action == gmcpkg.ActionRefused {
					m.logf(world, "%% %s was not installed: %s", c.ID, c.Error)
				}
			}
			commit()
			return
		}
		m.logf(world, "%% The game's packages need your yes: %s.", why)
	}
	if !plain && (policy == perm.PushAutomatic && !needs || scanAnswers(p.Plan)) {
		if scanAnswers(p.Plan) {
			for _, c := range p.Plan.Changes {
				m.logf(world, "%% Installing %s %s from %s without asking: %s, signed with key %.16s.", c.ID, c.Version, origin, c.Scan, c.Signer)
			}
		}
		commit()
		return
	}
	con := m.stdConsentText(Request{World: world}, stdPlan{p: p}, main, "game:"+origin)
	con.Offer = true
	con.Lines = append([]string{"You are asked because " + why + "."}, con.Lines...)
	if plain {
		con.Lines = append(con.Lines, plainNote(world))
	}
	// every package a Yes installs is named here, not only the first: the player confirms what is written
	var total int64
	for _, c := range p.Plan.Changes {
		if c.Dependency || c.Action == gmcpkg.ActionRefused {
			continue
		}
		total += int64(c.Download)
		con.Lines = append(con.Lines, "Package: "+c.ID+" "+c.Version)
	}
	if n := len(con.Lines); n > 0 {
		con.Lines = append(con.Lines, fmt.Sprintf("Total download: %d KiB", (total+1023)/1024))
	}
	j.stage(TransferWaiting, "Waiting for your answer…")
	m.record(world, false, "asked to install, because %s", why)
	m.askerFor(asker).Confirm(con, func(yes bool) {
		m.record(world, false, "answered: install %t", yes)
		if !yes {
			rememberStdDeclines(m.index(world), origin, pending)
			_ = m.save(world)
			decline("denied", "declined")
			return
		}
		m.forgetStdDeclines(world, origin, p.Plan.Changes)
		commit()
	})
}

// stdDeclineKey names a game's release the player declined: the game, the package and its version.
func stdDeclineKey(origin string, o gmcpkg.Offer) string {
	return "std\x00" + origin + "\x00" + o.ID + "\x00" + o.Version
}

func stdDeclined(ix *worldIndex, origin string, o gmcpkg.Offer) bool {
	return slices.Contains(ix.Declined, stdDeclineKey(origin, o))
}

func rememberStdDeclines(ix *worldIndex, origin string, offers []gmcpkg.Offer) {
	for _, o := range offers {
		if k := stdDeclineKey(origin, o); !slices.Contains(ix.Declined, k) {
			ix.Declined = append(ix.Declined, k)
		}
	}
}

func plainNote(world string) string {
	if _, _, _, relayed := ParseRelayWorld(world); relayed {
		return RelayNote
	}
	return HTTPNote
}

// startOffered switches on and starts an installed release for a world.
func (m *Manager) startOffered(world string, o gmcpkg.Offer) OfferResult {
	res := OfferResult{ID: o.ID, Version: o.Version, State: OfferRunning}
	fail := func(state, reason string, err error) OfferResult {
		res.State, res.Reason, res.Detail = state, reason, err.Error()
		return res
	}
	g, err := m.Std()
	if err != nil {
		return fail(OfferFailed, "not_implemented", err)
	}
	r, ok := m.stdGet(world, o.ID)
	if !ok {
		return fail(OfferFailed, "missing_dependency", errors.New("it is not installed"))
	}
	if a := r.Worlds[world]; r.Disabled || a.Active != nil && !*a.Active {
		return fail(OfferRefused, "denied", errors.New("you switched it off"))
	}
	loaded, err := g.Load(world, o.ID)
	if err != nil {
		return fail(OfferFailed, "missing_dependency", err)
	}
	res.Loaded = &loaded
	if r.Kind == "world" && r.World == "" && r.Worlds[world].Active == nil {
		if err := m.stdChoose(o.ID, world, yes(), ""); err != nil {
			return fail(OfferFailed, "not_implemented", err)
		}
	}
	if !loaded.RunsCode || r.Entry == nil {
		res.Detail = loaded.Why // its layouts and data work without its code
		return res
	}
	if err := m.stdStart(world, o.ID, nil); err != nil {
		return fail(OfferFailed, "script_error", err)
	}
	return res
}

// ErrNoExport is returned by CallExport for a function the entry does not export.
var ErrNoExport = errors.New("the package exports no such function")

// ErrNotRunning is returned by CallExport while the package's code does not run (yet).
var ErrNotRunning = errors.New("the package's code is not running")

// Exporter is a Target that can call a function a running package's entry exports, as GMCP+
// layouts name them.
type Exporter interface {
	CallExport(world, id, name string, args []any) (any, error)
}

// CallExport calls an exported function of a package running in a world.
func (m *Manager) CallExport(world, id, name string, args []any) (any, error) {
	var t Target
	switch m.stdLoaded[stdRunKey(world, id)] {
	case "lua":
		t = m.target(world)
	case "js":
		t = m.jsTarget(world)
	}
	e, ok := t.(Exporter)
	if !ok {
		return nil, ErrNotRunning
	}
	return e.CallExport(world, id, name, args)
}

// Presented lists the installed packages a world presents as GMCP+ packages: world packages
// switched on there, and the skins it can use. The answer is kept until what is installed
// changes; it is not kept while a developer's linked folder or a broken package is among them,
// which can change without that.
func (m *Manager) Presented(world string) []gmcpkg.Loaded {
	if l, ok := m.cache().presented[world]; ok {
		return slices.Clone(l)
	}
	keep := true
	g, err := m.Std()
	if err != nil {
		return nil
	}
	var out []gmcpkg.Loaded
	for _, r := range m.stdRecords() {
		if r.Disabled || r.World != "" && r.World != world {
			continue
		}
		if r.Kind != "skin" && !(stdListed(r, world) && r.ActiveIn(world)) {
			continue
		}
		keep = keep && r.Linked == ""
		l, err := g.Load(world, r.ID)
		if err != nil {
			keep = false
			continue
		}
		if IsGMCPPlus(l.Manifest) {
			out = append(out, l)
		}
	}
	// a package installed only because one presented here requires it, and is linked to it
	for i := 0; i < len(out); i++ {
		if out[i].Manifest.Kind != "world" {
			continue
		}
		for _, dep := range m.linkedDeps(world, out[i].Manifest.ID) {
			if slices.ContainsFunc(out, func(l gmcpkg.Loaded) bool { return l.Manifest.ID == dep }) {
				continue
			}
			if l, err := g.Load(world, dep); err == nil && IsGMCPPlus(l.Manifest) {
				out = append(out, l)
			}
		}
	}
	if keep {
		m.cache().presented[world] = slices.Clone(out)
	}
	return out
}

// IsGMCPPlus reports whether a package may be presented as a GMCP+ package: it has the
// gmcp-plus profile and a gnext target (SPEC.3 3.3.1).
func IsGMCPPlus(man gmcpkg.Manifest) bool {
	_, ok := man.Profiles[gmcpplus.Profile]
	return ok && slices.ContainsFunc(man.Targets, func(t gmcpkg.Target) bool { return t.Platform == "gnext" })
}

// SwitchOffered switches a package a game delivered for a world on or off; off, a later offer
// of it is refused.
func (m *Manager) SwitchOffered(world, id string, on bool) error {
	g, err := m.Std()
	if err != nil {
		return err
	}
	r, ok := m.stdGet(world, id)
	if !ok || r.World != world || world == "" {
		return fmt.Errorf("%s is not a package this game delivered", id)
	}
	a := r.Worlds[world]
	a.Active = &on
	if !on {
		m.stdStop(world, id, false)
	}
	defer m.stdChanged()
	return g.Activate(world, id, world, a)
}

// scanAnswers reports that a passing scan answers for every change of a game's offer (gmcpkg's Path.Asks: the game's
// own world package, needing no more than such a package has anyway), so the player is not asked.
func scanAnswers(plan gmcpkg.Plan) bool {
	for _, c := range plan.Changes {
		if !c.ScanAnswers || c.NeedsRun || len(c.Permissions) > 0 || c.Takeover != nil || len(c.UsesCodeOf) > 0 || len(c.ReadsDataOf) > 0 {
			return false
		}
	}
	return len(plan.Changes) > 0
}
