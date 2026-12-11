// The window's own renderer for .mud3de models: WebGL2, drawing the polygons Go tessellated (ModelMesh) every frame, so
// turning a model costs no call into Go and no picture crosses the bridge. It draws what the engine's depth-buffer
// renderer (waypointmu/ui/mud3d/zbuf.go) draws, with the same bands of light, outlines and crease lines:
//
//   pass 1  the polygons, with a depth buffer, into three targets: the colour of each pixel (the band of light of its
//           colour table), which face/table it belongs to, and its depth;
//   pass 2  from those, a full-screen pass: the outline band round every shape that has something farther behind it,
//           and thin lines where two parts meet or a surface turns a corner (both judged against the slope of the
//           surface itself, so the polygons of a smooth shell draw no lines);
//   pass 3  the picture on the canvas: 2x2 averaged when drawn at twice the size, or its edge pixels softened, and the
//           lights of the model over it.
//
// All of it is plain arrays and numbers, so a test can run it in a headless browser and compare with the Go picture.

export interface MeshJSON {
  radius: number; smooth: boolean; faces: number; triangles: number; vertices: number;
  pos: string; cn: string; fn: string; ids: string; faceN: string; faceI: string;
  partZone: number[]; slots: string[]; zones?: string[];
  glows: { at: number[]; r: number; dir: number[]; zone: number; colour: string; rgb: number[] }[];
}
export interface TablesJSON { tabs: string; rim: number[]; crease: number[]; glowRGB: number[][]; hurt: number[]; palette: string }

export interface Mesh {
  radius: number; smooth: boolean; faces: number; triangles: number; vertices: number;
  pos: Float32Array; cn: Float32Array; fn: Float32Array; ids: Int32Array; faceN: Float32Array; faceI: Int32Array;
  partZone: Int32Array; slots: string[]; zones: string[];
  glows: { at: number[]; r: number; dir: number[]; zone: number }[];
}
export interface Tables { tabs: Uint8Array; rim: Uint8Array; crease: Uint8Array; glow: number[][]; hurt: number[] }

export interface GLView { az: number; el: number; zoom: number }

/** The viewer's screen axes in model space (right, up, towards the eye) for az and el, as the Go renderer has them. */
export function orbitBasis(az: number, el: number): { right: number[]; up: number[]; dir: number[] } {
  const a = (az * Math.PI) / 180, e = (el * Math.PI) / 180;
  const ca = Math.cos(a), sa = Math.sin(a), ce = Math.cos(e), se = Math.sin(e);
  return { right: [sa, -ca, 0], up: [-se * ca, -se * sa, ce], dir: [ce * ca, ce * sa, se] };
}
export interface GLOptions { outline: 'light' | 'dark' | 'off'; aa: boolean; flat: boolean; creases: boolean; damage: string[] }
export interface GLStats { uploadMs: number; frameMs: number; width: number; height: number; ss: number; renderer: string }

/** base64 of little-endian 32-bit values, as a typed array (the bytes are copied so they are aligned). */
function bytesOf(b64: string): ArrayBuffer {
  const bin = atob(b64);
  const buf = new ArrayBuffer(bin.length);
  const u8 = new Uint8Array(buf);
  for (let i = 0; i < bin.length; i++) u8[i] = bin.charCodeAt(i);
  return buf;
}
export const f32 = (b64: string): Float32Array => new Float32Array(bytesOf(b64));
export const i32 = (b64: string): Int32Array => new Int32Array(bytesOf(b64));

export function decodeMesh(m: MeshJSON, zones: string[]): Mesh {
  return {
    radius: m.radius, smooth: m.smooth, faces: m.faces, triangles: m.triangles, vertices: m.vertices,
    pos: f32(m.pos), cn: f32(m.cn), fn: f32(m.fn), ids: i32(m.ids), faceN: f32(m.faceN), faceI: i32(m.faceI),
    partZone: Int32Array.from(m.partZone ?? []), slots: m.slots ?? [], zones: zones ?? [], glows: m.glows ?? [],
  };
}

