// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/png"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	m3 "github.com/waypointmu/gmcpkg/mud3d"
)

type vectors struct {
	Hashes   []struct{ Text, Hash string }
	Quantise []struct {
		Spec map[string]any
		Key  string
	}
	Bad []struct{ Name, Text, Error string }
}

func readVectors(t testing.TB) vectors {
	t.Helper()
	b, err := os.ReadFile("testdata/behaviour.json")
	if err != nil {
		t.Fatal(err)
	}
	var v vectors
	if err := json.Unmarshal(b, &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func file(t testing.TB, name string) []byte {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// The vectors cairn's two libraries share (cairn-lua tests/vectors/mud3d): the refusals through
// this renderer's loading, and the rounding rule.
func TestVectors(t *testing.T) {
	v := readVectors(t)
	for i, q := range v.Quantise {
		s := q.Spec
		got := Quantise(s["heading"], s["elevation"], s["size"], s["palette"], s["damage"], s["lod"], s["step"]).Key()
		if got != q.Key {
			t.Errorf("quantise %d %v: %s, want %s", i, s, got, q.Key)
		}
	}
	if len(v.Bad) != 31 {
		t.Errorf("%d bad files, expected 31", len(v.Bad))
	}
	h := NewStore().NewHolder("pkg:a")
	for _, b := range v.Bad {
		if _, err := h.Load([]byte(b.Text)); err == nil {
			t.Errorf("%s: accepted", b.Name)
		} else if err.Error() != b.Error {
			t.Errorf("%s: %q, want %q", b.Name, err, b.Error)
		}
	}
}

// This renderer rounds to the degree and draws in full unless a node says otherwise.
func TestHostView(t *testing.T) {
	if got := HostView(31.4, 7.6, nil, nil, nil, nil).Key(); got != "31|8|3||" {
		t.Errorf("default: %s", got)
	}
	if got := HostView(31.4, 7.6, nil, nil, 1.0, 10.0).Key(); got != "30|10|1||" {
		t.Errorf("asked: %s", got)
	}
}

// hostile is a model within the limits that is as dear to draw as one can be made: thousands of
// faces over the whole picture, absurd coordinates, huge glows.
func hostile(radius string) []byte {
	var f, bsp []string
	for i := range 11000 {
		f = append(f, "[0,0,0,4,0,1,2,3,1,-2,-3,-10]")
		if i%24 == 0 {
			f = append(f, "[0,0,0,0,0]")
		}
	}
	bsp = append(bsp, fmt.Sprint(len(f)), "0")
	return []byte(`{"mud3d":1,"q":1,` + radius + `"slots":{"a":["#ffffff","#888888","#000000"]},"parts":[["p","pod"]],` +
		`"glows":[[10000,"#ff0000"]],"v":[-10000000,-10000000,0,10000000,-10000000,0,10000000,10000000,0,-10000000,10000000,0],` +
		`"n":[0,0,1000],"f":[` + strings.Join(f, ",") + `],"bsp":[` + strings.Join(bsp, ",") + `]}`)
}

func TestHostileDrawingIsBounded(t *testing.T) {
	for _, radius := range []string{`"radius":0.0000001,`, `"radius":10000000,`, `"halo":[10000000,"#ffffff"],`, ""} {
		m, err := Parse(hostile(radius))
		if err != nil {
			t.Fatal(err)
		}
		for _, el := range []int{90, 0, 40} {
			img := paint(m, rasterise(m, 33, el, 3, 1280, 2), m.known(View{Damage: []string{"pod"}}))
			if img.Rect.Dx() != 1280 {
				t.Fatal("size")
			}
		}
	}
}

func decode(t *testing.T, b []byte) image.Image {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(b))
	if err != nil {
		t.Fatal(err)
	}
	return img
}

func covered(img image.Image) int {
	n := 0
	for y := img.Bounds().Min.Y; y < img.Bounds().Max.Y; y++ {
		for x := img.Bounds().Min.X; x < img.Bounds().Max.X; x++ {
			if _, _, _, a := img.At(x, y).RGBA(); a > 0 {
				n++
			}
		}
	}
	return n
}

func TestStore(t *testing.T) {
	s := NewStore()
	a, b := s.NewHolder("pkg:a"), s.NewHolder("pkg:b")
	ship := file(t, "ship.mud3d")
	ia, err := a.Load(ship)
	if err != nil {
		t.Fatal(err)
	}
	ib, err := b.Load(ship)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := a.Load(ship); err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Models != 1 || st.Loads != 3 || st.Parses != 1 {
		t.Fatalf("one model for one content: %+v", st)
	}
	if ia.ID == ib.ID || ia.Hash != ib.Hash || ia.Hash != m3.Hash(ship) || ia.Faces == 0 || ia.Vertices == 0 {
		t.Fatalf("info %+v %+v", ia, ib)
	}
	props := map[string]any{"model": ia.ID, "heading": 31.0, "pixels": 500.0}
	name := s.Picture("pkg:a", props)
	if name == "" || s.Picture("pkg:b", props) != "" || s.Picture("pkg:a", map[string]any{}) != "" {
		t.Fatalf("only the package that loaded it: %q", name)
	}
	props["heading"] = 31.4
	if s.Picture("pkg:a", props) != name {
		t.Error("a change that rounds to the same view changes nothing")
	}
	props["palette"], props["damage"] = "no_such", []any{"nowhere"}
	if s.Picture("pkg:a", props) != name {
		t.Error("an unknown palette or zone is ignored")
	}
	one, err := s.Request(name + "&w=640")
	if err != nil {
		t.Fatal(err)
	}
	img := decode(t, one)
	if img.Bounds().Dx() != 640 || img.Bounds().Dy() != 480 || covered(img) < 1000 {
		t.Fatalf("picture %v covered %d", img.Bounds(), covered(img))
	}
	two, _ := s.Request(name + "&w=600") // the same size bucket
	if !bytes.Equal(one, two) || s.Stats().Rasters != 1 || s.Stats().Hits != 1 {
		t.Errorf("shared: %+v", s.Stats())
	}
	if len(ia.Zones) > 0 {
		hurt, err := s.Request(name + "&w=640&d=" + ia.Zones[len(ia.Zones)-1])
		if err != nil || bytes.Equal(hurt, one) {
			t.Errorf("damage: %v", err)
		}
		if st := s.Stats(); st.Rasters != 1 || st.Paints != 2 {
			t.Errorf("damage recolours without rasterising: %+v", st)
		}
	}
	draft, err := s.Request(name + "&w=640&draft=1")
	if err != nil || decode(t, draft).Bounds().Dx() != 320 {
		t.Errorf("draft: %v", err)
	}
	for _, bad := range []string{"", "x?az=0", name, name + "&w=-1", strings.Replace(name, "az=", "az=1000", 1) + "&w=64"} {
		if _, err := s.Request(bad); err == nil {
			t.Errorf("%q was drawn", bad)
		}
	}

	rec := httptest.NewRecorder()
	s.ServeHTTP(rec, httptest.NewRequest("GET", Prefix+name+"&w=64", nil))
	if rec.Code != 200 || rec.Header().Get("Content-Type") != "image/png" {
		t.Errorf("http %d", rec.Code)
	}

	a.Unload(ia.ID)
	a.Unload(ia.ID) // twice
	a.Unload(ib.ID) // not a's
	if st := s.Stats(); st.Loads != 2 || st.Models != 1 {
		t.Fatalf("%+v", st)
	}
	a.Close()
	if s.Stats().Models != 1 {
		t.Fatal("b still holds it")
	}
	b.Close()
	if st := s.Stats(); st.Models != 0 || st.Loads != 0 || st.Pictures != 0 || st.PictureBytes != 0 || st.IDBytes != 0 || st.ModelBytes != 0 {
		t.Fatalf("all freed: %+v", st)
	}
	if _, err := s.Request(name + "&w=640"); err != ErrGone {
		t.Errorf("gone: %v", err)
	}
}

func TestLimits(t *testing.T) {
	s := NewStore()
	h := s.NewHolder("pkg:a")
	info, err := h.Load(file(t, "ship.mud3d"))
	if err != nil {
		t.Fatal(err)
	}
	for range maxLoads - 1 {
		if _, err := h.Load(file(t, "ship.mud3d")); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := h.Load(file(t, "ship.mud3d")); err == nil {
		t.Fatal("no bound on loads")
	}
	h.Limit(3000)
	name := s.Picture("pkg:a", map[string]any{"model": info.ID})
	var wg sync.WaitGroup
	for i := range 40 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := s.Request(strings.Replace(name, "az=35", fmt.Sprintf("az=%d", i*5), 1) + "&w=96"); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	if st := s.Stats(); st.PictureBytes > 3000 {
		t.Errorf("limit: %+v", st)
	}
}

// A compiled model loads as its source does and draws the same picture, byte for byte.
func TestCompiled(t *testing.T) {
	src := file(t, "ship.mud3d")
	bin, err := m3.Convert(src)
	if err != nil {
		t.Fatal(err)
	}
	s := NewStore()
	h := s.NewHolder("pkg:a")
	var pics [][]byte
	var hashes []string
	for _, b := range [][]byte{src, bin} {
		info, err := h.Load(b)
		if err != nil {
			t.Fatal(err)
		}
		p, err := s.Request(s.Picture("pkg:a", map[string]any{"model": info.ID}) + "&w=320")
		if err != nil {
			t.Fatal(err)
		}
		pics, hashes = append(pics, p), append(hashes, info.Hash)
	}
	if !bytes.Equal(pics[0], pics[1]) || hashes[1] != m3.Hash(bin) {
		t.Error("the two forms differ")
	}
}

func TestReadAheadAndPreDraw(t *testing.T) {
	s := NewStore()
	h := s.NewHolder("pkg:a")
	files := [][]byte{file(t, "ship.mud3d"), []byte("{nonsense"), nil}
	i := 0
	done := make(chan struct{})
	h.ReadAhead(func() []byte {
		b := files[i]
		if i++; i == len(files) {
			close(done)
		}
		return b
	})
	<-done
	wait := func(what string, ok func() bool) {
		t.Helper()
		for range 500 {
			if ok() {
				return
			}
			time.Sleep(2 * time.Millisecond)
		}
		t.Fatal(what)
	}
	warm := func() int { s.mu.Lock(); defer s.mu.Unlock(); return s.warm.len() }
	wait("not read ahead", func() bool { return warm() == 1 })
	info, err := h.Load(files[0])
	if err != nil || warm() != 0 || s.Stats().Models != 1 {
		t.Fatalf("load of a model read ahead: %v %d", err, warm())
	}
	name := s.Picture("pkg:a", map[string]any{"model": info.ID, "heading": 10.0, "elevation": 0.0})
	if _, err := s.Request(name + "&w=96&next=11"); err != nil {
		t.Fatal(err)
	}
	wait("the next angle was not drawn", func() bool { return s.Stats().Paints == 2 })
	hits := s.Stats().Hits
	if _, err := s.Request(strings.Replace(name, "az=10", "az=11", 1) + "&w=96"); err != nil || s.Stats().Hits != hits+1 {
		t.Error("the next angle is not from the cache")
	}
	h.Close()
	if warm() != 0 || s.Stats().Models != 0 {
		t.Error("not freed")
	}
}

func TestLargestFirst(t *testing.T) {
	q := &queue{free: 1}
	q.enter(0)
	var mu sync.Mutex
	var order []int
	var wg sync.WaitGroup
	for i, p := range []int{96, 640, idle, 320 + draftBoost, 640} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			q.enter(p)
			mu.Lock()
			order = append(order, i)
			mu.Unlock()
			q.leave()
		}()
		for q.waiting() != i+1 {
			time.Sleep(time.Millisecond)
		}
	}
	q.leave()
	wg.Wait()
	if fmt.Sprint(order) != "[3 1 4 0 2]" {
		t.Errorf("order %v", order)
	}
}

func FuzzParse(f *testing.F) {
	v := readVectors(f)
	for _, b := range v.Bad {
		f.Add([]byte(b.Text))
	}
	f.Add(file(f, "box.mud3d"))
	f.Add(file(f, "ship.mud3d"))
	for _, name := range []string{"box.mud3d", "ship.mud3d"} {
		b, err := m3.Convert(file(f, name))
		if err != nil {
			f.Fatal(err)
		}
		f.Add(b)
	}
	// the readers are fuzzed in gmcpkg; here, whatever they accept must draw
	f.Fuzz(func(t *testing.T, text []byte) {
		m, err := Parse(text)
		if err != nil {
			if !strings.HasPrefix(err.Error(), "mud3d:") || err.Error() == "mud3d: the model cannot be read" {
				t.Fatalf("%v on %q", err, text)
			}
			return
		}
		view := View{Az: 35, El: 30, Damage: m.Zones}
		if len(m.Palettes) > 0 {
			view.Palette = m.Palettes[0]
		}
		for lod := range 4 {
			paint(m, rasterise(m, view.Az, view.El, lod, 96, samples(96)), view)
		}
	})
}
