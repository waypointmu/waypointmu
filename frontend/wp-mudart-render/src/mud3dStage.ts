// The turning view: one canvas bitmap (not thousands of SVG nodes), a cheap pass while it moves, the full picture
// once it rests, and all the pointer, wheel, key and spin handling. Used by the Studio and by the standalone viewer.
import { renderGlobe, slotRamps, hexRgb } from './mud3dGlobe.ts';
import { barGeometry, besideGeometry, paintGhost, paintScene, scene, starfield, type Ctx, type Model, type RenderOptions } from './mud3d';

export interface StageLook {
  model: Model | null;
  beside: Model | null; // drawn at its true size next to a much bigger model
  faction: string | null;
  damage: string[];
  lines: boolean;
  glow: boolean;
  screen: boolean; // viewscreen framing
  scaleBar: boolean;
}
export interface StageView {
  az: number;
  el: number;
  zoom: number;
}
export interface Stage {
  set(look: Partial<StageLook>): void;
  setView(view: Partial<StageView>): void;
  view(): StageView;
  spin(on: boolean): void;
  stats(): { faces: number; items: number; ms: number; sceneMs: number; paintMs: number; cheap: boolean };
  destroy(): void;
}

// a full turn is about 1000 pixels of drag; elevation a little slower, and it stops at the poles (no flipping over)
export const DRAG_AZ = 0.36;
export const DRAG_EL = 0.3;
const wrap = (a: number): number => ((a % 360) + 360) % 360;
const clamp = (v: number, lo: number, hi: number): number => Math.max(lo, Math.min(hi, v));

/** The model's globe, drawn per pixel into a bitmap at device pixels and laid under its faces. */
function paintBall(g: Ctx, m: Model, o: RenderOptions, s: number, ratio: number, cheap: boolean): void {
  if (!m.globe) return;
  const pal = ((o.faction && m.palettes[o.faction]) || {}) as Record<string, unknown>;
  const w = Math.max(1, Math.round(o.width * ratio));
  const h = Math.max(1, Math.round(o.height * ratio));
  const px = renderGlobe(m.globe, { az: o.az, el: o.el, width: w, height: h, scale: s * ratio, ramps: slotRamps(m.slots, m.slotNames, pal),
    halo: m.halo ? hexRgb(m.halo[1]) : null, samples: cheap || w * h > 1_200_000 ? 1 : 2 });
  const tmp = document.createElement('canvas');
  tmp.width = w;
  tmp.height = h;
  tmp.getContext('2d')?.putImageData(new ImageData(px, w, h), 0, 0);
  g.drawImage(tmp as unknown as CanvasImageSource, 0, 0, o.width, o.height);
}

