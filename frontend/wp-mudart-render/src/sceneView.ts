// The 3D viewscreen (waypointmu ui/mud3d SCENE.md): draws the engine's placements on a 2D canvas, each ship as its
// real model from the side the engine says we see (WebGL), planets and stars with
// the body shader, a starfield, markers, the target bracket and the labels.
import type { RenderHost } from './host';
import { Mud3deGL, decodeMesh, decodeTables } from './mud3deGL';
import { BodyGL } from './planetGL';
import { placeLabels, type Box, type SceneFrame, type ScenePart } from './sceneLayout';

export interface SceneDrawOptions { tint?: 'red' | 'yellow' | ''; backend?: (b: 'webgl' | 'fallback') => void }

type Sprite = { img: CanvasImageSource; scale: number } | null;

const MAX_SPRITE = 2048;
// the model viewer draws a model's radius at 0.46 of a square canvas: its diameter spans 0.92 of it
const SPAN = 0.92;

export class SceneView {
  private glCanvas = document.createElement('canvas');
  private gl: Mud3deGL | null = null;
  private loaded = '';
  private meshes = new Map<string, Promise<{ mesh: ReturnType<typeof decodeMesh>; tables: ReturnType<typeof decodeTables> } | null>>();
  private sprites = new Map<string, Sprite>();
  private bodies = new Map<string, Promise<Sprite>>();
  private pending = new Set<string>();
  private stars: { x: number; y: number; r: number; a: number }[] = [];
  errors = new Map<string, string>();

  constructor(private host: RenderHost, private changed: () => void) {
    let s = 7;
    const rnd = () => { s = (s * 16807) % 2147483647; return s / 2147483647; };
    this.stars = Array.from({ length: 260 }, () => ({ x: rnd(), y: rnd(), r: rnd() < 0.92 ? 0.6 : 1.4, a: 0.35 + rnd() * 0.6 }));
  }

  dispose(): void {
    this.gl?.dispose();
    // the canvas is this view's own: give its context back now, not when it is collected
    this.gl?.gl.getExtension('WEBGL_lose_context')?.loseContext();
    this.gl = null;
    this.sprites.clear();
  }

