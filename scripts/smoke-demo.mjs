// Exercise one real ntlayout WASM demo through booba's JS bridge in Node.
// Verifies startup, OSC 7501 action snapshots, resize, state transitions, and clean exit.
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { setTimeout as delay } from 'node:timers/promises';

const demo = process.argv[2];
const siteDir = process.argv[3] ?? 'web';
const validDemos = [
  'trading-dashboard',
  'wall-of-screens',
  'nebula-editor-shell',
  'stickers-parity',
];
assert.ok(validDemos.includes(demo), `unknown demo: ${demo}`);

vm.runInThisContext(await readFile(`${siteDir}/wasm_exec.js`, 'utf8'));
const go = new Go();
go.argv = [demo];

let exitCode;
go.exit = code => { exitCode = code; };

const { instance } = await WebAssembly.instantiate(await readFile(`${siteDir}/demos/${demo}.wasm`), go.importObject);
const timeout = setTimeout(() => {
  console.error(`${demo}: timed out`);
  process.exit(1);
}, 25000);

const running = go.run(instance);
try {
  for (let n = 0; typeof globalThis.bubbletea_read !== 'function' && n < 160; n++) {
    await delay(25);
  }
  assert.equal(typeof globalThis.bubbletea_read, 'function', 'booba bridge installed');
  bubbletea_resize(112, 30);

  let output = '';
  for (let n = 0; n < 160 && !output.includes('\x1b]7501;?'); n++) {
    await delay(25);
    output += bubbletea_read();
  }
  assert.ok(output.length > 0, 'initial terminal view rendered');
  assert.ok(output.includes('\x1b]7501;?'), 'application queries OSC 7501 action support');

  bubbletea_write('\x1b]7501;?\x1b\\');
  let report;
  for (let n = 0; n < 160 && !report; n++) {
    await delay(25);
    output += bubbletea_read();
    report = output.match(/\x1b\]7501;state=idle:[^\x1b]*:msg=([A-Za-z0-9+/=]+)\x1b\\/);
  }
  assert.ok(report, 'application publishes OSC 7501 action snapshot');

  const payload = Buffer.from(report[1], 'base64').toString('utf8');
  const snapshot = JSON.parse(payload.split(' | booba-actions/v1 ')[1]);
  const quit = snapshot.actions.find(action => action.label === 'Quit');
  assert.ok(quit?.enabled, 'Quit action enabled');

  const checkAction = label => assert.ok(
    snapshot.actions.some(action => action.label === label && action.enabled),
    `${label} action`,
  );

  async function expectSummary(expected) {
    let received = '';
    for (let n = 0; n < 160; n++) {
      await delay(25);
      received += bubbletea_read();
      for (const match of received.matchAll(/\x1b\]7501;state=idle:[^\x1b]*:msg=([A-Za-z0-9+/=]+)\x1b\\/g)) {
        const message = Buffer.from(match[1], 'base64').toString('utf8');
        if (message.split(' | booba-actions/v1 ')[0] === expected) return;
      }
    }
    assert.fail(`Missing summary state: ${expected}; received ${JSON.stringify(received.slice(-600))}`);
  }

  async function send(bytes, summary) {
    bubbletea_read();
    bubbletea_write(bytes);
    await delay(40);
    bubbletea_write('\x1b]7501;?\x1b\\');
    await expectSummary(summary);
  }

  bubbletea_resize(108, 28);
  await delay(30);

  if (demo === 'trading-dashboard') {
    checkAction('Tick');
    checkAction('Sidebar');
    checkAction('Border');
    checkAction('Merge');
    await send('t', 'Dashboard: tick=1 sidebar=24ch border=rounded merge=true');
    await send('w', 'Dashboard: tick=1 sidebar=32ch border=rounded merge=true');
    await send('b', 'Dashboard: tick=1 sidebar=32ch border=light merge=true');
  } else if (demo === 'nebula-editor-shell') {
    checkAction('A/B Split');
    checkAction('Dock');
    checkAction('Widen');
    checkAction('Narrow');
    await send('b', 'Shell: ab=true dock=true right=0 cols=108');
    await send('d', 'Shell: ab=true dock=false right=0 cols=108');
  } else if (demo === 'stickers-parity') {
    checkAction('Ratios');
    checkAction('Border');
    checkAction('Merge');
    await send('p', 'Stickers: preset=golden border=rounded merge=true');
    await send('b', 'Stickers: preset=golden border=light merge=true');
    await send('m', 'Stickers: preset=golden border=light merge=false');
  } else if (demo === 'wall-of-screens') {
    checkAction('Surface');
    checkAction('Orbit L');
    checkAction('Orbit R');
    checkAction('Reset');
    await send('s', 'Wall3D: surface=plane panels=7 yaw=0.00');
    await send('l', 'Wall3D: surface=plane panels=7 yaw=0.18');
    await send('r', 'Wall3D: surface=cylinder panels=7 yaw=0.00');
  }

  bubbletea_write(quit.keys[quit.preferred].key);
  const runResult = await running;
  assert.equal(exitCode ?? runResult ?? go.exitCode, 0);
  assert.equal(globalThis.bubbletea_exited, true, 'exit published to adapter');
  console.log(`${demo}: WASM startup, OSC 7501 actions, resize, state transitions, and clean exit passed.`);
} finally {
  clearTimeout(timeout);
}
process.exit(0);