/** packed 0xAABBGGRR values are bytes R, G, B, A in a little-endian buffer: exactly an RGBA8 texture. */
const u32bytes = (b64: string): Uint8Array => new Uint8Array(bytesOf(b64));
const u32list = (v: number[]): Uint8Array => {
  const a = new Uint32Array(v.length);
  for (let i = 0; i < v.length; i++) a[i] = v[i] >>> 0;
  return new Uint8Array(a.buffer);
};
export function decodeTables(t: TablesJSON): Tables {
  // a list the Go side leaves out is an empty list (a model with no lights has no glowRGB)
  return { tabs: u32bytes(t.tabs), rim: u32list(t.rim ?? []), crease: u32list(t.crease ?? []), glow: t.glowRGB ?? [], hurt: t.hurt ?? [0, 0, 0] };
}

const FACE_ROW = 2048; // faces per row of the face textures

const VS_SCENE = `#version 300 es
precision highp float; precision highp int;
layout(location=0) in vec3 aPos;
layout(location=1) in vec3 aCN;
layout(location=2) in vec3 aFN;
layout(location=3) in ivec4 aIds;
uniform vec3 uRight, uUp, uDir;
uniform float uS, uInvRz;
uniform vec2 uWH;
uniform sampler2D uHurt;
out vec3 vCN;
flat out vec3 vFN;
flat out int vTab;
flat out int vFace;
void main() {
  if (dot(aFN, uDir) <= 0.0005) { gl_Position = vec4(2.0, 2.0, 2.0, 1.0); vTab = 0; vFace = 0; vCN = aCN; vFN = aFN; return; }
  float x = dot(uRight, aPos) * uS * 2.0 / uWH.x;
  float y = dot(uUp, aPos) * uS * 2.0 / uWH.y;
  float z = -dot(uDir, aPos) * uInvRz;
  gl_Position = vec4(x, y, z, 1.0);
  float h = texelFetch(uHurt, ivec2(aIds.y, 0), 0).r;
  vTab = 2 * aIds.z + (h > 0.5 ? 1 : 0);
  vFace = aIds.x;
  vCN = aCN; vFN = aFN;
}`;

const FS_SCENE = `#version 300 es
precision highp float; precision highp int;
in vec3 vCN;
flat in vec3 vFN;
flat in int vTab;
flat in int vFace;
uniform vec3 uLight;
uniform bool uFlat;
uniform sampler2D uTabs;
layout(location=0) out vec4 oColor;
layout(location=1) out vec4 oId;
void main() {
  vec3 n = uFlat ? vFN : vCN;
  float nl = dot(n, uLight) / sqrt(dot(n, n) + 1e-12);
  int lvl = int(floor((nl - 0.66) * 12.8 + 0.5));
  int idx = clamp(lvl + 8, 0, 16);
  vec4 c = texelFetch(uTabs, ivec2(idx, vTab), 0);
  oColor = vec4(c.rgb, 1.0);
  oId = vec4(float(vFace & 255) / 255.0, float((vFace >> 8) & 255) / 255.0, float(vTab) / 255.0, 1.0);
}`;

const VS_FULL = `#version 300 es
void main() {
  vec2 p = vec2(float((gl_VertexID << 1) & 2), float(gl_VertexID & 2));
  gl_Position = vec4(p * 2.0 - 1.0, 0.0, 1.0);
}`;

