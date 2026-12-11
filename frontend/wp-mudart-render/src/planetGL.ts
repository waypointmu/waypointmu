// Planets and stars in WebGL: a shader that wraps painted maps (equirectangular pictures) on a sphere and lights it. The maps
// come from the recipe (baked in Go, or painted: see gmcpkg/mud3de body.go, FORMAT.md); the shader reads the same 64-row table
// of the recipe as the Go renderer (waypointmu ui/mud3d zbody.go), and does what it does, line for line: the terminator, the
// glint on the sea, the clouds and their shadows, the lights of the night side, the air, a ring and its shadows, a star's limb,
// corona and beam. There is no noise in it: everything that was worked out is in the maps.

import { ROW, applyView } from './planetRows';
export { ROW, applyView };
export const ROWS = 64;

/** A planet or star as the Studio sends it (ModelBody). */
export interface BodyData {
  name: string; title: string; star: boolean; sizeM: number;
  table: string;           // 64 x 4 float32, base64
  quad: number;            // how far the picture reaches from the middle, in radii
  maps: { albedo?: string; clouds?: string; lights?: string; height?: string }; // data URLs
  baked: boolean; bakeMs: number;
  source: Record<string, string>; // for each map: its file, or 'baked'
}

export function decodeTable(b64: string): Float32Array {
  const s = atob(b64);
  const u = new Uint8Array(s.length);
  for (let i = 0; i < s.length; i++) u[i] = s.charCodeAt(i);
  return new Float32Array(u.buffer);
}

const cross = (a: number[], b: number[]): number[] => [a[1] * b[2] - a[2] * b[1], a[2] * b[0] - a[0] * b[2], a[0] * b[1] - a[1] * b[0]];
const norm = (a: number[]): number[] => { const l = Math.hypot(a[0], a[1], a[2]) || 1; return [a[0] / l, a[1] / l, a[2] / l]; };

/** The body's own axes in view axes, as NewBodyView of the Go renderer builds them: [local x, local y, pole]. */
export function bodyRows(table: Float32Array, spin: number, star: boolean): number[][] {
  const tilt = table[ROW.head * 4 + 2], incl = star ? 0 : table[ROW.crater2 * 4 + 2];
  const st = Math.sin(tilt), ct = Math.cos(tilt), si = Math.sin(incl), ci = Math.cos(incl);
  const axis = [st * ci, ct * ci, -si];
  let u = [-axis[1], axis[0], 0];
  if (u[0] * u[0] + u[1] * u[1] < 1e-8) u = [1, 0, 0];
  u = norm(u);
  const w = cross(axis, u);
  const phi = table[ROW.head * 4 + 3] + spin, sp = Math.sin(phi), cp = Math.cos(phi);
  return [
    [u[0] * cp + w[0] * sp, u[1] * cp + w[1] * sp, u[2] * cp + w[2] * sp],
    [-u[0] * sp + w[0] * cp, -u[1] * sp + w[1] * cp, -u[2] * sp + w[2] * cp],
    axis,
  ];
}

const TABLE_DEFS = Object.entries(ROW).map(([k, v]) => `#define R_${k.toUpperCase()} ${v}`).join('\n');

export const VS_BODY = `#version 300 es
precision highp float;
uniform vec2 uC;       // centre in buffer pixels
uniform float uR;      // radius in pixels
uniform vec2 uWH;
uniform float uQuad;   // the quad reaches this many radii from the middle
out vec2 vP;
void main() {
  int c = gl_VertexID % 6;
  vec2 q = c == 0 ? vec2(-1, -1) : c == 1 ? vec2(1, -1) : c == 2 ? vec2(1, 1) : c == 3 ? vec2(-1, -1) : c == 4 ? vec2(1, 1) : vec2(-1, 1);
  vP = q * uQuad;
  vec2 p = uC + q * uR * uQuad;
  gl_Position = vec4(p / uWH * 2.0 - 1.0, 0.0, 1.0);
}`;

