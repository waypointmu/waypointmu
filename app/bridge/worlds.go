// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package bridge

import (
	"errors"
	"strings"

	"github.com/waypointmu/waypointmu/app/config"
	"github.com/waypointmu/waypointmu/lang/js"
)

// phoneWorlds is the engine's view of the saved worlds (engine.WorldRecords): what extensions list
// with wpmu.worlds and where the values of the fields they add are kept (World.Ext, which
// getWorlds and saveWorld carry as "ext").
type phoneWorlds struct{ cfg *config.Store }

func (p phoneWorlds) find(world string) (config.World, error) {
	for _, w := range p.cfg.Worlds() {
		if strings.EqualFold(config.TFWorldName(w.Name), world) {
			return w, nil
		}
	}
	return config.World{}, errors.New("no saved world " + world)
}

func (p phoneWorlds) WorldRefs() []js.WorldRef {
	var out []js.WorldRef
	for _, w := range p.cfg.Worlds() {
		out = append(out, js.WorldRef{Name: config.TFWorldName(w.Name), ID: w.ID, Group: w.Group, Host: w.Host, Port: w.Port})
	}
	return out
}

func (p phoneWorlds) WorldExt(world, key string) (any, error) {
	w, err := p.find(world)
	if err != nil {
		return nil, err
	}
	return w.Ext[key], nil
}

func (p phoneWorlds) SetWorldExt(world, key string, v any) error {
	w, err := p.find(world)
	if err != nil {
		return err
	}
	if v != nil {
		if err := config.ValidWorldExt(map[string]any{key: v}); err != nil {
			return err
		}
	}
	return p.cfg.SetWorldExt(w.ID, key, v)
}

// WorldGameType is the game type the player saved for the world at an address.
func (p phoneWorlds) WorldGameType(host string, port int) string {
	for _, w := range p.cfg.Worlds() {
		if w.Port == port && strings.EqualFold(w.Host, host) && w.GameType != "" {
			return w.GameType
		}
	}
	return ""
}
