// A scene of many .mud3de models in one WebGL view: the stage for a game viewscreen (ships at every distance, a planet, a
// star, an asteroid field). It draws what mud3deGL.ts draws for one model (the same bands of light, the same outline), but
//
//   - every model's polygons are uploaded once per level and drawn with GPU instancing: a thousand objects of one class
//     are one draw call, with a 64-byte instance record each (placement, palette block, damaged zones, object id);
//   - the camera is a perspective (or orthographic 'viewscreen') camera, depth is logarithmic so a ship 100 m away and a
//     planet 20,000 km away share one depth buffer;
//   - there is ONE outline pass for the whole frame (not one per ship), working on the depth and ids the polygons wrote;
//   - the level of detail of each object is chosen from its size on the screen (level 3 near ... level 0 far, a small
//     lit disc below about 12 px, nothing below 2 px), with a little hysteresis so a ship does not pop back and forth;
//   - the planet and the star are drawn analytically (a lit sphere with bands and a rim of atmosphere; a disc with a
//     corona); asteroids are instances of a small rock model like any other.
//
// Nothing is allocated per frame: the objects live in typed arrays that a caller updates in place.

import type { Mesh, Tables } from './mud3deGL';

/** One object of the scene, by index into the typed arrays of Scene. */
export interface Scene {
  n: number;
  cap: number;
  px: Float64Array; py: Float64Array; pz: Float64Array;     // position, metres
  heading: Float32Array; pitch: Float32Array; roll: Float32Array; // degrees; model x forward, y starboard, z up
  size: Float32Array;                                          // longest dimension of the object, metres
  model: Uint16Array; palette: Uint16Array;                    // indexes into the stage's models and each model's palettes
  hurt: Uint32Array;                                           // bit i set: zone i of the model is drawn damaged (first 24 zones)
}

export interface Camera {
  x: number; y: number; z: number; heading: number; elevation: number;
  fovDeg: number;        // vertical field of view of the perspective camera
  orthoM?: number;       // if set: an orthographic camera showing this many metres from top to bottom
}
export interface Body { x: number; y: number; z: number; radiusM: number; colour: [number, number, number]; atmosphere?: [number, number, number]; bands?: number }
export interface StageOptions { outline: boolean; aa: boolean; stars: boolean }
export interface StageStats {
  cpuMs: number; gpuMs: number; drawCalls: number; trisSubmitted: number; instances: number; sprites: number; culled: number;
  perLevel: number[]; uploadBytes: number; width: number; height: number; ss: number; renderer: string;
}

interface Level { vao: WebGLVertexArrayObject; verts: number; tris: number; bufs: WebGLBuffer[]; inst: WebGLBuffer; data: Float32Array; count: number }
interface StageModel { key: string; radius: number; sizeM: number; levels: Level[]; palettes: Map<string, number>; zones: string[]; palBase: number[][]; palNames: string[] }

const REC = 16; // floats per instance record: iA (pos, scale), iB (cx, palBase), iC (cy, hurt), iD (object id)
export const LOD_PX = [12, 42, 120, 280]; // projected diameter at which level 0, 1, 2, 3 begins
const SPRITE_MAX_PX = 12, CULL_PX = 2;
const MAX_ROWS = 65535; // the colour-table row of a pixel travels in a 16-bit channel

const VS_SHIP = `#version 300 es
precision highp float; precision highp int;
layout(location=0) in vec3 aPos;
layout(location=1) in vec3 aCN;
layout(location=2) in vec3 aFN;
layout(location=3) in ivec4 aIds;   // face, zone, slot, part
layout(location=4) in vec4 iA;      // position (relative to the camera), scale
layout(location=5) in vec4 iB;      // model x axis in the world, palette block
layout(location=6) in vec4 iC;      // model y (starboard) axis in the world, damaged-zone mask
layout(location=7) in vec4 iD;      // object id
uniform vec3 uRight, uUp, uDir;
uniform vec2 uF;                    // clip units per metre of view x and y at distance 1 (perspective) or per metre (orthographic)
uniform float uOrtho;
out vec3 vN;
out float vZ;
flat out int vTab;
flat out int vKey;
void main() {
  // the placement mirrors model y (see placement()), so z (up) is y cross x, not x cross y
  vec3 cx = iB.xyz, cy = iC.xyz, cz = cross(cy, cx);
  vec3 w = (cx * aPos.x + cy * aPos.y + cz * aPos.z) * iA.w + iA.xyz;      // relative to the camera
  vec3 fn = cx * aFN.x + cy * aFN.y + cz * aFN.z;
  vec3 view = vec3(dot(uRight, w), dot(uUp, w), dot(uDir, w));
  bool back = uOrtho > 0.5 ? dot(fn, uDir) >= -0.0005 : dot(fn, w) >= 0.0;
  if (back) { gl_Position = vec4(2.0, 2.0, 2.0, 1.0); vN = vec3(0.0); vZ = 1.0; vTab = 0; vKey = 0; return; }
  gl_Position = uOrtho > 0.5 ? vec4(view.xy * uF, 0.0, 1.0) : vec4(view.xy * uF, 0.0, view.z);
  vN = cx * aCN.x + cy * aCN.y + cz * aCN.z;
  vZ = view.z;
  int hz = aIds.y < 24 ? ((int(iC.w) >> aIds.y) & 1) : 0;
  vTab = int(iB.w) + 2 * aIds.z + hz;
  vKey = (int(iD.x) * 37 + aIds.w) & 65535;
}`;

const FS_SHIP = `#version 300 es
precision highp float; precision highp int;
in vec3 vN;
in float vZ;
flat in int vTab;
flat in int vKey;
uniform vec3 uLight;
uniform float uInvLogFar;
uniform sampler2D uTabs;
layout(location=0) out vec4 oColor;
layout(location=1) out uvec4 oId;
void main() {
  float nl = dot(vN, uLight) / sqrt(dot(vN, vN) + 1e-12);
  int lvl = int(floor((nl - 0.66) * 12.8 + 0.5));
  int idx = clamp(lvl + 8, 0, 16);
  oColor = vec4(texelFetch(uTabs, ivec2(idx, vTab), 0).rgb, 1.0);
  oId = uvec4(uint(vTab), uint(vKey), 2u, 0u);
  gl_FragDepth = log2(1.0 + max(vZ, 0.0)) * uInvLogFar;
}`;