/** The fragment shader. With STAGE defined it writes the stage's two outputs and a logarithmic depth; else one premultiplied colour. */
export const FS_BODY = `#version 300 es
precision highp float; precision highp int;
${TABLE_DEFS}
in vec2 vP;                         // the point in radii from the middle, x right, y up
uniform vec4 uB[64];
uniform sampler2D uAlb, uCld, uLit, uHgt;
uniform vec4 uHas;                  // which maps there are: albedo, clouds, lights, height
uniform vec3 uRX, uRY, uRZ;         // the body's own axes in view axes (local = rows . n); uRZ is the pole
uniform vec3 uL;                    // toward the light, in view axes (x right, y up, z away)
uniform float uTime;
uniform vec4 uView;                 // view-only: cloud opacity, lights gain, flat albedo (1), 0
#ifdef STAGE
uniform float uDepthZ, uInvLogFar;
layout(location=0) out vec4 oColor;
layout(location=1) out uvec4 oId;
#else
out vec4 oColor;
#endif

float sat(float x) { return clamp(x, 0.0, 1.0); }
vec3 rgb(int r) { return uB[r].rgb; }
float bstep(float a, float b, float x) { float t = sat((x - a) / (b - a)); return t * t * (3.0 - 2.0 * t); }

vec3 ramp(int row, float x) {
  int n = int(uB[row].x);
  if (n == 0) return vec3(0.5);
  vec4 first = uB[row + 1];
  if (x <= first.x) return first.yzw;
  for (int i = 1; i < 8; i++) {
    if (i >= n) break;
    vec4 b = uB[row + 1 + i];
    if (x <= b.x) { vec4 a = uB[row + i]; float k = (x - a.x) / max(b.x - a.x, 1e-5); return mix(a.yzw, b.yzw, k); }
  }
  return uB[row + n].yzw;
}

vec3 local(vec3 n) { return vec3(dot(n, uRX), dot(n, uRY), dot(n, uRZ)); }

// the equirectangular coordinates of a point of the sphere, and gradients that do not jump at the seam
vec2 sphereUV(vec3 p) { return vec2(atan(p.y, p.x) / 6.28318530718 + 0.5, asin(clamp(p.z, -1.0, 1.0)) / 3.14159265359 + 0.5); }
vec2 gUx, gUy;                      // the gradients of the main point's texture coordinates, taken where they are smooth
vec4 mapAt(sampler2D s, vec3 p, float du) {
  vec2 uv = sphereUV(p);
  return textureGrad(s, vec2(uv.x + du, 1.0 - uv.y), gUx, gUy);
}

// the ring: its colour and alpha at a radius, and where a ray along z through (x, y) meets its plane
vec4 ringAt(float rr) {
  float rin = uB[R_RING].x, rout = uB[R_RING].y;
  float u = (rr - rin) / (rout - rin);
  if (u < 0.0 || u > 1.0) return vec4(0.0);
  int n = int(uB[R_RINGRAMP].x);
  vec3 c; float a;
  if (u <= uB[R_RINGRAMP + 1].x) { c = uB[R_RINGRAMP + 1].yzw; a = uB[R_RINGRAMP + 2].x; }
  else if (u >= uB[R_RINGRAMP + 1 + 2 * (n - 1)].x) { c = uB[R_RINGRAMP + 1 + 2 * (n - 1)].yzw; a = uB[R_RINGRAMP + 2 + 2 * (n - 1)].x; }
  else {
    c = vec3(0.0); a = 0.0;
    for (int i = 1; i < 8; i++) {
      if (i >= n) break;
      if (u <= uB[R_RINGRAMP + 1 + 2 * i].x) {
        vec4 A = uB[R_RINGRAMP + 2 * i - 1], B = uB[R_RINGRAMP + 1 + 2 * i];
        float k = (u - A.x) / max(B.x - A.x, 1e-5);
        c = mix(A.yzw, B.yzw, k);
        a = mix(uB[R_RINGRAMP + 2 * i].x, uB[R_RINGRAMP + 2 + 2 * i].x, k);
        break;
      }
    }
  }
  return vec4(c, sat(a));
}
uint hash3(uint x, uint y, uint z, uint s) {
  uint h = s ^ (x * 0x9E3779B1u) ^ (y * 0x85EBCA77u) ^ (z * 0xC2B2AE3Du);
  h ^= h >> 15; h *= 0x2C1B3C6Du; h ^= h >> 12; h *= 0x297A2D39u; h ^= h >> 15;
  return h;
}
float hashf(uint x, uint s) { return float(hash3(x, 0u, 0u, s) >> 8) / 16777216.0; }
// fine gaps in the ring: value noise on the radius (the same in the Go renderer)
float ringFine(float rr) {
  float rin = uB[R_RING].x, rout = uB[R_RING].y;
  float x = (rr - rin) / (rout - rin) * 70.0 + uB[R_HEAD].y;
  float fi = floor(x), f = x - fi;
  uint seed = uint(uB[R_HEAD].y) + 3u;
  float v = mix(hashf(uint(int(fi)), seed), hashf(uint(int(fi)) + 1u, seed), f * f * (3.0 - 2.0 * f)) * 2.0 - 1.0;
  return sat(0.55 + 0.6 * (0.5 + 0.5 * v));
}

void main() {
  vec2 q = vP;
  float r2 = dot(q, q);
  float nzv = sqrt(max(0.0, 1.0 - r2));
  vec3 n = vec3(q.x, q.y, -nzv);
  vec3 pl = local(n);
  // the gradients of the main point's coordinates, taken where they do not jump (at the seam of the map they do)
  vec2 uv0 = sphereUV(pl);
  vec2 tcA = vec2(uv0.x, 1.0 - uv0.y), tcB = vec2(fract(uv0.x + 0.5) - 0.5, 1.0 - uv0.y);
  bool useB = abs(dFdx(tcB.x)) + abs(dFdy(tcB.x)) < abs(dFdx(tcA.x)) + abs(dFdy(tcA.x));
  gUx = useB ? dFdx(tcB) : dFdx(tcA);
  gUy = useB ? dFdy(tcB) : dFdy(tcA);

  float thick = uB[R_ATMO].x;
  vec3 col = vec3(0.0); float alpha = 0.0; bool solid = false;
  vec3 ringC = vec3(0.0); float ringA = 0.0; float ringT = 0.0;
  bool ringOn = uB[R_RING].w > 0.0;
  bool isStar = uB[R_HEAD].x > 0.5;
  vec3 pole = uRZ;
  if (ringOn && !isStar && abs(pole.z) > 1e-3) {
    float tz = -(q.x * pole.x + q.y * pole.y) / pole.z;
    float rr = sqrt(r2 + tz * tz);
    vec4 rc = ringAt(rr);
    ringC = rc.rgb; ringA = rc.a * ringFine(rr); ringT = tz;
    if (ringA > 0.0) {
      vec3 P = vec3(q, tz);
      float b = dot(P, uL), c = dot(P, P) - 1.0, disc = b * b - c;
      float sh = 1.0;
      if (disc > 0.0 && -b - sqrt(disc) > 0.0) sh = 0.12;
      float side = abs(dot(pole, uL));
      ringC *= sh * (0.22 + 0.78 * sat(side * 1.5 + 0.3));
    }
  }

  if (isStar) {
    vec3 core = rgb(R_STARCORE), edge = rgb(R_STAREDGE);
    float cs = uB[R_STAR].w, ck = uB[R_STAR2].x;
    vec3 cc = rgb(R_ATMOCOL);
    if (r2 <= 1.0) {
      float mu = nzv;
      float limb = 1.0 - uB[R_STAR].x * (1.0 - mu);
      vec3 base = mix(edge, core, pow(mu, 0.6));
      float a = textureGrad(uAlb, vec2(uv0.x + uTime * 0.004, 1.0 - uv0.y), gUx, gUy).r;
      float b = textureGrad(uAlb, vec2(uv0.x - uTime * 0.007 + 0.31, 1.0 - uv0.y), gUx, gUy).r;
      base *= (a * 0.6 + b * 0.4) * 1.6;
      col = clamp(base * limb * 1.12, 0.0, 1.0); alpha = 1.0; solid = true;
    } else {
      float r = sqrt(r2);
      float d = (r - 1.0) / max(cs, 0.01);
      float a = 0.0;
      if (d < 6.0) {
        float glow = exp(-d * ck);
        float ang = atan(q.y, q.x);
        float fl = sin(ang * 5.0 + uTime * 0.3 + uB[R_HEAD].y) * 0.5 + sin(ang * 11.0 - uTime * 0.2) * 0.25;
        glow *= 1.0 + 0.5 * fl;
        a = sat(glow * 0.95);
      }
      col = mix(cc, vec3(1.0), 0.4 * a);
      float beam = uB[R_STAR2].z;
      if (beam > 0.0) {
        vec2 ax = pole.xy; float l = length(ax); ax = l < 1e-3 ? vec2(0.0, 1.0) : ax / l;
        float along = dot(q, ax), perp = abs(q.x * ax.y - q.y * ax.x);
        float w = 0.02 * (1.0 + 0.18 * abs(along));
        float bb = exp(-perp * perp / (w * w)) * exp(-abs(along) * 0.28);
        float pf = uB[R_STAR2].w;
        float pulse = pf > 0.0 ? 0.55 + 0.45 * sin(uTime * pf * 6.2831853) : 1.0;
        bb *= pulse * beam;
        col = mix(col, vec3(0.85, 0.93, 1.0), bb);
        a = sat(max(a, bb));
      }
      alpha = a;
    }
  } else if (r2 > 1.0) {
    // the air's glow outside the sphere, and the ring over it
    float ga = 0.0; vec3 gc = vec3(0.0);
    if (uB[R_ATMO].w > 0.0) {
      float r = sqrt(r2);
      if (r < 1.0 + thick * 1.35) {
        float s = (r - 1.0) / (thick * 1.35);
        vec3 e = vec3(q / r, 0.0);
        float nl = dot(e, uL);
        ga = (1.0 - s) * (1.0 - s) * (1.0 - s) * sat(nl * 0.9 + 0.4) * 0.8;
        gc = rgb(R_ATMOCOL);
      }
    }
    if (ringA > 0.0) {
      float a = ringA + ga * (1.0 - ringA);
      float k = ringA / a;
      col = ringC * k + gc * (1.0 - k); alpha = a; solid = true;
    } else { col = gc; alpha = ga; }
  } else {
    float nl = dot(n, uL);
    float lit = sat(nl * 1.1 + 0.08);
    vec3 alb = uView.z > 0.5 ? vec3(0.6) : textureGrad(uAlb, tcA, gUx, gUy).rgb;
    float h = 0.0; bool water = false;
    float sea = uB[R_TERRAIN2].y;
    if (uHas.w > 0.5) { h = mapAt(uHgt, pl, 0.0).r; if (sea >= 0.0 && h < sea) water = true; }
    bool gas = uB[R_BANDS].z > 0.0;
    vec3 c = alb;
    if (!water && !gas && h > 0.0 && uB[R_TERRAIN2].z > 0.0) {
      vec3 Ll = local(uL);
      vec3 tl = Ll - pl * dot(Ll, pl);
      if (dot(tl, tl) > 1e-6) {
        tl = normalize(tl);
        vec3 qq = normalize(pl + tl * 0.02);
        float h2 = mapAt(uHgt, qq, 0.0).r;
        c *= clamp(1.0 + uB[R_TERRAIN2].z * 0.06 * ((h2 - h) / 0.02), 0.5, 1.5);
      }
    }
    // the shadow of the ring on the planet
    if (ringOn && uB[R_RING].z > 0.0) {
      float dl = dot(pole, uL);
      if (abs(dl) > 1e-3) {
        float ts = -dot(n, pole) / dl;
        if (ts > 0.0) {
          vec3 Q = n + uL * ts;
          vec4 rc = ringAt(length(Q));
          c *= 1.0 - rc.a * ringFine(length(Q)) * uB[R_RING].z * 0.9;
        }
      }
    }
    float cl = 0.0;
    if (uB[R_CLOUDS2].z > 0.0 && uHas.y > 0.5) {
      float drift = uTime * uB[R_CLOUDS2].x;
      cl = mapAt(uCld, pl, drift).r * uView.x;
      vec3 Ll = local(uL);
      float cs = mapAt(uCld, normalize(pl + Ll * 0.035), drift).r;
      c *= 1.0 - cs * uB[R_CLOUDS].w * 0.55 * (1.0 - cl);
    }
    vec3 o = c * (0.06 + 0.94 * lit);
    if (water) {
      vec3 hv = normalize(uL + vec3(0.0, 0.0, -1.0));
      float spec = pow(max(0.0, dot(n, hv)), 70.0) * 0.5 * (1.0 - cl);
      o += vec3(spec);
    }
    if (uHas.z > 0.5) {
      vec3 s = mapAt(uLit, pl, 0.0).rgb;
      vec3 e = s * s * 4.0 * uView.y;
      if (uB[R_LIGHTS].w > 0.0 && uB[R_LAVA].w == 0.0) e *= (1.0 - bstep(-0.06, 0.22, nl)) * (1.0 - cl * 0.85);
      o += e;
    }
    if (cl > 0.0) {
      vec3 cc = vec3(1.0) * (0.05 + 0.95 * lit);
      cc = mix(cc, vec3(0.72, 0.74, 0.8) * (0.05 + 0.95 * lit), 0.25);
      o = mix(o, cc, cl * 0.92);
    }
    if (uB[R_ATMO].w > 0.0) {
      vec3 ac = rgb(R_ATMOCOL);
      float rim = pow(1.0 - nzv, 3.0) * sat(nl + 0.45);
      float sc = uB[R_ATMO].y;
      float term = exp(-9.0 * nl * nl) * sc * (1.0 - nzv) * 0.9;
      o += ac * (rim * 0.9 * (0.6 + sc * 0.4) + term);
      float hz = uB[R_ATMO].z;
      if (hz > 0.0) o = mix(o, ac * (0.35 + 0.65 * lit), hz * 0.35 * (1.0 - nzv) * 0.8);
    }
    col = clamp(o, 0.0, 1.0); alpha = 1.0; solid = true;
    if (ringOn && ringA > 0.0 && ringT < -nzv) col = mix(col, ringC, ringA);
  }
  if (alpha <= 0.0) discard;
#ifdef STAGE
  oColor = vec4(col, alpha);
  oId = uvec4(0u, 0u, solid && alpha > 0.999 ? 1u : 3u, 0u);
  gl_FragDepth = log2(1.0 + uDepthZ) * uInvLogFar;
#else
  oColor = vec4(col * alpha, alpha);
#endif
}`;

