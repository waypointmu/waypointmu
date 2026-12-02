// SPDX-License-Identifier: GPL-3.0-or-later

package tf

import (
	"fmt"
	"os"
	"strings"

	"github.com/itsnotyoutoday/gtfparser"
	"github.com/itsnotyoutoday/waypointmu/world"
)

// WorldBackend is gtfparser's world database as a world.Backend: the Book drives it with
// PutWorld/DeleteWorld/RenameWorld and TF world files go through TF's own loader. Call its methods
// on the loop, like everything that touches the interpreter.
func WorldBackend(in *gtfparser.Interp) world.Backend { return worldBackend{in} }

type worldBackend struct{ in *gtfparser.Interp }

func toRecord(w gtfparser.WorldInfo) world.TFRecord {
	return world.TFRecord{
		Name: w.Name, Type: w.Type, Host: w.Host, Port: w.Port, Character: w.Character, Password: w.Password,
		MacroFile: w.MFile, SrcHost: w.SrcHost, Charset: w.Charset, NoProxy: w.NoProxy, TLS: w.SSL, Echo: w.Echo,
		Temp: w.Temp, Rev: w.Rev,
	}
}

func (b worldBackend) TFWorlds() []world.TFRecord {
	ws := b.in.Worlds()
	out := make([]world.TFRecord, 0, len(ws))
	for _, w := range ws {
		out = append(out, toRecord(w))
	}
	return out
}

func (b worldBackend) PutTF(r world.TFRecord) (world.TFRecord, error) {
	got, err := b.in.PutWorld(gtfparser.WorldInfo{
		Name: r.Name, Type: r.Type, Host: r.Host, Port: r.Port, Character: r.Character, Password: r.Password,
		MFile: r.MacroFile, SrcHost: r.SrcHost, Charset: r.Charset, NoProxy: r.NoProxy, SSL: r.TLS, Echo: r.Echo,
		Temp: r.Temp,
	})
	if err != nil {
		return world.TFRecord{}, err
	}
	return toRecord(got), nil
}

func (b worldBackend) DeleteTF(name string) error { return b.in.DeleteWorld(name) }

func (b worldBackend) RenameTF(old, newName string) (world.TFRecord, error) {
	got, err := b.in.RenameWorld(old, newName)
	if err != nil {
		return world.TFRecord{}, err
	}
	return toRecord(got), nil
}

// LoadFile runs the file through TF's loader, as /loadworld does.
func (b worldBackend) LoadFile(path string) error { return b.in.LoadFile(path) }

// SaveFile writes the world definitions the way /saveworld does.
func (b worldBackend) SaveFile(path string) error {
	if strings.ContainsAny(path, " \t") {
		return fmt.Errorf("tf: /saveworld cannot take a path with blanks: %q", path)
	}
	b.in.Exec("/saveworld " + path)
	if _, err := os.Stat(path); err != nil {
		return fmt.Errorf("tf: /saveworld did not write %s", path)
	}
	return nil
}
