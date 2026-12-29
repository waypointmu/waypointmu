package engine

import (
	"errors"

	"github.com/waypointmu/waypointmu/lang/tf"
)

var _ tf.ProtocolSender = (*Engine)(nil)

// ScriptGMCP implements tf.ProtocolSender: a TF script's gmcp(), sent as a Mudlet script's is.
func (e *Engine) ScriptGMCP(world, pkg, data string) error {
	ref, ok := e.resolveWorld(world)
	if !ok {
		return errors.New("gmcp: no connection to " + world)
	}
	return luaHost{e: e}.SendGMCP(ref.key, pkg, data)
}

// ScriptMSDP implements tf.ProtocolSender. A world a relay holds has no MSDP send.
func (e *Engine) ScriptMSDP(world, name string, value any) error {
	ref, ok := e.resolveWorld(world)
	if !ok || ref.direct == nil {
		return errors.New("msdp: no direct connection to " + world)
	}
	return ref.direct.sendProto("msdp", name, value)
}
