// How long things took, for the status bar: the most recent measurement of each open tab, and a short history.
// A measurement is a few named times in milliseconds and some facts (pixels, faces, bytes). The frontend measures
// with performance.now(); the Go side's own times come in the results of the calls (ReadImage, RenderModel).
import { create } from 'zustand';

export type PerfKind = 'text' | 'image' | 'mud3d' | 'mud3de';
export interface PerfPart {
  name: string; ms: number;
  /** shown in the status bar itself, not only in the tooltip */ show?: boolean;
  /** how the part reads, where 'name 3 ms' is not it ('60 fps') */ text?: string;
}
export interface PerfEntry {
  id: number; key: string; kind: PerfKind; label: string; at: number; parts: PerfPart[]; facts: string[];
  /** which renderer drew it ('WebGL', 'Go'): the status bar starts with it */ tag?: string;
}
export type PerfInput = Omit<PerfEntry, 'id' | 'at'>;

export const HISTORY = 20;
// a measurement made again within this many ms of the last one of the same tab replaces it instead of adding to the history
export const HISTORY_GAP_MS = 1000;

export const perfKey = (root: string, path: string): string => `${root}\u0000${path}`;

export function fmtMs(ms: number): string {
  if (!Number.isFinite(ms)) return '? ms';
  if (ms < 10) return `${Math.round(ms * 10) / 10} ms`;
  if (ms < 1000) return `${Math.round(ms)} ms`;
  return `${Math.round(ms / 100) / 10} s`;
}

/** 'load 12 ms · draw 6 ms': the parts marked show, in order, after the renderer's name when it has one ('WebGL 3.1 ms · 60 fps'). */
export function perfSummary(e: PerfEntry): string {
  const shown = e.parts.filter((p) => p.show);
  const body = (shown.length > 0 ? shown : e.parts.slice(0, 2)).map((p) => p.text ?? `${p.name} ${fmtMs(p.ms)}`).join(' · ');
  return e.tag ? `${e.tag} ${body}` : body;
}

/** The tooltip: the active measurement in full, then the recent ones, newest first. */
export function perfTooltip(current: PerfEntry | undefined, history: PerfEntry[]): string {
  const lines: string[] = [];
  if (current) {
    lines.push(`${current.label} (${current.kind}${current.tag ? `, ${current.tag}` : ''})`);
    for (const p of current.parts) lines.push(`  ${p.name}: ${p.text ?? fmtMs(p.ms)}`);
    if (current.facts.length > 0) lines.push(`  ${current.facts.join(' · ')}`);
  }
  if (history.length > 0) {
    if (lines.length > 0) lines.push('');
    lines.push(`Last ${history.length}:`);
    for (const e of history) lines.push(`  ${e.label}: ${perfSummary(e)}`);
  }
  return lines.length > 0 ? lines.join('\n') : 'Nothing measured yet';
}

interface PerfState {
  history: PerfEntry[]; // newest first
  latest: Record<string, PerfEntry>;
  record: (e: PerfInput, now?: number) => void;
  forget: (key: string) => void;
}

let next = 1;
const lastPushed: Record<string, number> = {};

export const usePerf = create<PerfState>((set, get) => ({
  history: [],
  latest: {},
  record: (input, now = Date.now()) => {
    const entry: PerfEntry = { ...input, id: next++, at: now };
    const s = get();
    const gap = now - (lastPushed[input.key] ?? -Infinity);
    let history = s.history;
    if (gap >= HISTORY_GAP_MS) {
      lastPushed[input.key] = now;
      history = [entry, ...history].slice(0, HISTORY);
    } else {
      // the same tab measured again at once (turning a model): the newest replaces the one the history holds for it
      const i = history.findIndex((h) => h.key === input.key);
      if (i >= 0) history = history.map((h, j) => (j === i ? entry : h));
    }
    set({ history, latest: { ...s.latest, [input.key]: entry } });
  },
  forget: (key) => {
    const { [key]: _gone, ...rest } = get().latest;
    delete lastPushed[key];
    set({ latest: rest, history: get().history.filter((h) => h.key !== key) });
  },
}));
