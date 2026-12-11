// Which picture of a model to use on a surface. A .m3b holds the recipe (drawn live) and views baked into compiled
// art; a surface takes the best it can draw, and the ones below it are the fallbacks. The order is the owner's:
// the recipe on a GPU, the recipe in the engine's software renderer, the baked art, and last the text.
export type ViewKind = 'webgl' | 'go' | 'mudart' | 'text';

export interface Surface {
  /** a real (not software) WebGL2 context is available */
  webgl: boolean;
  /** the engine can draw the recipe itself (Go software renderer) */
  go: boolean;
  /** the surface can show compiled art (SVG layers or cells) */
  mudart: boolean;
}

export interface Offer {
  /** the file holds a recipe (.mud3de or .m3b) */
  recipe: boolean;
  /** the file holds baked views */
  baked: boolean;
}

/** webgl, then go, then baked mudart, then the text (alt / title). `prefer` pins the user's choice when it is possible. */
export function pickView(surface: Surface, offer: Offer, prefer: 'auto' | ViewKind = 'auto'): ViewKind {
  const can: Record<ViewKind, boolean> = {
    webgl: surface.webgl && offer.recipe,
    go: surface.go && offer.recipe,
    mudart: surface.mudart && offer.baked,
    text: true,
  };
  if (prefer !== 'auto' && can[prefer]) return prefer;
  for (const k of ['webgl', 'go', 'mudart'] as const) if (can[k]) return k;
  return 'text';
}