const FS_POST = `#version 300 es
precision highp float; precision highp int;
uniform sampler2D uColor, uIds, uDepth, uFaceN, uFaceI, uRim, uCrease;
uniform float uRz, uS;
uniform int uBand;
uniform bool uOutline, uCreases;
uniform ivec2 uSize;
layout(location=0) out vec4 oCol;
layout(location=1) out vec4 oFlag;

bool cov(ivec2 p) { return p.x >= 0 && p.y >= 0 && p.x < uSize.x && p.y < uSize.y && texelFetch(uIds, p, 0).a > 0.5; }
float Z(ivec2 p) { return (1.0 - 2.0 * texelFetch(uDepth, p, 0).r) * uRz; }
int FID(ivec2 p) { vec4 t = texelFetch(uIds, p, 0); return int(t.r * 255.0 + 0.5) + 256 * int(t.g * 255.0 + 0.5); }
int TAB(ivec2 p) { return int(texelFetch(uIds, p, 0).b * 255.0 + 0.5); }
vec4 faceN(int f) { return texelFetch(uFaceN, ivec2(f & ${FACE_ROW - 1}, f >> 11), 0); }
vec4 faceI(int f) { return texelFetch(uFaceI, ivec2(f & ${FACE_ROW - 1}, f >> 11), 0); }

// a drawn pixel is on an edge when a neighbour has nothing drawn, or lies behind it by more than the slope of the
// surface itself explains (a surface seen at a grazing angle falls away steeply from one pixel to the next)
bool isEdge(ivec2 q) {
  if (!cov(q)) return false;
  if (q.x == 0 || q.y == 0 || q.x == uSize.x - 1 || q.y == uSize.y - 1) return true;
  int f = FID(q);
  float z = Z(q);
  float T = 3.5 / uS;
  for (int k = 0; k < 4; k++) {
    ivec2 d = k == 0 ? ivec2(-1, 0) : (k == 1 ? ivec2(1, 0) : (k == 2 ? ivec2(0, -1) : ivec2(0, 1)));
    ivec2 n = q + d;
    if (!cov(n)) return true;
    if (FID(n) == f) continue;
    float g = 0.0;
    ivec2 pp = q - d;
    if (cov(pp)) { g = z - Z(pp); if (g > 8.0 * T || g < -8.0 * T) g = 0.0; }
    if (z + g - Z(n) > T + 0.5 * abs(g)) return true;
  }
  return false;
}

void main() {
  ivec2 P = ivec2(gl_FragCoord.xy);
  bool covP = cov(P);
  vec4 col = covP ? vec4(texelFetch(uColor, P, 0).rgb, 1.0) : vec4(0.0);
  float flag = 0.0;
  float T = 3.5 / uS;
  if (uOutline) {
    bool interior = covP;
    if (covP) {
      int f = FID(P);
      for (int dy = -1; dy <= 1 && interior; dy++)
        for (int dx = -1; dx <= 1; dx++) {
          ivec2 n = P + ivec2(dx, dy);
          if (!cov(n) || FID(n) != f) { interior = false; break; }
        }
    }
    if (!interior) {
      float zp = covP ? Z(P) : 0.0;
      float bestZ = -1e30;
      int bestTab = -1;
      for (int dy = -uBand; dy <= uBand; dy++)
        for (int dx = -uBand; dx <= uBand; dx++) {
          if (dx == 0 && dy == 0) continue;
          if (dx * dx + dy * dy > uBand * uBand + 1) continue;
          ivec2 q = P + ivec2(dx, dy);
          if (!cov(q)) continue;
          float zq = Z(q);
          if (zq <= bestZ) continue;
          int d = max(abs(dx), abs(dy));
          if (covP && zq - zp <= T * float(d)) continue;
          if (!isEdge(q)) continue;
          bestZ = zq;
          bestTab = TAB(q);
        }
      if (bestTab >= 0) { col = vec4(texelFetch(uRim, ivec2(bestTab, 0), 0).rgb, 1.0); flag = 1.0; }
    }
  }
  if (uCreases && covP) {
    int f = FID(P);
    float z = Z(P);
    float T2 = 2.5 / uS;
    for (int k = 0; k < 2; k++) {
      ivec2 d = k == 0 ? ivec2(1, 0) : ivec2(0, -1);
      ivec2 j = P + d;
      if (!cov(j)) continue;
      int g = FID(j);
      if (g == f) continue;
      float slope = 0.0;
      ivec2 pp = P - d;
      if (cov(pp)) { slope = abs(z - Z(pp)); if (slope > 8.0 * T2) slope = 0.0; }
      float dz = abs(z - Z(j));
      if (dz > T2 + 1.5 * slope) continue;
      vec4 a = faceN(f), b = faceN(g);
      vec4 ai = faceI(f), bi = faceI(g);
      if (ai.x != bi.x || dot(a.xyz, b.xyz) < a.w) {
        col = vec4(texelFetch(uCrease, ivec2(TAB(P), 0), 0).rgb, 1.0);
        flag = 1.0;
        break;
      }
    }
  }
  oCol = col;
  oFlag = vec4(flag, 0.0, 0.0, 1.0);
}`;

