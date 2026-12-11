// Which renderer draws a .mud3de: WebGL in the window (the GPU), or the engine's depth-buffer renderer in Go (the CPU,
// one picture a frame). 'Auto' is WebGL where there is a real graphics card and Go where WebGL is missing or is the
// browser's own software emulation (SwiftShader, llvmpipe), which is far slower than Go's. The choice is kept, and
// shared by the model viewer and the Stage test.
import { create } from 'zustand';

export type RendererPref = 'auto' | 'webgl' | 'go';
export type Renderer = 'webgl' | 'go';

export interface GpuInfo { webgl2: boolean; software: boolean; renderer: string }

const KEY = 'studio.mud3d.renderer';
const SOFTWARE = /swiftshader|llvmpipe|softpipe|software|basic render|lavapipe|mesa offscreen|angle \(.*software/i;

/** the renderer's name as the browser reports it; software when the name says so */
export function classifyGpu(renderer: string): boolean {
  return SOFTWARE.test(renderer);
}

let cached: GpuInfo | null = null;
/** WebGL2 available? and is it a graphics card? (a small canvas; its context is given back at once) */
export function detectGpu(): GpuInfo {
  if (cached) return cached;
  let info: GpuInfo = { webgl2: false, software: false, renderer: '' };
  try {
    const c = document.createElement('canvas');
    c.width = c.height = 4;
    const gl = c.getContext('webgl2');
    if (gl) {
      const ext = gl.getExtension('WEBGL_debug_renderer_info');
      const name = String(ext ? gl.getParameter(ext.UNMASKED_RENDERER_WEBGL) : gl.getParameter(gl.RENDERER));
      // one frame must also work: a context that cannot clear and read a pixel is no use
      gl.clearColor(0.2, 0.4, 0.6, 1);
      gl.clear(gl.COLOR_BUFFER_BIT);
      const px = new Uint8Array(4);
      gl.readPixels(0, 0, 1, 1, gl.RGBA, gl.UNSIGNED_BYTE, px);
      const works = px[2] > 100 && !gl.isContextLost();
      info = { webgl2: works, software: classifyGpu(name), renderer: name };
      gl.getExtension('WEBGL_lose_context')?.loseContext();
    }
  } catch {
    // no WebGL
  }
  cached = info;
  return info;
}

/** what a preference comes to: Auto is WebGL on a real GPU, else Go; WebGL asked for where there is none is Go as well */
export function resolveRenderer(pref: RendererPref, gpu: GpuInfo): Renderer {
  if (pref === 'go') return 'go';
  if (!gpu.webgl2) return 'go';
  if (pref === 'webgl') return 'webgl';
  return gpu.software ? 'go' : 'webgl';
}

function load(): RendererPref {
  try {
    const v = localStorage.getItem(KEY);
    if (v === 'auto' || v === 'webgl' || v === 'go') return v;
  } catch {
    // no storage
  }
  return 'auto';
}

interface RendererState { pref: RendererPref; setPref: (p: RendererPref) => void }
export const useRendererPref = create<RendererState>((set) => ({
  pref: load(),
  setPref: (pref) => {
    try { localStorage.setItem(KEY, pref); } catch { /* not kept */ }
    set({ pref });
  },
}));

/** the renderer in use now, and why */
export function describeChoice(pref: RendererPref, gpu: GpuInfo): string {
  const r = resolveRenderer(pref, gpu);
  if (pref === 'webgl' && r === 'go') return 'WebGL is not available here, so Go draws';
  if (pref === 'auto') {
    if (!gpu.webgl2) return 'Auto: no WebGL here, so Go draws';
    return gpu.software ? `Auto: WebGL here is software (${gpu.renderer}), so Go draws` : `Auto: ${gpu.renderer || 'a graphics card'}, so WebGL draws`;
  }
  return r === 'webgl' ? `WebGL on ${gpu.renderer || 'this machine'}` : 'Go, on the CPU';
}
