// A frame-time governor for a live scene: it keeps one frame inside a budget (33 ms by default) by moving the render
// scale and the detail bias a step at a time, slowly up and quickly down, so a slow GPU or a software context stays
// usable. Pure: the caller feeds it the last frame's time and applies what it says.
export interface GovernorState { scale: number; lodBias: number; slow: number; fast: number }
export interface GovernorOptions { budgetMs?: number; minScale?: number; maxScale?: number; maxLodBias?: number; step?: number }

export const newGovernor = (): GovernorState => ({ scale: 1, lodBias: 0, slow: 0, fast: 0 });

/** One frame's time in, the next scale and detail bias out. Three slow frames in a row step down; thirty fast ones step up. */
export function govern(s: GovernorState, frameMs: number, o: GovernorOptions = {}): GovernorState {
  const budget = o.budgetMs ?? 33, minS = o.minScale ?? 0.5, maxS = o.maxScale ?? 1, maxL = o.maxLodBias ?? 2, step = o.step ?? 0.125;
  let { scale, lodBias, slow, fast } = s;
  if (frameMs > budget) { slow++; fast = 0; } else if (frameMs < budget * 0.6) { fast++; slow = 0; } else { slow = 0; fast = 0; }
  if (slow >= 3) {
    slow = 0;
    if (scale > minS) scale = Math.max(minS, scale - step);
    else if (lodBias < maxL) lodBias++;
  } else if (fast >= 30) {
    fast = 0;
    if (lodBias > 0) lodBias--;
    else if (scale < maxS) scale = Math.min(maxS, scale + step);
  }
  return { scale, lodBias, slow, fast };
}
