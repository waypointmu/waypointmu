// SPDX-License-Identifier: GPL-3.0-or-later

package world

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
)

type rawJSON = json.RawMessage

// JSONVersion is the worlds.json schema version this package reads and writes (squatClient's
// config.CurrentVersion).
const JSONVersion = 1

// jsonKnown are the per-world keys of worlds.json that map onto World fields.
var jsonKnown = map[string]bool{
	"id": true, "name": true, "group": true, "host": true, "port": true, "tls": true, "tlsVerify": true,
	"encoding": true, "via": true, "notes": true, "login": true, "autoConnect": true, "macrosFile": true,
	"layout": true, "gameType": true,
	// fields TF has that squatClient's worlds.json did not; written only when set
	"type": true, "srcHost": true, "noProxy": true, "echo": true, "character": true, "temp": true, "hasSecret": true,
}

// jsonSettings are worlds.json keys that are per-world overrides (the same values /worldset sets):
// bool-typed ones are stored as "on"/"off".
var jsonSettings = map[string]bool{"soundMuted": true, "localEcho": false, "cmcp": false, "devHttp": true}

// LoadJSON replaces nothing: it adds or updates the worlds in a worlds.json file (Put for each, so a
// backend sees them), and sets the per-world overrides it carries. Unknown keys are kept and
// written back by SaveJSON.
func (b *Book) LoadJSON(path string) error {
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var f struct {
		Version int               `json:"version"`
		Worlds  []json.RawMessage `json:"worlds"`
	}
	if err := json.Unmarshal(data, &f); err != nil {
		return fmt.Errorf("%s: %w", path, err)
	}
	if f.Version > JSONVersion {
		return fmt.Errorf("%s: version %d is newer than supported %d", path, f.Version, JSONVersion)
	}
	b.loaded = nil
	for _, raw := range f.Worlds {
		w, sets, err := decodeWorld(raw)
		if err != nil {
			return fmt.Errorf("%s: %w", path, err)
		}
		w.Origin = Origin{Format: FormatJSON, Path: path}
		if _, err := b.Put(w); err != nil {
			return fmt.Errorf("%s: world %q: %w", path, w.Name, err)
		}
		b.loaded = append(b.loaded, key(w.Name))
		for k, v := range sets {
			if err := b.Set(w.Name, k, v); err != nil {
				return fmt.Errorf("%s: world %q: %w", path, w.Name, err)
			}
		}
	}
	return nil
}

func decodeWorld(raw json.RawMessage) (World, map[string]string, error) {
	var m map[string]json.RawMessage
	if err := json.Unmarshal(raw, &m); err != nil {
		return World{}, nil, err
	}
	var j struct {
		ID          string `json:"id"`
		Name        string `json:"name"`
		Group       string `json:"group"`
		Host        string `json:"host"`
		Port        int    `json:"port"`
		TLS         bool   `json:"tls"`
		TLSVerify   string `json:"tlsVerify"`
		Encoding    string `json:"encoding"`
		Via         string `json:"via"`
		Notes       string `json:"notes"`
		Login       *Login `json:"login"`
		AutoConnect bool   `json:"autoConnect"`
		MacrosFile  string `json:"macrosFile"`
		Layout      string `json:"layout"`
		GameType    string `json:"gameType"`
		Type        string `json:"type"`
		SrcHost     string `json:"srcHost"`
		NoProxy     bool   `json:"noProxy"`
		Echo        bool   `json:"echo"`
		Character   string `json:"character"`
		Temp        bool   `json:"temp"`
		HasSecret   bool   `json:"hasSecret"`
	}
	if err := json.Unmarshal(raw, &j); err != nil {
		return World{}, nil, err
	}
	w := World{
		ID: j.ID, Name: j.Name, Group: j.Group, Host: j.Host, Port: j.Port, TLS: j.TLS, TLSVerify: j.TLSVerify,
		Charset: j.Encoding, Via: j.Via, Notes: j.Notes, Login: j.Login, AutoConnect: j.AutoConnect,
		MacroFile: j.MacrosFile, Layout: j.Layout, GameType: j.GameType, Type: j.Type, SrcHost: j.SrcHost,
		NoProxy: j.NoProxy, Echo: j.Echo, Character: j.Character, Temp: j.Temp, HasSecret: j.HasSecret,
	}
	if w.Character == "" && w.Login != nil {
		w.Character = w.Login.CharName
	}
	if w.Login != nil && w.Login.HasPassword {
		w.HasSecret = true
	}
	sets := map[string]string{}
	for k, v := range m {
		if jsonKnown[k] {
			continue
		}
		isBool, isSetting := jsonSettings[k]
		if !isSetting {
			if w.extra == nil {
				w.extra = map[string]rawJSON{}
			}
			w.extra[k] = append(rawJSON(nil), v...)
			continue
		}
		if isBool {
			var bv bool
			if err := json.Unmarshal(v, &bv); err != nil {
				return World{}, nil, fmt.Errorf("world %q: %s: %w", w.Name, k, err)
			}
			if bv {
				sets[k] = "on"
			} else {
				sets[k] = "off"
			}
			continue
		}
		var sv string
		if err := json.Unmarshal(v, &sv); err != nil {
			return World{}, nil, fmt.Errorf("world %q: %s: %w", w.Name, k, err)
		}
		if sv != "" {
			sets[k] = sv
		}
	}
	return w, sets, nil
}

