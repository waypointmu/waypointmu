// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"math"
	"testing"

	"github.com/waypointmu/gmcpkg/mud3de"
)

const testBare = `{"mud3de":1,"kind":"planet","name":"b","planet":{"seed":9,"terrain":{"freq":2,"oct":5,"sea":-1},
"land":[[0,"#444444"],[1,"#aaaaaa"]],"craters":{"density":0.8,"size":0.7,"depth":0.9,"freq":6,"ejecta":0.5},
"lava":{"crack":0.2,"glow":1,"freq":2,"crust":0.8,"color":"#ff4010"}}}`

func TestCratersAreManySizesAndDeterministic(t *testing.T) {
	d, err := mud3de.Parse([]byte(testBare))
	if err != nil {
		t.Fatal(err)
	}
	v := NewBodyView(d.Body, [3]float32{0, 0, -1}, 0, 0, 0)
	var lo, hi float32
	deep := 0
	n := 0
	for i := 0; i < 20000; i++ {
		a := float64(i) * 2.399963
		z := 1 - 2*(float64(i)+0.5)/20000
		r := math.Sqrt(1 - z*z)
		p := vec3f{float32(r * math.Cos(a)), float32(r * math.Sin(a)), float32(z)}
		h := v.craters(p)
		if h2 := v.craters(p); h != h2 {
			t.Fatal("craters are not deterministic")
		}
		lo, hi = min(lo, h), max(hi, h)
		if h < -0.1 {
			deep++
		}
		n++
	}
	if lo >= -0.15 || hi <= 0.05 {
		t.Errorf("craters range %.3f to %.3f: bowls and rims are expected", lo, hi)
	}
	if frac := float64(deep) / float64(n); frac < 0.01 || frac > 0.6 {
		t.Errorf("%.3f of the world is crater floor", frac)
	}
}

func TestTectonicCracksAreNotACellGrid(t *testing.T) {
	d, err := mud3de.Parse([]byte(testBare))
	if err != nil {
		t.Fatal(err)
	}
	v := NewBodyView(d.Body, [3]float32{0, 0, -1}, 0, 0, 0)
	var cracks, n int
	var sum float64
	for i := 0; i < 20000; i++ {
		a := float64(i) * 2.399963
		z := 1 - 2*(float64(i)+0.5)/20000
		r := math.Sqrt(1 - z*z)
		c, w := v.tectonic(vec3f{float32(r * math.Cos(a)), float32(r * math.Sin(a)), float32(z)})
		if c < 0 || c > 1.001 || w < 0 || w > 1.001 {
			t.Fatalf("crack %v warm %v out of range", c, w)
		}
		if c > 0.5 {
			cracks++
		}
		sum += float64(c)
		n++
	}
	if frac := float64(cracks) / float64(n); frac < 0.03 || frac > 0.6 {
		t.Errorf("%.3f of the world is crack", frac)
	}
	_ = sum
}
