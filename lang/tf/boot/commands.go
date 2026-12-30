// SPDX-License-Identifier: GPL-3.0-or-later

package boot

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/waypointmu/waypointmu/ledger"
	"github.com/waypointmu/waypointmu/pkg"
	"github.com/waypointmu/waypointmu/tfe"
)

func (b *Boot) register() {
	cmd := func(name string, f func(args string)) {
		b.in.RegisterCommand(name, func(_ *tfe.Interp, args string) tfe.Value {
			f(strings.TrimSpace(args))
			return tfe.Int(1)
		})
	}
	cmd("lib", b.cmdLib)
	cmd("wpask", b.cmdAsk)
	cmd("wpstate", b.cmdState)
	cmd("wpmu_boot", b.cmdBoot)
	cmd("ext", b.cmdExt)

	str := func(name string, f func(a []string) string) {
		b.in.RegisterFunction(name, func(_ *tfe.Interp, a []tfe.Value) (tfe.Value, error) {
			args := make([]string, len(a))
			for i, v := range a {
				args[i] = v.String()
			}
			b.refresh()
			return tfe.Str(f(args)), nil
		})
	}
	arg := func(a []string) string {
		if len(a) == 0 {
			return ""
		}
		return a[0]
	}
	str("lib_needs", func([]string) string {
		var p []string
		for _, n := range b.cfg.Needs {
			p = append(p, n.ID)
		}
		return strings.Join(p, " ")
	})
	str("lib_missing", func([]string) string { return ids(b.missing()) })
	str("lib_state", func(a []string) string { return b.state(arg(a)) })
	str("lib_dir", func(a []string) string {
		d, _, _ := b.h.Locate(arg(a))
		return slash(d)
	})
	str("lib_version", func(a []string) string { return b.installed(arg(a)) })
	str("lib_decision", func(a []string) string { return b.decision(arg(a)) })
	str("lib_autoupdate", func(a []string) string { return b.autoUpdate(arg(a)) })
	b.in.RegisterFunction("lib_check_due", func(_ *tfe.Interp, _ []tfe.Value) (tfe.Value, error) {
		if b.checkDue() {
			return tfe.Int(1), nil
		}
		return tfe.Int(0), nil
	})
}

