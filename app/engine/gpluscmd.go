// SPDX-License-Identifier: GPL-3.0-or-later

package engine

// gpluscmd.go: /widget, the player's arrangement of a world's GMCP+ widgets by typing.

import (
	"fmt"
	"github.com/waypointmu/waypointmu/gplus/window"
	"github.com/waypointmu/waypointmu/widgetset"
	"strconv"
	"strings"

	"github.com/waypointmu/waypointmu/gplus"
)

// windowVerbs are the /widget commands about where a widget is and how it looks. In a window with
// the widget container they act there, on a package's widgets and a game's alike; the syntax is
// wpmu's.
var windowVerbs = map[string]bool{"list": true, "add": true, "remove": true, "undo": true, "move": true, "float": true,
	"size": true, "fold": true, "unfold": true, "collapse": true, "open": true, "lock": true, "unlock": true,
	"title": true, "tab": true, "pin": true, "unpin": true, "window": true, "text": true, "opacity": true}

var widgetUsage = []string{
	"% /widget                          the widgets offered here",
	"% /widget add|remove|pin|unpin|lock|unlock|collapse|open <id>",
	"% /widget move <id> left|right|top|bottom|float [x y]",
	"% /widget size <id> <width> <height>    /widget style <id> <style>",
	"% /widget title <id> on|off             /widget window <id> on|off",
	"% /widget text <id> <pixels>            /widget opacity <id> <percent>",
	"% /widget tab <id> [group]              /widget offer|never <id>",
	"% /widget view immersive|widgets|text   /widget reset [all]",
	"% /widget settings                      the Layout Settings dialog",
	"% In the desktop window these act on every widget, a package's too; NAME is its title:",
	"% /widget move NAME left|right|top|bottom|float|REGION [N]    /widget float NAME [X Y]",
	"% /widget size NAME WIDTH [HEIGHT]      /widget fold|unfold NAME   /widget tab NAME [OTHER]",
	"% /widget list                          /widget undo               /widget remove NAME",
}

// widgetOp reads /widget's arguments. A nil op with no error lists the widgets.
func widgetOp(args string) (*GplusOp, error) {
	f := strings.Fields(args)
	if len(f) == 0 || f[0] == "list" {
		return nil, nil
	}
	verb := strings.ToLower(f[0])
	rest := f[1:]
	yes, no := true, false
	usage := fmt.Errorf("see /widget help")
	arg := func(i int) string {
		if i < len(rest) {
			return rest[i]
		}
		return ""
	}
	num := func(i int) (float64, error) {
		n, err := strconv.ParseFloat(arg(i), 64)
		if err != nil || n < 0 || n > 100000 {
			return 0, usage
		}
		return n, nil
	}
	onOff := func(i int) (*bool, error) {
		switch strings.ToLower(arg(i)) {
		case "on", "yes":
			return &yes, nil
		case "off", "no":
			return &no, nil
		}
		return nil, usage
	}
	switch verb {
	case "view":
		return &GplusOp{Op: "view", Value: strings.ToLower(arg(0))}, nil
	case "reset":
		if arg(0) == "all" {
			return &GplusOp{Op: "resetAll"}, nil
		}
		return &GplusOp{Op: "reset"}, nil
	}
	id := arg(0)
	if id == "" {
		return nil, usage
	}
	o := &GplusOp{ID: id}
	switch verb {
	case "add":
		o.Op = "choose"
	case "remove":
		o.Op = "remove"
	case "pin", "unpin":
		o.Op, o.On = "pin", verb == "pin"
	case "lock", "unlock":
		o.Op, o.Locked = "options", &yes
		if verb == "unlock" {
			o.Locked = &no
		}
	case "collapse", "open":
		o.Op, o.Collapsed = "options", &yes
		if verb == "open" {
			o.Collapsed = &no
		}
	case "move":
		o.Op, o.Zone = "move", strings.ToLower(arg(1))
		if len(rest) > 2 {
			var err error
			if o.X, err = num(2); err != nil {
				return nil, err
			}
			if o.Y, err = num(3); err != nil {
				return nil, err
			}
		}
	case "size":
		var err error
		o.Op = "resize"
		if o.W, err = num(1); err != nil {
			return nil, err
		}
		if o.H, err = num(2); err != nil {
			return nil, err
		}
	case "style":
		o.Op, o.Value = "style", arg(1)
	case "title", "window":
		v, err := onOff(1)
		if err != nil {
			return nil, err
		}
		o.Op = "options"
		if verb == "title" {
			o.TitleBar = v
		} else {
			o.Window = v
		}
	case "text", "opacity":
		n, err := num(1)
		if err != nil {
			return nil, err
		}
		o.Op = "options"
		if verb == "text" {
			o.TextSize = &n
		} else {
			n /= 100
			o.Opacity = &n
		}
	case "tab":
		group := arg(1)
		o.Op, o.Tab = "options", &group
	case "offer", "never":
		o.Op, o.On = "never", verb == "never"
	default:
		return nil, usage
	}
	return o, nil
}

func (e *Engine) cmdWidget(args string) {
	world := e.scriptWorld()
	first, _, _ := strings.Cut(strings.TrimSpace(args), " ")
	// definitions and switches: new, on, off, delete, and the first part of list
	handled, mine := e.userWidgetCommand(world, args)
	if handled {
		return
	}
	if e.widgetWindow && windowVerbs[strings.ToLower(first)] {
		e.emitOnce("", "widget-command", map[string]any{"world": world, "args": strings.TrimSpace(args)})
		return
	}
	switch strings.ToLower(first) {
	case "help":
		for _, l := range append(append([]string(nil), widgetset.Usage...), widgetUsage...) {
			e.echo(l)
		}
		return
	case "settings":
		e.emitOnce("", "dialog", map[string]any{"name": "gplus"})
		return
	}
	w, _, err := e.gplusWorld(world)
	if err != nil {
		if mine == 0 {
			e.echo("% /widget: " + err.Error())
		}
		return
	}
	o, err := widgetOp(args)
	if err == nil && o != nil {
		err = window.Apply(w, *o)
	}
	if err != nil {
		e.echo("% /widget: " + window.Plain(err.Error()))
		return
	}
	if o != nil {
		return
	}
	list := w.Catalogue()
	if len(list) == 0 {
		e.echo("% No widgets are offered here.")
		return
	}
	for _, l := range widgetLines(list) {
		e.echo(l)
	}
}

func widgetLines(list []gplus.WidgetInfo) []string {
	out := []string{"% Widgets here (x shown, p pinned):"}
	for _, i := range list {
		mark := " "
		if i.Chosen {
			mark = "x"
		}
		if i.Pinned {
			mark = "p"
		}
		styles := make([]string, len(i.Styles))
		for n, s := range i.Styles {
			styles[n] = s.ID
		}
		out = append(out, window.Plain(fmt.Sprintf("%%  [%s] %-16s %s  (%s; styles %s)", mark, i.ID, i.Name, i.Zone, strings.Join(styles, " "))))
	}
	return out
}
