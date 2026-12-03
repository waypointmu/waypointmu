// SPDX-License-Identifier: GPL-3.0-or-later

package itemtree

import (
	"bytes"
	"reflect"
	"strings"
	"testing"
	"time"
)

func TestTreeAddFindAncestors(t *testing.T) {
	tr := New()
	var seen []Op
	cancel := tr.Watch(func(c Change) { seen = append(seen, c.Op) })
	top := &Item{Kind: KindTrigger, Name: "Top", Folder: true, Active: true}
	tr.Add(nil, top)
	mid := &Item{Name: "Mid", Folder: true, Active: true}
	tr.Add(top, mid)
	leaf := &Item{Name: "leaf one", Active: true, Patterns: []Pattern{{PatSubstring, "x"}}}
	tr.Add(mid, leaf)
	if leaf.Kind != KindTrigger || leaf.Owner != OwnerProfile || leaf.ID == 0 {
		t.Fatalf("leaf not attached: %+v", leaf)
	}
	if got := tr.Get(KindTrigger, leaf.ID); got != leaf {
		t.Fatal("Get by id")
	}
	anc := leaf.Ancestors()
	if len(anc) != 2 || anc[0] != mid || anc[1] != top {
		t.Fatalf("ancestors nearest first: %v", anc)
	}
	if !leaf.AncestorsActive() {
		t.Fatal("all on")
	}
	top.Active = false
	if leaf.AncestorsActive() {
		t.Fatal("a switched-off group two levels up holds the leaf back")
	}
	if ids := tr.Find(KindTrigger, "LEAF", false, false); len(ids) != 1 || ids[0] != leaf.ID {
		t.Fatalf("find part, any case: %v", ids)
	}
	if ids := tr.Find(KindTrigger, "leaf", true, true); len(ids) != 0 {
		t.Fatalf("exact match is the whole name: %v", ids)
	}
	second := &Item{Kind: KindTrigger, Name: "Mid", Folder: true}
	tr.Add(nil, second)
	if tr.Newest(KindTrigger, "Mid") != second {
		t.Fatal("Newest answers the item made last")
	}
	tr.Remove(top)
	if tr.Get(KindTrigger, leaf.ID) != nil || len(tr.Roots(KindTrigger)) != 1 {
		t.Fatal("removing a group takes what is below it")
	}
	cancel()
	if !reflect.DeepEqual(seen, []Op{Added, Added, Added, Added, Removed}) {
		t.Fatalf("watch saw %v", seen)
	}
}

func TestTreeOwnersAndIDs(t *testing.T) {
	tr := New()
	n := 100
	tr.Alloc = func(string) int { n++; return n }
	pkg := &Item{Kind: KindAlias, Name: "p", Folder: true, Owner: "pkg:p", Children: []*Item{{Name: "a"}}}
	tr.Add(nil, pkg)
	if pkg.ID != 101 || pkg.Children[0].ID != 102 || pkg.Children[0].Owner != "pkg:p" {
		t.Fatalf("ids from Alloc, owner inherited: %d %d %q", pkg.ID, pkg.Children[0].ID, pkg.Children[0].Owner)
	}
	mine := &Item{Name: "mine"}
	tr.Add(pkg, mine) // the player's item in the package's folder is the package's
	other := &Item{Name: "planted", Owner: "pkg:q"}
	user := &Item{Kind: KindAlias, Name: "user group", Folder: true}
	tr.Add(nil, user)
	tr.Add(user, other)
	if got := tr.Owned(KindAlias, "pkg:q"); len(got) != 1 || got[0] != other {
		t.Fatalf("owned inside another owner's group: %v", got)
	}
	tr.RemoveOwner("pkg:p")
	if tr.Get(KindAlias, mine.ID) != nil || len(tr.Roots(KindAlias)) != 1 {
		t.Fatal("RemoveOwner takes the package's folder with everything in it")
	}
	tr.RemoveOwner("pkg:q")
	if len(user.Children) != 0 || tr.Get(KindAlias, user.ID) == nil {
		t.Fatal("RemoveOwner takes an owner's item out of another owner's group, and leaves the group")
	}
}

func TestWriteXMLKeep(t *testing.T) {
	g := &Item{Kind: KindTimer, Name: "g & <co>", Folder: true, Active: true, Children: []*Item{
		{Kind: KindTimer, Name: "t", Script: "x = 1\x1b", Interval: 1500 * time.Millisecond, Owner: OwnerProfile},
		{Kind: KindTimer, Name: "skip", Owner: "pkg:x"},
	}, Owner: OwnerProfile}
	var b bytes.Buffer
	err := WriteXML(&b, map[string][]*Item{KindTimer: {g}}, func(it *Item) bool { return it.Owner == OwnerProfile })
	if err != nil {
		t.Fatal(err)
	}
	s := b.String()
	for _, want := range []string{`<TimerGroup isActive="yes" isFolder="yes"`, "<name>g &amp; &lt;co&gt;</name>", "<time>00:00:01.500</time>",
		"x = 1&#27;", "<TriggerPackage/>"} {
		if !strings.Contains(s, want) {
			t.Errorf("missing %q in\n%s", want, s)
		}
	}
	if strings.Contains(s, "skip") {
		t.Error("keep left an item in")
	}
}
