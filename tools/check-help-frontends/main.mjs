#!/usr/bin/env node
// Builds a help package into the help window of every front end (tui, gui, web, mobile) the way the clients do, with the
// shared client topics (waypointmu-ui-common/src/help/topics) and, for the web, the web's own topics. A release whose pages
// do not build (a command named by two topics, a link to a topic that `only:` leaves out of that front end) fails here
// instead of showing "the help package did not load" in a client.
//
//   node tools/check-help-frontends/main.mjs [-help ../waypointmu-libs/help/files] [-common ../waypointmu-ui-common]
//                                            [-web ../waypointmu-web]   ("" skips the web's own topics)
import { readFileSync, readdirSync, existsSync } from 'node:fs';
import { resolve, join } from 'node:path';
import { pathToFileURL } from 'node:url';

const a = process.argv.slice(2);
const arg = (n, d) => (a.includes(n) ? a[a.indexOf(n) + 1] : d);
const help = resolve(arg('-help', '../waypointmu-libs/help/files'));
const common = resolve(arg('-common', '../waypointmu-ui-common'));
const webRoot = arg('-web', '../waypointmu-web');
const read = (dir) =>
  readdirSync(dir)
    .filter((f) => f.endsWith('.md'))
    .sort()
    .map((f) => [f, readFileSync(join(dir, f), 'utf8')]);
const { buildHelp } = await import(pathToFileURL(join(common, 'src/help/build/core.mjs')).href);
const extra = JSON.parse(readFileSync(join(common, 'src/help/build/extra-aliases.json'), 'utf8'));
const shared = read(join(help, 'topics'));
const own = read(join(common, 'src/help/topics'));
const webTopics = webRoot && existsSync(join(webRoot, 'webui/src/help/topics')) ? read(join(webRoot, 'webui/src/help/topics')) : [];
let bad = 0;
for (const fe of ['tui', 'gui', 'web', 'mobile']) {
  try {
    const authored = fe === 'tui' ? [] : fe === 'web' ? [...own, ...webTopics] : own;
    const o = buildHelp({ authoredFiles: authored, sharedFiles: shared, extra, clientVersion: '', frontEnd: fe });
    console.log(`ok   ${fe}: ${o.topicsFile.topics.length} topics`);
  } catch (e) {
    bad++;
    console.log(`FAIL ${fe}: ${e.message}`);
  }
}
process.exit(bad ? 1 : 0);