func slash(p string) string { return strings.ReplaceAll(p, `\`, "/") }

// opts splits leading -x options (-c<macro>, -d<y|n>, -t<title>, -f, -a, -s) from the words.
func opts(args string) (map[byte]string, []string) {
	o := map[byte]string{}
	words := strings.Fields(args)
	for len(words) > 0 && strings.HasPrefix(words[0], "-") && len(words[0]) > 1 {
		w := words[0]
		words = words[1:]
		if w == "--" {
			break
		}
		o[w[1]] = w[2:]
	}
	return o, words
}

// ---- /lib ----

const libUsage = "% Usage: /lib [list|status] | offer|install [-c<macro>] <id>...|missing | check [-f] [-c<macro>] | update [-a] [-c<macro>] [<id>...] | decide <id> installed|declined|ask | autoupdate [<id>] ask|on|off"

func (b *Boot) cmdLib(args string) {
	b.refresh()
	sub, rest, _ := strings.Cut(args, " ")
	o, words := opts(rest)
	macro := o['c']
	switch sub {
	case "", "list", "status":
		b.list()
	case "offer", "install":
		needs, bad := b.needsFor(words)
		if len(bad) > 0 {
			b.h.Echo("% /lib: not a library this client uses: " + strings.Join(bad, " ") + " (/lib list)")
			b.callback(macro, "failed")
			return
		}
		if sub == "offer" {
			b.offer(needs, macro)
			return
		}
		if len(needs) == 0 {
			b.h.Echo("% Every library is installed.")
			b.callback(macro, "none")
			return
		}
		b.installNeeds(needs, macro)
	case "check":
		b.check(hasOpt(rest, "-f"), macro)
	case "update":
		b.update(hasOpt(rest, "-a"), words, macro)
	case "decide":
		if len(words) != 2 || !oneOf(words[1], ledger.Installed, ledger.Declined, ledger.Ask) {
			b.h.Echo("% Usage: /lib decide <id> installed|declined|ask")
			return
		}
		if _, ok := b.need(words[0]); !ok {
			b.h.Echo("% /lib: not a library this client uses: " + words[0])
			return
		}
		d := words[1]
		b.setLib(words[0], func(l *ledger.Lib) {
			l.Decision, l.DeclinedRange = d, ""
			if d == ledger.Ask {
				l.Decision, l.Skip = "", ""
			}
		})
		b.h.Echo("% " + words[0] + ": " + d + ".")
	case "autoupdate":
		var id, v string
		switch len(words) {
		case 1:
			v = words[0]
		case 2:
			id, v = words[0], words[1]
		}
		if !oneOf(v, ledger.UpdateAsk, ledger.UpdateOn, ledger.UpdateOff) {
			b.h.Echo("% Usage: /lib autoupdate [<id>] ask|on|off")
			return
		}
		if id == "" {
			if err := b.led.Set(ledger.Shared, []string{"libDefaults", "autoUpdate"}, v); err != nil {
				b.h.Echo("% " + err.Error())
			}
			b.led.Changed()
			b.loadVars()
			b.h.Echo("% Library updates by default: " + v + ".")
			return
		}
		if _, ok := b.need(id); !ok {
			b.h.Echo("% /lib: not a library this client uses: " + id)
			return
		}
		b.setLib(id, func(l *ledger.Lib) { l.AutoUpdate = v })
		b.h.Echo("% " + id + " updates: " + v + ".")
	default:
		b.h.Echo(libUsage)
	}
}

// installNeeds is /lib install: resolve and install without asking (typing it is the consent).
func (b *Boot) installNeeds(needs []pkg.Need, macro string) {
	boot := !b.finished
	b.begin()
	names := ids(needs)
	b.h.Echo("% Looking up " + names + " in the library repository...")
	var miss []pkg.Missing
	var err error
	b.h.Background(func(ctx context.Context) {
		ctx, cancel := context.WithTimeout(ctx, b.cfg.Timeout)
		defer cancel()
		miss, err = b.cfg.Source.Resolve(ctx, needs)
	}, func() {
		if err != nil {
			b.h.Echo("% Cannot reach the library repository: " + err.Error())
			b.end(boot, macro, "offline "+names)
			return
		}
		if len(miss) == 0 {
			b.h.Echo("% Every library is installed.")
			b.end(boot, macro, "none")
			return
		}
		b.install(miss, func(result string) { b.end(boot, macro, result+" "+names) })
	})
}

func hasOpt(args, opt string) bool {
	for _, w := range strings.Fields(args) {
		if !strings.HasPrefix(w, "-") {
			return false
		}
		if w == opt {
			return true
		}
	}
	return false
}

func oneOf(s string, set ...string) bool {
	for _, x := range set {
		if s == x {
			return true
		}
	}
	return false
}

// list is /lib list: each library, its range, what is installed and where, and the decisions.
func (b *Boot) list() {
	b.h.Echo(fmt.Sprintf("%% %-11s %-9s %-9s %-9s %-10s %s", "library", "range", "installed", "decision", "updates", "folder"))
	for _, n := range b.cfg.Needs {
		dir, _, ok := b.h.Locate(n.ID)
		ver := b.installed(n.ID)
		st := b.state(n.ID)
		where := slash(dir)
		if !ok {
			where = "(" + st + ")"
			if n.OnDemand {
				where = "(" + st + "; offered when first needed)"
			}
		}
		if ver == "" {
			ver = "-"
		}
		up := b.autoUpdate(n.ID)
		if l := b.in.Var(libVar(n.ID, "latest")); l != "" && newer(l, b.installed(n.ID)) {
			up += ", " + l + " out"
		}
		b.h.Echo(fmt.Sprintf("%% %-11s %-9s %-9s %-9s %-10s %s", n.ID, n.Range, ver, b.decision(n.ID), up, where))
	}
	b.h.Echo("% Start mode: " + b.mode.String() + ". Decisions are kept in " + b.name(b.led.Path()) + ".")
}

// ---- /wpask ----

func (b *Boot) cmdAsk(args string) {
	o, words := opts(args)
	text := strings.Join(words, " ")
	if text == "" {
		b.h.Echo("% Usage: /wpask [-c<macro>] [-d<y|n>] [-t<title>] <question>")
		return
	}
	def := strings.HasPrefix(strings.ToLower(o['d']), "y")
	title := strings.ReplaceAll(o['t'], "_", " ")
	if title == "" {
		title = "Question"
	}
	macro := o['c']
	boot := !b.finished
	b.begin()
	b.ask(Question{Title: title, Text: text, Default: def}, func(yes bool) {
		a := "n"
		if yes {
			a = "y"
		}
		b.end(boot, macro, a)
	})
}

// ---- /wpstate ----

func (b *Boot) cmdState(args string) {
	b.refresh()
	sub, rest, _ := strings.Cut(args, " ")
	o, words := opts(rest)
	section := b.cfg.Front
	if _, ok := o['s']; ok {
		section = ledger.Shared
	}
	path := func(p string) []string { return strings.Split(p, ".") }
	switch sub {
	case "", "list":
		for _, v := range b.led.Vars(b.cfg.Front) {
			cur := b.in.Var(v.Name)
			note := ""
			if cur != v.Value {
				note = "  (this session: " + cur + ")"
			}
			b.h.Echo(fmt.Sprintf("%% %s = %s  [%s]%s", v.Name, v.Value, v.Section, note))
		}
		b.h.Echo("% " + b.led.Path())
	case "load": // cairn-gtf asks for the saved state as %wpstate_* (spec 50)
		b.loadVars()
	case "get":
		if len(words) != 1 {
			b.h.Echo("% Usage: /wpstate get [-s] <path>")
			return
		}
		v, ok := b.led.Get(section, path(words[0])...)
		if !ok {
			b.h.Echo("% " + section + "." + words[0] + " is not set")
			return
		}
		js, _ := json.Marshal(v)
		b.h.Echo("% " + section + "." + words[0] + " = " + string(js))
	case "set":
		if len(words) < 2 {
			b.h.Echo("% Usage: /wpstate set [-s] <path> <value>")
			return
		}
		if err := b.led.Set(section, path(words[0]), ledger.Value(strings.Join(words[1:], " "))); err != nil {
			b.h.Echo("% " + err.Error())
			return
		}
		b.led.Changed()
		b.loadVars()
	case "unset":
		if len(words) != 1 {
			b.h.Echo("% Usage: /wpstate unset [-s] <path>")
			return
		}
		if err := b.led.Set(section, path(words[0]), nil); err != nil {
			b.h.Echo("% " + err.Error())
			return
		}
		b.led.Changed()
		b.loadVars()
	default:
		b.h.Echo("% Usage: /wpstate [list] | get|set|unset [-s] <path> [<value>]")
	}
}

// ---- /wpmu_boot and /ext ----

func (b *Boot) cmdBoot(args string) {
	switch args {
	case StepWorlds, StepStartup, StepRestore, StepDone:
		if b.mode.Safe && args != StepWorlds {
			return
		}
		b.step(args)
	case "status":
		var ran []string
		for _, s := range []string{StepTFLib, StepWorlds, StepStartup, StepActivate, StepRestore, StepDone} {
			if b.steps[s] {
				ran = append(ran, s)
			}
		}
		b.h.Echo(fmt.Sprintf("%% Start mode %s; entry point %q; steps run: %s; pending: %d.", b.mode.String(), b.entry, strings.Join(ran, " "), b.pending))
	default:
		b.h.Echo("% Usage: /wpmu_boot worlds|startup|restore|done|status")
	}
}

// cmdExt is /ext. Only activate-enabled exists yet; the other /ext commands of docs/design/06
// are /extensions today.
func (b *Boot) cmdExt(args string) {
	switch args {
	case "activate-enabled":
		if b.mode.Safe {
			return
		}
		b.step(StepActivate)
	default:
		b.h.Echo("% Usage: /ext activate-enabled (extensions are listed and switched with /extensions)")
	}
}

// ---- migration ----

// migrate brings the old decision files into the ledger, once: when the ledger does not exist yet.
func (b *Boot) migrate() {
	if b.led.Exists() {
		return
	}
	lg := b.cfg.Legacy
	type change struct {
		section string
		path    []string
		v       any
	}
	var ch []change
	if lg.Declined != "" {
		if _, err := os.Stat(lg.Declined); err == nil {
			// the old first-run "not now" was about start-up: an on-demand library is still
			// offered when its feature first needs it
			for _, n := range pkg.StartNeeds(b.cfg.Needs) {
				ch = append(ch, change{ledger.Shared, []string{"lib", n.ID, "decision"}, ledger.Declined})
			}
		}
	}
	if lg.UpgradeDeclined != "" {
		if f, err := os.Open(lg.UpgradeDeclined); err == nil {
			sc := bufio.NewScanner(f)
			for sc.Scan() {
				id, rng, ok := strings.Cut(strings.TrimSpace(sc.Text()), " ")
				if ok && id != "" {
					ch = append(ch, change{ledger.Shared, []string{"lib", id, "decision"}, ledger.Declined},
						change{ledger.Shared, []string{"lib", id, "declinedRange"}, rng})
				}
			}
			f.Close()
		}
	}
	if lg.UpdateState != "" {
		if raw, err := os.ReadFile(lg.UpdateState); err == nil {
			var st struct {
				LastCheck int64  `json:"lastCheck"` // unix ms
				Available string `json:"available"`
			}
			if json.Unmarshal(raw, &st) == nil {
				ch = append(ch, change{b.cfg.Front, []string{"update"}, map[string]any{"lastCheck": st.LastCheck / 1000, "available": st.Available}})
			}
		}
	}
	if len(ch) == 0 {
		return
	}
	_ = b.led.Update(func(root map[string]any) {
		for _, c := range ch {
			setPath(root, append([]string{c.section}, c.path...), c.v)
		}
	})
}

func setPath(m map[string]any, path []string, v any) {
	for _, p := range path[:len(path)-1] {
		next, ok := m[p].(map[string]any)
		if !ok {
			next = map[string]any{}
			m[p] = next
		}
		m = next
	}
	m[path[len(path)-1]] = v
}

// name is how messages name a file, where the host has names of its own for them.
func (b *Boot) name(path string) string {
	if h, ok := b.h.(interface{ Name(path string) string }); ok {
		return h.Name(path)
	}
	return path
}