// the picture: averaged when drawn at twice the size, or its edge pixels softened (as softenEdges in zbuf.go)
const FS_RESOLVE = `#version 300 es
precision highp float; precision highp int;
uniform sampler2D uPost, uFlag;
uniform int uSS;
uniform bool uSoften;
uniform ivec2 uSize;
out vec4 oOut;
vec4 src(ivec2 p) {
  if (p.x < 0 || p.y < 0 || p.x >= uSize.x || p.y >= uSize.y) return vec4(0.0);
  return texelFetch(uPost, p, 0);
}
float edge(ivec2 p) {
  if (p.x < 0 || p.y < 0 || p.x >= uSize.x || p.y >= uSize.y) return 0.0;
  return texelFetch(uFlag, p, 0).r;
}
float lum(vec4 c) { return dot(c.rgb, vec3(0.30, 0.59, 0.11)) * 255.0 * 100.0; }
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
  if (!uSoften) { oOut = vec4(c.rgb * c.a, c.a); return; }
  vec4 l = src(P + ivec2(-1, 0)), r = src(P + ivec2(1, 0)), u = src(P + ivec2(0, 1)), d = src(P + ivec2(0, -1));
  float eMine = edge(P);
  if (eMine > 0.5 && c.a > 0.5 && (edge(P + ivec2(-1, 0)) + edge(P + ivec2(1, 0)) + edge(P + ivec2(0, 1)) + edge(P + ivec2(0, -1))) > 0.5) { oOut = vec4(c.rgb, 1.0); return; }
  if (c.a > 0.5 && l.a > 0.5 && r.a > 0.5 && u.a > 0.5 && d.a > 0.5) {
    float lc = lum(c);
    if (abs(lc - lum(l)) < 1800.0 && abs(lc - lum(r)) < 1800.0 && abs(lc - lum(u)) < 1800.0 && abs(lc - lum(d)) < 1800.0) { oOut = vec4(c.rgb, 1.0); return; }
  } else if (c.a < 0.5 && l.a < 0.5 && r.a < 0.5 && u.a < 0.5 && d.a < 0.5) { oOut = vec4(0.0); return; }
  vec3 sum = vec3(0.0); float wc = 0.0, wt = 0.0;
  for (int dy = -1; dy <= 1; dy++) for (int dx = -1; dx <= 1; dx++) {
    float w = float((2 - abs(dx)) * (2 - abs(dy)));
    wt += w;
    vec4 q = src(P + ivec2(dx, dy));
    if (q.a > 0.5) { sum += q.rgb * w; wc += w; }
  }
  if (wc < 0.5) { oOut = vec4(0.0); return; }
  float a = (c.a > 0.5 && wc == wt) ? 1.0 : wc / wt;
  oOut = vec4(sum / wc * a, a);
}`;

const VS_GLOW = `#version 300 es
precision highp float; precision highp int;
layout(location=0) in vec4 iAt;    // x, y, z, radius in model units
layout(location=1) in vec4 iDir;   // direction (xyz), 1 when drawn
layout(location=2) in vec4 iCol;   // colour 0..1
uniform vec3 uRight, uUp, uDir;
uniform float uS;          // pixels per unit of the canvas
uniform float uSS;         // the scene buffer is this much bigger
uniform float uRz, uRadius;
uniform vec2 uWH;          // canvas pixels
uniform sampler2D uDepth;
out vec2 vPos;
out vec4 vCol;
out float vRad;
void main() {
  int corner = gl_VertexID % 6;
  vec2 q = corner == 0 ? vec2(-1, -1) : corner == 1 ? vec2(1, -1) : corner == 2 ? vec2(1, 1) : corner == 3 ? vec2(-1, -1) : corner == 4 ? vec2(1, 1) : vec2(-1, 1);
  float nd = dot(iDir.xyz, uDir);
  vec3 p = iAt.xyz;
  vec2 px = vec2(dot(uRight, p), dot(uUp, p)) * uS + uWH * 0.5;   // canvas pixels, y up
  float z = dot(uDir, p);
  ivec2 b = ivec2(px * uSS);
  ivec2 sz = textureSize(uDepth, 0);
  bool hidden = nd < -0.3 || iDir.w < 0.5 || b.x < 0 || b.y < 0 || b.x >= sz.x || b.y >= sz.y;
  if (!hidden) {
    float zb = (1.0 - 2.0 * texelFetch(uDepth, b, 0).r) * uRz;
    if (zb > z + uRadius * 0.02) hidden = true;
  }
  float rad = max(1.5, iAt.w * uS * 0.9);
  vec2 pos = px + q * rad;
  gl_Position = hidden ? vec4(2.0, 2.0, 2.0, 1.0) : vec4(pos / uWH * 2.0 - 1.0, 0.0, 1.0);
  vPos = q; vCol = iCol; vRad = rad;
}`;

