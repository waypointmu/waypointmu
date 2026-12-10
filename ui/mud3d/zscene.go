// SPDX-License-Identifier: GPL-3.0-or-later

package mud3d

import (
	"image"
	"math"
	"runtime"
	"sync"
	"sync/atomic"
	"time"
)

// ZScene draws many models in one picture with no GPU: the software twin of the Studio's WebGL stage
// (frontend/src/lib/mud3deStageGL.ts). It is the viewscreen for a machine that has no graphics hardware.
//
//   - one perspective camera, one depth buffer and one outline pass for the whole frame (not one per ship);
//   - the level of detail of each object comes from its size on the screen (level 3 near ... level 0 far, a lit dot
//     below about 12 px, nothing below 2 px), with the same hysteresis as the WebGL stage;
//   - the polygons of a model are shared by all its instances; each instance only transforms the vertices and the
//     light for itself, into pooled arrays that live from one frame to the next (nothing is allocated in a frame);
//   - triangles are put into horizontal bands and the bands are filled by a pool of goroutines; the outline and the
//     resolve are shared among the pool too, and every result is independent of the number of goroutines;
//   - an optional impostor cache draws a ship that is small on the screen as a picture of it (kept per model, level,
//     palette, damage and a coarse view direction), so far ships cost a blit instead of a rasterisation;
//   - the planet, the star and the asteroids are drawn as the WebGL stage draws them (an analytic sphere, a disc with a
//     corona, instances of a rock), and the picture can be drawn at a fraction of its size and scaled up.

// the size on the screen (diameter of an object's bounding sphere, in pixels) at which level 0, 1, 2 and 3 begin
var sceneLodPx = [4]float32{12, 42, 120, 280}

const (
	sceneSpriteMaxPx = 12 // below this an object is a lit dot
	sceneCullPx      = 2  // below this it is not drawn
	sceneLevels      = 4
	sceneFar         = 1e12
)

// ZSceneModel is one model for the scene: four levels of detail and the colour tables of each palette.
type ZSceneModel struct {
	Name   string
	SizeM  float64
	Radius float32
	Levels [sceneLevels]*ZModel
	Pal    []string // palette names; index 0 is the model's own

	rows   [sceneLevels][]int32   // [level][palette] first table row; slot s is rows 2s (as it is) and 2s+1 (damaged)
	planeD [sceneLevels][]float32 // [level][face] the plane of the face: n . v
	fslot  [sceneLevels][]int32   // [level][face] 2*slot
	fzone  [sceneLevels][]uint8   // [level][face] zone index (255: none)
	idx    int
}

// ZObjects are the objects of a scene, as arrays that a caller updates in place.
type ZObjects struct {
	N                          int
	PX, PY, PZ                 []float64 // metres
	Heading, Pitch, Roll, Size []float32 // degrees; Size is the longest dimension of the object in metres
	Model, Palette             []uint16
	Hurt                       []uint32 // bit i set: zone i of the model is damaged
}

// NewZObjects makes room for n objects.
func NewZObjects(n int) *ZObjects {
	return &ZObjects{PX: make([]float64, n), PY: make([]float64, n), PZ: make([]float64, n),
		Heading: make([]float32, n), Pitch: make([]float32, n), Roll: make([]float32, n), Size: make([]float32, n),
		Model: make([]uint16, n), Palette: make([]uint16, n), Hurt: make([]uint32, n)}
}

// ZCamera is a perspective camera: heading about z, elevation up, vertical field of view.
type ZCamera struct {
	X, Y, Z, Heading, Elevation, FovDeg float64
}

// ZBody is a planet or a star, drawn analytically.
type ZBody struct {
	X, Y, Z, RadiusM float64
	Colour           [3]float32 // 0 to 1
	Atmosphere       [3]float32
	Bands            float32
}

// ZSceneOptions is one drawing.
type ZSceneOptions struct {
	W, H          int
	Scale         float64 // 1, 0.75, 0.5: the picture is drawn at this fraction of W x H and scaled up; 0 means 1
	Outline       bool
	AA            int  // 0 none; 1 soften the pixels at an edge; 2 draw at twice the size and average (the GPU's way)
	Stars         bool // the background stars
	Impostors     bool
	ImpostorMaxPx float32 // ships smaller than this on the screen are drawn from the cache; 0 means 128
	Workers       int     // goroutines; 0 picks by the machine
}

// ZSceneStats says what the last drawing did and where its time went.
type ZSceneStats struct {
	Clear, Objects, Setup, Raster, Outline, AA, Resolve time.Duration
	Instances, Meshes, Dots, Impostors, Culled          int
	PerLevel                                            [sceneLevels]int
	Triangles, Binned                                   int // of the meshes drawn at their level; and (triangle, band) pairs kept
	ImpHits, ImpMisses                                  int
	RW, RH                                              int // the buffers
}

// Total is the whole drawing.
func (s ZSceneStats) Total() time.Duration {
	return s.Clear + s.Objects + s.Setup + s.Raster + s.Outline + s.AA + s.Resolve
}

type zBin struct{ inst, tri int32 } // tri < 0: the instance is a dot or an impostor blit

const (
	instMesh = iota
	instDot
	instImp
)

// zInst is one object that is on the screen this frame.
type zInst struct {
	kind    uint8
	lod     uint8
	sm      *ZSceneModel
	m       *ZModel
	obj     int32
	vb, cb  int32 // offsets into the pools of vertices and of corners (or faces for a flat model)
	keyBase int32 // the key of part p of this instance is keyBase+p, so two parts of one ship, and two ships, differ
	row     int32 // first table row of the palette at this level
	hurt    uint32
	scale   float32
	a       [9]float32 // model axes in view space, row-major
	t       [3]float32 // model origin in view space
	camL    [3]float32 // camera in model coordinates
	lightL  [3]float32
	// dot and impostor
	sx, sy, w, rpx float32
	imp            *zImp
	k              float32 // impostor: source pixels per destination pixel
	band0, band1   int32
}

