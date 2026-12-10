// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import "math"

// The demo fleet of the WebGL stage (frontend/src/lib/mud3deStageDemo.ts), the same random numbers and the same
// motion, so the scenes the two renderers are measured on are the same scene.

func zRng(seed uint32) func() float64 {
	s := seed
	return func() float64 {
		s += 0x6d2b79f5
		x := s
		x = (x ^ (x >> 15)) * (x | 1)
		x ^= x + (x^(x>>7))*(x|61)
		return float64(x^(x>>14)) / 4294967296
	}
}

// ZFleet is a fleet of ships flying about, an asteroid field, a planet and a star.
type ZFleet struct {
	Objects      *ZObjects
	Ships, Rocks int
	Planet, Star *ZBody
	Cam          ZCamera
	Time         float64
	fixed        bool
	vel          []float32
	spin         []float32
}

// NewZFleet makes the fleet of makeFleet(): models are the scene's ship models, rock the index of the rock model.
func NewZFleet(s *ZScene, ships []int, rock int, nShips, nRocks, near int, seed uint32, planet bool) *ZFleet {
	R := zRng(seed)
	f := &ZFleet{Objects: NewZObjects(nShips + nRocks), Ships: nShips, Rocks: nRocks}
	o := f.Objects
	f.vel = make([]float32, (nShips+nRocks)*3)
	f.spin = make([]float32, nShips+nRocks)
	for i := range nShips {
		nearShip := i < near
		var dist float64
		if nearShip {
			dist = 900 + R()*1400
		} else {
			dist = math.Exp(math.Log(1500) + R()*(math.Log(80000)-math.Log(1500)))
		}
		spread := 100.0
		if nearShip {
			spread = 36
		}
		az := (R() - 0.5) * spread * math.Pi / 180
		el := (R() - 0.5) * 40 * math.Pi / 180
		mi := ships[int(math.Floor(R()*float64(len(ships))))]
		sm := s.models[mi]
		o.Model[i] = uint16(mi)
		o.Size[i] = float32(sm.SizeM * (0.8 + R()*0.5))
		o.Palette[i] = uint16(math.Floor(R() * float64(len(sm.Pal))))
		o.PX[i], o.PY[i], o.PZ[i] = dist*math.Cos(el)*math.Cos(az), dist*math.Cos(el)*math.Sin(az), dist*math.Sin(el)
		o.Heading[i], o.Pitch[i], o.Roll[i] = float32(R()*360), float32((R()-0.5)*30), float32((R()-0.5)*40)
		if R() < 0.2 {
			o.Hurt[i] = uint32(math.Floor(R() * 7))
		}
		f.vel[i*3], f.vel[i*3+1], f.vel[i*3+2] = float32((R()-0.5)*300), float32((R()-0.5)*300), float32((R()-0.5)*60)
		f.spin[i] = float32((R() - 0.5) * 20)
	}
	fc := [3]float64{30000, 6000, -800}
	for j := range nRocks {
		i := nShips + j
		a := R() * math.Pi * 2
		rr := 9000 + R()*9000
		o.Model[i], o.Palette[i] = uint16(rock), 0
		o.Size[i] = float32(60 + R()*R()*500)
		o.PX[i], o.PY[i], o.PZ[i] = fc[0]+math.Cos(a)*rr, fc[1]+math.Sin(a)*rr, fc[2]+(R()-0.5)*2500
		o.Heading[i], o.Pitch[i], o.Roll[i] = float32(R()*360), float32(R()*360), float32(R()*360)
		f.spin[i] = float32((R() - 0.5) * 30)
	}
	o.N = nShips + nRocks
	f.Cam = ZCamera{FovDeg: 60}
	if planet {
		f.Planet = &ZBody{X: 2.2e7, Y: -1.1e7, Z: 3e6, RadiusM: 6.4e6, Colour: [3]float32{0.25, 0.5, 0.85}, Atmosphere: [3]float32{0.45, 0.7, 1}, Bands: 5}
	}
	f.Star = &ZBody{X: 4e10, Y: 1.3e11, Z: 4.5e10, RadiusM: 4e9, Colour: [3]float32{1, 0.85, 0.55}}
	f.Step(0)
	return f
}

// Freeze fixes the camera at a heading and elevation and the time, as the WebGL lab's ?t= does.
func (f *ZFleet) Freeze(heading, elevation, t float64) {
	f.fixed = true
	f.Time = t
	f.Cam.Heading, f.Cam.Elevation = heading, elevation
	f.Cam.X, f.Cam.Y, f.Cam.Z = 0, 0, 0
}

// Step moves the fleet and the camera by dt seconds.
func (f *ZFleet) Step(dt float64) {
	f.Time += dt
	t := f.Time
	if !f.fixed {
		f.Cam.Heading = 25 * math.Sin(t*0.6)
		f.Cam.Elevation = 4 * math.Sin(t*0.4)
		f.Cam.X, f.Cam.Y, f.Cam.Z = 800*math.Sin(t*0.25), 400*math.Cos(t*0.3), 0
	}
	o := f.Objects
	d := float32(dt)
	for i := 0; i < o.N; i++ {
		if i < f.Ships {
			o.PX[i] += float64(f.vel[i*3] * d)
			o.PY[i] += float64(f.vel[i*3+1] * d)
			o.PZ[i] += float64(f.vel[i*3+2] * d)
		}
		o.Heading[i] += f.spin[i] * d
	}
}