const FS_GLOW = `#version 300 es
precision highp float;
in vec2 vPos; in vec4 vCol; in float vRad;
out vec4 oOut;
void main() {
  float d = length(vPos);
  if (d >= 1.0) discard;
  vec3 c = vCol.rgb; float a = 0.95 * (1.0 - (d - 0.28) / 0.72);
  if (d < 0.28) { float k = d / 0.28; c = mix(vec3(1.0), c, k); a = 1.0 - 0.05 * k; }
  oOut = vec4(c * a, a);
}`;

type Prog = { p: WebGLProgram; u: Record<string, WebGLUniformLocation | null> };

export class Mud3deGL {
  readonly gl: WebGL2RenderingContext;
  readonly canvas: HTMLCanvasElement;
  stats: GLStats = { uploadMs: 0, frameMs: 0, width: 0, height: 0, ss: 1, renderer: '' };
  lost = false;

  private scene!: Prog; private post!: Prog; private resolve!: Prog; private glow!: Prog;
  private vao: WebGLVertexArrayObject; private emptyVao: WebGLVertexArrayObject;
  private buffers: WebGLBuffer[] = [];
  private glowBuf: WebGLBuffer;
  private glowVao: WebGLVertexArrayObject;
  private tex: Record<string, WebGLTexture> = {};
  private fbScene: WebGLFramebuffer | null = null;
  private fbPost: WebGLFramebuffer | null = null;
  private bw = 0; private bh = 0;
  private mesh: Mesh | null = null;
  private tables: Tables | null = null;
  private hurtZones = new Set<string>();
  private drawCount = 0;

  private static probed: boolean | undefined;

  // asked on every render of a view: probe once and give the probe's context back, or the page runs out of them and
  // the views that are drawing go black
  static supported(): boolean {
    if (Mud3deGL.probed !== undefined) return Mud3deGL.probed;
    try {
      const gl = document.createElement('canvas').getContext('webgl2');
      gl?.getExtension('WEBGL_lose_context')?.loseContext();
      return (Mud3deGL.probed = !!gl);
    } catch {
      return (Mud3deGL.probed = false);
    }
  }

