#!/usr/bin/env node
/**
 * Fail the build if the critical path grows past its budget.
 *
 * "Critical path" here is every script and stylesheet index.html references —
 * what a browser must fetch before it can paint the login screen. It was
 * 1,092,246 bytes with hand-rolled vendor buckets, and dropped to ~754,000 once
 * those were removed, because bucketing had been promoting the workflow
 * editor's graph library onto the login route. That regression is one
 * well-meaning `manualChunks` entry or one eager import away from coming back,
 * and nothing else in CI would notice.
 *
 * The budget is deliberately close to the measured figure. A vendor bucket
 * regression adds hundreds of kilobytes; ordinary feature churn adds a few.
 *
 *   node scripts/check-bundle-budget.mjs            # check against the budget
 *   node scripts/check-bundle-budget.mjs --report   # print, never fail
 */
import fs from 'node:fs';
import path from 'node:path';
import { fileURLToPath } from 'node:url';

const here = path.dirname(fileURLToPath(import.meta.url));
const dist = path.resolve(here, '..', 'dist');

/** Bytes, uncompressed. Raw is what the parser has to process; compressed size
 *  varies with the CDN and is reported but not gated.
 *
 *  Raised from 800,000 when Mantine went from 9.5.2 to 9.9.0 (with Vite 8.4.1).
 *  Measured on the login route, same source, as this script prints it:
 *
 *    Mantine 9.5.2   794.9 kB raw / 174.4 kB brotli (CSS 254.9 kB)
 *    Mantine 9.9.0   842.2 kB raw / 181.7 kB brotli (CSS 291.7 kB)
 *
 *  The growth is Mantine's own global stylesheet (@mantine/core/styles.layer.css),
 *  not a vendor bucket or an eager page import, so the gate still sits within
 *  a few kilobytes of the measured figure.
 *
 *  Raised to 882,000 for the update check's recovery from an old service
 *  worker (forceIntoBuild in src/lib/appUpdate.ts), measured in CI at 859.1 kB
 *  before and 859.8 kB after. It has to ship in the entry bundle: it runs when
 *  the tab is on an old build, whose lazy chunks the server may have deleted.
 *
 *  Raised to 884,000 for the notice shown when a page's code cannot load after
 *  an update (ChunkLoadFailed): 861.7 kB with it. It must not be lazy, because
 *  it is what shows when the lazy chunks fail to load.
 *
 *  Raised to 888,000 for the React Compiler (vite.config.ts), whose memo
 *  caches are compiled into every component, the shell's included: 862.1 kB
 *  without it and 863.6 kB with it, same source.
 *
 *  Lowered to 694,000 when the sign-in pages stopped loading Mantine's whole
 *  stylesheet (src/styles/mantinePublic.css; the rest loads with the app,
 *  src/lib/appStyles.ts): 863.6 kB before, 672.2 kB after, CSS 304.7 kB to
 *  112.5 kB. A component added to the sign-in pages adds its own styles. */
const BUDGET_RAW = 694_000;

const report = process.argv.includes('--report');

const indexPath = path.join(dist, 'index.html');
if (!fs.existsSync(indexPath)) {
  console.error(`bundle budget: ${indexPath} not found — run \`bun run build\` first`);
  process.exit(2);
}

const html = fs.readFileSync(indexPath, 'utf8');
const refs = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+\.(?:js|css))"/g)].map((m) => m[1]);
const unique = [...new Set(refs)];

if (unique.length === 0) {
  console.error('bundle budget: index.html references no assets — the build output looks wrong');
  process.exit(2);
}

let raw = 0;
let br = 0;
const rows = [];
for (const rel of unique) {
  const file = path.join(dist, rel);
  const size = fs.statSync(file).size;
  const brFile = `${file}.br`;
  const brSize = fs.existsSync(brFile) ? fs.statSync(brFile).size : 0;
  raw += size;
  br += brSize;
  rows.push({ rel, size, brSize });
}

rows.sort((a, b) => b.size - a.size);
const kb = (n) => `${(n / 1024).toFixed(1)} kB`;

console.log(`critical path: ${unique.length} files, ${kb(raw)} raw, ${kb(br)} brotli (budget ${kb(BUDGET_RAW)} raw)`);
for (const r of rows.slice(0, 8)) {
  console.log(`  ${kb(r.size).padStart(10)}  ${r.rel}`);
}

if (raw > BUDGET_RAW && !report) {
  console.error(
    `\nbundle budget exceeded by ${kb(raw - BUDGET_RAW)}.\n` +
      'Something now on the login route did not use to be. Check for a new eager\n' +
      'import of a page-only library, or a manualChunks entry in vite.config.ts —\n' +
      'see the comment there for why grouping is not free.'
  );
  process.exit(1);
}
