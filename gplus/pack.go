// SPDX-License-Identifier: GPL-3.0-or-later

package gplus

import (
	"encoding/xml"
	"errors"
	"io"
	"io/fs"
	"os"
	"path"
	"strings"

	"github.com/waypointmu/gmcpkg/gmcpplus"
	"github.com/waypointmu/waypointmu/ui/mudart"
)

// PackageSpec names an installed (or developed) package to present.
type PackageSpec struct {
	ID      string
	Version string
	Dir     string // its files
	Profile string // the manifest's gmcp-plus profile file ("" gmcp.json)
	Skin    bool   // kind "skin": no code
}

// maxArt bounds one drawing or other file read for a front end.
const maxArt = 8 << 20

// pack is a loaded package.
type pack struct {
	PackageSpec
	id   string
	set  gmcpplus.Set
	defs map[string]*gmcpplus.Def
	// chars: which drawings have character art
	chars map[string]bool
	// links are the ids it is linked to (link.go), as the host last said
	links     []string
	unchecked bool // the install-time check waits for a dependency
	unlinked  bool // it was a look package: its code runs again as an ordinary one
}

// hasCells reports whether a drawing of the package has character art.
func (p *pack) hasCells(art string) bool {
	has, known := p.chars[art]
	if !known {
		if b, err := p.file(art); err == nil {
			if d, err := mudart.Read(b); err == nil {
				has = len(d.Info().Cells) > 0
			}
		}
		if p.chars == nil {
			p.chars = map[string]bool{}
		}
		p.chars[art] = has
	}
	return has
}

func (p *pack) view(name string) (gmcpplus.View, bool) {
	for _, v := range p.set.GMCP.Views {
		if v.Name == name {
			return v, true
		}
	}
	return gmcpplus.View{}, false
}

func (p *pack) layout(a gmcpplus.Alternative) *gmcpplus.Layout {
	if a.Layout != nil {
		return a.Layout
	}
	return p.set.Layouts[a.File]
}

// file reads a file of the package, never outside it.
func (p *pack) file(name string) ([]byte, error) {
	if !fs.ValidPath(name) || name == "." {
		return nil, errors.New("gplus: not a file of the package")
	}
	f, err := os.OpenInRoot(p.Dir, name)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	if st, err := f.Stat(); err != nil || !st.Mode().IsRegular() {
		return nil, errors.New("gplus: not a file of the package")
	}
	b, err := io.ReadAll(io.LimitReader(f, maxArt+1))
	if err == nil && len(b) > maxArt {
		err = errors.New("gplus: the file is too large")
	}
	return b, err
}

func loadPack(spec PackageSpec) (*pack, []gmcpplus.Problem, error) {
	root, err := os.OpenRoot(spec.Dir)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	profile := spec.Profile
	if profile != "" {
		profile = path.Clean(profile)
	}
	set, problems, err := gmcpplus.Read(root.FS(), profile)
	if err != nil {
		return nil, nil, err
	}
	p := &pack{PackageSpec: spec, id: spec.ID, set: set, defs: map[string]*gmcpplus.Def{}}
	if set.Defs != nil {
		for i := range set.Defs.Defs {
			d := &set.Defs.Defs[i]
			p.defs[d.ID] = d
		}
	}
	return p, problems, nil
}

// Subscribe reads the <subscribe> list of a package's GMCP+ file, compiled or XML.
func Subscribe(dir, profile string) ([]string, error) {
	p, _, err := loadPack(PackageSpec{Dir: dir, Profile: profile})
	if err != nil {
		return nil, err
	}
	return p.set.GMCP.Subscribe, nil
}

// SoundRef is what a sound action names: the cue, and the package's own file for it when its
// sound map has one (section 3.3.16).
type SoundRef struct {
	Package  string
	Cue      string
	File     string // read with World.File
	Volume   string
	Priority string
}

func (p *pack) sound(cue string) SoundRef {
	out := SoundRef{Package: p.id, Cue: cue}
	b, err := p.file("sounds/map.xml")
	if err != nil || len(b) > 1<<20 {
		return out
	}
	var m struct {
		Events []struct {
			Name     string `xml:"name,attr"`
			File     string `xml:"file,attr"`
			Volume   string `xml:"volume,attr"`
			Priority string `xml:"priority,attr"`
		} `xml:"event"`
	}
	if xml.Unmarshal(b, &m) != nil {
		return out
	}
	for _, e := range m.Events {
		if e.Name == cue && fs.ValidPath(e.File) && strings.HasPrefix(e.File, "sounds/") {
			out.File, out.Volume, out.Priority = e.File, e.Volume, e.Priority
		}
	}
	return out
}
