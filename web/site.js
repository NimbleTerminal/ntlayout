import { BoobaTerminal, installActionBar, installRendererHud, parseRendererFromURL } from './booba/booba.js';

const demos = {
  'trading-dashboard': 'Trading Dashboard (CSS Grid)',
  'wall-of-screens': '3D Wall of Screens (Spatial)',
  'nebula-editor-shell': 'Nebula Studio Shell',
  'stickers-parity': 'Stickers Ratio Grid (Flexbox)',
};

const help = {
  'trading-dashboard': 'Press t (Tick) to stream market ticks · w: cycle $sidebar (24ch/32ch/18ch) · b: rounded/light/heavy borders · m: toggle junction merging · q: quit.',
  'wall-of-screens': 'Press s (Surface) to switch Cylinder / Plane / Billboard · h/l: orbit 3D camera · j/k: tilt elevation · r: reset · q: quit.',
  'nebula-editor-shell': 'Drag the │ splitter (or press [ / ]) to resize $right-pane · b: A/B output split · d: toggle params dock · r: reset · q: quit.',
  'stickers-parity': 'Press p (Ratios) to switch Flexbox ratio presets · b: rounded/light/heavy borders · m: toggle ┬┼┴ border collapsing · q: quit.',
};

const params = new URLSearchParams(location.search);
const requested = params.get('demo');
const demo = Object.hasOwn(demos, requested) ? requested : 'trading-dashboard';
const title = demos[demo];

const status = document.querySelector('#status');
document.querySelector('#title').textContent = title;
document.title = `${title} · ntlayout`;

const restart = new URL(location.href);
restart.searchParams.set('demo', demo);
document.querySelector('#restart').href = restart.href;
document.querySelector('#source').href = `https://github.com/NimbleTerminal/ntlayout/tree/main/examples/${demo}`;

for (const link of document.querySelectorAll('[data-demo]')) {
  if (link.dataset.demo === demo) {
    link.setAttribute('aria-current', 'page');
  }
}
document.querySelector('#help').textContent = help[demo];

function failed(error) {
  status.dataset.error = '';
  status.textContent = `Could not run the demo: ${error.message}. Try Restart.`;
  console.error(error);
}

async function main() {
  const go = new Go();
  go.argv = [demo];

  const response = await fetch(`demos/${demo}.wasm`);
  if (!response.ok) {
    throw new Error(`Download failed (${response.status})`);
  }

  let instance;
  if (typeof WebAssembly.instantiateStreaming === 'function') {
    try {
      ({ instance } = await WebAssembly.instantiateStreaming(response.clone(), go.importObject));
    } catch {
      const bytes = await response.arrayBuffer();
      ({ instance } = await WebAssembly.instantiate(bytes, go.importObject));
    }
  } else {
    const bytes = await response.arrayBuffer();
    ({ instance } = await WebAssembly.instantiate(bytes, go.importObject));
  }

  const running = go.run(instance);
  running.then(() => {
    status.textContent = 'Session ended. Choose Restart or another example above to run again.';
  }, failed);

  const terminal = new BoobaTerminal('terminal', {
    renderer: parseRendererFromURL(),
    allowOSC7501Actions: true,
    theme: { background: '#0b0f19', foreground: '#e2e8f0' },
  });
  await terminal.init();

  terminal.attachCustomWheelEventHandler(event => {
    if (terminal.hasMouseTracking() && terminal.term?.inputHandler) {
      terminal.term.inputHandler.handleWheel(event);
      return true;
    }
    return false;
  });

  terminal.setActionKeyEncoder({
    canEncode: gesture => terminal.encodeKey(gesture) !== null,
    encode: gesture => terminal.encodeKey(gesture),
  });
  installActionBar(terminal.actions, {
    parent: document.querySelector('#controls'),
    openKeyboard: () => terminal.focus(),
    onLayout: () => terminal.fitAddon?.fit(),
  });
  terminal.onActionError = failed;
  window.addEventListener('pagehide', () => terminal.dispose(), { once: true });

  terminal.connectWasm();
  terminal.focus();

  installRendererHud(terminal.term, {
    parent: document.querySelector('.terminal-frame'),
    position: 'absolute',
    bindToggleHotkey: false,
  });

  status.textContent = 'Running 100% locally in your browser (pure Go js/wasm + Kitty/Unicode). No terminal server required.';
}

main().catch(failed);