  /** Draws one frame. Sprites still being made are drawn when they arrive (changed is called). */
  draw(canvas: HTMLCanvasElement, frame: SceneFrame, o: SceneDrawOptions = {}): void {
    const ctx = canvas.getContext('2d');
    if (!ctx) return;
    const W = canvas.width, H = canvas.height;
    ctx.fillStyle = '#04050c';
    ctx.fillRect(0, 0, W, H);
    for (const s of this.stars) {
      ctx.globalAlpha = s.a; ctx.fillStyle = '#cfd8ff';
      ctx.beginPath(); ctx.arc(s.x * W, s.y * H, s.r, 0, 7); ctx.fill();
    }
    ctx.globalAlpha = 1;
    const size = (p: ScenePart) => (p.marker ? 14 : Math.min(p.px, W * 2));
    // where labels may not go: the drawn bodies and ships, and the bracket's corners
    const brackets: Box[] = [];
    for (const p of frame.parts) {
      const d = size(p);
      if (p.marker) this.marker(ctx, p);
      else {
        this.thing(ctx, p, d);
        // ships are long and low; a body is round
        const bw = Math.min(d * (p.body ? 0.8 : 0.7), W / 2), bh = Math.min(d * (p.body ? 0.8 : 0.3), H / 2);
        brackets.push({ x: p.x - bw / 2, y: p.y - bh / 2, w: bw, h: bh });
      }
      if (p.target) {
        const r = Math.max(16, d * 0.52);
        this.bracket(ctx, p.x, p.y, r);
        // only the corners take room: a label may sit under the model, not on a corner
        for (const [sx, sy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) brackets.push({ x: p.x + sx * r - 6, y: p.y + sy * r - 6, w: 12, h: 12 });
      }
    }
    const line = Math.max(14, Math.round(H / 34));
    ctx.font = `${line - 3}px system-ui, sans-serif`;
    ctx.textBaseline = 'middle';
    for (const l of placeLabels(frame.parts, (p) => (p.marker || p.body ? size(p) : size(p) * 0.5), (s) => ctx.measureText(s).width, W, H, line, brackets)) {
      if (l.leader) {
        ctx.strokeStyle = 'rgba(160,180,220,0.7)'; ctx.lineWidth = 1;
        ctx.beginPath(); ctx.moveTo(l.ax, l.ay); ctx.lineTo(l.box.x + l.box.w / 2, l.box.y > l.ay ? l.box.y : l.box.y + l.box.h); ctx.stroke();
      }
      ctx.fillStyle = 'rgba(6,10,22,0.72)'; ctx.fillRect(l.box.x, l.box.y, l.box.w, l.box.h);
      ctx.fillStyle = '#dfe6ff'; ctx.fillText(l.text, l.box.x + 4, l.box.y + l.box.h / 2 + 1);
    }
    if (o.tint) {
      ctx.fillStyle = o.tint === 'red' ? 'rgba(255,40,30,0.14)' : 'rgba(255,190,40,0.10)';
      ctx.fillRect(0, 0, W, H);
    }
    o.backend?.(Mud3deGL.supported() ? 'webgl' : 'fallback');
  }

  private marker(ctx: CanvasRenderingContext2D, p: ScenePart): void {
    ctx.strokeStyle = '#ffcc66'; ctx.lineWidth = 1.5;
    ctx.beginPath(); ctx.moveTo(p.x, p.y - 6); ctx.lineTo(p.x + 6, p.y); ctx.lineTo(p.x, p.y + 6); ctx.lineTo(p.x - 6, p.y); ctx.closePath(); ctx.stroke();
  }

  private bracket(ctx: CanvasRenderingContext2D, x: number, y: number, r: number): void {
    ctx.strokeStyle = '#ff5544'; ctx.lineWidth = 2;
    const c = Math.max(6, r * 0.3);
    for (const [sx, sy] of [[-1, -1], [1, -1], [-1, 1], [1, 1]]) {
      ctx.beginPath();
      ctx.moveTo(x + sx * r, y + sy * (r - c)); ctx.lineTo(x + sx * r, y + sy * r); ctx.lineTo(x + sx * (r - c), y + sy * r);
      ctx.stroke();
    }
  }

  private thing(ctx: CanvasRenderingContext2D, p: ScenePart, d: number): void {
    const sp = p.body ? this.body(p, d) : p.model ? this.model(p, d) : null;
    if (!sp) { // no model, refused, or still loading: a dot of its apparent size
      ctx.fillStyle = p.body ? '#5a7fb0' : '#8b93a8';
      ctx.beginPath(); ctx.arc(p.x, p.y, Math.max(2, d / 2 * (p.body ? 1 : 0.35)), 0, 7); ctx.fill();
      return;
    }
    const s = d * sp.scale;
    ctx.save();
    ctx.translate(p.x, p.y);
    ctx.rotate((p.roll * Math.PI) / 180);
    ctx.drawImage(sp.img, -s / 2, -s / 2, s, s);
    ctx.restore();
  }

  private bucket(d: number): number {
    return Math.max(32, Math.min(MAX_SPRITE, 2 ** Math.ceil(Math.log2(d / SPAN))));
  }

  private model(p: ScenePart, d: number): Sprite {
    const side = this.bucket(d);
    const key = [p.scope, p.model, p.palette ?? '', (p.damage ?? []).join(), side, Math.round(p.viewAz / 2), Math.round(p.viewEl / 2)].join('|');
    const have = this.sprites.get(key);
    if (have !== undefined) return have;
    if (!this.pending.has(key)) {
      this.pending.add(key);
      void this.makeModel(p, side).then((sp) => {
        this.pending.delete(key);
        if (this.sprites.size > 200) this.sprites.clear();
        this.sprites.set(key, sp);
        this.changed();
      });
    }
    // while it is made, the nearest picture of the same model
    const prefix = [p.scope, p.model, p.palette ?? ''].join('|');
    for (const [k, v] of this.sprites) if (v && k.startsWith(prefix)) return v;
    return null;
  }

  private async makeModel(p: ScenePart, side: number): Promise<Sprite> {
    try {
      const id = [p.scope, p.model, p.palette ?? ''].join('|');
      let m = this.meshes.get(id);
      if (!m) {
        m = (async () => {
          const mesh = await this.host.ModelMesh(p.scope!, p.model!, 2);
          const tables = await this.host.ModelTables(p.scope!, p.model!, mesh.lod, p.palette ?? '', 'light');
          return { mesh: decodeMesh(mesh, mesh.info.zones), tables: decodeTables(tables) };
        })();
        this.meshes.set(id, m);
      }
      const got = await m;
      if (!got) return null;
      this.gl ??= new Mud3deGL(this.glCanvas);
      if (this.loaded !== id) { this.gl.setMesh(got.mesh); this.gl.setTables(got.tables); this.loaded = id; }
      this.gl.setDamage(p.damage ?? []);
      this.gl.render({ az: p.viewAz, el: p.viewEl, zoom: 1 }, { outline: 'light', aa: true, flat: false, creases: true, damage: p.damage ?? [] }, side, side, 1);
      const copy = document.createElement('canvas');
      copy.width = side; copy.height = side;
      copy.getContext('2d')!.drawImage(this.glCanvas, 0, 0, side, side);
      return { img: copy, scale: 1 / SPAN };
    } catch (e) {
      this.errors.set(p.key, String(e));
      return null;
    }
  }

  private body(p: ScenePart, d: number): Sprite {
    const side = Math.max(64, Math.min(MAX_SPRITE, 2 ** Math.ceil(Math.log2(d))));
    const key = `${p.scope}|${p.body}|${side}`;
    const have = this.sprites.get(key);
    if (have !== undefined) return have;
    if (!this.bodies.has(key)) {
      const made = this.makeBody(p, side);
      this.bodies.set(key, made);
      void made.then((sp) => { this.sprites.set(key, sp); this.bodies.delete(key); this.changed(); });
    }
    for (const [k, v] of this.sprites) if (v && k.startsWith(`${p.scope}|${p.body}|`)) return v;
    return null;
  }

  private async makeBody(p: ScenePart, side: number): Promise<Sprite> {
    try {
      const data = await this.host.ModelBody(p.scope!, p.body!);
      const canvas = document.createElement('canvas');
      canvas.width = side; canvas.height = side;
      const gl = canvas.getContext('webgl2', { premultipliedAlpha: true, preserveDrawingBuffer: true });
      if (!gl) return null;
      const g = new BodyGL(gl, false);
      await g.load(data);
      gl.viewport(0, 0, side, side);
      gl.clearColor(0, 0, 0, 0); gl.clear(gl.COLOR_BUFFER_BIT);
      gl.enable(gl.BLEND); gl.blendFunc(gl.ONE, gl.ONE_MINUS_SRC_ALPHA);
      const quad = g.quad;
      g.draw({ cx: side / 2, cy: side / 2, rpx: side / 2 / quad, W: side, H: side, spin: 0, light: [-0.5, 0.4, -0.75], time: 0 });
      const copy = document.createElement('canvas');
      copy.width = side; copy.height = side;
      copy.getContext('2d')!.drawImage(canvas, 0, 0);
      g.dispose();
      gl.getExtension('WEBGL_lose_context')?.loseContext();
      // the body's own radius is side/2/quad: its diameter spans 1/quad of the picture
      return { img: copy, scale: quad };
    } catch (e) {
      this.errors.set(p.key, String(e));
      return null;
    }
  }
}