export const FS_BODY_STAGE = FS_BODY.replace('#version 300 es', '#version 300 es\n#define STAGE 1');

export interface BodyUniforms {
  table: Float32Array;
  rows: number[][];
  light: number[];
  time: number;
  has: [number, number, number, number];
}

function compile(gl: WebGL2RenderingContext, vs: string, fs: string, names: string[]): { p: WebGLProgram; u: Record<string, WebGLUniformLocation | null> } {
  const sh = (type: number, src: string): WebGLShader => {
    const s = gl.createShader(type)!;
    gl.shaderSource(s, src);
    gl.compileShader(s);
    if (!gl.getShaderParameter(s, gl.COMPILE_STATUS)) throw new Error(`planet shader: ${gl.getShaderInfoLog(s)}`);
    return s;
  };
  const p = gl.createProgram()!;
  gl.attachShader(p, sh(gl.VERTEX_SHADER, vs));
  gl.attachShader(p, sh(gl.FRAGMENT_SHADER, fs));
  gl.linkProgram(p);
  if (!gl.getProgramParameter(p, gl.LINK_STATUS)) throw new Error(`planet program: ${gl.getProgramInfoLog(p)}`);
  const u: Record<string, WebGLUniformLocation | null> = {};
  for (const n of names) u[n] = gl.getUniformLocation(p, n);
  return { p, u };
}

