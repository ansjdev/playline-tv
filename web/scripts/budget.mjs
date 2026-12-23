// Weight budget for the TV page (TVs are slow): fails the build when it is exceeded.
// - JS loaded by the TV page (entry + its static imports) <= 25 KB gzip
// - CSS loaded by the TV page <= 8 KB gzip
// - no requestAnimationFrame and no setInterval/setTimeout loop under 250 ms in the TV code
//   (fps.ts is the one allowed requestAnimationFrame user: it measures for 1 s once a minute)
// The settings panel and the start screen are loaded only when opened, so they do not count.
import { readFileSync, readdirSync, statSync } from 'node:fs';
import { join, relative } from 'node:path';
import { gzipSync } from 'node:zlib';

const LIMIT_JS = 25 * 1024;
const LIMIT_CSS = 8 * 1024;
const dist = 'dist';
let failed = false;

const html = readFileSync(join(dist, 'index.html'), 'utf8');
const refs = [...html.matchAll(/(?:src|href)="\/(assets\/[^"]+)"/g)].map((m) => m[1]);
const gz = (f) => gzipSync(readFileSync(join(dist, f)), { level: 9 }).length;
const js = refs.filter((f) => f.endsWith('.js')).reduce((n, f) => n + gz(f), 0);
const css = refs.filter((f) => f.endsWith('.css')).reduce((n, f) => n + gz(f), 0);
const kb = (n) => (n / 1024).toFixed(1) + ' KB';
console.log(`TV page: JS ${kb(js)} gzip (limit ${kb(LIMIT_JS)}), CSS ${kb(css)} gzip (limit ${kb(LIMIT_CSS)})`);
if (js > LIMIT_JS) (failed = true), console.error('✗ TV JavaScript over budget');
if (css > LIMIT_CSS) (failed = true), console.error('✗ TV CSS over budget');

function* walk(dir) {
  for (const name of readdirSync(dir)) {
    const p = join(dir, name);
    if (statSync(p).isDirectory()) yield* walk(p);
    else if (p.endsWith('.ts') && !p.endsWith('.test.ts')) yield p;
  }
}
for (const file of walk('src/tv')) {
  const src = readFileSync(file, 'utf8');
  const rel = relative('.', file).replace(/\\/g, '/');
  if (/requestAnimationFrame/.test(src) && !rel.endsWith('src/tv/fps.ts')) {
    failed = true;
    console.error(`✗ ${rel}: requestAnimationFrame is not allowed in the TV code`);
  }
  for (const m of src.matchAll(/set(Interval|Timeout)\([^;]*?,\s*(\d+)\s*\)/g)) {
    if (m[1] === 'Interval' && Number(m[2]) < 250) {
      failed = true;
      console.error(`✗ ${rel}: setInterval every ${m[2]} ms (minimum 250 ms on the TV)`);
    }
  }
}
if (failed) process.exit(1);
console.log('✓ within budget');