// ZScene is not safe for two drawings at once.
type ZScene struct {
	models []*ZSceneModel
	tabs   []uint32 // 17 band colours per row
	rims   []uint32 // per row: the outline colour
	rowTot int32

	prevLod []uint8

	// frame state
	W, H, RW, RH, ss int
	fPx, fLod, T     float32
	insts            []zInst
	psx, psy, pw     []float32 // pooled vertex positions: x, y on the screen, 1/depth
	pnl              []float32 // pooled N.L per corner (smooth) or per face (flat)
	bands, chunks    int
	bandH            int
	bins             [][][]zBin // [chunk][band]
	chunkEnd         []int      // chunk c handles instances [chunkEnd[c-1], chunkEnd[c])

	zb, stampZ     []float32 // 1/depth of the nearest surface; the outline's best
	key, trow      []int32   // face key (-1 nothing, -2 drawn but not a ship's polygon); table row
	col, stampC    []uint32
	ln             []uint8
	rmin, rmax     []int32 // per row: the columns drawn
	ext0, ext1     []int32 // per row: and after the outline
	occ            []uint8 // per row and 16 pixels: something was drawn here or next to here (the resolve skips the sky)
	segW           int
	edgeL, touched [][]int32
	aaOut          [][]uint32 // pairs: pixel, colour
	pool           *zpool
	poolN          int

	// the background and bodies
	starDirs   []float32 // 4 per star: direction and brightness
	rockModel  *ZSceneModel
	imp        map[impKey]*zImp
	impRend    map[*ZModel]*ZRenderer
	cam        ZCamera
	basis      [3][3]float32 // right, up, dir
	light      [3]float32
	planet     *zPlanet
	opts       ZSceneOptions
	dst        *image.NRGBA
	statsLive  ZSceneStats
	Stats      ZSceneStats
	fnClear    func(int)
	fnSetup    func(int)
	fnRaster   func(int)
	fnEdge     func(int)
	fnStamp    func(int)
	fnAA       func(int)
	fnAAApply  func(int)
	fnResolve  func(int)
	rowBlocks  int
	outlineOn  bool
	resolveStd int // rows per resolve task
}

// NewZScene makes an empty scene; add models, then draw frames.
func NewZScene() *ZScene {
	s := &ZScene{imp: map[impKey]*zImp{}, impRend: map[*ZModel]*ZRenderer{}}
	s.fnClear, s.fnSetup, s.fnRaster = s.taskClear, s.taskSetup, s.taskRaster
	s.fnEdge, s.fnStamp, s.fnAA, s.fnAAApply, s.fnResolve = s.taskEdge, s.taskStamp, s.taskAA, s.taskAAApply, s.taskResolve
	s.initStars()
	return s
}

// AddModel registers a model from its four levels (a model with fewer levels gets its last one for the missing
// ones) and returns its index. sizeM is the real longest dimension used by the demo fleet; 0 takes the model's own.
func (s *ZScene) AddModel(name string, levels []*ZModel, sizeM float64) int {
	return s.AddModelPalettes(name, levels, sizeM, nil)
}

// AddModelPalettes is AddModel with the palettes the scene may pick from named: index 0 is the model's own colours,
// then these (nil takes every palette the model has), so a caller that draws the same fleet as another renderer can
// make the lists the same.
func (s *ZScene) AddModelPalettes(name string, levels []*ZModel, sizeM float64, palettes []string) int {
	sm := &ZSceneModel{Name: name, SizeM: sizeM}
	for l := range sceneLevels {
		sm.Levels[l] = levels[min(l, len(levels)-1)]
	}
	top := sm.Levels[sceneLevels-1]
	sm.Radius = top.Radius
	if sm.SizeM == 0 {
		sm.SizeM = top.SizeM
	}
	if palettes == nil {
		palettes = top.Palettes
	}
	sm.Pal = append([]string{""}, palettes...)
	for l := range sceneLevels {
		lv := sm.Levels[l]
		sm.rows[l] = make([]int32, len(sm.Pal))
		for p, pn := range sm.Pal {
			tabs, rims, _ := lv.buildTables(ZOptions{Palette: pn, Outline: OutlineLight})
			sm.rows[l][p] = s.rowTot
			for _, t := range tabs {
				s.tabs = append(s.tabs, t[:]...)
			}
			s.rims = append(s.rims, rims...)
			s.rowTot += int32(len(tabs))
		}
		sm.planeD[l] = make([]float32, len(lv.face))
		sm.fslot[l] = make([]int32, len(lv.face))
		sm.fzone[l] = make([]uint8, len(lv.face))
		seen := make([]bool, len(lv.face))
		for t, f := range lv.triFace {
			if seen[f] {
				continue
			}
			seen[f] = true
			v := lv.cv[lv.tri[3*t]]
			n := lv.face[f].n
			sm.planeD[l][f] = n[0]*lv.vx[v] + n[1]*lv.vy[v] + n[2]*lv.vz[v]
		}
		for f, fc := range lv.face {
			sm.fslot[l][f] = 2 * fc.slot
			z := lv.partZone[fc.part]
			if z < 0 || z > 31 {
				z = 255
			}
			sm.fzone[l][f] = uint8(z)
		}
	}
	sm.idx = len(s.models)
	s.models = append(s.models, sm)
	return sm.idx
}

// ---- a pool of goroutines that survives from frame to frame, so a frame starts no goroutines ----

type zpool struct {
	n     int
	wake  []chan struct{}
	done  sync.WaitGroup
	fn    func(int)
	tasks int32
	next  atomic.Int32
}

func newZPool(n int) *zpool {
	p := &zpool{n: n}
	p.wake = make([]chan struct{}, n)
	for i := 1; i < n; i++ {
		p.wake[i] = make(chan struct{})
		go func(c chan struct{}) {
			for range c {
				p.work()
				p.done.Done()
			}
		}(p.wake[i])
	}
	return p
}

func (p *zpool) work() {
	for {
		t := int(p.next.Add(1)) - 1
		if t >= int(p.tasks) {
			return
		}
		p.fn(t)
	}
}

func (p *zpool) run(tasks int, fn func(int)) {
	if p.n <= 1 || tasks <= 1 {
		for t := range tasks {
			fn(t)
		}
		return
	}
	p.fn, p.tasks = fn, int32(tasks)
	p.next.Store(0)
	p.done.Add(p.n - 1)
	for i := 1; i < p.n; i++ {
		p.wake[i] <- struct{}{}
	}
	p.work()
	p.done.Wait()
}