const UNIFORMS = ['uC', 'uR', 'uWH', 'uQuad', 'uB', 'uAlb', 'uCld', 'uLit', 'uHgt', 'uHas', 'uRX', 'uRY', 'uRZ', 'uL', 'uTime', 'uView', 'uDepthZ', 'uInvLogFar'];

export interface BodyDraw {
  cx: number; cy: number;     // the middle, in pixels of the target (y down from the top for a canvas: pass it as the stage does)
  rpx: number;                // the radius in pixels
  W: number; H: number;       // the target's size
  spin: number;               // an extra turn about the pole, radians
  light: number[];            // toward the light, in view axes
  time: number;               // seconds
  view?: { cloud: number; lights: number; flat: boolean; hide?: string[] }; // view-only settings, the same in the Go renderer
  stage?: { depthZ: number; invLogFar: number };
  table?: Float32Array<ArrayBufferLike>; // a table to draw instead of the recipe's (see applyView)
}


/** A planet or a star in a WebGL context: its table, its maps as textures, and the shader that draws it. */
export class BodyGL {
  private prog: ReturnType<typeof compile>;
  private tex: Record<string, WebGLTexture> = {};
  private dummy: WebGLTexture;
  table: Float32Array<ArrayBufferLike> = new Float32Array(ROWS * 4);
  has: [number, number, number, number] = [0, 0, 0, 0];
  star = false;
  quad = 1.08;
  ready = false;
  loadMs = { decode: 0, upload: 0 };
  vao: WebGLVertexArrayObject;

