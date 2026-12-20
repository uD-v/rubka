// Reusable log viewer: toolbar (live/priority/since/grep), virtual-ish list, live WebSocket.
import { h, clear, icon, ibtn, time, debounce, toast } from './ui.js';
import { get, q, wsURL } from './api.js';

const PRIO = ['EMERG', 'ALERT', 'CRIT', 'ERROR', 'WARN', 'NOTICE', 'INFO', 'DEBUG'];
const MAX = 3000;

export function logView({ unit = '', priority = '', since = '', grep = '', showUnit = false, units = null } = {}) {
  const opts = { unit, priority, since, grep };
  let live = true;
  let ws = null;
  let atBottom = true;
  let count = 0;
  let errs = 0;
  let warns = 0;

  const list = h('div.lines');
  const liveBadge = h('button.badge.live', { type: 'button', style: { border: 0, cursor: 'pointer' }, onclick: () => setLive(!live) }, 'LIVE · follow');
  const prio = h('select.mini-select', { onchange: () => { opts.priority = prio.value; restart(); } },
    h('option', { value: '' }, 'priority: all'),
    [['err', 'errors'], ['warning', 'warnings+'], ['notice', 'notice+'], ['info', 'info+']].map(([v, l]) => h('option', { value: v, selected: v === priority }, l)));
  const sinceSel = h('select.mini-select', { onchange: () => { opts.since = sinceSel.value; restart(); } },
    [['', 'since: last 300'], ['-15m', '15 min'], ['-1h', '1 hour'], ['-6h', '6 hours'], ['-24h', '24 hours'], ['today', 'today'], ['-7d', '7 days']].map(([v, l]) => h('option', { value: v, selected: v === since }, l)));
  const grepIn = h('input.mini-input', { placeholder: 'grep…', value: grep, spellcheck: false, autocapitalize: 'off',
    oninput: debounce(() => { opts.grep = grepIn.value.trim(); restart(); }, 450) });
  let unitSel = null;
  if (units) {
    unitSel = h('select.mini-select', { onchange: () => { opts.unit = unitSel.value; restart(); } }, h('option', { value: '' }, 'all units'));
    units.then((us) => us.forEach((u) => unitSel.append(h('option', { value: u.name, selected: u.name === unit }, u.name)))).catch(() => {});
  }
  const counter = h('span.mono-s.dim');
  const status = h('span');
  const cmd = h('span.truncate');
  const jump = h('button.btn.secondary.jump.hidden', { type: 'button', onclick: () => { list.scrollTop = list.scrollHeight; } }, icon('chevron'), 'Jump to latest');

  const el = h('div.card.logbox',
    h('div.toolbar', liveBadge, unitSel, prio, sinceSel, grepIn, h('span.grow'), counter,
      ibtn('download', 'Download visible lines', download),
      ibtn('trash', 'Clear view', () => { clear(list); count = 0; errs = 0; warns = 0; paintCount(); })),
    list,
    jump,
    h('div.statusbar', cmd, h('span.grow'), status));

  list.addEventListener('scroll', () => {
    atBottom = list.scrollHeight - list.scrollTop - list.clientHeight < 40;
    jump.classList.toggle('hidden', atBottom);
  });

  function row(e) {
    const p = Math.min(7, Math.max(0, e.priority));
    if (p <= 3) errs++; else if (p === 4) warns++;
    return h('div.l' + (p <= 3 ? '.e' : ''),
      h('span.t', time(e.time) + '  '),
      h('span.p.p' + p, PRIO[p].slice(0, 5)),
      h('span.s', (showUnit || !opts.unit ? (e.unit || e.ident || '') : (e.ident || '')).replace(/\.service$/, '').slice(0, 18)),
      h('span.m', e.message));
  }

  function add(entries) {
    if (!entries.length) return;
    const frag = document.createDocumentFragment();
    for (const e of entries) frag.append(row(e));
    list.append(frag);
    count += entries.length;
    while (list.childElementCount > MAX) list.firstElementChild.remove();
    paintCount();
    if (atBottom) list.scrollTop = list.scrollHeight;
  }

  function paintCount() {
    counter.textContent = `${Math.min(count, MAX).toLocaleString()} lines`;
    clear(status, errs ? h('span.err', `● ${errs} errors`) : null, errs && warns ? '  ' : null, warns ? h('span.warn', `${warns} warnings`) : null,
      !errs && !warns ? h('span.dim', 'no errors in view') : null);
  }

  function paintCmd() {
    const parts = ['journalctl'];
    if (opts.unit) parts.push('-u ' + opts.unit.replace(/\.service$/, ''));
    if (opts.priority) parts.push('-p ' + opts.priority);
    if (opts.since) parts.push('--since ' + opts.since);
    if (opts.grep) parts.push('-g ' + JSON.stringify(opts.grep));
    if (live) parts.push('-f');
    cmd.textContent = '$ ' + parts.join(' ');
  }

  function stopWS() { if (ws) { ws.onclose = null; ws.close(); ws = null; } }

  async function restart() {
    stopWS();
    clear(list); count = 0; errs = 0; warns = 0; atBottom = true;
    paintCmd();
    if (live) {
      ws = new WebSocket(wsURL('/logs/stream' + q({ ...opts, n: 300 })));
      ws.onmessage = (ev) => {
        const d = JSON.parse(ev.data);
        if (Array.isArray(d)) add(d);
        else if (d.error) toast('Log stream error', 'err', d.error);
      };
      ws.onclose = () => { if (live) { liveBadge.className = 'badge paused'; liveBadge.textContent = 'reconnecting…'; setTimeout(() => live && restart(), 2500); } };
      ws.onopen = () => { liveBadge.className = 'badge live'; liveBadge.textContent = 'LIVE · follow'; };
    } else {
      try { add(await get('/logs' + q({ ...opts, n: 1000 }))); } catch (e) { toast('Failed to load logs', 'err', e.message); }
      paintCount();
    }
  }

  function setLive(on) {
    live = on;
    liveBadge.className = 'badge ' + (on ? 'live' : 'paused');
    liveBadge.textContent = on ? 'LIVE · follow' : 'PAUSED';
    restart();
  }

  function download() {
    const text = [...list.children].map((n) => n.textContent).join('\n');
    const a = h('a', { href: URL.createObjectURL(new Blob([text], { type: 'text/plain' })), download: (opts.unit || 'journal') + '.log' });
    a.click();
    setTimeout(() => URL.revokeObjectURL(a.href), 1000);
  }

  restart();
  return { el, destroy: () => { live = false; stopWS(); } };
}