func (p *zpool) close() {
	for i := 1; i < p.n; i++ {
		close(p.wake[i])
	}
}

// Close stops the goroutines of the pool.
func (s *ZScene) Close() {
	if s.pool != nil {
		s.pool.close()
		s.pool = nil
	}
}

func (s *ZScene) ensureBuffers(RW, RH int) {
	if s.RW == RW && s.RH == RH && s.zb != nil {
		return
	}
	s.RW, s.RH = RW, RH
	n := RW * RH
	s.zb, s.stampZ = make([]float32, n), make([]float32, n)
	s.key, s.trow = make([]int32, n), make([]int32, n)
	s.col, s.stampC = make([]uint32, n), make([]uint32, n)
	s.ln = make([]uint8, n)
	s.rmin, s.rmax = make([]int32, RH), make([]int32, RH)
	s.ext0, s.ext1 = make([]int32, RH), make([]int32, RH)
	s.segW = (RW >> 4) + 3
	s.occ = make([]uint8, RH*s.segW)
}

func ceilDiv(a, b int) int { return (a + b - 1) / b }

// mark records that pixels xs to xe of row y were drawn: the resolve visits only the 16-pixel pieces that have been.
func (s *ZScene) mark(y, xs, xe int) {
	o := s.occ[y*s.segW : (y+1)*s.segW]
	for g := max(0, xs>>4); g <= min(len(o)-1, (xe>>4)+2); g++ {
		o[g] = 1
	}
}

// ---- one frame ----

// Render draws a frame into dst (made if nil, or if it has the wrong size) and returns it.
func (s *ZScene) Render(dst *image.NRGBA, cam ZCamera, star, planet *ZBody, objs *ZObjects, o ZSceneOptions) *image.NRGBA {
	W, H := max(2, o.W), max(2, o.H)
	if dst == nil || dst.Rect.Dx() != W || dst.Rect.Dy() != H {
		dst = image.NewNRGBA(image.Rect(0, 0, W, H))
	}
	sc := o.Scale
	if sc <= 0 || sc > 1 {
		sc = 1
	}
	ss := 1
	if o.AA == 2 {
		ss = 2
	}
	RW, RH := max(2, int(math.Round(float64(W)*sc)))*ss, max(2, int(math.Round(float64(H)*sc)))*ss
	s.W, s.H, s.ss = W, H, ss
	s.opts, s.dst, s.cam = o, dst, cam
	workers := o.Workers
	if workers <= 0 {
		workers = runtime.NumCPU()
	}
	workers = max(1, min(workers, 32))
	if s.pool == nil || s.poolN != workers {
		s.Close()
		s.pool, s.poolN = newZPool(workers), workers
	}
	s.ensureBuffers(RW, RH)
	s.statsLive = ZSceneStats{RW: RW, RH: RH}
	s.fPx = float32(RH) / 2 / float32(math.Tan(cam.FovDeg*math.Pi/360))
	s.fLod = s.fPx // as the WebGL stage: the level comes from the size in the pixels that are drawn, super-sampled ones too
	s.T = 3.5 / s.fPx
	s.outlineOn = o.Outline

	// bands of rows for the fill; chunks of objects for the setup
	s.bandH = max(8, ceilDiv(RH, workers*3))
	s.bands = ceilDiv(RH, s.bandH)
	s.chunks = workers
	s.rowBlocks = workers

	// the camera axes (as the model viewer: heading about z, elevation up)
	a, e := cam.Heading*math.Pi/180, cam.Elevation*math.Pi/180
	ca, sa, ce, se := math.Cos(a), math.Sin(a), math.Cos(e), math.Sin(e)
	s.basis = [3][3]float32{{float32(sa), float32(-ca), 0}, {float32(-se * ca), float32(-se * sa), float32(ce)}, {float32(ce * ca), float32(ce * sa), float32(se)}}
	s.light = [3]float32{0.5, 0.3, 0.8}
	if star != nil {
		lx, ly, lz := star.X-cam.X, star.Y-cam.Y, star.Z-cam.Z
		l := math.Sqrt(lx*lx + ly*ly + lz*lz)
		if l > 0 {
			s.light = [3]float32{float32(lx / l), float32(ly / l), float32(lz / l)}
		}
	}

	t1 := time.Now()
	s.pool.run(workers*2, s.fnClear)
	s.statsLive.Clear = time.Since(t1)

	// the background: the sky, its stars and the star
	t1 = time.Now()
	s.background(star, o.Stars)
	s.statsLive.Clear += time.Since(t1)

	t1 = time.Now()
	s.planet = nil
	if planet != nil {
		s.planet = s.planetFor(planet, cam)
	}
	s.collect(objs, o)
	s.statsLive.Objects = time.Since(t1)

	t1 = time.Now()
	s.pool.run(s.chunks, s.fnSetup)
	s.statsLive.Setup = time.Since(t1)

	t1 = time.Now()
	s.pool.run(s.bands, s.fnRaster)
	s.statsLive.Raster = time.Since(t1)

	t1 = time.Now()
	s.finishRows()
	if o.Outline {
		s.pool.run(s.rowBlocks, s.fnEdge)
		s.pool.run(s.rowBlocks, s.fnStamp)
	}
	s.statsLive.Outline = time.Since(t1)

	t1 = time.Now()
	if o.AA == 1 && o.Outline {
		s.pool.run(s.rowBlocks, s.fnAA)
		s.pool.run(s.rowBlocks, s.fnAAApply)
	}
	s.statsLive.AA = time.Since(t1)

	t1 = time.Now()
	s.resolveStd = max(8, ceilDiv(H, workers*3))
	s.pool.run(ceilDiv(H, s.resolveStd), s.fnResolve)
	s.statsLive.Resolve = time.Since(t1)

	s.Stats = s.statsLive
	return dst
}

