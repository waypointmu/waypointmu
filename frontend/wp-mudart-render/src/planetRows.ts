// The rows of a body's table that the viewers read or switch (the table is built by gmcpkg mud3de/body.go).
export const ROW = {
  head: 0, terrain: 1, terrain2: 2, ice: 3, clouds: 4, clouds2: 5, atmo: 6, atmoCol: 7, lights: 8, bands: 9, storm: 10, stormCol: 11,
  ring: 12, lava: 13, lavaCol: 14, crater: 15, crater2: 16, star: 17, star2: 18, tex: 19, waterDeep: 20, waterShallow: 21,
  landA: 22, landB: 29, bandRamp: 36, ringRamp: 45, starCore: 62, starEdge: 63,
} as const;

/** The same layer switches the Go renderer applies (app_planet_live.go bodyOff): a copy of the table with the air, rings, clouds or corona off. */
export function applyView(table: Float32Array<ArrayBufferLike>, off: string[]): Float32Array<ArrayBufferLike> {
  const t = new Float32Array(table);
  const set = (row: number, col: number) => { t[row * 4 + col] = 0; };
  for (const o of off) {
    if (o === 'atmo') set(ROW.atmo, 3);
    else if (o === 'rings') set(ROW.ring, 3);
    else if (o === 'clouds') set(ROW.clouds2, 2);
    else if (o === 'glow') set(ROW.star, 3);
  }
  return t;
}