// SaveJSON writes every world to a worlds.json file atomically, in squatClient's layout (version,
// worlds; keys as squatClient writes them, then the per-world overrides worlds.json has keys for,
// then keys this version does not know, unchanged). Temporary worlds are not saved.
func (b *Book) SaveJSON(path string) error {
	var worlds []json.RawMessage
	for _, w := range b.List() {
		if w.Temp {
			continue
		}
		raw, err := b.encodeWorld(w)
		if err != nil {
			return err
		}
		worlds = append(worlds, raw)
	}
	if worlds == nil {
		worlds = []json.RawMessage{}
	}
	out, err := json.MarshalIndent(struct {
		Version int               `json:"version"`
		Worlds  []json.RawMessage `json:"worlds"`
	}{JSONVersion, worlds}, "", "  ")
	if err != nil {
		return err
	}
	out = append(out, '\n')
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), ".worlds-*")
	if err != nil {
		return err
	}
	if _, err := tmp.Write(out); err != nil {
		tmp.Close()
		os.Remove(tmp.Name())
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmp.Name())
		return err
	}
	return os.Rename(tmp.Name(), path)
}

// orderedObject writes JSON object members in the given order.
type orderedObject []struct {
	k string
	v any
}

func (o *orderedObject) add(k string, v any) {
	*o = append(*o, struct {
		k string
		v any
	}{k, v})
}

func (o orderedObject) MarshalJSON() ([]byte, error) {
	var buf bytes.Buffer
	buf.WriteByte('{')
	for i, m := range o {
		if i > 0 {
			buf.WriteByte(',')
		}
		buf.WriteString(strconv.Quote(m.k))
		buf.WriteByte(':')
		b, err := json.Marshal(m.v)
		if err != nil {
			return nil, err
		}
		buf.Write(b)
	}
	buf.WriteByte('}')
	return buf.Bytes(), nil
}

func (b *Book) encodeWorld(w World) (json.RawMessage, error) {
	var o orderedObject
	o.add("id", w.ID)
	o.add("name", w.Name)
	if w.Group != "" {
		o.add("group", w.Group)
	}
	o.add("host", w.Host)
	o.add("port", w.Port)
	o.add("tls", w.TLS)
	o.add("tlsVerify", w.TLSVerify)
	o.add("encoding", w.Charset)
	o.add("via", w.Via)
	if w.Notes != "" {
		o.add("notes", w.Notes)
	}
	if w.Login != nil {
		o.add("login", w.Login)
	}
	if w.AutoConnect {
		o.add("autoConnect", true)
	}
	if w.MacroFile != "" {
		o.add("macrosFile", w.MacroFile)
	}
	if w.Layout != "" {
		o.add("layout", w.Layout)
	}
	if w.GameType != "" {
		o.add("gameType", w.GameType)
	}
	sets := b.WorldSettings(w.Name)
	for _, k := range []string{"soundMuted", "localEcho", "cmcp", "devHttp"} {
		v, ok := sets[k]
		if !ok {
			continue
		}
		if jsonSettings[k] {
			on, _ := b.SettingBool(w.Name, k)
			if on {
				o.add(k, true)
			}
			continue
		}
		o.add(k, v)
	}
	// TF-only fields, written only when set so a squatClient-written file round-trips unchanged
	if w.Type != "" {
		o.add("type", w.Type)
	}
	if w.SrcHost != "" {
		o.add("srcHost", w.SrcHost)
	}
	if w.NoProxy {
		o.add("noProxy", true)
	}
	if w.Echo {
		o.add("echo", true)
	}
	if w.Character != "" && (w.Login == nil || w.Login.CharName != w.Character) {
		o.add("character", w.Character)
	}
	keys := make([]string, 0, len(w.extra))
	for k := range w.extra {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		o.add(k, w.extra[k])
	}
	return json.Marshal(o)
}

// Import adds or replaces the worlds of another file (same name = replaced).
func (b *Book) Import(path string, f Format) (added, replaced int, err error) {
	rev := map[string]uint64{}
	for k, w := range b.worlds {
		rev[k] = w.Rev
	}
	count := func(k string) {
		if _, had := rev[k]; had {
			replaced++
		} else {
			added++
		}
	}
	switch f {
	case FormatJSON:
		err = b.LoadJSON(path)
		for _, k := range b.loaded {
			count(k)
		}
	case FormatTF:
		err = b.LoadTF(path)
		for k, w := range b.worlds {
			if r, had := rev[k]; !had || r != w.Rev {
				count(k)
			}
		}
	default:
		err = fmt.Errorf("world: unknown format %d", f)
	}
	return added, replaced, err
}