// taskClear empties the buffers (two tasks per worker): rows of the buffers, and the background of the picture.
func (s *ZScene) taskClear(t int) {
	n := s.pool.n * 2
	y0, y1 := s.RH*t/n, s.RH*(t+1)/n
	W := s.RW
	zb, key, col, ln := s.zb[y0*W:y1*W], s.key[y0*W:y1*W], s.col[y0*W:y1*W], s.ln[y0*W:y1*W]
	clear(zb)
	clear(col)
	clear(ln)
	clear(s.occ[y0*s.segW : y1*s.segW])
	for i := range key {
		key[i] = -1
	}
	for y := y0; y < y1; y++ {
		s.rmin[y], s.rmax[y] = int32(s.RW), -1
	}
	// the sky
	d0, d1 := s.H*t/n, s.H*(t+1)/n
	row := s.dst.Pix[d0*s.dst.Stride : d1*s.dst.Stride]
	for i := 0; i+3 < len(row); i += 4 {
		row[i], row[i+1], row[i+2], row[i+3] = skyR, skyG, skyB, 255
	}
}

const skyR, skyG, skyB = 3, 5, 10 // the clear colour of the WebGL stage: 0.012, 0.018, 0.04

func bandRows(s *ZScene, t int) (int, int) {
	y0 := t * s.bandH
	return y0, min(s.RH, y0+s.bandH)
}

// ---- collecting what is on the screen ----

func (s *ZScene) collect(objs *ZObjects, o ZSceneOptions) {
	st := &s.statsLive
	s.insts = s.insts[:0]
	if len(s.prevLod) < objs.N {
		s.prevLod = append(s.prevLod, make([]uint8, objs.N-len(s.prevLod))...)
	}
	b := s.basis
	tanY := float32(s.RH) / 2 / s.fLod
	tanX := tanY * float32(s.W) / float32(s.H)
	impMax := o.ImpostorMaxPx
	if impMax <= 0 {
		impMax = 128
	}
	cam := s.cam
	var nv, nc, nfaces int32
	for i := 0; i < objs.N; i++ {
		rx, ry, rz := float32(objs.PX[i]-cam.X), float32(objs.PY[i]-cam.Y), float32(objs.PZ[i]-cam.Z)
		vz := b[2][0]*rx + b[2][1]*ry + b[2][2]*rz
		vx := b[0][0]*rx + b[0][1]*ry + b[0][2]*rz
		vy := b[1][0]*rx + b[1][1]*ry + b[1][2]*rz
		rad := objs.Size[i] * 0.5
		if vz <= 0.01 || vz < -rad {
			st.Culled++
			continue
		}
		if abs32(vx) > vz*tanX+rad || abs32(vy) > vz*tanY+rad {
			st.Culled++
			continue
		}
		px := 2 * rad * s.fLod / vz
		if px < sceneCullPx {
			st.Culled++
			continue
		}
		sm := s.models[objs.Model[i]]
		pal := int(objs.Palette[i]) % len(sm.Pal)
		inst := zInst{obj: int32(i), sm: sm, hurt: objs.Hurt[i]}
		inst.w = 1 / vz
		inst.sx = float32(s.RW)/2 + vx*s.fPx*inst.w
		inst.sy = float32(s.RH)/2 - vy*s.fPx*inst.w
		if px < sceneSpriteMaxPx {
			inst.kind = instDot
			inst.rpx = max(1, px/2)
			inst.row = sm.rows[0][pal]
			s.prevLod[i] = 0
			s.addBlit(&inst)
			st.Dots++
			continue
		}
		cx, cy, cz := stageAxes(float64(objs.Heading[i]), float64(objs.Pitch[i]), float64(objs.Roll[i]))
		scale := rad / sm.Radius
		inst.scale = scale
		axis := func(c [3]float32, r int) float32 { return b[r][0]*c[0] + b[r][1]*c[1] + b[r][2]*c[2] }
		inst.a = [9]float32{axis(cx, 0), axis(cy, 0), axis(cz, 0), axis(cx, 1), axis(cy, 1), axis(cz, 1), axis(cx, 2), axis(cy, 2), axis(cz, 2)}
		inst.t = [3]float32{vx, vy, vz}
		// the camera in model coordinates: -rel . axes / scale; the light in model coordinates
		inst.camL = [3]float32{-(rx*cx[0] + ry*cx[1] + rz*cx[2]) / scale, -(rx*cy[0] + ry*cy[1] + rz*cy[2]) / scale, -(rx*cz[0] + ry*cz[1] + rz*cz[2]) / scale}
		L := s.light
		inst.lightL = [3]float32{L[0]*cx[0] + L[1]*cx[1] + L[2]*cx[2], L[0]*cy[0] + L[1]*cy[1] + L[2]*cy[2], L[0]*cz[0] + L[1]*cz[1] + L[2]*cz[2]}
		if o.Impostors && px <= impMax {
			if s.addImpostor(&inst, sm, pal, px, rx, ry, rz, cx, cy, cz) {
				st.Impostors++
				continue
			}
		}
		lod := 0
		for k := 1; k < sceneLevels; k++ {
			if px >= sceneLodPx[k] {
				lod = k
			}
		}
		prev := int(s.prevLod[i])
		if prev != lod {
			if prev == lod+1 && px > sceneLodPx[prev]*0.85 {
				lod = prev
			} else if prev == lod-1 && px < sceneLodPx[lod]*1.15 {
				lod = prev
			}
		}
		s.prevLod[i] = uint8(lod)
		m := sm.Levels[lod]
		inst.kind, inst.lod, inst.m = instMesh, uint8(lod), m
		inst.row = sm.rows[lod][pal]
		inst.vb = nv
		nv += int32(len(m.vx))
		if m.cn != nil {
			inst.cb = nc
			nc += int32(len(m.cv))
		} else {
			inst.cb = nfaces
			nfaces += int32(len(m.face))
		}
		inst.keyBase = int32(len(s.insts)) * 1024
		st.Meshes++
		st.PerLevel[lod]++
		st.Triangles += len(m.triFace)
		s.insts = append(s.insts, inst)
	}
	st.Instances = len(s.insts)
	// the pools
	if int(nv) > len(s.psx) {
		n := int(nv) + int(nv)/4
		s.psx, s.psy, s.pw = make([]float32, n), make([]float32, n), make([]float32, n)
	}
	need := int(nc) + int(nfaces)
	if need > len(s.pnl) {
		s.pnl = make([]float32, need+need/4)
	}
	// flat models keep their faces after the corners
	for k := range s.insts {
		in := &s.insts[k]
		if in.kind == instMesh && in.m.cn == nil {
			in.cb += nc
		}
	}
	s.partitionChunks()
}