// far objects: a small lit disc each
const VS_SPRITE = `#version 300 es
precision highp float; precision highp int;
layout(location=0) in vec4 aA;      // position relative to the camera, diameter in pixels
layout(location=1) in vec4 aB;      // palette block
uniform vec3 uRight, uUp, uDir;
uniform vec2 uF;
uniform float uOrtho;
out float vZ;
flat out int vTab;
void main() {
  vec3 view = vec3(dot(uRight, aA.xyz), dot(uUp, aA.xyz), dot(uDir, aA.xyz));
  gl_Position = uOrtho > 0.5 ? vec4(view.xy * uF, 0.0, 1.0) : vec4(view.xy * uF, 0.0, view.z);
  gl_PointSize = max(aA.w, 1.0);
  vZ = view.z;
  vTab = int(aB.x);
}`;
const FS_SPRITE = `#version 300 es
precision highp float; precision highp int;
in float vZ;
flat in int vTab;
uniform float uInvLogFar;
uniform sampler2D uTabs;
layout(location=0) out vec4 oColor;
layout(location=1) out uvec4 oId;
void main() {
  vec2 q = gl_PointCoord * 2.0 - 1.0;
  float d = dot(q, q);
  if (d > 1.0) discard;
  int idx = d < 0.35 ? 12 : 8;
  oColor = vec4(texelFetch(uTabs, ivec2(idx, vTab), 0).rgb, 1.0);
  oId = uvec4(uint(vTab), 0u, 1u, 0u);
  gl_FragDepth = log2(1.0 + max(vZ, 0.0)) * uInvLogFar;
}`;

// a planet: a lit sphere with bands, drawn analytically on a quad (the planet is far, so the disc is taken as orthographic)
const VS_QUAD = `#version 300 es
precision highp float;
uniform vec2 uC;       // centre in buffer pixels
uniform float uR;      // radius in pixels
uniform vec2 uWH;
out vec2 vP;
void main() {
  int c = gl_VertexID % 6;
  vec2 q = c == 0 ? vec2(-1, -1) : c == 1 ? vec2(1, -1) : c == 2 ? vec2(1, 1) : c == 3 ? vec2(-1, -1) : c == 4 ? vec2(1, 1) : vec2(-1, 1);
  vP = q;
  vec2 p = uC + q * uR * 1.08;
  gl_Position = vec4(p / uWH * 2.0 - 1.0, 0.0, 1.0);
}`;
const FS_PLANET = `#version 300 es
precision highp float;
in vec2 vP;
uniform vec3 uLightView;   // toward the star, in camera axes (x right, y up, z forward)
uniform vec3 uCol, uAtmo;
uniform float uBands, uDepthZ, uInvLogFar, uRimScale;
layout(location=0) out vec4 oColor;
layout(location=1) out uvec4 oId;
float h(vec2 p) { return fract(sin(dot(p, vec2(127.1, 311.7))) * 43758.5453); }
float vn(vec2 p) { vec2 i = floor(p), f = fract(p); f = f * f * (3.0 - 2.0 * f); return mix(mix(h(i), h(i + vec2(1, 0)), f.x), mix(h(i + vec2(0, 1)), h(i + vec2(1, 1)), f.x), f.y); }
void main() {
  vec2 q = vP * 1.08;
  float r2 = dot(q, q);
  if (r2 > 1.0) discard;
  float nz = sqrt(1.0 - r2);
  vec3 n = vec3(q.x, q.y, -nz);
  float lat = q.y;
  float band = 0.5 + 0.5 * sin(lat * uBands * 3.14159 + 2.0 * vn(vec2(lat * 7.0, q.x * 2.0)));
  vec3 base = mix(uCol * 0.62, uCol * 1.1, band) * (0.9 + 0.2 * vn(q * 9.0));
  float nl = dot(n, uLightView);
  float lit = clamp(nl * 1.1 + 0.08, 0.0, 1.0);
  vec3 c = base * (0.07 + 0.93 * lit);
  float rim = pow(1.0 - nz, 3.0) * clamp(nl + 0.45, 0.0, 1.0);
  c += uAtmo * rim * uRimScale;
  oColor = vec4(c, 1.0);
  oId = uvec4(0u, 0u, 1u, 0u);
  gl_FragDepth = log2(1.0 + uDepthZ * (1.0 - 0.0 * nz)) * uInvLogFar;
}`;

const VS_FULL = `#version 300 es
void main() {
  vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

// the outline of everything drawn, in one pass: a band outside every shape that has something farther behind it
const FS_POST = `#version 300 es
precision highp float; precision highp int; precision highp usampler2D;
uniform sampler2D uColor, uDepth, uRim;
uniform usampler2D uIds;
uniform float uLog, uT;
uniform int uBand;
uniform bool uOutline;
uniform ivec2 uSize;
out vec4 oCol;

bool solid(ivec2 p) { return p.x >= 0 && p.y >= 0 && p.x < uSize.x && p.y < uSize.y && texelFetch(uIds, p, 0).b == 2u; }
bool drawn(ivec2 p) { return p.x >= 0 && p.y >= 0 && p.x < uSize.x && p.y < uSize.y && texelFetch(uIds, p, 0).b >= 1u; }
float Z(ivec2 p) { return texelFetch(uDepth, p, 0).r * uLog; }
int KEY(ivec2 p) { return int(texelFetch(uIds, p, 0).g); }
int TAB(ivec2 p) { return int(texelFetch(uIds, p, 0).r); }

// a solid pixel is on an edge when a neighbour has nothing solid, or lies farther by more than the slope of the surface
// itself explains (all depths are logarithmic, so the thresholds do not depend on how far away the object is)
bool isEdge(ivec2 q) {
  if (!solid(q)) return false;
  if (q.x == 0 || q.y == 0 || q.x == uSize.x - 1 || q.y == uSize.y - 1) return true;
  int f = KEY(q);
  float z = Z(q);
  for (int k = 0; k < 4; k++) {
    ivec2 d = k == 0 ? ivec2(-1, 0) : (k == 1 ? ivec2(1, 0) : (k == 2 ? ivec2(0, -1) : ivec2(0, 1)));
    ivec2 n = q + d;
    if (!solid(n)) return true;
    if (KEY(n) == f) continue;
    float g = 0.0;
    ivec2 pp = q - d;
    if (solid(pp)) { g = z - Z(pp); if (g > 8.0 * uT || g < -8.0 * uT) g = 0.0; }
    if (z + g - Z(n) > uT + 0.5 * abs(g)) return true;
  }
  return false;
}

