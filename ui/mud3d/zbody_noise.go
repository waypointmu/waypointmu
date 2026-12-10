// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

// The noise of the planets and stars. It is written twice, here and in the GLSL of the WebGL renderer
// (frontend/src/lib/planetGL.ts), and the two agree: a hash on unsigned 32-bit integers (which wrap the same way in both),
// gradient noise from it (Perlin's improved gradients), fractal sums, and cellular noise. A test holds sample values that the
// shader is checked against (frontend/webgl-lab/noise.html).

var gradTab = [16][3]float32{
	{1, 1, 0}, {-1, 1, 0}, {1, -1, 0}, {-1, -1, 0},
	{1, 0, 1}, {-1, 0, 1}, {1, 0, -1}, {-1, 0, -1},
	{0, 1, 1}, {0, -1, 1}, {0, 1, -1}, {0, -1, -1},
	{1, 1, 0}, {-1, 1, 0}, {0, -1, 1}, {0, -1, -1},
}

func hash3(x, y, z, s uint32) uint32 {
	h := s ^ (x * 0x9E3779B1) ^ (y * 0x85EBCA77) ^ (z * 0xC2B2AE3D)
	h ^= h >> 15
	h *= 0x2C1B3C6D
	h ^= h >> 12
	h *= 0x297A2D39
	h ^= h >> 15
	return h
}

// hashf is a hash as a number from 0 to 1.
func bhashf(x, y, z, s uint32) float32 { return float32(hash3(x, y, z, s)>>8) / 16777216 }

func ffloor(x float32) float32 {
	i := float32(int32(x))
	if i > x {
		return i - 1
	}
	return i
}

func fade(t float32) float32 { return t * t * t * (t*(t*6-15) + 10) }

func lerp(a, b, t float32) float32 { return a + (b-a)*t }

func gcorner(ix, iy, iz uint32, s uint32, dx, dy, dz float32) float32 {
	g := &gradTab[hash3(ix, iy, iz, s)&15]
	return g[0]*dx + g[1]*dy + g[2]*dz
}

// gnoise is gradient noise, roughly from -1 to 1.
func gnoise(px, py, pz float32, s uint32) float32 {
	fx, fy, fz := ffloor(px), ffloor(py), ffloor(pz)
	x, y, z := px-fx, py-fy, pz-fz
	ix, iy, iz := uint32(int32(fx)), uint32(int32(fy)), uint32(int32(fz))
	u, v, w := fade(x), fade(y), fade(z)
	n000 := gcorner(ix, iy, iz, s, x, y, z)
	n100 := gcorner(ix+1, iy, iz, s, x-1, y, z)
	n010 := gcorner(ix, iy+1, iz, s, x, y-1, z)
	n110 := gcorner(ix+1, iy+1, iz, s, x-1, y-1, z)
	n001 := gcorner(ix, iy, iz+1, s, x, y, z-1)
	n101 := gcorner(ix+1, iy, iz+1, s, x-1, y, z-1)
	n011 := gcorner(ix, iy+1, iz+1, s, x, y-1, z-1)
	n111 := gcorner(ix+1, iy+1, iz+1, s, x-1, y-1, z-1)
	return lerp(lerp(lerp(n000, n100, u), lerp(n010, n110, u), v), lerp(lerp(n001, n101, u), lerp(n011, n111, u), v), w)
}

// fbm is fractal noise of up to 8 octaves, scaled to about -1 to 1.
func fbm(px, py, pz float32, s uint32, oct int, gain float32) float32 {
	var sum, amp, norm float32 = 0, 1, 0
	for i := 0; i < 8; i++ {
		if i >= oct {
			break
		}
		sum += amp * gnoise(px, py, pz, s)
		norm += amp
		amp *= gain
		px, py, pz = px*2+13.7, py*2+7.3, pz*2+19.1
	}
	return sum / norm * 1.35
}

// cell is cellular noise: the distances to the nearest and the second nearest of the jittered points of a unit grid, and a
// number from 0 to 1 that belongs to the nearest one.
func cell(px, py, pz float32, s uint32) (f1, f2, id float32) {
	fx, fy, fz := ffloor(px), ffloor(py), ffloor(pz)
	ix, iy, iz := uint32(int32(fx)), uint32(int32(fy)), uint32(int32(fz))
	f1, f2 = 8, 8
	for k := int32(-1); k <= 1; k++ {
		for j := int32(-1); j <= 1; j++ {
			for i := int32(-1); i <= 1; i++ {
				cx, cy, cz := ix+uint32(i), iy+uint32(j), iz+uint32(k)
				h := hash3(cx, cy, cz, s)
				jx := float32(h&255)/255*0.9 + 0.05
				jy := float32((h>>8)&255)/255*0.9 + 0.05
				jz := float32((h>>16)&255)/255*0.9 + 0.05
				dx := float32(i) + jx - (px - fx)
				dy := float32(j) + jy - (py - fy)
				dz := float32(k) + jz - (pz - fz)
				d := sqrt32(dx*dx + dy*dy + dz*dz)
				if d < f1 {
					f2 = f1
					f1 = d
					id = float32(h>>24) / 255
				} else if d < f2 {
					f2 = d
				}
			}
		}
	}
	return
}