func abs32(v float32) float32 {
	if v < 0 {
		return -v
	}
	return v
}

// addBlit adds a dot or an impostor to the instances: it covers the rows its box covers.
func (s *ZScene) addBlit(in *zInst) {
	r := in.rpx
	in.band0 = int32(max(0, int(in.sy-r-1)) / s.bandH)
	in.band1 = int32(min(s.RH-1, int(in.sy+r+1)) / s.bandH)
	if in.sy+r+1 < 0 || in.sy-r-1 >= float32(s.RH) || in.sx+r+1 < 0 || in.sx-r-1 >= float32(s.RW) {
		s.statsLive.Culled++
		return
	}
	s.insts = append(s.insts, *in)
}

// partitionChunks splits the instances into chunks of about the same number of triangles, in order.
func (s *ZScene) partitionChunks() {
	total := 0
	for k := range s.insts {
		total += s.cost(&s.insts[k])
	}
	if cap(s.chunkEnd) < s.chunks {
		s.chunkEnd = make([]int, s.chunks)
	}
	s.chunkEnd = s.chunkEnd[:s.chunks]
	acc, c := 0, 0
	for k := range s.insts {
		acc += s.cost(&s.insts[k])
		for c < s.chunks-1 && acc*s.chunks >= total*(c+1) {
			s.chunkEnd[c] = k + 1
			c++
		}
	}
	for ; c < s.chunks; c++ {
		s.chunkEnd[c] = len(s.insts)
	}
	if len(s.bins) < s.chunks {
		nb := make([][][]zBin, s.chunks)
		copy(nb, s.bins)
		s.bins = nb
	}
	for c := range s.chunks {
		if len(s.bins[c]) < s.bands {
			nb := make([][]zBin, s.bands)
			copy(nb, s.bins[c])
			s.bins[c] = nb
		}
		for b := range s.bands {
			s.bins[c][b] = s.bins[c][b][:0]
		}
	}
}

func (s *ZScene) cost(in *zInst) int {
	if in.kind == instMesh {
		return len(in.m.tri)/3 + len(in.m.vx)
	}
	return 40
}

// ---- setup: transform the vertices, light the corners and put the triangles into bands ----

func (s *ZScene) taskSetup(c int) {
	lo := 0
	if c > 0 {
		lo = s.chunkEnd[c-1]
	}
	hi := s.chunkEnd[c]
	bins := s.bins[c]
	cx, cy := float32(s.RW)/2, float32(s.RH)/2
	fPx := s.fPx
	bandH := int32(s.bandH)
	RW, RH := float32(s.RW), float32(s.RH)
	binned := 0
	for k := lo; k < hi; k++ {
		in := &s.insts[k]
		if in.kind != instMesh {
			for b := in.band0; b <= in.band1; b++ {
				bins[b] = append(bins[b], zBin{int32(k), -1})
			}
			continue
		}
		m := in.m
		a, t, sc := in.a, in.t, in.scale
		sx, sy, sw := s.psx[in.vb:], s.psy[in.vb:], s.pw[in.vb:]
		for v := range m.vx {
			x, y, z := m.vx[v], m.vy[v], m.vz[v]
			X := t[0] + sc*(a[0]*x+a[1]*y+a[2]*z)
			Y := t[1] + sc*(a[3]*x+a[4]*y+a[5]*z)
			Z := t[2] + sc*(a[6]*x+a[7]*y+a[8]*z)
			if Z <= 0.01 {
				sw[v] = 0
				continue
			}
			w := 1 / Z
			sw[v] = w
			sx[v] = cx + X*fPx*w
			sy[v] = cy - Y*fPx*w
		}
		L := in.lightL
		if m.cn != nil {
			nl := s.pnl[in.cb:]
			for q := range m.cv {
				nl[q] = m.cn[3*q]*L[0] + m.cn[3*q+1]*L[1] + m.cn[3*q+2]*L[2]
			}
		} else {
			nl := s.pnl[in.cb:]
			for f := range m.face {
				n := m.face[f].n
				nl[f] = n[0]*L[0] + n[1]*L[1] + n[2]*L[2]
			}
		}
		pd := in.sm.planeD[in.lod]
		cl := in.camL
		eps := 1e-3 * in.sm.Radius
		for t3 := 0; t3 < len(m.tri); t3 += 3 {
			f := m.triFace[t3/3]
			n := m.face[f].n
			if n[0]*cl[0]+n[1]*cl[1]+n[2]*cl[2]-pd[f] <= eps {
				continue
			}
			v0, v1, v2 := m.cv[m.tri[t3]], m.cv[m.tri[t3+1]], m.cv[m.tri[t3+2]]
			if sw[v0] <= 0 || sw[v1] <= 0 || sw[v2] <= 0 {
				continue
			}
			x0, x1, x2 := sx[v0], sx[v1], sx[v2]
			if (x0 < 0 && x1 < 0 && x2 < 0) || (x0 >= RW && x1 >= RW && x2 >= RW) {
				continue
			}
			y0, y1, y2 := sy[v0], sy[v1], sy[v2]
			miny, maxy := min(y0, y1, y2), max(y0, y1, y2)
			if maxy < 0 || miny >= RH {
				continue
			}
			b0 := max(0, int32(math.Floor(float64(miny)))) / bandH
			b1 := min(int32(RH)-1, int32(math.Ceil(float64(maxy)))) / bandH
			for b := b0; b <= b1; b++ {
				bins[b] = append(bins[b], zBin{int32(k), int32(t3 / 3)})
			}
			binned += int(b1-b0) + 1
		}
	}
	s.addBinned(binned)
}

var binnedMu sync.Mutex

func (s *ZScene) addBinned(n int) {
	binnedMu.Lock()
	s.statsLive.Binned += n
	binnedMu.Unlock()
}

// ---- the fill ----