void main() {
  ivec2 P = ivec2(gl_FragCoord.xy);
  bool dP = drawn(P);
  bool sP = solid(P);
  vec4 col = dP ? vec4(texelFetch(uColor, P, 0).rgb, 1.0) : vec4(0.0);
  // far from everything drawn (a coarse mip of the coverage is empty around this pixel): nothing to outline
  bool near = textureLod(uColor, (gl_FragCoord.xy) / vec2(uSize), 3.0).a > 0.001;
  if (uOutline && near) {
    bool interior = sP;
    if (sP) {
      int f = KEY(P);
      for (int dy = -1; dy <= 1 && interior; dy++)
        for (int dx = -1; dx <= 1; dx++) {
          ivec2 n = P + ivec2(dx, dy);
          if (!solid(n) || KEY(n) != f) { interior = false; break; }
        }
    }
    if (!interior) {
      float zp = sP ? Z(P) : 1e9;
      float bestZ = 1e9;
      int bestTab = -1;
      for (int dy = -uBand; dy <= uBand; dy++)
        for (int dx = -uBand; dx <= uBand; dx++) {
          if (dx == 0 && dy == 0) continue;
          if (dx * dx + dy * dy > uBand * uBand + 1) continue;
          ivec2 q = P + ivec2(dx, dy);
          if (!solid(q)) continue;
          float zq = Z(q);
          if (zq >= bestZ) continue;                                 // nearer wins
          int d = max(abs(dx), abs(dy));
          if (sP && zp - zq <= uT * float(d)) continue;              // a solid pixel is outlined only by something nearer
          if (!isEdge(q)) continue;
          bestZ = zq;
          bestTab = TAB(q);
        }
      if (bestTab >= 0) col = vec4(texelFetch(uRim, ivec2(bestTab, 0), 0).rgb, 1.0);
    }
  }
  oCol = col;
}`;

const FS_RESOLVE = `#version 300 es
precision highp float; precision highp int;
uniform sampler2D uPost;
uniform int uSS;
uniform ivec2 uSize;
out vec4 oOut;
vec4 src(ivec2 p) {
  if (p.x < 0 || p.y < 0 || p.x >= uSize.x || p.y >= uSize.y) return vec4(0.0);
  return texelFetch(uPost, p, 0);
}
void main() {
  ivec2 P = ivec2(gl_FragCoord.xy);
  if (uSS == 2) {
    vec3 s = vec3(0.0); float n = 0.0;
    for (int j = 0; j < 2; j++) for (int i = 0; i < 2; i++) {
      vec4 c = src(P * 2 + ivec2(i, j));
      if (c.a > 0.5) { s += c.rgb; n += 1.0; }
    }
    if (n < 0.5) { oOut = vec4(0.0); return; }
    float a = n / 4.0;
    oOut = vec4(s / n * a, a);
    return;
  }
  vec4 c = src(P);
  oOut = vec4(c.rgb * c.a, c.a);
}`;

// the background: stars at infinity, then the sun
const VS_STARS = `#version 300 es
precision highp float;
layout(location=0) in vec4 aD;  // direction, brightness
uniform vec3 uRight, uUp, uDir;
uniform vec2 uF;
out float vB;
void main() {
  vec3 v = vec3(dot(uRight, aD.xyz), dot(uUp, aD.xyz), dot(uDir, aD.xyz));
  if (v.z <= 0.05) { gl_Position = vec4(2.0, 2.0, 2.0, 1.0); vB = 0.0; return; }
  gl_Position = vec4(v.xy * uF, 0.0, v.z);
  gl_PointSize = aD.w > 0.85 ? 2.0 : 1.0;
  vB = aD.w;
}`;
const FS_STARS = `#version 300 es
precision highp float;
in float vB;
out vec4 oOut;
void main() { float a = 0.25 + 0.7 * vB; oOut = vec4(vec3(0.8, 0.88, 1.0) * a, a); }`;
const FS_SUN = `#version 300 es
precision highp float;
in vec2 vP;
uniform vec3 uCol;
uniform float uCore;   // disc radius as a fraction of the quad
out vec4 oOut;
void main() {
  float d = length(vP);
  float disc = smoothstep(uCore, uCore * 0.92, d);
  float fade = smoothstep(1.0, 0.55, d);
  float glow = (exp(-(d - uCore) * 5.5) * 0.9 * step(uCore, d) + exp(-d * 2.2) * 0.25) * fade;
  vec3 c = mix(uCol, vec3(1.0), 0.65) * disc + uCol * glow;
  float a = clamp(max(disc, glow), 0.0, 1.0);
  if (d > 1.0) discard;
  oOut = vec4(c, a);
}`;

type Prog = { p: WebGLProgram; u: Record<string, WebGLUniformLocation | null> };

/** A small rock, for asteroid fields: a rough icosahedron with flat faces. */
/**
 * Where a placed model's x (nose) and y (starboard) axes point in the world, from its heading, pitch and roll in
 * radians: [x axis, y axis]. A .mud3de is x forward, y STARBOARD, z up, which is left-handed, and the world is
 * right-handed (bearing 0 = +x, counter-clockwise, z up), so a rotation alone would draw every ship mirrored: after
 * the rotation Rz(h) Ry(p) Rx(r) the y axis is negated, which puts starboard at heading - 90. The z (up) axis is
 * y cross x.
 */
export function placement(h: number, p: number, r: number): [number, number, number, number, number, number] {
  const ch = Math.cos(h), sh = Math.sin(h), cp = Math.cos(p), sp = Math.sin(p), cr = Math.cos(r), sr = Math.sin(r);
  return [ch * cp, sh * cp, -sp, sh * cr - ch * sp * sr, -(sh * sp * sr + ch * cr), -cp * sr];
}

export function rockMesh(seed: number): Mesh {
  const t = (1 + Math.sqrt(5)) / 2;
  const base: number[][] = [[-1, t, 0], [1, t, 0], [-1, -t, 0], [1, -t, 0], [0, -1, t], [0, 1, t], [0, -1, -t], [0, 1, -t], [t, 0, -1], [t, 0, 1], [-t, 0, -1], [-t, 0, 1]];
  const tri: number[][] = [[0, 11, 5], [0, 5, 1], [0, 1, 7], [0, 7, 10], [0, 10, 11], [1, 5, 9], [5, 11, 4], [11, 10, 2], [10, 7, 6], [7, 1, 8], [3, 9, 4], [3, 4, 2], [3, 2, 6], [3, 6, 8], [3, 8, 9], [4, 9, 5], [2, 4, 11], [6, 2, 10], [8, 6, 7], [9, 8, 1]];
  let s = seed >>> 0;
  const rnd = (): number => { s = (s + 0x6d2b79f5) >>> 0; let x = s; x = Math.imul(x ^ (x >>> 15), x | 1); x ^= x + Math.imul(x ^ (x >>> 7), x | 61); return ((x ^ (x >>> 14)) >>> 0) / 4294967296; };
  const verts = base.map((v) => { const l = Math.hypot(v[0], v[1], v[2]); const r = 0.7 + 0.45 * rnd(); return [v[0] / l * r, v[1] / l * r * 0.85, v[2] / l * r]; });
  const nT = tri.length;
  const pos = new Float32Array(nT * 9), cn = new Float32Array(nT * 9), fn = new Float32Array(nT * 9), ids = new Int32Array(nT * 12);
  const faceN = new Float32Array(nT * 4), faceI = new Int32Array(nT * 4);
  for (let i = 0; i < nT; i++) {
    const a = verts[tri[i][0]], b = verts[tri[i][1]], c = verts[tri[i][2]];
    const e1 = [b[0] - a[0], b[1] - a[1], b[2] - a[2]], e2 = [c[0] - a[0], c[1] - a[1], c[2] - a[2]];
    let n = [e1[1] * e2[2] - e1[2] * e2[1], e1[2] * e2[0] - e1[0] * e2[2], e1[0] * e2[1] - e1[1] * e2[0]];
    const cx = (a[0] + b[0] + c[0]) / 3, cy = (a[1] + b[1] + c[1]) / 3, cz = (a[2] + b[2] + c[2]) / 3;
    if (n[0] * cx + n[1] * cy + n[2] * cz < 0) n = n.map((x) => -x);
    const l = Math.hypot(n[0], n[1], n[2]) || 1;
    n = n.map((x) => x / l);
    const order = [a, b, c];
    for (let k = 0; k < 3; k++) {
      pos.set(order[k], i * 9 + k * 3); cn.set(n, i * 9 + k * 3); fn.set(n, i * 9 + k * 3);
      ids.set([i, 0, 0, 0], i * 12 + k * 4);
    }
    faceN.set([n[0], n[1], n[2], 0.5], i * 4); faceI.set([i, 0, 0, 0], i * 4);
  }
  return { radius: 1, smooth: false, faces: nT, triangles: nT, vertices: nT * 3, pos, cn, fn, ids, faceN, faceI, partZone: Int32Array.from([0]), slots: ['rock'], zones: ['rock'], glows: [] };
}

/** The colour tables of a plain stone: 17 bands of light on row 0, the damaged colours on row 1. */
export function rockTables(): Tables {
  const tabs = new Uint8Array(17 * 2 * 4);
  for (let i = 0; i < 17; i++) {
    const k = i / 16;
    tabs.set([Math.round(48 + 130 * k), Math.round(42 + 112 * k), Math.round(38 + 96 * k), 255], i * 4);
    tabs.set([Math.round(70 + 170 * k), Math.round(28 + 40 * k), Math.round(24 + 30 * k), 255], (17 + i) * 4);
  }
  const rim = new Uint8Array([20, 16, 14, 255, 40, 12, 10, 255]);
  return { tabs, rim, crease: rim, glow: [], hurt: [255, 42, 26] };
}

export class StageGL {
  readonly gl: WebGL2RenderingContext;
  readonly canvas: HTMLCanvasElement;
  stats: StageStats = { cpuMs: 0, gpuMs: -1, drawCalls: 0, trisSubmitted: 0, instances: 0, sprites: 0, culled: 0, perLevel: [0, 0, 0, 0], uploadBytes: 0, width: 0, height: 0, ss: 1, renderer: '' };
  models: StageModel[] = [];
  readonly cap: number;
  private ship!: Prog; private sprite!: Prog; private planet!: Prog; private post!: Prog; private resolve!: Prog; private stars!: Prog; private sun!: Prog;
  private emptyVao: WebGLVertexArrayObject;
  private spriteVao: WebGLVertexArrayObject; private spriteBuf: WebGLBuffer; private spriteData: Float32Array;
  private starVao: WebGLVertexArrayObject; private starCount = 0;
  private tex: Record<string, WebGLTexture> = {};
  private fbScene: WebGLFramebuffer; private fbPost: WebGLFramebuffer;
  private bw = 0; private bh = 0;
  private tabRows = 0;
  private tabsDirty = false;
  private tabBlocks: { tabs: Uint8Array; rim: Uint8Array }[] = [];
  private prevLod: Uint8Array;
  private timer: { ext: any; q: WebGLQuery | null; pending: WebGLQuery | null } | null = null;

  static supported(): boolean {
    try { return !!document.createElement('canvas').getContext('webgl2'); } catch { return false; }
  }

  constructor(canvas: HTMLCanvasElement, capacity: number) {
    this.canvas = canvas;
    this.cap = capacity;
    const gl = canvas.getContext('webgl2', { alpha: true, premultipliedAlpha: true, antialias: false, depth: false, preserveDrawingBuffer: true });
    if (!gl) throw new Error('WebGL 2 is not available');
    this.gl = gl;
    const info = gl.getExtension('WEBGL_debug_renderer_info');
    this.stats.renderer = info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : 'WebGL 2';
    const ext = gl.getExtension('EXT_disjoint_timer_query_webgl2');
    this.timer = ext ? { ext, q: null, pending: null } : null;
    this.ship = this.program(VS_SHIP, FS_SHIP, ['uRight', 'uUp', 'uDir', 'uF', 'uOrtho', 'uLight', 'uInvLogFar', 'uTabs']);
    this.sprite = this.program(VS_SPRITE, FS_SPRITE, ['uRight', 'uUp', 'uDir', 'uF', 'uOrtho', 'uInvLogFar', 'uTabs']);
    this.planet = this.program(VS_QUAD, FS_PLANET, ['uC', 'uR', 'uWH', 'uLightView', 'uCol', 'uAtmo', 'uBands', 'uDepthZ', 'uInvLogFar', 'uRimScale']);
    this.post = this.program(VS_FULL, FS_POST, ['uColor', 'uIds', 'uDepth', 'uRim', 'uLog', 'uT', 'uBand', 'uOutline', 'uSize']);
    this.resolve = this.program(VS_FULL, FS_RESOLVE, ['uPost', 'uSS', 'uSize']);
    this.stars = this.program(VS_STARS, FS_STARS, ['uRight', 'uUp', 'uDir', 'uF']);
    this.sun = this.program(VS_QUAD.replace('vP = q;', 'vP = q;'), FS_SUN, ['uC', 'uR', 'uWH', 'uCol', 'uCore']);
    this.emptyVao = gl.createVertexArray()!;
    this.spriteVao = gl.createVertexArray()!;
    this.spriteBuf = gl.createBuffer()!;
    this.spriteData = new Float32Array(capacity * 8);
    gl.bindVertexArray(this.spriteVao);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.spriteBuf);
    gl.bufferData(gl.ARRAY_BUFFER, this.spriteData.byteLength, gl.DYNAMIC_DRAW);
    gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 4, gl.FLOAT, false, 32, 0);
    gl.enableVertexAttribArray(1); gl.vertexAttribPointer(1, 4, gl.FLOAT, false, 32, 16);
    // stars at infinity
    this.starVao = gl.createVertexArray()!;
    gl.bindVertexArray(this.starVao);
    const sb = gl.createBuffer()!;
    const N = 900; this.starCount = N;
    const sd = new Float32Array(N * 4);
    let s = 12345;
    const rnd = (): number => { s = (Math.imul(s, 1103515245) + 12345) >>> 0; return s / 4294967296; };
    for (let i = 0; i < N; i++) {
      const z = rnd() * 2 - 1, a = rnd() * Math.PI * 2, r = Math.sqrt(1 - z * z);
      sd.set([r * Math.cos(a), r * Math.sin(a), z, Math.pow(rnd(), 3)], i * 4);
    }
    gl.bindBuffer(gl.ARRAY_BUFFER, sb);
    gl.bufferData(gl.ARRAY_BUFFER, sd, gl.STATIC_DRAW);
    gl.enableVertexAttribArray(0); gl.vertexAttribPointer(0, 4, gl.FLOAT, false, 0, 0);
    gl.bindVertexArray(null);
    this.fbScene = gl.createFramebuffer()!;
    this.fbPost = gl.createFramebuffer()!;
    this.prevLod = new Uint8Array(capacity);
  }

  private program(vs: string, fs: string, uniforms: string[]): Prog {
    const gl = this.gl;
    const sh = (type: number, src: string): WebGLShader => {
      const s = gl.createShader(type)!;
      gl.shaderSource(s, src);
      gl.compileShader(s);
      if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(`shader: ${gl.getShaderInfoLog(s)}`);
      return s;
    };
    const p = gl.createProgram()!;
    gl.attachShader(p, sh(gl.VERTEX_SHADER, vs));
    gl.attachShader(p, sh(gl.FRAGMENT_SHADER, fs));
    gl.linkProgram(p);
    if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(`program: ${gl.getProgramInfoLog(p)}`);
    const u: Record<string, WebGLUniformLocation | null> = {};
    for (const n of uniforms) u[n] = gl.getUniformLocation(p, n);
    return { p, u };
  }

  private texture(name: string, fn: (gl: WebGL2RenderingContext) => void): WebGLTexture {
    const gl = this.gl;
    let t = this.tex[name];
    if (!t) { t = gl.createTexture()!; this.tex[name] = t; }
    gl.bindTexture(gl.TEXTURE_2D, t);
    gl.pixelStorei(gl.UNPACK_ALIGNMENT, 1);
    fn(gl);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    return t;
  }

  /**
   * Registers a model: its four levels (index 0 far .. 3 nearest; a model with fewer levels is given its last one for the
   * missing ones) and its palettes, each a table set per level (level order). Returns the model's index.
   */
  addModel(key: string, sizeM: number, levels: Mesh[], tables: Record<string, Tables[]>): number {
    const gl = this.gl;
    const lv: Level[] = [];
    for (let l = 0; l < 4; l++) {
      const m = levels[Math.min(l, levels.length - 1)];
      const vao = gl.createVertexArray()!;
      gl.bindVertexArray(vao);
      const bufs: WebGLBuffer[] = [];
      const f = (loc: number, data: Float32Array): void => {
        const b = gl.createBuffer()!;
        bufs.push(b);
        gl.bindBuffer(gl.ARRAY_BUFFER, b);
        gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
        gl.enableVertexAttribArray(loc);
        gl.vertexAttribPointer(loc, 3, gl.FLOAT, false, 0, 0);
      };
      f(0, m.pos); f(1, m.cn); f(2, m.fn);
      // the part's zone replaces the part in the ids, so the instance's damaged-zone mask can be tested per vertex
      const ids = new Int32Array(m.ids.length);
      ids.set(m.ids);
      for (let i = 0; i + 3 < ids.length; i += 4) {
        const part = m.ids[i + 1];
        ids[i + 1] = m.partZone.length > part && part >= 0 ? m.partZone[part] : 0;
        ids[i + 3] = part;
      }
      const ib = gl.createBuffer()!;
      bufs.push(ib);
      gl.bindBuffer(gl.ARRAY_BUFFER, ib);
      gl.bufferData(gl.ARRAY_BUFFER, ids, gl.STATIC_DRAW);
      gl.enableVertexAttribArray(3);
      gl.vertexAttribIPointer(3, 4, gl.INT, 0, 0);
      const inst = gl.createBuffer()!;
      gl.bindBuffer(gl.ARRAY_BUFFER, inst);
      gl.bufferData(gl.ARRAY_BUFFER, this.cap * REC * 4, gl.DYNAMIC_DRAW);
      for (let k = 0; k < 4; k++) {
        gl.enableVertexAttribArray(4 + k);
        gl.vertexAttribPointer(4 + k, 4, gl.FLOAT, false, REC * 4, 16 * k);
        gl.vertexAttribDivisor(4 + k, 1);
      }
      lv.push({ vao, verts: m.vertices, tris: m.triangles, bufs, inst, data: new Float32Array(this.cap * REC), count: 0 });
    }
    gl.bindVertexArray(null);
    const names = Object.keys(tables);
    const palBase: number[][] = [];
    for (const name of names) {
      const per: number[] = [];
      for (let l = 0; l < 4; l++) {
        const t = tables[name][Math.min(l, tables[name].length - 1)];
        per.push(this.tabRows);
        this.tabBlocks.push({ tabs: t.tabs, rim: t.rim });
        this.tabRows += t.rim.length / 4;
      }
      palBase.push(per);
    }
    if (this.tabRows > MAX_ROWS) throw new Error(`the colour tables have ${this.tabRows} rows; the pixel id holds ${MAX_ROWS}`);
    this.tabsDirty = true;
    const model: StageModel = { key, radius: levels[0].radius, sizeM, levels: lv, palettes: new Map(names.map((n, i) => [n, i])), zones: levels[0].zones, palBase, palNames: names };
    this.models.push(model);
    return this.models.length - 1;
  }

  private uploadTables(): void {
    const total = this.tabRows;
    const tabs = new Uint8Array(17 * total * 4), rim = new Uint8Array(total * 4);
    let r = 0;
    for (const b of this.tabBlocks) { tabs.set(b.tabs, r * 17 * 4); rim.set(b.rim, r * 4); r += b.rim.length / 4; }
    this.texture('tabs', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, 17, total, 0, g.RGBA, g.UNSIGNED_BYTE, tabs));
    this.texture('rim', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, total, 1, 0, g.RGBA, g.UNSIGNED_BYTE, rim));
    this.tabsDirty = false;
  }

  /** The sizes of the arrays of a scene: its objects are updated in place by the caller. */
  newScene(): Scene {
    const c = this.cap;
    return { n: 0, cap: c, px: new Float64Array(c), py: new Float64Array(c), pz: new Float64Array(c), heading: new Float32Array(c), pitch: new Float32Array(c), roll: new Float32Array(c), size: new Float32Array(c), model: new Uint16Array(c), palette: new Uint16Array(c), hurt: new Uint32Array(c) };
  }

  private targets(w: number, h: number): void {
    const gl = this.gl;
    if (this.bw === w && this.bh === h) return;
    this.bw = w; this.bh = h;
    const rt = (name: string, internal: number, format: number, type: number): void => {
      this.texture(name, (g) => g.texImage2D(g.TEXTURE_2D, 0, internal, w, h, 0, format, type, null));
    };
    rt('color', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    gl.bindTexture(gl.TEXTURE_2D, this.tex.color);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_NEAREST);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    rt('ids', gl.RGBA16UI, gl.RGBA_INTEGER, gl.UNSIGNED_SHORT);
    rt('depth', gl.DEPTH_COMPONENT24, gl.DEPTH_COMPONENT, gl.UNSIGNED_INT);
    rt('post', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbScene);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.tex.color, 0);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT1, gl.TEXTURE_2D, this.tex.ids, 0);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.TEXTURE_2D, this.tex.depth, 0);
    gl.drawBuffers([gl.COLOR_ATTACHMENT0, gl.COLOR_ATTACHMENT1]);
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error('the scene targets are not complete');
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbPost);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.tex.post, 0);
    gl.drawBuffers([gl.COLOR_ATTACHMENT0]);
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error('the picture target is not complete');
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
  }

  private bind(unit: number, name: string, loc: WebGLUniformLocation | null): void {
    const gl = this.gl;
    gl.activeTexture(gl.TEXTURE0 + unit);
    gl.bindTexture(gl.TEXTURE_2D, this.tex[name]);
    gl.uniform1i(loc, unit);
  }

  /**
   * Draws a frame. cssW and cssH are the size of the canvas on the page, ratio the device pixel ratio. The star lights
   * everything and is drawn as a disc; the planet is drawn if given. Returns after submitting; call finish() to wait.
   */
  frame(cam: Camera, sc: Scene, star: Body | null, planet: Body | null, o: StageOptions, cssW: number, cssH: number, ratio: number): void {
    const t0 = performance.now();
    const gl = this.gl;
    if (this.tabsDirty) this.uploadTables();
    const W = Math.max(2, Math.min(4096, Math.round(cssW * ratio))), H = Math.max(2, Math.min(4096, Math.round(cssH * ratio)));
    if (this.canvas.width !== W || this.canvas.height !== H) { this.canvas.width = W; this.canvas.height = H; }
    const ss = ratio >= 1.75 ? 1 : (o.aa ? 2 : 1);
    const BW = W * ss, BH = H * ss;
    this.targets(BW, BH);
    const st = this.stats;
    st.width = W; st.height = H; st.ss = ss; st.drawCalls = 0; st.trisSubmitted = 0; st.instances = 0; st.sprites = 0; st.culled = 0; st.perLevel.fill(0); st.uploadBytes = 0;

    // camera basis (as the model viewer: heading about z, elevation up)
    const a = cam.heading * Math.PI / 180, e = cam.elevation * Math.PI / 180;
    const ca = Math.cos(a), sa = Math.sin(a), ce = Math.cos(e), se = Math.sin(e);
    const right = [sa, -ca, 0], up = [-se * ca, -se * sa, ce], dir = [ce * ca, ce * sa, se];
    const ortho = cam.orthoM !== undefined;
    const fPx = ortho ? BH / cam.orthoM! : (BH / 2) / Math.tan(cam.fovDeg * Math.PI / 360); // perspective: pixels at distance 1; ortho: pixels per metre
    const uF = [2 * fPx / BW, 2 * fPx / BH];
    const FAR = 1e12;
    const logFar2 = Math.log2(1 + FAR), invLogFar = 1 / logFar2;
    const tanX = (BW / 2) / fPx, tanY = (BH / 2) / fPx;
    // the light: toward the star (it is far, so one direction)
    let L = [0.5, 0.3, 0.8];
    if (star) { L = [star.x - cam.x, star.y - cam.y, star.z - cam.z]; const l = Math.hypot(L[0], L[1], L[2]) || 1; L = [L[0] / l, L[1] / l, L[2] / l]; }

    // ---- the objects: level of detail from the size on the screen, then into the instance records of that level ----
    for (const m of this.models) for (const l of m.levels) l.count = 0;
    let sprites = 0;
    const sd = this.spriteData;
    const pl = this.prevLod;
    for (let i = 0; i < sc.n; i++) {
      const rx = sc.px[i] - cam.x, ry = sc.py[i] - cam.y, rz = sc.pz[i] - cam.z;
      const vz = dir[0] * rx + dir[1] * ry + dir[2] * rz;
      const vx = right[0] * rx + right[1] * ry + right[2] * rz;
      const vy = up[0] * rx + up[1] * ry + up[2] * rz;
      const rad = sc.size[i] * 0.5;
      let px: number;
      if (ortho) {
        if (Math.abs(vx) > (BW / 2) / fPx + rad || Math.abs(vy) > (BH / 2) / fPx + rad) { st.culled++; continue; }
        px = 2 * rad * fPx;
      } else {
        if (vz <= 0.01 || vz < -rad) { st.culled++; continue; }
        if (Math.abs(vx) > vz * tanX + rad || Math.abs(vy) > vz * tanY + rad) { st.culled++; continue; }
        px = 2 * rad * fPx / vz;
      }
      if (px < CULL_PX) { st.culled++; continue; }
      const mi = sc.model[i];
      const mod = this.models[mi];
      if (px < SPRITE_MAX_PX) {
        const base = mod.palBase[sc.palette[i]][0];
        const o8 = sprites * 8;
        sd[o8] = rx; sd[o8 + 1] = ry; sd[o8 + 2] = rz; sd[o8 + 3] = px;
        sd[o8 + 4] = base; sd[o8 + 5] = i; sd[o8 + 6] = 0; sd[o8 + 7] = 0;
        sprites++;
        pl[i] = 0;
        continue;
      }
      // level from the projected diameter, with hysteresis: stay on the old level while within 15% of its boundary
      let lod = 0;
      for (let k = 1; k < 4; k++) if (px >= LOD_PX[k]) lod = k;
      const prev = pl[i];
      if (prev !== lod) {
        if (prev === lod + 1 && px > LOD_PX[prev] * 0.85) lod = prev;
        else if (prev === lod - 1 && px < LOD_PX[lod] * 1.15) lod = prev;
      }
      pl[i] = lod;
      const lv = mod.levels[lod];
      const h = sc.heading[i] * Math.PI / 180, p = sc.pitch[i] * Math.PI / 180, r = sc.roll[i] * Math.PI / 180;
      const [cxx, cxy, cxz, cyx, cyy, cyz] = placement(h, p, r);
      const o = lv.count * REC;
      const d = lv.data;
      d[o] = rx; d[o + 1] = ry; d[o + 2] = rz; d[o + 3] = rad / mod.radius;
      d[o + 4] = cxx; d[o + 5] = cxy; d[o + 6] = cxz; d[o + 7] = mod.palBase[sc.palette[i]][lod];
      d[o + 8] = cyx; d[o + 9] = cyy; d[o + 10] = cyz; d[o + 11] = sc.hurt[i];
      d[o + 12] = i; d[o + 13] = 0; d[o + 14] = 0; d[o + 15] = 0;
      lv.count++;
    }

    // ---- pass 1: the polygons ----
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbScene);
    gl.viewport(0, 0, BW, BH);
    gl.disable(gl.BLEND);
    gl.enable(gl.DEPTH_TEST);
    gl.depthFunc(gl.LESS);
    gl.depthMask(true);
    gl.clearBufferfv(gl.COLOR, 0, [0, 0, 0, 0]);
    gl.clearBufferuiv(gl.COLOR, 1, [0, 0, 0, 0]);
    gl.clearBufferfv(gl.DEPTH, 0, [1]);
    if (this.timer && !this.timer.pending) { this.timer.q = gl.createQuery(); gl.beginQuery(this.timer.ext.TIME_ELAPSED_EXT, this.timer.q!); }
    // the planet first (it writes its own depth)
    if (planet) this.drawPlanet(cam, planet, right, up, dir, fPx, BW, BH, invLogFar, L, ortho);
    const sh = this.ship;
    gl.useProgram(sh.p);
    gl.uniform3fv(sh.u.uRight, right); gl.uniform3fv(sh.u.uUp, up); gl.uniform3fv(sh.u.uDir, dir);
    gl.uniform2fv(sh.u.uF, uF); gl.uniform1f(sh.u.uOrtho, ortho ? 1 : 0); gl.uniform3fv(sh.u.uLight, L); gl.uniform1f(sh.u.uInvLogFar, invLogFar);
    this.bind(0, 'tabs', sh.u.uTabs);
    for (const m of this.models) {
      for (let l = 0; l < 4; l++) {
        const lv = m.levels[l];
        if (lv.count === 0) continue;
        gl.bindVertexArray(lv.vao);
        gl.bindBuffer(gl.ARRAY_BUFFER, lv.inst);
        gl.bufferSubData(gl.ARRAY_BUFFER, 0, lv.data, 0, lv.count * REC);
        gl.drawArraysInstanced(gl.TRIANGLES, 0, lv.verts, lv.count);
        st.drawCalls++; st.trisSubmitted += lv.tris * lv.count; st.instances += lv.count; st.perLevel[l] += lv.count;
        st.uploadBytes += lv.count * REC * 4;
      }
    }
    if (sprites > 0) {
      const sp = this.sprite;
      gl.useProgram(sp.p);
      gl.uniform3fv(sp.u.uRight, right); gl.uniform3fv(sp.u.uUp, up); gl.uniform3fv(sp.u.uDir, dir);
      gl.uniform2fv(sp.u.uF, uF); gl.uniform1f(sp.u.uOrtho, ortho ? 1 : 0); gl.uniform1f(sp.u.uInvLogFar, invLogFar);
      this.bind(0, 'tabs', sp.u.uTabs);
      gl.bindVertexArray(this.spriteVao);
      gl.bindBuffer(gl.ARRAY_BUFFER, this.spriteBuf);
      gl.bufferSubData(gl.ARRAY_BUFFER, 0, sd, 0, sprites * 8);
      gl.drawArrays(gl.POINTS, 0, sprites);
      st.drawCalls++; st.sprites = sprites; st.uploadBytes += sprites * 32;
    }

    // ---- pass 2: the outline, once for the frame ----
    gl.bindTexture(gl.TEXTURE_2D, this.tex.color);
    gl.generateMipmap(gl.TEXTURE_2D);
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbPost);
    gl.disable(gl.DEPTH_TEST);
    const po = this.post;
    gl.useProgram(po.p);
    this.bind(0, 'color', po.u.uColor); this.bind(1, 'ids', po.u.uIds); this.bind(2, 'depth', po.u.uDepth); this.bind(3, 'rim', po.u.uRim);
    gl.uniform1f(po.u.uLog, Math.LN2 * logFar2);
    gl.uniform1f(po.u.uT, ortho ? 0.01 : 3.5 / fPx);
    gl.uniform1i(po.u.uBand, ss); gl.uniform1i(po.u.uOutline, o.outline ? 1 : 0); gl.uniform2i(po.u.uSize, BW, BH);
    gl.bindVertexArray(this.emptyVao);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    st.drawCalls += 1;

    // ---- pass 3: the canvas: stars and the sun, then the frame over them ----
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, W, H);
    gl.clearColor(0.012, 0.018, 0.04, 1);
    gl.clear(gl.COLOR_BUFFER_BIT);
    gl.enable(gl.BLEND);
    gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
    if (o.stars) {
      const sp = this.stars;
      gl.useProgram(sp.p);
      gl.uniform3fv(sp.u.uRight, right); gl.uniform3fv(sp.u.uUp, up); gl.uniform3fv(sp.u.uDir, dir);
      gl.uniform2f(sp.u.uF, 2 * (fPx / ss) / W, 2 * (fPx / ss) / H);
      gl.bindVertexArray(this.starVao);
      gl.drawArrays(gl.POINTS, 0, this.starCount);
      st.drawCalls++;
    }
    if (star && !ortho) {
      const rx = star.x - cam.x, ry = star.y - cam.y, rz = star.z - cam.z;
      const vz = dir[0] * rx + dir[1] * ry + dir[2] * rz;
      if (vz > 0) {
        const vx = right[0] * rx + right[1] * ry + right[2] * rz, vy = up[0] * rx + up[1] * ry + up[2] * rz;
        const f = fPx / ss;
        const rpx = Math.max(star.radiusM * f / vz, 3);
        const su = this.sun;
        gl.useProgram(su.p);
        gl.uniform2f(su.u.uC, W / 2 + vx / vz * f, H / 2 + vy / vz * f);
        gl.uniform1f(su.u.uR, Math.min(rpx * 5, 4000));
        gl.uniform2f(su.u.uWH, W, H);
        gl.uniform3fv(su.u.uCol, star.colour);
        gl.uniform1f(su.u.uCore, Math.min(0.9, rpx / (Math.min(rpx * 5, 4000) * 1.08)));
        gl.bindVertexArray(this.emptyVao);
        gl.drawArrays(gl.TRIANGLES, 0, 6);
        st.drawCalls++;
      }
    }
    const rs = this.resolve;
    gl.useProgram(rs.p);
    this.bind(0, 'post', rs.u.uPost);
    gl.uniform1i(rs.u.uSS, ss); gl.uniform2i(rs.u.uSize, BW, BH);
    gl.bindVertexArray(this.emptyVao);
    gl.drawArrays(gl.TRIANGLES, 0, 3);
    st.drawCalls++;
    gl.disable(gl.BLEND);
    gl.bindVertexArray(null);
    if (this.timer && this.timer.q) {
      gl.endQuery(this.timer.ext.TIME_ELAPSED_EXT);
      this.timer.pending = this.timer.q; this.timer.q = null;
    }
    st.cpuMs = performance.now() - t0;
  }

  /** Collects a finished GPU timer query (if the browser has them), in milliseconds; -1 when there is none yet. */
  pollGpu(): number {
    const t = this.timer;
    if (!t || !t.pending) return this.stats.gpuMs;
    const gl = this.gl;
    const avail = gl.getQueryParameter(t.pending, gl.QUERY_RESULT_AVAILABLE);
    const dis = gl.getParameter(t.ext.GPU_DISJOINT_EXT);
    if (avail && !dis) this.stats.gpuMs = Number(gl.getQueryParameter(t.pending, gl.QUERY_RESULT)) / 1e6;
    if (avail) { gl.deleteQuery(t.pending); t.pending = null; }
    return this.stats.gpuMs;
  }

  private drawPlanet(cam: Camera, p: Body, right: number[], up: number[], dir: number[], fPx: number, BW: number, BH: number, invLogFar: number, L: number[], ortho: boolean): void {
    const gl = this.gl;
    const rx = p.x - cam.x, ry = p.y - cam.y, rz = p.z - cam.z;
    const vz = dir[0] * rx + dir[1] * ry + dir[2] * rz;
    if (vz <= p.radiusM * 0.2 || ortho) return;
    const vx = right[0] * rx + right[1] * ry + right[2] * rz, vy = up[0] * rx + up[1] * ry + up[2] * rz;
    const dist = Math.hypot(rx, ry, rz);
    const rpx = Math.min(p.radiusM * fPx / Math.max(Math.sqrt(Math.max(dist * dist - p.radiusM * p.radiusM, 1)), 1), 6000);
    const pr = this.planet;
    gl.useProgram(pr.p);
    gl.uniform2f(pr.u.uC, BW / 2 + vx / vz * fPx, BH / 2 + vy / vz * fPx);
    gl.uniform1f(pr.u.uR, rpx);
    gl.uniform2f(pr.u.uWH, BW, BH);
    gl.uniform3f(pr.u.uLightView, dot3(L, right), dot3(L, up), dot3(L, dir));
    gl.uniform3fv(pr.u.uCol, p.colour);
    gl.uniform3fv(pr.u.uAtmo, p.atmosphere ?? [0.4, 0.6, 1.0]);
    gl.uniform1f(pr.u.uBands, p.bands ?? 6);
    gl.uniform1f(pr.u.uDepthZ, Math.max(vz - p.radiusM * 0.5, 1));
    gl.uniform1f(pr.u.uInvLogFar, invLogFar);
    gl.uniform1f(pr.u.uRimScale, 0.9);
    gl.bindVertexArray(this.emptyVao);
    gl.drawArrays(gl.TRIANGLES, 0, 6);
    this.stats.drawCalls++;
  }

  /** Waits for the GPU. */
  finish(): void { this.gl.finish(); }

  dispose(): void {
    const gl = this.gl;
    for (const t of Object.values(this.tex)) gl.deleteTexture(t);
    for (const m of this.models) for (const l of m.levels) { for (const b of l.bufs) gl.deleteBuffer(b); gl.deleteBuffer(l.inst); }
  }
}

const dot3 = (a: number[], b: number[]): number => a[0] * b[0] + a[1] * b[1] + a[2] * b[2];
