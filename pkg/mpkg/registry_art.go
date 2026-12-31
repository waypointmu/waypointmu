// SPDX-License-Identifier: GPL-3.0-or-later

package mpkg

// registry_art.go: the files of an art library's release, to be looked at. Nothing is installed,
// written to disk or run: the archive is downloaded with the signature checks an install makes,
// its author signature is required, and only drawings, pictures and text come out of it.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/waypointmu/gmcpkg"
)

// What a view of an art library carries at most.
const (
	MaxArtFiles = 200
	MaxArtFile  = 4 << 20
	MaxArtBytes = 12 << 20
)

// ErrNotArt says the package is not an art library.
var ErrNotArt = errors.New("that package is not an art library")

// ArtView is one release of an art library.
type ArtView struct {
	ID          string        `json:"id"`
	Version     string        `json:"version"`
	Title       string        `json:"title"`
	AuthorKeyID string        `json:"authorKeyId"` // the key that signed the package
	Files       []ArtViewFile `json:"files"`
	// Omitted are the files left out: a kind that cannot be viewed, or over a limit.
	Omitted []string `json:"omitted"`
}

// ArtViewFile is one file of an ArtView.
type ArtViewFile struct {
	Name string `json:"name"`
	Type string `json:"type"` // a media type; "application/x-mudart" for a compiled drawing
	Data []byte `json:"data"`
}

// artViewType is the media type a file is shown as, "" when it is not shown. A picture must be what
// its name says.
func artViewType(name string, data []byte) string {
	want := ""
	switch strings.ToLower(path.Ext(name)) {
	case ".mudart":
		return "application/x-mudart"
	case ".md", ".txt":
		return "text/plain"
	case ".png":
		want = "image/png"
	case ".jpg", ".jpeg":
		want = "image/jpeg"
	case ".webp":
		want = "image/webp"
	case ".gif":
		want = "image/gif"
	case "":
		switch path.Base(name) {
		case "LICENSE", "LICENCE", "NOTICE", "README":
			return "text/plain"
		}
	}
	if want != "" && http.DetectContentType(data) == want {
		return want
	}
	return ""
}

// RegistryArt downloads the newest release of an art library (at most MaxRegistryDetail bytes) and
// returns what can be viewed of it. It does network I/O.
func (m *Manager) RegistryArt(ctx context.Context, id string) (ArtView, error) {
	c, srcs, err := m.registryClient(ctx)
	if err != nil {
		return ArtView{}, err
	}
	step, err := m.planDetail(c, srcs, id)
	if err != nil {
		return ArtView{}, err
	}
	pk, err := gmcpkg.Open(step.Archive)
	if err != nil {
		return ArtView{}, err
	}
	if !pk.Manifest.IsArtLibrary() || pk.Manifest.ID != id {
		return ArtView{}, ErrNotArt
	}
	_, signer, err := gmcpkg.VerifyAuthor(pk)
	if err != nil {
		return ArtView{}, fmt.Errorf("%s: %w", id, err)
	}
	v := ArtView{ID: id, Version: pk.Manifest.Version, Title: pk.Manifest.Title, AuthorKeyID: signer,
		Files: []ArtViewFile{}, Omitted: []string{}}
	names := make([]string, 0, len(pk.Files))
	for name := range pk.Files {
		names = append(names, name)
	}
	slices.Sort(names)
	total := 0
	for _, name := range names {
		data := pk.Files[name]
		kind := artViewType(name, data)
		if kind == "" || len(v.Files) == MaxArtFiles || len(data) > MaxArtFile || total+len(data) > MaxArtBytes {
			v.Omitted = append(v.Omitted, name)
			continue
		}
		total += len(data)
		v.Files = append(v.Files, ArtViewFile{Name: name, Type: kind, Data: data})
	}
	return v, nil
}