func (s *ZScene) taskRaster(b int) {
	y0, y1 := bandRows(s, b)
	if s.planet != nil {
		s.drawPlanetRows(y0, y1)
	}
	for c := range s.chunks {
		for _, r := range s.bins[c][b] {
			in := &s.insts[r.inst]
			switch {
			case r.tri >= 0:
				s.fillTri(in, r.tri, y0, y1)
			case in.kind == instDot:
				s.drawDot(in, y0, y1)
			default:
				s.drawImp(in, y0, y1)
			}
		}
	}
}

func (s *ZScene) fillTri(in *zInst, t int32, y0, y1 int) {
	m := in.m
	W := s.RW
	c0, c1, c2 := m.tri[3*t], m.tri[3*t+1], m.tri[3*t+2]
	v0, v1, v2 := m.cv[c0], m.cv[c1], m.cv[c2]
	sx, sy, sw := s.psx[in.vb:], s.psy[in.vb:], s.pw[in.vb:]
	x0, ya, x1, yb, x2, yc := sx[v0], sy[v0], sx[v1], sy[v1], sx[v2], sy[v2]
	area := (x1-x0)*(yc-ya) - (x2-x0)*(yb-ya)
	if area > -1e-6 && area < 1e-6 {
		return
	}
	minx := int(math.Floor(float64(min(x0, x1, x2))))
	maxx := int(math.Ceil(float64(max(x0, x1, x2))))
	miny := int(math.Floor(float64(min(ya, yb, yc))))
	maxy := int(math.Ceil(float64(max(ya, yb, yc))))
	minx, miny = max(minx, 0), max(miny, y0)
	maxx, maxy = min(maxx, W-1), min(maxy, y1-1)
	if minx > maxx || miny > maxy {
		return
	}
	f := m.triFace[t]
	w0, w1, w2 := sw[v0], sw[v1], sw[v2]
	var l0, l1, l2 float32
	if m.cn != nil {
		l0, l1, l2 = s.pnl[in.cb+c0], s.pnl[in.cb+c1], s.pnl[in.cb+c2]
	} else {
		l0 = s.pnl[in.cb+f]
		l1, l2 = l0, l0
	}
	inv := 1 / area
	A0, B0 := -(yc-yb)*inv, (x2-x1)*inv
	C0 := (-(x2-x1)*yb + (yc-yb)*x1) * inv
	A1, B1 := -(ya-yc)*inv, (x0-x2)*inv
	C1 := (-(x0-x2)*yc + (ya-yc)*x2) * inv
	A2, B2, C2 := -A0-A1, -B0-B1, 1-C0-C1
	wx, wy, wc := A0*w0+A1*w1+A2*w2, B0*w0+B1*w1+B2*w2, C0*w0+C1*w1+C2*w2
	q0, q1, q2 := l0*w0, l1*w1, l2*w2
	qx, qy, qc := A0*q0+A1*q1+A2*q2, B0*q0+B1*q1+B2*q2, C0*q0+C1*q1+C2*q2
	row := in.row + in.sm.fslot[in.lod][f] + int32((in.hurt>>in.sm.fzone[in.lod][f])&1)
	if in.sm.fzone[in.lod][f] == 255 {
		row = in.row + in.sm.fslot[in.lod][f]
	}
	fkey := in.keyBase + m.face[f].part&1023
	tab := s.tabs[int(row)*17 : int(row)*17+17]
	zb, key, trow, col := s.zb, s.key, s.trow, s.col
	const eps = -1e-4
	e0a, e0b, e0c := A0, B0, C0-eps
	e1a, e1b, e1c := A1, B1, C1-eps
	e2a, e2b, e2c := A2, B2, C2-eps
	for y := miny; y <= maxy; y++ {
		py := float32(y) + 0.5
		lo, hi := float32(minx)+0.5, float32(maxx)+0.5
		ok := true
		if e0a > 1e-9 {
			lo = max(lo, -(e0b*py+e0c)/e0a)
		} else if e0a < -1e-9 {
			hi = min(hi, -(e0b*py+e0c)/e0a)
		} else if e0b*py+e0c < 0 {
			ok = false
		}
		if e1a > 1e-9 {
			lo = max(lo, -(e1b*py+e1c)/e1a)
		} else if e1a < -1e-9 {
			hi = min(hi, -(e1b*py+e1c)/e1a)
		} else if e1b*py+e1c < 0 {
			ok = false
		}
		if e2a > 1e-9 {
			lo = max(lo, -(e2b*py+e2c)/e2a)
		} else if e2a < -1e-9 {
			hi = min(hi, -(e2b*py+e2c)/e2a)
		} else if e2b*py+e2c < 0 {
			ok = false
		}
		if !ok {
			continue
		}
		xs, xe := int(math.Ceil(float64(lo-0.5))), int(math.Floor(float64(hi-0.5)))
		xs, xe = max(xs, minx), min(xe, maxx)
		if xs > xe {
			continue
		}
		if int32(xs) < s.rmin[y] {
			s.rmin[y] = int32(xs)
		}
		if int32(xe) > s.rmax[y] {
			s.rmax[y] = int32(xe)
		}
		s.mark(y, xs, xe)
		base := y * W
		wr := wy*py + wc
		qr := qy*py + qc
		for x := xs; x <= xe; x++ {
			px := float32(x) + 0.5
			w := wx*px + wr
			i := base + x
			if w <= zb[i] {
				continue
			}
			zb[i] = w
			key[i] = fkey
			trow[i] = row
			nl := (qx*px + qr) / w
			v := (nl-0.66)*12.8 + 0.5
			l := int(v)
			if v < 0 && float32(l) != v {
				l--
			}
			col[i] = tab[max(0, min(16, l+8))]
		}
	}
}

// ---- the outline: a band round every shape that has something farther behind it ----

func (s *ZScene) finishRows() {
	// the extents after the fill; the outline widens them
	copy(s.ext0, s.rmin)
	copy(s.ext1, s.rmax)
	n := s.rowBlocks
	if len(s.edgeL) < n {
		s.edgeL = make([][]int32, n)
		s.touched = make([][]int32, n)
		s.aaOut = make([][]uint32, n)
	}
	for k := range n {
		s.edgeL[k], s.touched[k], s.aaOut[k] = s.edgeL[k][:0], s.touched[k][:0], s.aaOut[k][:0]
	}
}

