// Validate the generated Pages artifact without requiring a local HTTP server.
import assert from 'node:assert/strict';
import { readFile, access } from 'node:fs/promises';

const siteDir = process.argv[2] ?? 'web';

const demos = [
  'trading-dashboard',
  'wall-of-screens',
  'nebula-editor-shell',
  'stickers-parity',
];

for (const file of [
  'index.html',
  'site.css',
  'site.js',
  'wasm_exec.js',
  'booba/booba.js',
  'ntwebterm/ntwebterm.js',
  'ntwebterm/ghostty-vt.wasm',
  'LICENSE',
  'THIRD_PARTY_NOTICES.md',
]) {
  await access(`${siteDir}/${file}`);
}

for (const demo of demos) {
  const bytes = await readFile(`${siteDir}/demos/${demo}.wasm`);
  assert.deepEqual([...bytes.subarray(0, 4)], [0, 97, 115, 109], `${demo}: WASM header`);
  assert.ok(WebAssembly.validate(bytes), `${demo}: valid WASM`);
}

const html = await readFile(`${siteDir}/index.html`, 'utf8');
assert.ok(html.includes('id="source"'), 'demo source link present');
for (const [, path] of html.matchAll(/(?:src|href)="([^"?#]+)"/g)) {
  if (/^(https?:|\.\/)/.test(path)) continue;
  await access(`${siteDir}/${path}`);
}
for (const name of demos) {
  assert.ok(html.includes(`data-demo="${name}"`), `${name}: navigation`);
  await access(`examples/${name}`);
}

console.log('Site links, booba/ntwebterm runtime assets, notices, and four WASM binaries verified.');
