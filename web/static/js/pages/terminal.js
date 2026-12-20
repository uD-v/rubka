import { h, clear, icon, ibtn, btn, toast, loadScript, loadCSS, confirmBox, promptBox } from '../ui.js';
import { get, post, wsURL, q } from '../api.js';
import { page, parseHash } from '../app.js';

const THEME = {
  background: '#0A0C0B', foreground: '#E8ECE9', cursor: '#F5B84B', cursorAccent: '#0A0C0B', selectionBackground: 'rgba(245,184,75,0.3)',
  black: '#171B19', red: '#F87171', green: '#4ADE80', yellow: '#F5B84B', blue: '#7DB4FF', magenta: '#C4B5FD', cyan: '#67E8F9', white: '#E8ECE9',
  brightBlack: '#5C645F', brightRed: '#FCA5A5', brightGreen: '#86EFAC', brightYellow: '#FCD34D', brightBlue: '#A5C8FF', brightMagenta: '#DDD6FE', brightCyan: '#A5F3FC', brightWhite: '#FFFFFF',
};

// Keys for the touch key bar: [label, sequence | special]
const ROW1 = [['Esc', '\x1b'], ['Tab', '\t'], ['Ctrl', 'CTRL'], ['Alt', 'ALT'], ['↑', '\x1b[A'], ['↓', '\x1b[B'], ['←', '\x1b[D'], ['→', '\x1b[C']];
const ROW2 = [['^C', '\x03'], ['^D', '\x04'], ['^Z', '\x1a'], ['^R', '\x12'], ['|', '|'], ['/', '/'], ['-', '-'], ['~', '~']];
const ROW3 = [['Home', '\x1b[H'], ['End', '\x1b[F'], ['PgUp', '\x1b[5~'], ['PgDn', '\x1b[6~'], ['^L', '\x0c'], ['^A', '\x01'], ['^E', '\x05'], ['^W', '\x17']];