export function createStage(host: HTMLElement, start: StageView, onView: (v: StageView, spinning: boolean) => void): Stage {
  const base = document.createElement('canvas');
  const glass = document.createElement('canvas'); // the pulsing damage highlight
  for (const c of [base, glass]) {
    c.style.cssText = 'position:absolute;inset:0;width:100%;height:100%;display:block';
    host.appendChild(c);
  }
  glass.className = 'mud3d-pulse';
  const view: StageView = { az: wrap(start.az), el: clamp(start.el, -90, 90), zoom: start.zoom };
  const look: StageLook = { model: null, beside: null, faction: null, damage: [], lines: true, glow: true, screen: true, scaleBar: true };
  let frame = 0;
  let moving = false; // a drag, a wheel burst or the spin
  let dragging: { id: number; x: number; y: number; } | null = null;
  let spinning = false;
  let spunAt = 0;
  let settle = 0;
  let last = { faces: 0, items: 0, ms: 0, sceneMs: 0, paintMs: 0, cheap: false };

  const request = (): void => {
    if (!frame) frame = requestAnimationFrame(draw);
  };

  function backdrop(g: Ctx, width: number, height: number): string {
    const sky = starfield(width, height, view.az, view.el);
    const grad = g.createRadialGradient(width / 2, height * 0.45, 0, width / 2, height * 0.45, Math.max(width, height) * 0.75);
    grad.addColorStop(0, '#0d1830');
    grad.addColorStop(0.6, '#050a18');
    grad.addColorStop(1, '#010207');
    g.fillStyle = grad;
    g.fillRect(0, 0, width, height);
    for (const [x, y, r, colour, alpha] of sky.stars) {
      g.globalAlpha = alpha;
      g.fillStyle = colour;
      g.fillRect(x - r, y - r, r * 1.7, r * 1.7);
    }
    g.globalAlpha = 1;
    return sky.inner;
  }

  function draw(now: number): void {
    frame = 0;
    if (spinning) {
      view.az = wrap(view.az + Math.min(60, now - spunAt) * 0.025);
      spunAt = now;
    }
    const began = performance.now();
    const width = Math.max(50, host.clientWidth);
    const height = Math.max(50, host.clientHeight);
    const m = look.model;
    // cheap pass only for models heavy enough to need it; it is also drawn at fewer device pixels
    const cheap = moving && !!m && m.faces.length > 900;
    const ratio = Math.min(window.devicePixelRatio || 1, cheap ? 1.25 : 2);
    for (const c of [base, glass]) {
      const w = Math.round(width * ratio);
      const h = Math.round(height * ratio);
      if (c.width !== w || c.height !== h) {
        c.width = w;
        c.height = h;
      }
    }
    const g = base.getContext('2d') as Ctx;
    const top = glass.getContext('2d') as Ctx;
    for (const c of [g, top]) {
      c.setTransform(1, 0, 0, 1, 0, 0);
      c.clearRect(0, 0, base.width, base.height);
      c.setTransform(base.width / width, 0, 0, base.height / height, 0, 0);
    }
    const inner = look.screen ? backdrop(g, width, height) : '';
    if (m) {
      const o: RenderOptions = { ...view, width, height, faction: look.faction, damage: look.damage, lines: look.lines, glow: look.glow, motion: cheap };
      const builtAt = performance.now();
      const sc = scene(m, o);
      const paintAt = performance.now();
      if (m.globe) paintBall(g, m, o, sc.s, ratio, cheap);
      paintScene(g, sc);
      paintGhost(top, sc);
      last = { faces: sc.faces, items: sc.items.length, ms: 0, sceneMs: paintAt - builtAt, paintMs: performance.now() - paintAt, cheap };
      if (inner) {
        const edge = new Path2D(inner);
        const surround = new Path2D(`M0 0H${width}V${height}H0Z`);
        surround.addPath(edge);
        g.fillStyle = '#1b2231';
        g.fill(surround, 'evenodd');
        g.strokeStyle = '#c98a2a';
        g.lineWidth = 2;
        g.globalAlpha = 0.85;
        g.stroke(edge);
        g.globalAlpha = 1;
      }
      if (look.scaleBar) {
        g.fillStyle = g.strokeStyle = '#c9d4e4';
        g.font = '11px Menlo, monospace';
        const other = look.beside ? besideGeometry(m, look.beside, o) : null;
        if (other && look.beside) {
          paintScene(g, scene(look.beside, other.options));
          g.fillStyle = g.strokeStyle = '#c9d4e4';
          g.textAlign = 'center';
          g.fillText(other.label, other.x, other.y);
          g.textAlign = 'left';
        }
        const bar = barGeometry(m, o);
        if (bar) {
          g.lineWidth = 1.5;
          g.beginPath();
          g.moveTo(bar.x, bar.y - 5);
          g.lineTo(bar.x, bar.y + 5);
          g.moveTo(bar.x, bar.y);
          g.lineTo(bar.x + bar.w, bar.y);
          g.moveTo(bar.x + bar.w, bar.y - 5);
          g.lineTo(bar.x + bar.w, bar.y + 5);
          g.stroke();
          g.fillText(bar.label, bar.x, bar.y - 10);
        }
      }
    }
    last.ms = performance.now() - began;
    host.dataset.quality = cheap ? 'moving' : 'full';
    onView({ ...view }, spinning);
    if (spinning) request();
  }

  const rest = (): void => {
    moving = spinning || !!dragging;
    request();
  };

  const down = (e: PointerEvent): void => {
    if (e.button !== 0 || dragging) return;
    dragging = { id: e.pointerId, x: e.clientX, y: e.clientY };
    spinning = false;
    host.setPointerCapture(e.pointerId);
    host.focus({ preventScroll: true });
    e.preventDefault();
  };
  const move = (e: PointerEvent): void => {
    if (!dragging || e.pointerId !== dragging.id) return;
    const dx = e.clientX - dragging.x;
    const dy = e.clientY - dragging.y;
    if (!dx && !dy) return;
    dragging.x = e.clientX;
    dragging.y = e.clientY;
    view.az = wrap(view.az + dx * DRAG_AZ);
    view.el = clamp(view.el + dy * DRAG_EL, -90, 90);
    moving = true;
    request(); // any number of moves, one drawing per frame
  };
  const up = (e: PointerEvent): void => {
    if (!dragging || e.pointerId !== dragging.id) return;
    dragging = null;
    rest();
  };
  const wheel = (e: WheelEvent): void => {
    e.preventDefault();
    view.zoom = clamp(view.zoom * Math.exp(-clamp(e.deltaY, -120, 120) * 0.0016), 0.25, 6);
    moving = true;
    request();
    window.clearTimeout(settle);
    settle = window.setTimeout(rest, 180);
  };
  const key = (e: KeyboardEvent): void => {
    const step = ({ ArrowLeft: [-15, 0], ArrowRight: [15, 0], ArrowUp: [0, 15], ArrowDown: [0, -15] } as Record<string, number[]>)[e.key];
    if (!step) return;
    e.preventDefault();
    spinning = false;
    moving = false;
    view.az = wrap(view.az + step[0]);
    view.el = clamp(view.el + step[1], -90, 90);
    request();
  };
  host.addEventListener('pointerdown', down);
  host.addEventListener('pointermove', move);
  host.addEventListener('pointerup', up);
  host.addEventListener('pointercancel', up);
  host.addEventListener('lostpointercapture', up);
  host.addEventListener('wheel', wheel, { passive: false });
  host.addEventListener('keydown', key);
  const observer = new ResizeObserver(request);
  observer.observe(host);

  return {
    set(next) {
      Object.assign(look, next);
      request();
    },
    setView(next) {
      if (next.az !== undefined) view.az = wrap(next.az);
      if (next.el !== undefined) view.el = clamp(next.el, -90, 90);
      if (next.zoom !== undefined) view.zoom = clamp(next.zoom, 0.25, 6);
      spinning = false;
      moving = !!dragging;
      request();
    },
    view: () => ({ ...view }),
    spin(on) {
      spinning = on;
      spunAt = performance.now();
      rest();
    },
    stats: () => ({ ...last }),
    destroy() {
      cancelAnimationFrame(frame);
      window.clearTimeout(settle);
      observer.disconnect();
      host.removeEventListener('pointerdown', down);
      host.removeEventListener('pointermove', move);
      host.removeEventListener('pointerup', up);
      host.removeEventListener('pointercancel', up);
      host.removeEventListener('lostpointercapture', up);
      host.removeEventListener('wheel', wheel);
      host.removeEventListener('keydown', key);
      base.remove();
      glass.remove();
    },
  };
}
