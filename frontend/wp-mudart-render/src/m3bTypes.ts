// What the engine says about a .m3b file (gmcpkg mud3de/M3B.md; the Studio's app_m3b.go M3bOpen).
export interface M3bSection { kind: string; name: string; type: string; codec?: string; stored: number; raw: number; version?: number; optional?: boolean; skipped?: string; mesh?: M3bMeshInfo }
export interface M3bViewInfo { id: string; heading: number; elevation: number; palette?: string; locked?: boolean; storedBytes: number; mudartBytes: number }
/** What a mesh section says about itself (M3B.md, The mesh section). */
export interface M3bMeshInfo { encoding: string; recipe_sha256: string; tessellator: string; level: number; vertices: number; triangles: number; index_bits: number; normals: boolean; crease_deg: number; glows: number; bounds: number[] }
/** How a file can be drawn, as its manifest states it, and the plan for this host. */
export interface M3bStyles { recipe?: { version: number; maps?: number }; mesh?: { version: number; levels?: number[]; encoding?: string }; views?: { version: number; count?: number }; text?: { alt: boolean; thumbnail: boolean } }
export interface M3bPlan { kind: string; ways: { style: string; version: number; level: number; count?: number }[]; unusable: { style: string; feature: string; since: string; why: string }[] }
/** The file's own version and what a reader needs (M3B.md, Versions). `rungs` is what the host can show of it, best first. */
export interface M3bContainer { version: number; minor: number; flags: number; requires: string[]; optional: string[]; render?: Record<string, { api: number }>; rungs: string[]; styles?: M3bStyles; plan?: M3bPlan }
export interface M3bReport {
  manifest: { name: string; title?: string; alt?: string; kind: string; faction?: string; size_m?: number; view: [number, number]; zones: string[]; palettes: string[]; slots: string[]; levels?: { level: number; faces: number }[]; bake?: Record<string, unknown> };
  sections: M3bSection[]; views: M3bViewInfo[]; checked: string; container?: M3bContainer;
}