export function render(main) {
  const { params } = parseHash();
  let session = params.get('s') || localStorage.getItem('rubka.term') || 'web-1';
  let term = null, fit = null, ws = null, ro = null;
  let ctrl = 0, alt = 0; // 0 off, 1 once, 2 locked
  let fontSize = +(localStorage.getItem('rubka.font') || (document.body.classList.contains('touch') ? 12 : 13));
  let disposed = false;
  let reconnectTimer = null;

  const { content } = page(main, {
    title: 'Terminal',
    sub: 'tmux sessions survive disconnects — close the tab and come back later',
    actions: [btn('secondary', 'New session', 'plus', newSession)],
    fill: true,
    cls: 'term-page',
  });

  const stabs = h('div.stabs');
  const metaEl = h('span.mono-s.dim');
  const hostEl = h('div.xterm-host');
  const conn = h('span.row.mono-s.dim', h('span.dot.sm'), 'connecting…');
  const keybar = buildKeybar();
  const hints = h('div.hints',
    kb('Ctrl+C', 'SIGINT'), kb('Ctrl+Shift+C', 'copy'), kb('Ctrl+Shift+V', 'paste'), kb('Ctrl+Shift+F', 'font size'),
    h('span.grow'), conn);
  const card = h('div.card.term', { style: { flex: 1 } },
    h('div.stabs-wrap', { style: { display: 'flex', alignItems: 'center', background: 'var(--surface-2)', borderBottom: '1px solid var(--border)' } },
      stabs, h('span.grow'), h('div.row', { style: { padding: '0 8px', gap: '4px' } }, metaEl,
        ibtn('keyboard', 'Toggle key bar', () => document.body.classList.toggle('touch')),
        ibtn('x', 'Kill session', killSession))),
    hostEl, keybar, hints);
  clear(content, card);

  function kb(k, d) { return h('span.row', { style: { gap: '6px' } }, h('span.kbd', k), d); }

  function buildKeybar() {
    const hint = h('div.hint', h('span.label.accent', 'keys'), h('span.kh', 'Ctrl then a letter = Ctrl+letter · double-tap locks'), h('span.grow'),
      h('button.key', { type: 'button', style: { height: '28px', padding: '0 10px' }, onclick: () => setFont(fontSize - 1) }, 'A−'),
      h('button.key', { type: 'button', style: { height: '28px', padding: '0 10px' }, onclick: () => setFont(fontSize + 1) }, 'A+'),
      h('button.key', { type: 'button', style: { height: '28px', padding: '0 10px' }, onclick: () => paste() }, 'Paste'));
    const mkRow = (keys) => h('div.krow', keys.map(([label, seq]) => {
      const b = h('button.key', { type: 'button', 'data-k': seq });
      b.textContent = label;
      let last = 0;
      b.addEventListener('pointerdown', (e) => {
        e.preventDefault(); // keep focus on the terminal textarea (mobile keyboard stays up)
        if (seq === 'CTRL' || seq === 'ALT') {
          const now = Date.now();
          const cur = seq === 'CTRL' ? ctrl : alt;
          const next = now - last < 350 ? 2 : cur ? 0 : 1;
          last = now;
          if (seq === 'CTRL') ctrl = next; else alt = next;
          paintMods();
        } else {
          send(applyMods(seq));
        }
        term?.focus();
      });
      return b;
    }));
    const extra = mkRow(ROW3);
    extra.classList.add('hidden');
    const more = h('button.key', { type: 'button', style: { height: '28px', padding: '0 10px' }, onclick: () => extra.classList.toggle('hidden') }, '⋯');
    hint.append(more);
    return h('div.keybar', hint, mkRow(ROW1), mkRow(ROW2), extra);
  }

  function paintMods() {
    keybar.querySelectorAll('.key').forEach((k) => {
      const m = k.dataset.k === 'CTRL' ? ctrl : k.dataset.k === 'ALT' ? alt : 0;
      k.classList.toggle('on', m > 0);
      k.classList.toggle('lock', m === 2);
    });
  }

  // Apply sticky Ctrl / Alt to a single typed character.
  function applyMods(data) {
    let out = data;
    if (ctrl && data.length === 1) {
      const c = data.toUpperCase().charCodeAt(0);
      if (c >= 64 && c <= 95) out = String.fromCharCode(c - 64);
      else if (data === ' ') out = '\x00';
      else if (data === '?') out = '\x7f';
    }
    if (alt && out.length >= 1 && !out.startsWith('\x1b[')) out = '\x1b' + out;
    if (ctrl === 1) ctrl = 0;
    if (alt === 1) alt = 0;
    paintMods();
    return out;
  }

  function send(data) {
    if (ws && ws.readyState === 1) ws.send(JSON.stringify({ t: 'i', d: data }));
  }

  function setConn(state, text) {
    clear(conn, h('span.dot.sm', { style: { background: `var(--${state})` } }), text);
  }

  function setFont(n) {
    fontSize = Math.max(9, Math.min(22, n));
    localStorage.setItem('rubka.font', fontSize);
    if (term) { term.options.fontSize = fontSize; fitNow(); }
  }

  async function paste() {
    try { const t = await navigator.clipboard.readText(); if (t) send(t); } catch { toast('Clipboard access denied — long-press in the terminal to paste', 'err'); }
  }

  function fitNow() {
    if (!fit || !term) return;
    try { fit.fit(); } catch {}
    if (ws && ws.readyState === 1) ws.send(JSON.stringify({ t: 'r', c: term.cols, r: term.rows }));
    metaEl.textContent = `${term.cols}×${term.rows}`;
  }

  async function paintSessions() {
    let r = { sessions: [], tmux: false };
    try { r = await get('/terminal/sessions'); } catch {}
    const names = new Set(r.sessions.map((s) => s.name));
    names.add(session);
    clear(stabs, [...names].sort().map((n) => {
      const s = r.sessions.find((x) => x.name === n);
      return h('div.stab' + (n === session ? '.on' : ''), { onclick: () => switchTo(n), title: s ? `${s.windows} window(s), ${s.attached} attached` : 'new' },
        h('span.dot.sm', { style: { background: s ? 'var(--ok)' : 'var(--text-dim)' } }), n);
    }), r.tmux ? null : h('span.mono-s.warn', { style: { padding: '0 12px' } }, 'tmux not installed — sessions end on disconnect'));
  }

  function switchTo(n) {
    if (n === session) return;
    session = n;
    localStorage.setItem('rubka.term', n);
    history.replaceState(null, '', '#/terminal?s=' + encodeURIComponent(n));
    connect();
    paintSessions();
  }

  async function newSession() {
    const n = await promptBox({ title: 'New tmux session', label: 'Name (letters, digits, - and _)', value: 'web-' + (Math.floor(Math.random() * 90) + 10) });
    if (!n) return;
    if (!/^[A-Za-z0-9_-]{1,32}$/.test(n)) { toast('Invalid name', 'err'); return; }
    switchTo(n);
  }

  async function killSession() {
    if (!(await confirmBox({ title: `Kill session ${session}?`, text: 'All processes running inside this tmux session will be terminated.', ok: 'Kill', danger: true }))) return;
    try { await post(`/terminal/sessions/${encodeURIComponent(session)}/kill`); } catch (e) { toast('Kill failed', 'err', e.message); }
    session = 'web-1';
    localStorage.setItem('rubka.term', session);
    connect();
    paintSessions();
  }

  function connect() {
    clearTimeout(reconnectTimer);
    if (ws) { ws.onclose = null; ws.close(); }
    if (!term) return;
    term.reset();
    setConn('warn', 'connecting…');
    ws = new WebSocket(wsURL('/terminal' + q({ session, cols: term.cols, rows: term.rows })));
    ws.binaryType = 'arraybuffer';
    ws.onopen = () => { setConn('ok', 'connected · ' + session); fitNow(); term.focus(); };
    ws.onmessage = (ev) => {
      if (typeof ev.data === 'string') {
        try {
          const m = JSON.parse(ev.data);
          if (m.error) toast('Terminal error', 'err', m.error);
          if (m.exit) { setConn('text-dim', 'session ended'); term.write('\r\n\x1b[2m[session ended — press any key to reconnect]\x1b[0m\r\n'); }
        } catch {}
        return;
      }
      term.write(new Uint8Array(ev.data));
    };
    ws.onclose = () => {
      if (disposed) return;
      setConn('err', 'disconnected — reconnecting');
      reconnectTimer = setTimeout(() => { if (!disposed) { connect(); paintSessions(); } }, 2000);
    };
  }

  (async () => {
    loadCSS('vendor/xterm.css');
    await loadScript('vendor/xterm.js');
    await loadScript('vendor/addon-fit.js');
    if (disposed) return;
    await document.fonts.load(`${fontSize}px "Geist Mono"`).catch(() => {});
    term = new window.Terminal({
      fontFamily: '"Geist Mono", ui-monospace, Menlo, monospace',
      fontSize, lineHeight: 1.25, cursorBlink: true, cursorStyle: 'block', scrollback: 10000,
      allowProposedApi: true, theme: THEME, macOptionIsMeta: true, rightClickSelectsWord: true,
    });
    fit = new window.FitAddon.FitAddon();
    term.loadAddon(fit);
    term.open(hostEl);
    term.attachCustomKeyEventHandler((e) => {
      if (e.type !== 'keydown') return true;
      const mod = e.ctrlKey || e.metaKey;
      if (mod && e.shiftKey && (e.code === 'KeyC')) {
        const sel = term.getSelection();
        if (sel) navigator.clipboard?.writeText(sel).then(() => toast('Copied', 'ok')).catch(() => {});
        e.preventDefault();
        return false;
      }
      if (mod && e.shiftKey && e.code === 'KeyV') { paste(); e.preventDefault(); return false; }
      if (mod && e.shiftKey && e.code === 'KeyF') { setFont(fontSize >= 18 ? 12 : fontSize + 2); return false; }
      if (e.metaKey && e.code === 'KeyV') return false; // let the browser paste event through on macOS
      return true;
    });
    term.onData((d) => {
      if (ws && ws.readyState !== 1) { connect(); return; }
      send(ctrl || alt ? applyMods(d) : d);
    });
    term.onSelectionChange(() => {
      // on touch devices copy selections automatically
      if (document.body.classList.contains('touch')) {
        const s = term.getSelection();
        if (s) navigator.clipboard?.writeText(s).catch(() => {});
      }
    });
    fitNow();
    ro = new ResizeObserver(() => fitNow());
    ro.observe(hostEl);
    window.visualViewport?.addEventListener('resize', fitNow);
    connect();
    paintSessions();
  })().catch((e) => toast('Failed to start terminal', 'err', e.message));

  const sessIv = setInterval(paintSessions, 15000);
  return () => {
    disposed = true;
    clearInterval(sessIv);
    clearTimeout(reconnectTimer);
    window.visualViewport?.removeEventListener('resize', fitNow);
    ro?.disconnect();
    if (ws) { ws.onclose = null; ws.close(); }
    term?.dispose();
  };
}
