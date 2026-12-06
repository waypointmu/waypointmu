// SPDX-License-Identifier: GPL-3.0-or-later

package pkg

import (
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"strconv"
)

// Layout is the root of a layout document (GMCP+ 3.2.2): its format, id, version and screens.
type Layout struct {
	Format  string
	ID      string
	Version string
	Screens []string // the screen ids, in document order
}

// xmlLayout is the root element of a layout document. Only the root and the screens are read here;
// the rest of the grammar is the XSD's (3.2.2, open question O4).
type xmlLayout struct {
	XMLName xml.Name `xml:"layout"`
	Format  string   `xml:"format,attr"`
	ID      string   `xml:"id,attr"`
	Version string   `xml:"version,attr"`
	Screens []struct {
		ID string `xml:"id,attr"`
	} `xml:"screen"`
}

// ParseLayout reads a layout document. Its root must be <layout> with format "1", a non-empty id, a
// semver version and one or more screens (3.2.2). A layout of another format is refused.
func ParseLayout(data []byte) (Layout, error) {
	var x xmlLayout
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err != nil {
		return Layout{}, fmt.Errorf("layout: %w", err)
	}
	if x.Format != "1" {
		return Layout{}, fmt.Errorf("layout format %q: this client reads format 1", x.Format)
	}
	if x.ID == "" {
		return Layout{}, errors.New("layout has no id")
	}
	if !semverRE.MatchString(x.Version) {
		return Layout{}, fmt.Errorf("layout %q: version %q is not semver", x.ID, x.Version)
	}
	if len(x.Screens) == 0 {
		return Layout{}, fmt.Errorf("layout %q has no screen", x.ID)
	}
	l := Layout{Format: x.Format, ID: x.ID, Version: x.Version}
	for _, s := range x.Screens {
		l.Screens = append(l.Screens, s.ID)
	}
	return l, nil
}

// xmlSounds is sounds/map.xml (3.3.16).
type xmlSounds struct {
	XMLName xml.Name `xml:"sounds"`
	Format  string   `xml:"format,attr"`
	Events  []struct {
		Name     string `xml:"name,attr"`
		File     string `xml:"file,attr"`
		Priority string `xml:"priority,attr"`
		Volume   string `xml:"volume,attr"`
		OnStop   string `xml:"on_stop,attr"`
	} `xml:"event"`
}

// ParseSoundMap reads sounds/map.xml (3.3.16): a <sounds format="1"> whose <event> elements name an
// event, a file in the package, and optionally a priority, a volume and an on_stop event. A file that
// is not in the package is not checked here; the package reader reports it (3.3.11).
func ParseSoundMap(data []byte) ([]SoundEvent, error) {
	var x xmlSounds
	if err := xml.NewDecoder(bytes.NewReader(data)).Decode(&x); err != nil {
		return nil, err
	}
	if x.Format != "1" {
		return nil, fmt.Errorf("sounds format %q: this client reads format 1", x.Format)
	}
	var out []SoundEvent
	for _, e := range x.Events {
		if e.Name == "" {
			return nil, errors.New("sound event without a name")
		}
		if !validPackageName(e.File) {
			return nil, fmt.Errorf("sound event %q: file %q is not a package path", e.Name, e.File)
		}
		ev := SoundEvent{Name: e.Name, File: e.File, OnStop: e.OnStop}
		if e.Priority != "" {
			n, err := strconv.Atoi(e.Priority)
			if err != nil {
				return nil, fmt.Errorf("sound event %q: priority %q", e.Name, e.Priority)
			}
			ev.Priority = &n
		}
		if e.Volume != "" {
			v, err := strconv.ParseFloat(e.Volume, 64)
			if err != nil {
				return nil, fmt.Errorf("sound event %q: volume %q", e.Name, e.Volume)
			}
			ev.Volume = &v
		}
		out = append(out, ev)
	}
	return out, nil
}