  constructor(private gl: WebGL2RenderingContext, stage = false) {
    this.prog = compile(gl, VS_BODY, stage ? FS_BODY_STAGE : FS_BODY, UNIFORMS);
    this.dummy = this.makeTexture(null);
    this.vao = gl.createVertexArray()!;
  }

  private makeTexture(img: HTMLImageElement | null): WebGLTexture {
    const gl = this.gl;
    const t = gl.createTexture()!;
    gl.bindTexture(gl.TEXTURE_2D, t);
    gl.pixelStorei(gl.UNPACK_FLIP_Y_WEBGL, false);
    if (img) gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, gl.RGBA, gl.UNSIGNED_BYTE, img);
    else gl.texImage2D(gl.TEXTURE_2D, 0, gl.RGBA, 1, 1, 0, gl.RGBA, gl.UNSIGNED_BYTE, new Uint8Array([0, 0, 0, 255]));
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_S, gl.REPEAT);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_WRAP_T, gl.CLAMP_TO_EDGE);
    gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MAG_FILTER, gl.LINEAR);
    if (img) {
      gl.generateMipmap(gl.TEXTURE_2D);
      gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR_MIPMAP_LINEAR);
      const ext = gl.getExtension('EXT_texture_filter_anisotropic');
      if (ext) gl.texParameterf(gl.TEXTURE_2D, ext.TEXTURE_MAX_ANISOTROPY_EXT, Math.min(8, gl.getParameter(ext.MAX_TEXTURE_MAX_ANISOTROPY_EXT)));
    } else gl.texParameteri(gl.TEXTURE_2D, gl.TEXTURE_MIN_FILTER, gl.LINEAR);
    return t;
  }

  /** An edit of the recipe: the new table now, and the maps too when they changed. */
  async update(d: BodyData, withMaps: boolean): Promise<void> {
    if (withMaps) return this.load(d);
    this.table = decodeTable(d.table);
    this.star = d.star;
    this.quad = d.quad;
  }

  /** Reads the recipe's table and decodes and uploads its maps (a promise: the maps arrive as pictures). */
  async load(d: BodyData): Promise<void> {
    this.ready = false;
    this.table = decodeTable(d.table);
    this.star = d.star;
    this.quad = d.quad;
    const gl = this.gl;
    for (const t of Object.values(this.tex)) gl.deleteTexture(t);
    this.tex = {};
    const t0 = performance.now();
    const imgs: Record<string, HTMLImageElement> = {};
    await Promise.all(Object.entries(d.maps).map(async ([k, url]) => {
      const img = new Image();
      img.src = url;
      await img.decode();
      imgs[k] = img;
    }));
    const t1 = performance.now();
    for (const [k, img] of Object.entries(imgs)) this.tex[k] = this.makeTexture(img);
    gl.finish();
    this.loadMs = { decode: t1 - t0, upload: performance.now() - t1 };
    this.has = [imgs.albedo ? 1 : 0, imgs.clouds ? 1 : 0, imgs.lights ? 1 : 0, imgs.height ? 1 : 0];
    this.ready = true;
  }

  draw(o: BodyDraw): void {
    if (!this.ready) return;
    const gl = this.gl, p = this.prog;
    gl.useProgram(p.p);
    gl.uniform2f(p.u.uC, o.cx, o.cy);
    gl.uniform1f(p.u.uR, o.rpx);
    gl.uniform2f(p.u.uWH, o.W, o.H);
    gl.uniform1f(p.u.uQuad, this.quad);
    gl.uniform4fv(p.u.uB, o.table ?? this.table);
    const hide = o.view?.hide ?? [];
    gl.uniform4f(p.u.uHas, this.has[0], this.has[1], hide.includes('lights') ? 0 : this.has[2], hide.includes('height') ? 0 : this.has[3]);
    gl.uniform4f(p.u.uView, o.view?.cloud ?? 1, o.view?.lights ?? 1, o.view?.flat ? 1 : 0, 0);
    const rows = bodyRows(this.table, o.spin, this.star);
    gl.uniform3fv(p.u.uRX, rows[0]); gl.uniform3fv(p.u.uRY, rows[1]); gl.uniform3fv(p.u.uRZ, rows[2]);
    const l = norm(o.light);
    gl.uniform3f(p.u.uL, l[0], l[1], l[2]);
    gl.uniform1f(p.u.uTime, o.time);
    if (o.stage) { gl.uniform1f(p.u.uDepthZ, o.stage.depthZ); gl.uniform1f(p.u.uInvLogFar, o.stage.invLogFar); }
    const names: [string, number, string][] = [['uAlb', 0, 'albedo'], ['uCld', 1, 'clouds'], ['uLit', 2, 'lights'], ['uHgt', 3, 'height']];
    for (const [u, unit, key] of names) {
      gl.activeTexture(gl.TEXTURE0 + unit);
      gl.bindTexture(gl.TEXTURE_2D, this.tex[key] ?? this.dummy);
      gl.uniform1i(p.u[u], unit);
    }
    gl.bindVertexArray(this.vao);
    gl.drawArrays(gl.TRIANGLES, 0, 6);
  }

  dispose(): void {
    const gl = this.gl;
    for (const t of Object.values(this.tex)) gl.deleteTexture(t);
    gl.deleteTexture(this.dummy);
    gl.deleteProgram(this.prog.p);
  }
}
