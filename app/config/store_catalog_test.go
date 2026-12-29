// SPDX-License-Identifier: GPL-3.0-or-later
// Copyright (C) 2026 Rick Bird

package config

import "testing"

func TestCatalogAndFavouriteAreKept(t *testing.T) {
	dir := t.TempDir()
	s, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	link := CatalogLink{ID: "e1", Version: 3, Following: true}
	l := link
	w, err := s.SaveWorld(World{Name: "inn", Host: "mush.example.org", Port: 4201, Catalog: &l, CatalogSubmission: "s1", Favourite: true, Order: 2})
	if err != nil {
		t.Fatal(err)
	}
	w.Catalog.ID = "changed by the caller"
	again, err := Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, st := range []*Store{s, again} {
		got, err := st.World(w.ID)
		if err != nil {
			t.Fatal(err)
		}
		if got.Catalog == nil || *got.Catalog != link || got.CatalogSubmission != "s1" || !got.Favourite || got.Order != 2 {
			t.Fatalf("kept %+v %q %v", got.Catalog, got.CatalogSubmission, got.Favourite)
		}
	}
}
