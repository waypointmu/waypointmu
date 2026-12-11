# wp-mudart-render

One codebase for WaypointMU's graphics in a web view: `.mud3de` and `.m3b` models, planets and stars, version 2
`.mud3d`, and compiled `.mudart` art. The Studio and the client load this same folder, so what one draws the other
draws the same way. The folder has no imports from either app and can move to its own repository unchanged.

- `src/host.ts` — the `RenderHost` an app passes in (the engine calls it needs) and `RENDER_API_VERSION`.
- `src/mud3deGL.ts`, `mud3deStageGL.ts`, `planetGL.ts` — the WebGL2 renderers (ship, instanced fleet stage, planet/star).
- `src/rendererChoice.ts`, `perfStore.ts`, `governor.ts` — Auto / WebGL / Go switch, status-bar timings, frame-time governor.
- `src/cairnHost.ts` — the hook a host binds into cairn-lua / cairn-js (SPEC.md section 8) and the capability ladder.
- `src/m3b.ts` — which picture of a model a surface should use (webgl, go, baked mudart, text).
- `src/mud3d*.ts`, `src/mudart.ts` — the TypeScript drawing of `.mud3d` v1/v2 and compiled art.

Use: `import { Mud3deGL, decodeMesh, pickView, type RenderHost } from 'wp-mudart-render'`; subpaths
`wp-mudart-render/mud3d`, `/mud3dGlobe`, `/mud3dStage`, `/mudart`. Test: `npm test` in this folder (node 22.6+; no build step).
See SPEC.md.
