// A demo fleet for the stage (lib/mud3deStageGL.ts): ships of the registered models at every distance flying about, an
// asteroid field, a planet and a sun. The lab page (webgl-lab/stage.html) and the window's 'Stage test' use it, so what is
// measured in headless Chrome is what the window runs.
import type { Body, Camera, Scene, StageGL } from './mud3deStageGL';

export function rng(seed: number): () => number {
  let s = seed >>> 0;
  return () => { s = (s + 0x6d2b79f5) >>> 0; let x = s; x = Math.imul(x ^ (x >>> 15), x | 1); x ^= x + Math.imul(x ^ (x >>> 7), x | 61); return ((x ^ (x >>> 14)) >>> 0) / 4294967296; };
}

export interface FleetModel { index: number; sizeM: number; palettes: number }
export interface Fleet { scene: Scene; ships: number; rocks: number; planet: Body | null; star: Body; cam: Camera; time: number; step(dt: number): void }

/** model indexes are those of StageGL.addModel; `rock` is the asteroid model's index. */
export function makeFleet(stage: StageGL, models: FleetModel[], rock: number, ships: number, rocks: number, near: number, seed: number, planet: boolean, fixed?: { heading: number; elevation: number; t: number }): Fleet {
  const sc = stage.newScene();
  const R = rng(seed);
  const vel = new Float32Array((ships + rocks) * 3);
  const spin = new Float32Array(ships + rocks);
  for (let i = 0; i < ships; i++) {
    const nearShip = i < near;
    const dist = nearShip ? 900 + R() * 1400 : Math.exp(Math.log(1500) + R() * (Math.log(80000) - Math.log(1500)));
    const az = (R() - 0.5) * (nearShip ? 36 : 100) * Math.PI / 180, el = (R() - 0.5) * 40 * Math.PI / 180;
    const m = models[Math.floor(R() * models.length)];
    sc.model[i] = m.index;
    sc.size[i] = m.sizeM * (0.8 + R() * 0.5);
    sc.palette[i] = Math.floor(R() * m.palettes);
    sc.px[i] = dist * Math.cos(el) * Math.cos(az); sc.py[i] = dist * Math.cos(el) * Math.sin(az); sc.pz[i] = dist * Math.sin(el);
    sc.heading[i] = R() * 360; sc.pitch[i] = (R() - 0.5) * 30; sc.roll[i] = (R() - 0.5) * 40;
    sc.hurt[i] = R() < 0.2 ? Math.floor(R() * 7) : 0;
    vel.set([(R() - 0.5) * 300, (R() - 0.5) * 300, (R() - 0.5) * 60], i * 3);
    spin[i] = (R() - 0.5) * 20;
  }
  const FC = [30000, 6000, -800];
  for (let j = 0; j < rocks; j++) {
    const i = ships + j;
    const a = R() * Math.PI * 2, rr = 9000 + R() * 9000;
    sc.model[i] = rock; sc.palette[i] = 0; sc.size[i] = 60 + R() * R() * 500;
    sc.px[i] = FC[0] + Math.cos(a) * rr; sc.py[i] = FC[1] + Math.sin(a) * rr; sc.pz[i] = FC[2] + (R() - 0.5) * 2500;
    sc.heading[i] = R() * 360; sc.pitch[i] = R() * 360; sc.roll[i] = R() * 360;
    spin[i] = (R() - 0.5) * 30;
  }
  sc.n = ships + rocks;
  const cam: Camera = { x: 0, y: 0, z: 0, heading: 0, elevation: 0, fovDeg: 60 };
  const f: Fleet = {
    scene: sc, ships, rocks, cam, time: fixed ? fixed.t : 0,
    planet: planet ? { x: 2.2e7, y: -1.1e7, z: 3e6, radiusM: 6.4e6, colour: [0.25, 0.5, 0.85], atmosphere: [0.45, 0.7, 1], bands: 5 } : null,
    star: { x: 4e10, y: 1.3e11, z: 4.5e10, radiusM: 4e9, colour: [1, 0.85, 0.55] },
    step(dt: number): void {
      f.time += dt;
      const t = f.time;
      cam.heading = fixed ? fixed.heading : 25 * Math.sin(t * 0.6);
      cam.elevation = fixed ? fixed.elevation : 4 * Math.sin(t * 0.4);
      cam.x = fixed ? 0 : 800 * Math.sin(t * 0.25); cam.y = fixed ? 0 : 400 * Math.cos(t * 0.3); cam.z = 0;
      for (let i = 0; i < sc.n; i++) {
        if (i < ships) { sc.px[i] += vel[i * 3] * dt; sc.py[i] += vel[i * 3 + 1] * dt; sc.pz[i] += vel[i * 3 + 2] * dt; }
        sc.heading[i] += spin[i] * dt;
      }
    },
  };
  f.step(0);
  return f;
}