  constructor(canvas: HTMLCanvasElement) {
    this.canvas = canvas;
    const gl = canvas.getContext('webgl2', { alpha: true, premultipliedAlpha: true, antialias: false, depth: false, preserveDrawingBuffer: true });
    if (!gl) throw new Error('WebGL 2 is not available');
    this.gl = gl;
    const info = gl.getExtension('WEBGL_debug_renderer_info');
    this.stats.renderer = info ? String(gl.getParameter(info.UNMASKED_RENDERER_WEBGL)) : 'WebGL 2';
    this.scene = this.program(VS_SCENE, FS_SCENE, ['uRight', 'uUp', 'uDir', 'uS', 'uInvRz', 'uWH', 'uHurt', 'uLight', 'uFlat', 'uTabs']);
    this.post = this.program(VS_FULL, FS_POST, ['uColor', 'uIds', 'uDepth', 'uFaceN', 'uFaceI', 'uRim', 'uCrease', 'uRz', 'uS', 'uBand', 'uOutline', 'uCreases', 'uSize']);
    this.resolve = this.program(VS_FULL, FS_RESOLVE, ['uPost', 'uFlag', 'uSS', 'uSoften', 'uSize']);
    this.glow = this.program(VS_GLOW, FS_GLOW, ['uRight', 'uUp', 'uDir', 'uS', 'uSS', 'uRz', 'uRadius', 'uWH', 'uDepth']);
    this.vao = gl.createVertexArray()!;
    this.emptyVao = gl.createVertexArray()!;
    this.glowVao = gl.createVertexArray()!;
    this.glowBuf = gl.createBuffer()!;
    canvas.addEventListener('webglcontextlost', (e) => { e.preventDefault(); this.lost = true; });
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

  /** Uploads a level of a model. Done once per file and level; turning does not touch it again. */
  setMesh(mesh: Mesh): void {
    const t0 = performance.now();
    const gl = this.gl;
    this.mesh = mesh;
    for (const b of this.buffers) gl.deleteBuffer(b);
    this.buffers = [];
    gl.bindVertexArray(this.vao);
    const f = (loc: number, data: Float32Array, size: number): void => {
      const b = gl.createBuffer()!;
      this.buffers.push(b);
      gl.bindBuffer(gl.ARRAY_BUFFER, b);
      gl.bufferData(gl.ARRAY_BUFFER, data, gl.STATIC_DRAW);
      gl.enableVertexAttribArray(loc);
      gl.vertexAttribPointer(loc, size, gl.FLOAT, false, 0, 0);
    };
    f(0, mesh.pos, 3); f(1, mesh.cn, 3); f(2, mesh.fn, 3);
    const ib = gl.createBuffer()!;
    this.buffers.push(ib);
    gl.bindBuffer(gl.ARRAY_BUFFER, ib);
    gl.bufferData(gl.ARRAY_BUFFER, mesh.ids, gl.STATIC_DRAW);
    gl.enableVertexAttribArray(3);
    gl.vertexAttribIPointer(3, 4, gl.INT, 0, 0);
    // per-face data: normal and crease cosine, group/part/slot, in rows of FACE_ROW
    const rows = Math.max(1, Math.ceil(mesh.faces / FACE_ROW));
    const fn = new Float32Array(FACE_ROW * rows * 4); fn.set(mesh.faceN);
    const fi = new Float32Array(FACE_ROW * rows * 4);
    for (let i = 0; i < mesh.faceI.length; i++) fi[i] = mesh.faceI[i];
    this.texture('faceN', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA32F, FACE_ROW, rows, 0, g.RGBA, g.FLOAT, fn));
    this.texture('faceI', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA32F, FACE_ROW, rows, 0, g.RGBA, g.FLOAT, fi));
    this.uploadHurt();
    this.uploadGlows();
    this.stats.uploadMs = performance.now() - t0;
  }

  /** Uploads the colour tables of a palette and outline. */
  setTables(t: Tables): void {
    const gl = this.gl;
    this.tables = t;
    const n = t.rim.length / 4;
    this.texture('tabs', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, 17, n, 0, g.RGBA, g.UNSIGNED_BYTE, t.tabs));
    this.texture('rim', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, n, 1, 0, g.RGBA, g.UNSIGNED_BYTE, t.rim));
    this.texture('crease', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.RGBA8, n, 1, 0, g.RGBA, g.UNSIGNED_BYTE, t.crease));
    this.uploadGlows();
    gl.bindTexture(gl.TEXTURE_2D, null);
  }

  setDamage(zones: string[]): void {
    this.hurtZones = new Set(zones);
    this.uploadHurt();
    this.uploadGlows();
  }

  private uploadHurt(): void {
    const m = this.mesh;
    if (!m) return;
    const n = Math.max(1, m.partZone.length);
    const data = new Uint8Array(n);
    for (let i = 0; i < m.partZone.length; i++) data[i] = this.hurtZones.has(m.zones[m.partZone[i]]) ? 255 : 0;
    this.texture('hurt', (g) => g.texImage2D(g.TEXTURE_2D, 0, g.R8, n, 1, 0, g.RED, g.UNSIGNED_BYTE, data));
  }

  private uploadGlows(): void {
    const m = this.mesh, t = this.tables;
    if (!m) return;
    const gl = this.gl;
    const n = m.glows.length;
    const d = new Float32Array(n * 12);
    for (let i = 0; i < n; i++) {
      const g = m.glows[i];
      let c = t?.glow[i] ?? [159, 216, 255];
      if (g.zone >= 0 && this.hurtZones.has(m.zones[g.zone])) c = t?.hurt ?? [255, 42, 26];
      d.set([g.at[0], g.at[1], g.at[2], g.r, g.dir[0], g.dir[1], g.dir[2], 1, c[0] / 255, c[1] / 255, c[2] / 255, 1], i * 12);
    }
    this.drawCount = n;
    gl.bindVertexArray(this.glowVao);
    gl.bindBuffer(gl.ARRAY_BUFFER, this.glowBuf);
    gl.bufferData(gl.ARRAY_BUFFER, d, gl.DYNAMIC_DRAW);
    for (let k = 0; k < 3; k++) {
      gl.enableVertexAttribArray(k);
      gl.vertexAttribPointer(k, 4, gl.FLOAT, false, 48, 16 * k);
      gl.vertexAttribDivisor(k, 1);
    }
    gl.bindVertexArray(null);
  }

  private targets(w: number, h: number): void {
    const gl = this.gl;
    if (this.bw === w && this.bh === h && this.fbScene) return;
    this.bw = w; this.bh = h;
    const rt = (name: string, internal: number, format: number, type: number): void => {
      this.texture(name, (g) => g.texImage2D(g.TEXTURE_2D, 0, internal, w, h, 0, format, type, null));
    };
    rt('color', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    rt('ids', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    rt('depth', gl.DEPTH_COMPONENT24, gl.DEPTH_COMPONENT, gl.UNSIGNED_INT);
    rt('post', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    rt('flag', gl.RGBA8, gl.RGBA, gl.UNSIGNED_BYTE);
    if (!this.fbScene) { this.fbScene = gl.createFramebuffer(); this.fbPost = gl.createFramebuffer(); }
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbScene);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.tex.color, 0);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT1, gl.TEXTURE_2D, this.tex.ids, 0);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.DEPTH_ATTACHMENT, gl.TEXTURE_2D, this.tex.depth, 0);
    gl.drawBuffers([gl.COLOR_ATTACHMENT0, gl.COLOR_ATTACHMENT1]);
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error('the scene targets are not complete');
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbPost);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT0, gl.TEXTURE_2D, this.tex.post, 0);
    gl.framebufferTexture2D(gl.FRAMEBUFFER, gl.COLOR_ATTACHMENT1, gl.TEXTURE_2D, this.tex.flag, 0);
    gl.drawBuffers([gl.COLOR_ATTACHMENT0, gl.COLOR_ATTACHMENT1]);
    if (gl.checkFramebufferStatus(gl.FRAMEBUFFER) !== gl.FRAMEBUFFER_COMPLETE) throw new Error('the picture targets are not complete');
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
  }

  /** Draws the model. cssW and cssH are the canvas's size on the page; ratio the device pixel ratio. */
  render(view: GLView, o: GLOptions, cssW: number, cssH: number, ratio: number): void {
    const m = this.mesh, tb = this.tables;
    if (!m || !tb || this.lost) return;
    const gl = this.gl;
    const t0 = performance.now();
    const W = Math.max(2, Math.min(4096, Math.round(cssW * ratio))), H = Math.max(2, Math.min(4096, Math.round(cssH * ratio)));
    if (this.canvas.width !== W || this.canvas.height !== H) { this.canvas.width = W; this.canvas.height = H; }
    // a screen that is not at least twice the page's size draws at twice and averages; a retina one is fine as it is
    const ss = ratio >= 1.75 ? 1 : (o.aa ? 2 : 1);
    const BW = W * ss, BH = H * ss;
    this.targets(BW, BH);
    this.stats.width = W; this.stats.height = H; this.stats.ss = ss;

    const { right, up, dir } = orbitBasis(view.az, view.el);
    const light = [0, 0, 0];
    for (let i = 0; i < 3; i++) light[i] = -0.42 * right[i] + 0.6 * up[i] + 0.68 * dir[i];
    const ll = Math.hypot(light[0], light[1], light[2]);
    for (let i = 0; i < 3; i++) light[i] /= ll;
    const zoom = view.zoom > 0 ? view.zoom : 1;
    const sBuf = zoom * 0.46 * Math.min(BW, BH * 4 / 3) / m.radius;
    const Rz = m.radius * 1.05;

    // pass 1: the polygons
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbScene);
    gl.viewport(0, 0, BW, BH);
    gl.disable(gl.BLEND);
    gl.enable(gl.DEPTH_TEST);
    gl.depthFunc(gl.LESS);
    gl.depthMask(true);
    gl.clearBufferfv(gl.COLOR, 0, [0, 0, 0, 0]);
    gl.clearBufferfv(gl.COLOR, 1, [0, 0, 0, 0]);
    gl.clearBufferfv(gl.DEPTH, 0, [1]);
    const sc = this.scene;
    gl.useProgram(sc.p);
    gl.uniform3fv(sc.u.uRight, right); gl.uniform3fv(sc.u.uUp, up); gl.uniform3fv(sc.u.uDir, dir); gl.uniform3fv(sc.u.uLight, light);
    gl.uniform1f(sc.u.uS, sBuf); gl.uniform1f(sc.u.uInvRz, 1 / Rz); gl.uniform2f(sc.u.uWH, BW, BH);
    gl.uniform1i(sc.u.uFlat, o.flat || !m.smooth ? 1 : 0);
    this.bind(0, 'hurt', sc.u.uHurt); this.bind(1, 'tabs', sc.u.uTabs);
    gl.bindVertexArray(this.vao);
    gl.drawArrays(gl.TRIANGLES, 0, m.vertices);

    // pass 2: outline and creases
    gl.bindFramebuffer(gl.FRAMEBUFFER, this.fbPost);
    gl.disable(gl.DEPTH_TEST);
    const po = this.post;
    gl.useProgram(po.p);
    this.bind(0, 'color', po.u.uColor); this.bind(1, 'ids', po.u.uIds); this.bind(2, 'depth', po.u.uDepth);
    this.bind(3, 'faceN', po.u.uFaceN); this.bind(4, 'faceI', po.u.uFaceI); this.bind(5, 'rim', po.u.uRim); this.bind(6, 'crease', po.u.uCrease);
    gl.uniform1f(po.u.uRz, Rz); gl.uniform1f(po.u.uS, sBuf); gl.uniform1i(po.u.uBand, ss);
    gl.uniform1i(po.u.uOutline, o.outline === 'off' ? 0 : 1); gl.uniform1i(po.u.uCreases, o.creases ? 1 : 0);
    gl.uniform2i(po.u.uSize, BW, BH);
    gl.bindVertexArray(this.emptyVao);
    gl.drawArrays(gl.TRIANGLES, 0, 3);

    // pass 3: the canvas
    gl.bindFramebuffer(gl.FRAMEBUFFER, null);
    gl.viewport(0, 0, W, H);
    gl.clearColor(0, 0, 0, 0);
    gl.clear(gl.COLOR_BUFFER_BIT);
    const rs = this.resolve;
    gl.useProgram(rs.p);
    this.bind(0, 'post', rs.u.uPost); this.bind(1, 'flag', rs.u.uFlag);
    gl.uniform1i(rs.u.uSS, ss); gl.uniform1i(rs.u.uSoften, o.aa ? 1 : 0); gl.uniform2i(rs.u.uSize, BW, BH);
    gl.drawArrays(gl.TRIANGLES, 0, 3);

    // the lights, over the picture
    if (this.drawCount > 0) {
      const g = this.glow;
      gl.enable(gl.BLEND);
      gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
      gl.useProgram(g.p);
      gl.uniform3fv(g.u.uRight, right); gl.uniform3fv(g.u.uUp, up); gl.uniform3fv(g.u.uDir, dir);
      gl.uniform1f(g.u.uS, sBuf / ss); gl.uniform1f(g.u.uSS, ss); gl.uniform1f(g.u.uRz, Rz); gl.uniform1f(g.u.uRadius, m.radius);
      gl.uniform2f(g.u.uWH, W, H);
      this.bind(0, 'depth', g.u.uDepth);
      gl.bindVertexArray(this.glowVao);
      gl.drawArraysInstanced(gl.TRIANGLES, 0, 6, this.drawCount);
      gl.disable(gl.BLEND);
    }
    gl.bindVertexArray(null);
    this.stats.frameMs = performance.now() - t0;
  }

  private bind(unit: number, name: string, loc: WebGLUniformLocation | null): void {
    const gl = this.gl;
    gl.activeTexture(gl.TEXTURE0 + unit);
    gl.bindTexture(gl.TEXTURE_2D, this.tex[name]);
    gl.uniform1i(loc, unit);
  }

  /** Waits for the GPU, so the time of a frame can be measured (a frame is queued and costs nothing until then). */
  finish(): void { this.gl.finish(); }

  dispose(): void {
    const gl = this.gl;
    for (const t of Object.values(this.tex)) gl.deleteTexture(t);
    for (const b of this.buffers) gl.deleteBuffer(b);
    gl.deleteBuffer(this.glowBuf);
  }
}