func (s *ZScene) blockRows(k int) (int, int) {
	n := s.rowBlocks
	return s.RH * k / n, s.RH * (k + 1) / n
}

func (s *ZScene) taskEdge(k int) {
	y0, y1 := s.blockRows(k)
	W, H := s.RW, s.RH
	zb, key := s.zb, s.key
	T := s.T
	list := s.edgeL[k][:0]
	for y := y0; y < y1; y++ {
		lo, hi := int(s.rmin[y]), int(s.rmax[y])
		for x := lo; x <= hi; x++ {
			i := y*W + x
			f := key[i]
			if f < 0 {
				continue
			}
			if x == 0 || y == 0 || x == W-1 || y == H-1 {
				list = append(list, int32(i))
				continue
			}
			z := zb[i]
			for _, d := range [4]int{-1, 1, -W, W} {
				q := i + d
				fq := key[q]
				if fq < 0 {
					list = append(list, int32(i))
					break
				}
				if fq == f {
					continue
				}
				// the depth the surface would have at q going on as it was, from the pixel on the other side
				var g float32
				if p := i - d; key[p] >= 0 {
					if g = (z - zb[p]) / z; g > 8*T || g < -8*T {
						g = 0
					}
				}
				if (z*(1+g)-zb[q])/z > T+0.5*abs32(g) {
					list = append(list, int32(i))
					break
				}
			}
		}
	}
	s.edgeL[k] = list
}

func (s *ZScene) taskStamp(k int) {
	y0, y1 := s.blockRows(k)
	W := s.RW
	zb, key, trow := s.zb, s.key, s.trow
	T := s.T
	band := s.ss
	rr := band*band + 1
	touched := s.touched[k][:0]
	for kk := max(0, k-1); kk <= min(s.rowBlocks-1, k+1); kk++ {
		for _, i32 := range s.edgeL[kk] {
			i := int(i32)
			y, x := i/W, i%W
			if y+band < y0 || y-band >= y1 {
				continue
			}
			z := zb[i]
			rim := s.rims[trow[i]]
			for dy := -band; dy <= band; dy++ {
				py := y + dy
				if py < y0 || py >= y1 {
					continue
				}
				for dx := -band; dx <= band; dx++ {
					if dx*dx+dy*dy > rr {
						continue
					}
					px := x + dx
					if px < 0 || px >= W {
						continue
					}
					p := py*W + px
					d := max(abs(dx), abs(dy))
					if d == 0 {
						continue
					}
					if key[p] != -1 && z-zb[p] <= T*float32(d)*z {
						continue // not behind this shape
					}
					if s.stampZ[p] == 0 {
						touched = append(touched, int32(p))
					}
					if z > s.stampZ[p] {
						s.stampZ[p], s.stampC[p] = z, rim
					}
				}
			}
		}
	}
	for _, p32 := range touched {
		p := int(p32)
		s.col[p] = s.stampC[p]
		s.ln[p] = 1
		s.stampZ[p], s.stampC[p] = 0, 0
		y, x := p/W, int32(p%W)
		s.mark(y, int(x)-16, int(x))
		if x < s.ext0[y] {
			s.ext0[y] = x
		}
		if x > s.ext1[y] {
			s.ext1[y] = x
		}
	}
	s.touched[k] = touched
}

func abs(v int) int {
	if v < 0 {
		return -v
	}
	return v
}

// ---- softening: the pixels at the edge of a shape are blended with their neighbours ----

func (s *ZScene) taskAA(k int) {
	y0, y1 := s.blockRows(k)
	W, H := s.RW, s.RH
	col, ln := s.col, s.ln
	out := s.aaOut[k][:0]
	lum := func(c uint32) int { return int(c&255)*30 + int(c>>8&255)*59 + int(c>>16&255)*11 }
	one := func(i int) {
		y, x := i/W, i%W
		if y < y0 || y >= y1 || x < 1 || y < 1 || x >= W-1 || y >= H-1 {
			return
		}
		c := col[i]
		if ln[i] != 0 && c != 0 && ln[i-1]|ln[i+1]|ln[i-W]|ln[i+W] != 0 {
			return // a line of the outline stays as drawn: a thin line blurred into dashes
		}
		l, r2, u, d := col[i-1], col[i+1], col[i-W], col[i+W]
		if c != 0 && l != 0 && r2 != 0 && u != 0 && d != 0 {
			lc := lum(c)
			if absInt(lc-lum(l)) < 1800 && absInt(lc-lum(r2)) < 1800 && absInt(lc-lum(u)) < 1800 && absInt(lc-lum(d)) < 1800 {
				return
			}
		} else if c == 0 && l == 0 && r2 == 0 && u == 0 && d == 0 {
			return
		}
		var sr, sg, sb, wc, wt int
		for dy := -1; dy <= 1; dy++ {
			for dx := -1; dx <= 1; dx++ {
				w := (2 - absInt(dx)) * (2 - absInt(dy))
				wt += w
				if q := col[i+dy*W+dx]; q != 0 {
					sr, sg, sb, wc = sr+int(q&255)*w, sg+int(q>>8&255)*w, sb+int(q>>16&255)*w, wc+w
				}
			}
		}
		if wc == 0 {
			return
		}
		a := wc * 255 / wt
		if c != 0 && wc == wt {
			a = 255
		}
		out = append(out, uint32(i), uint32(a)<<24|uint32(sb/wc)<<16|uint32(sg/wc)<<8|uint32(sr/wc))
	}
	for kk := max(0, k-1); kk <= min(s.rowBlocks-1, k+1); kk++ {
		for _, p32 := range s.touched[kk] {
			p := int(p32)
			one(p)
			one(p - 1)
			one(p + 1)
			one(p - W)
			one(p + W)
		}
	}
	s.aaOut[k] = out
}

func (s *ZScene) taskAAApply(k int) {
	out := s.aaOut[k]
	for j := 0; j < len(out); j += 2 {
		s.col[out[j]] = out[j+1]
	}
}

// ---- the picture: the buffers over the sky, scaled to the size asked ----

