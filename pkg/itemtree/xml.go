// SPDX-License-Identifier: GPL-3.0-or-later

package itemtree

import (
	"bufio"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"
)

// unit is how a kind is written in a MudletPackage document.
var unit = map[string]struct{ pkg, leaf, group string }{
	KindTrigger: {"TriggerPackage", "Trigger", "TriggerGroup"},
	KindTimer:   {"TimerPackage", "Timer", "TimerGroup"},
	KindAlias:   {"AliasPackage", "Alias", "AliasGroup"},
	KindAction:  {"ActionPackage", "Action", "ActionGroup"},
	KindScript:  {"ScriptPackage", "Script", "ScriptGroup"},
	KindKey:     {"KeyPackage", "Key", "KeyGroup"},
}

// WriteXML writes items as a MudletPackage document, in the layout Mudlet's XMLexport writes (so
// Mudlet and pkg/mpkg read it back): each kind's top items, with their groups, in Kinds order.
// keep, when not nil, leaves out the items (with what is below them) it answers false for.
func WriteXML(w io.Writer, byKind map[string][]*Item, keep func(*Item) bool) error {
	b := bufio.NewWriter(w)
	b.WriteString("<?xml version=\"1.0\" encoding=\"UTF-8\"?>\n<!DOCTYPE MudletPackage>\n<MudletPackage version=\"1.001\">\n")
	for _, k := range Kinds {
		u := unit[k]
		its := byKind[k]
		if len(its) == 0 {
			fmt.Fprintf(b, "\t<%s/>\n", u.pkg)
			continue
		}
		fmt.Fprintf(b, "\t<%s>\n", u.pkg)
		for _, it := range its {
			if keep == nil || keep(it) {
				writeItem(b, it, 2, keep)
			}
		}
		fmt.Fprintf(b, "\t</%s>\n", u.pkg)
	}
	b.WriteString("</MudletPackage>\n")
	return b.Flush()
}

func yesNo(v bool) string {
	if v {
		return "yes"
	}
	return "no"
}

// esc escapes text for XML; control characters Mudlet writes (ANSI escapes in scripts) become
// character references, which pkg/mpkg reads back.
func esc(s string) string {
	var b strings.Builder
	for _, r := range s {
		switch {
		case r == '&':
			b.WriteString("&amp;")
		case r == '<':
			b.WriteString("&lt;")
		case r == '>':
			b.WriteString("&gt;")
		case r == '"':
			b.WriteString("&quot;")
		case (r < 0x20 && r != '\t' && r != '\n' && r != '\r') || r == 0x7f:
			fmt.Fprintf(&b, "&#%d;", r)
		default:
			b.WriteRune(r)
		}
	}
	return b.String()
}

// timeText is Mudlet's timer time, hh:mm:ss.zzz.
func timeText(d time.Duration) string {
	ms := d.Milliseconds()
	return fmt.Sprintf("%02d:%02d:%02d.%03d", ms/3600000, ms/60000%60, ms/1000%60, ms%1000)
}

func writeItem(b *bufio.Writer, it *Item, depth int, keep func(*Item) bool) {
	u := unit[it.Kind]
	tag := u.leaf
	if it.Folder || len(it.Children) > 0 {
		tag = u.group
	}
	ind := strings.Repeat("\t", depth)
	in := ind + "\t"
	el := func(name, v string) { fmt.Fprintf(b, "%s<%s>%s</%s>\n", in, name, esc(v), name) }
	num := func(name string, v int) { el(name, strconv.Itoa(v)) }
	attrs := fmt.Sprintf(`isActive="%s" isFolder="%s"`, yesNo(it.Active), yesNo(it.Folder))
	switch it.Kind {
	case KindTrigger:
		attrs += fmt.Sprintf(` isTempTrigger="%s" isMultiline="%s" isPerlSlashGOption="%s" isColorizerTrigger="%s" isFilterTrigger="%s" isSoundTrigger="%s" isColorTrigger="%s" isColorTriggerFg="no" isColorTriggerBg="no"`,
			yesNo(it.Temp), yesNo(it.Multiline), yesNo(it.PerlG), yesNo(it.Colorizer), yesNo(it.Filter), yesNo(it.Sound), yesNo(it.ColorFlags))
	case KindTimer:
		attrs += fmt.Sprintf(` isTempTimer="%s" isOffsetTimer="%s"`, yesNo(it.Temp), yesNo(it.Offset))
	case KindAction:
		attrs += fmt.Sprintf(` isPushButton="%s" isFlatButton="%s" useCustomLayout="no"`, yesNo(it.Push), yesNo(it.Flat))
	}
	fmt.Fprintf(b, "%s<%s %s>\n", ind, tag, attrs)
	el("name", it.Name)
	el("script", it.Script)
	switch it.Kind {
	case KindTrigger:
		num("triggerType", 0)
		num("conditonLineDelta", it.Delta)
		num("mStayOpen", it.StayOpen)
		el("mCommand", it.Command)
		el("packageName", it.PackageName)
		el("mFgColor", it.Fg)
		el("mBgColor", it.Bg)
		el("mSoundFile", it.SoundFile)
		el("colorTriggerFgColor", it.ColorFg)
		el("colorTriggerBgColor", it.ColorBg)
		fmt.Fprintf(b, "%s<regexCodeList>\n", in)
		for _, p := range it.Patterns {
			fmt.Fprintf(b, "%s\t<string>%s</string>\n", in, esc(p.Text))
		}
		fmt.Fprintf(b, "%s</regexCodeList>\n%s<regexCodePropertyList>\n", in, in)
		for _, p := range it.Patterns {
			fmt.Fprintf(b, "%s\t<integer>%d</integer>\n", in, p.Type)
		}
		fmt.Fprintf(b, "%s</regexCodePropertyList>\n", in)
	case KindTimer:
		el("command", it.Command)
		el("packageName", it.PackageName)
		el("time", timeText(it.Interval))
	case KindAlias:
		el("command", it.Command)
		el("packageName", it.PackageName)
		el("regex", it.Regex)
	case KindAction:
		el("packageName", it.PackageName)
		el("css", it.CSS)
		el("commandButtonUp", it.Command)
		el("commandButtonDown", it.ButtonDown)
		el("icon", it.Icon)
		num("orientation", it.Orientation)
		num("location", it.Location)
		state := 1
		if it.State {
			state = 2
		}
		num("mButtonState", state)
		num("buttonColumn", it.Columns)
	case KindScript:
		el("packageName", it.PackageName)
		fmt.Fprintf(b, "%s<eventHandlerList>\n", in)
		for _, h := range it.Handlers {
			fmt.Fprintf(b, "%s\t<string>%s</string>\n", in, esc(h))
		}
		fmt.Fprintf(b, "%s</eventHandlerList>\n", in)
	case KindKey:
		el("command", it.Command)
		el("packageName", it.PackageName)
		num("keyCode", it.KeyCode)
		num("keyModifier", it.KeyMods)
	}
	for _, c := range it.Children {
		if keep == nil || keep(c) {
			writeItem(b, c, depth+1, keep)
		}
	}
	fmt.Fprintf(b, "%s</%s>\n", ind, tag)
}
