package tf

import (
	"strings"

	"github.com/waypointmu/gtfparser"
)

// ProtocolSender is an optional part of Client: a client that can send GMCP and MSDP for a
// script's gmcp() and msdp(). world "" is the current world.
type ProtocolSender interface {
	ScriptGMCP(world, pkg, data string) error
	ScriptMSDP(world, name string, value any) error
}

// attachProtocol adds gmcp() and msdp() when the client can send them. A client that cannot keeps
// the engine's own (unsupported) functions, or the ones it registers itself.
//
//	gmcp("Package.Name json" [, world])   1 if it was sent
//	msdp("VAR=value" [, world])           "VAR={ a b }" sends a list
func (h *Host) attachProtocol(in *gtfparser.Interp) {
	p, ok := h.c.(ProtocolSender)
	if !ok {
		return
	}
	args := func(v []gtfparser.Value) (text, world string) {
		if len(v) > 0 {
			text = v[0].String()
		}
		if len(v) > 1 {
			world = v[1].String()
		}
		return
	}
	in.RegisterFunction("gmcp", func(_ *gtfparser.Interp, v []gtfparser.Value) (gtfparser.Value, error) {
		text, world := args(v)
		pkg := strings.TrimSpace(text)
		data := ""
		if i := strings.IndexAny(pkg, " \t"); i >= 0 {
			pkg, data = pkg[:i], strings.TrimSpace(pkg[i+1:])
		}
		return gtfparser.Bool(pkg != "" && p.ScriptGMCP(world, pkg, data) == nil), nil
	})
	in.RegisterFunction("msdp", func(_ *gtfparser.Interp, v []gtfparser.Value) (gtfparser.Value, error) {
		text, world := args(v)
		name, val, _ := strings.Cut(text, "=")
		name, val = strings.TrimSpace(name), strings.TrimSpace(val)
		var value any = val
		if len(val) >= 2 && val[0] == '{' && val[len(val)-1] == '}' {
			var list []any
			for _, w := range strings.Fields(val[1 : len(val)-1]) {
				list = append(list, w)
			}
			value = list
		}
		return gtfparser.Bool(name != "" && p.ScriptMSDP(world, name, value) == nil), nil
	})
}