func (s *ZScene) taskResolve(t int) {
	H := s.H
	y0, y1 := t*s.resolveStd, min(H, (t+1)*s.resolveStd)
	dst := s.dst
	W := s.W
	RW, RH, ss := s.RW, s.RH, s.ss
	col := s.col
	fx, fy := float32(RW)/float32(W), float32(RH)/float32(H)
	sw := s.segW
	super := ss == 2 && RW == 2*W && RH == 2*H
	direct := ss == 1 && RW == W && RH == H
	for y := y0; y < y1; y++ {
		// the buffer rows this row of the picture looks at
		var ra, rb int
		var ty float32
		switch {
		case direct:
			ra, rb = y, y
		case super:
			ra, rb = 2*y, 2*y+1
		default:
			syf := (float32(y)+0.5)*fy/float32(ss) - 0.5
			iy := int(math.Floor(float64(syf)))
			ty = syf - float32(iy)
			ra, rb = min(max(iy, 0), RH-1), min(max(iy+1, 0), RH-1)
		}
		prow := dst.Pix[y*dst.Stride:]
		ro0, ro1 := s.occ[ra*sw:(ra+1)*sw], s.occ[rb*sw:(rb+1)*sw]
		// the pieces of 16 pixels of the picture, each looking at the pieces of the buffer under it
		for d := 0; d < (W+15)>>4; d++ {
			xa, xb := d<<4, min(W, (d<<4)+16)
			sa := int(float32(xa)*fx/float32(ss)) >> 4
			sb := (int(float32(xb)*fx/float32(ss)) + 2) >> 4
			if sb >= sw {
				sb = sw - 1
			}
			seen := false
			for g := sa; g <= sb; g++ {
				if ro0[g]|ro1[g] != 0 {
					seen = true
					break
				}
			}
			if !seen {
				continue
			}
			switch {
			case direct:
				for x := xa; x < xb; x++ {
					c := col[y*RW+x]
					if c == 0 {
						continue
					}
					p := prow[4*x:]
					a := c >> 24
					if a == 0 || a == 255 {
						p[0], p[1], p[2] = uint8(c), uint8(c>>8), uint8(c>>16)
						continue
					}
					ia := 255 - a
					p[0] = uint8((uint32(p[0])*ia + (c&255)*a + 127) / 255)
					p[1] = uint8((uint32(p[1])*ia + (c>>8&255)*a + 127) / 255)
					p[2] = uint8((uint32(p[2])*ia + (c>>16&255)*a + 127) / 255)
				}
			case super:
				r0, r1 := col[ra*RW:], col[rb*RW:]
				for x := xa; x < xb; x++ {
					c00, c10, c01, c11 := r0[2*x], r0[2*x+1], r1[2*x], r1[2*x+1]
					if c00|c10|c01|c11 == 0 {
						continue
					}
					var cr, cg, cb, n uint32
					for _, c := range [4]uint32{c00, c10, c01, c11} {
						if c != 0 {
							cr, cg, cb, n = cr+c&255, cg+c>>8&255, cb+c>>16&255, n+1
						}
					}
					pa := float32(n) / 4
					k := pa / float32(n)
					p := prow[4*x:]
					ia := 1 - pa
					p[0] = uint8(min(255, float32(cr)*k+float32(p[0])*ia+0.5))
					p[1] = uint8(min(255, float32(cg)*k+float32(p[1])*ia+0.5))
					p[2] = uint8(min(255, float32(cb)*k+float32(p[2])*ia+0.5))
				}
			default: // bilinear, on premultiplied colour
				rowA, rowB := col[ra*RW:], col[rb*RW:]
				for x := xa; x < xb; x++ {
					sxf := (float32(x)+0.5)*fx/float32(ss) - 0.5
					ix := int(math.Floor(float64(sxf)))
					xl, xr := min(max(ix, 0), RW-1), min(max(ix+1, 0), RW-1)
					c := [4]uint32{rowA[xl], rowA[xr], rowB[xl], rowB[xr]}
					if c[0]|c[1]|c[2]|c[3] == 0 {
						continue
					}
					tx := sxf - float32(ix)
					wg := [4]float32{(1 - tx) * (1 - ty), tx * (1 - ty), (1 - tx) * ty, tx * ty}
					var pr, pg, pb, pa float32
					for k := range 4 {
						if c[k] == 0 {
							continue
						}
						a := float32(c[k]>>24) / 255
						if c[k]>>24 == 0 {
							a = 1
						}
						w := wg[k] * a
						pr += w * float32(c[k]&255)
						pg += w * float32(c[k]>>8&255)
						pb += w * float32(c[k]>>16&255)
						pa += w
					}
					p := prow[4*x:]
					ia := 1 - pa
					p[0] = uint8(min(255, pr+float32(p[0])*ia+0.5))
					p[1] = uint8(min(255, pg+float32(p[1])*ia+0.5))
					p[2] = uint8(min(255, pb+float32(p[2])*ia+0.5))
				}
			}
		}
	}
}

// stageAxes are the model's axes in the stage's world, for a ship at heading, pitch and roll (degrees): the columns of
// Rz(h) Ry(p) Rx(r) with the model's y negated. The format's frame is x forward, y starboard, z up (left-handed), and
// the world is the engine's (bearing 0 is +X, counter-clockwise, z up), so the y axis is a reflection: starboard is at
// heading minus 90, and z stays up. The reflection is orthogonal, so normals and the light take the same columns.
func stageAxes(heading, pitch, roll float64) (cx, cy, cz [3]float32) {
	hb, pb, rb := heading*math.Pi/180, pitch*math.Pi/180, roll*math.Pi/180
	ch, sh := float32(math.Cos(hb)), float32(math.Sin(hb))
	cp, sp := float32(math.Cos(pb)), float32(math.Sin(pb))
	cr, sr := float32(math.Cos(rb)), float32(math.Sin(rb))
	cx = [3]float32{ch * cp, sh * cp, -sp}
	cy = [3]float32{ch*sp*sr - sh*cr, sh*sp*sr + ch*cr, cp * sr}
	cz = [3]float32{cx[1]*cy[2] - cx[2]*cy[1], cx[2]*cy[0] - cx[0]*cy[2], cx[0]*cy[1] - cx[1]*cy[0]}
	cy = [3]float32{-cy[0], -cy[1], -cy[2]}
	return
}
