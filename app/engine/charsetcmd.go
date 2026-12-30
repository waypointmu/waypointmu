// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package engine

import (
	"strings"

	gnet "github.com/waypointmu/waypointmu/net"
	"github.com/waypointmu/waypointmu/tfe"
)

// SetEncodingSaver gives the engine the way to store a world's encoding setting (config), for
// /charset -w. Without it -w says the setting cannot be saved here.
func (e *Engine) SetEncodingSaver(f func(worldID, encoding string) error) {
	_ = e.Do(func() { e.saveEncoding = f })
}

// defineWorld is DefineWorld that keeps the world's encoding setting: TinyFugue's /addworld
// records %default_charset ("UTF-8") in every world it defines and DefineWorld never takes a
// charset from the caller, so it is put in afterwards. It runs on the loop.
func (e *Engine) defineWorld(w tfe.WorldInfo) bool {
	if e.phone() {
		// the client defining its saved worlds is nothing to report: a phone's console would
		// fill with "% Redefined world"
		e.in.Exec(`/def -i -F -ag -h"REDEF world *" wpmu_quiet_world`)
		defer e.in.Exec("/undef wpmu_quiet_world")
	}
	if !e.in.DefineWorld(w) {
		return false
	}
	if w.Charset == "" {
		return true
	}
	if cur, ok := e.in.World(w.Name); ok && cur.Charset != w.Charset {
		cur.Charset = w.Charset
		_, _ = e.in.PutWorld(cur)
	}
	return true
}

// DefineSavedWorld defines a world the application saved, or brings its definition up to date:
// unlike addworld(), a field that was cleared is cleared. What only TfScript set stays.
func (e *Engine) DefineSavedWorld(w tfe.WorldInfo) {
	_ = e.Do(func() {
		if old, ok := e.in.World(w.Name); ok {
			w.MFile, w.SrcHost, w.Link, w.Opts = old.MFile, old.SrcHost, old.Link, old.Opts
		}
		if w.Host != "" && w.Port != "" {
			_, _ = e.in.PutWorld(w)
		}
	})
}

// ForgetSavedWorld removes the definition of a world the application deleted. A connected one
// stays until the next start.
func (e *Engine) ForgetSavedWorld(name string) {
	_ = e.Do(func() { e.in.RemoveWorld(name) })
}

// encodingSetting is the encoding setting a TinyFugue world's charset field stands for. The field
// holds %default_charset, exactly "UTF-8", for a world nobody gave a setting: that is automatic.
// A setting that is UTF-8 on purpose is stored as "utf-8" (config.normalizeEncoding), so the two
// cannot be mistaken for each other.
func encodingSetting(tf string) string {
	if tf == "" || tf == "UTF-8" {
		return gnet.CharsetAuto
	}
	return tf
}

const charsetUsage = "% usage: /charset [-w] [name|auto]   (/charset -l lists the names; -w also saves it as the world's setting)"

// cmdCharset is /charset: show the connection's charset and how it was found, or set it for this
// connection only (with -w also as the world's override, "auto" clearing the override).
func (e *Engine) cmdCharset(args string) {
	f := strings.Fields(args)
	save := false
	if len(f) > 0 && f[0] == "-l" {
		e.echo("% charsets: auto, " + strings.Join(gnet.Charsets(), ", "))
		return
	}
	if len(f) > 0 && f[0] == "-w" {
		save, f = true, f[1:]
	}
	if len(f) > 1 {
		e.echo(charsetUsage)
		return
	}
	world := e.in.CurrentWorld()
	s := e.sessions[world]
	if s == nil {
		e.echo("% charset: there is no world in front")
		return
	}
	if len(f) == 0 {
		if save {
			e.echo(charsetUsage)
			return
		}
		in := s.info()
		set := s.world.Charset
		if gnet.CharsetIsAuto(set) {
			set = "auto"
		}
		e.echo("% charset: " + in.Charset + " (" + charsetSourceText(in.CharsetSource) + "); the world's setting is " + set)
		return
	}
	if err := e.sessSetCharset(world, f[0]); err != nil {
		e.echo("% charset: unknown charset " + f[0] + " (/charset -l lists them)")
		return
	}
	if !save {
		in := s.info()
		how, lasts := charsetSourceText(in.CharsetSource), " for this connection"
		if strings.HasSuffix(how, lasts) {
			lasts = "" // "chosen for this connection" says it already
		}
		e.echo("% charset: " + in.Charset + " (" + how + ")" + lasts)
		return
	}
	enc := gnet.CharsetAuto
	if cs, err := gnet.LookupCharset(f[0]); err == nil {
		enc = cs.Name()
		if cs.IsUTF8() {
			enc = "utf-8" // as config stores it
		}
	}
	switch {
	case s.worldID == "":
		e.echo("% charset: this is not a saved world, so the setting was not saved")
	case e.saveEncoding == nil:
		e.echo("% charset: the setting cannot be saved here")
	default:
		if err := e.saveEncoding(s.worldID, enc); err != nil {
			e.echo("% charset: could not save the world's setting: " + err.Error())
			return
		}
		s.world.Charset = enc
		e.echo("% charset: the world's setting is now " + enc)
	}
}

// cmdCharsetMenu is /charset_menu <world> <charset>, for cairn-charset.tf: the connection's charset
// is set to what is being answered at the game's menu, unless somebody chose another. 1 if it was.
// It is not remembered as a choice: the next connection starts from the world's setting again.
func (e *Engine) cmdCharsetMenu(_ *tfe.Interp, args string) tfe.Value {
	f := strings.Fields(args)
	if len(f) != 2 {
		return tfe.Int(0)
	}
	s := e.sessions[f[0]]
	cs, err := gnet.LookupCharset(f[1])
	if s == nil || err != nil || s.conn == nil || !s.open() || !gnet.CharsetMenuMaySet(s.world.Charset, s.charset, cs) {
		return tfe.Int(0)
	}
	if s.conn.SetCharset(cs.Name()) != nil {
		return tfe.Int(0)
	}
	e.publish(s)
	return tfe.Int(1)
}

func charsetSourceText(src string) string {
	switch src {
	case "negotiated":
		return "negotiated with the game"
	case "detected":
		return "detected from the text"
	case "override":
		return "the world's setting"
	case "chosen":
		return "chosen for this connection"
	}
	return "default"
}
