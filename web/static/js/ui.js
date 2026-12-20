// Small DOM + formatting helpers shared by all pages.

export function h(tag, attrs, ...children) {
  const [name, ...classes] = tag.split('.');
  const el = document.createElement(name || 'div');
  if (classes.length) el.className = classes.join(' ');
  if (attrs && (typeof attrs !== 'object' || attrs instanceof Node || Array.isArray(attrs))) {
    children.unshift(attrs);
    attrs = null;
  }
  for (const [k, v] of Object.entries(attrs || {})) {
    if (v == null || v === false) continue;
    if (k === 'class') el.className += (el.className ? ' ' : '') + v;
    else if (k === 'style' && typeof v === 'object') Object.assign(el.style, v);
    else if (k.startsWith('on')) el.addEventListener(k.slice(2).toLowerCase(), v);
    else if (k === 'html') el.innerHTML = v;
    else if (k in el && k !== 'list' && k !== 'type') el[k] = v;
    else el.setAttribute(k, v === true ? '' : v);
  }
  append(el, children);
  return el;
}

function append(el, children) {
  for (const c of children.flat(Infinity)) {
    if (c == null || c === false) continue;
    el.append(c instanceof Node ? c : document.createTextNode(String(c)));
  }
}

export function clear(el, ...children) {
  el.replaceChildren();
  append(el, children);
  return el;
}

// Lucide-style icons (same set as the Figma file).
const P = {
  dashboard: '<rect x="3" y="3" width="7" height="9" rx="1"/><rect x="14" y="3" width="7" height="5" rx="1"/><rect x="14" y="12" width="7" height="9" rx="1"/><rect x="3" y="16" width="7" height="5" rx="1"/>',
  services: '<rect x="2" y="2" width="20" height="8" rx="2"/><rect x="2" y="14" width="20" height="8" rx="2"/><path d="M6 6h.01M6 18h.01"/>',
  logs: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/><path d="M16 13H8M16 17H8M10 9H8"/>',
  folder: '<path d="M20 20a2 2 0 0 0 2-2V8a2 2 0 0 0-2-2h-7.9a2 2 0 0 1-1.69-.9L9.6 3.9A2 2 0 0 0 7.93 3H4a2 2 0 0 0-2 2v13a2 2 0 0 0 2 2Z"/>',
  globe: '<circle cx="12" cy="12" r="10"/><path d="M12 2a14.5 14.5 0 0 0 0 20 14.5 14.5 0 0 0 0-20"/><path d="M2 12h20"/>',
  terminal: '<path d="M4 17l6-6-6-6"/><path d="M12 19h8"/>',
  restart: '<path d="M21 12a9 9 0 1 1-9-9c2.52 0 4.93 1 6.74 2.74L21 8"/><path d="M21 3v5h-5"/>',
  stop: '<rect x="6" y="6" width="12" height="12" rx="1.5"/>',
  play: '<path d="M6 3l14 9-14 9V3z"/>',
  edit: '<path d="M21.174 6.812a1 1 0 0 0-3.986-3.987L3.842 16.174a2 2 0 0 0-.5.83l-1.321 4.352a.5.5 0 0 0 .623.622l4.353-1.32a2 2 0 0 0 .83-.497z"/>',
  search: '<circle cx="11" cy="11" r="8"/><path d="M21 21l-4.3-4.3"/>',
  chevron: '<path d="M6 9l6 6 6-6"/>',
  chevronRight: '<path d="M9 18l6-6-6-6"/>',
  back: '<path d="M19 12H5"/><path d="M12 19l-7-7 7-7"/>',
  more: '<circle cx="12" cy="12" r="1"/><circle cx="19" cy="12" r="1"/><circle cx="5" cy="12" r="1"/>',
  file: '<path d="M15 2H6a2 2 0 0 0-2 2v16a2 2 0 0 0 2 2h12a2 2 0 0 0 2-2V7Z"/><path d="M14 2v4a2 2 0 0 0 2 2h4"/>',
  arrow: '<path d="M5 12h14"/><path d="M12 5l7 7-7 7"/>',
  menu: '<path d="M4 6h16M4 12h16M4 18h16"/>',
  save: '<path d="M15.2 3a2 2 0 0 1 1.4.6l3.8 3.8a2 2 0 0 1 .6 1.4V19a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2z"/><path d="M17 21v-7a1 1 0 0 0-1-1H8a1 1 0 0 0-1 1v7"/><path d="M7 3v4a1 1 0 0 0 1 1h7"/>',
  server: '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M6 8h.01M10 8h.01M2 12h20"/>',
  plus: '<path d="M12 5v14M5 12h14"/>',
  lock: '<rect x="3" y="11" width="18" height="11" rx="2"/><path d="M7 11V7a5 5 0 0 1 10 0v4"/>',
  x: '<path d="M18 6 6 18M6 6l12 12"/>',
  trash: '<path d="M3 6h18M19 6v14a2 2 0 0 1-2 2H7a2 2 0 0 1-2-2V6M8 6V4a2 2 0 0 1 2-2h4a2 2 0 0 1 2 2v2"/>',
  download: '<path d="M21 15v4a2 2 0 0 1-2 2H5a2 2 0 0 1-2-2v-4"/><path d="M7 10l5 5 5-5M12 15V3"/>',
  logout: '<path d="M9 21H5a2 2 0 0 1-2-2V5a2 2 0 0 1 2-2h4"/><path d="M16 17l5-5-5-5M21 12H9"/>',
  up: '<path d="M12 19V5M5 12l7-7 7 7"/>',
  link: '<path d="M10 13a5 5 0 0 0 7.54.54l3-3a5 5 0 0 0-7.07-7.07l-1.72 1.71"/><path d="M14 11a5 5 0 0 0-7.54-.54l-3 3a5 5 0 0 0 7.07 7.07l1.71-1.71"/>',
  pause: '<rect x="6" y="4" width="4" height="16" rx="1"/><rect x="14" y="4" width="4" height="16" rx="1"/>',
  keyboard: '<rect x="2" y="4" width="20" height="16" rx="2"/><path d="M6 8h.01M10 8h.01M14 8h.01M18 8h.01M8 12h.01M12 12h.01M16 12h.01M7 16h10"/>',
  shield: '<path d="M20 13c0 5-3.5 7.5-7.66 8.95a1 1 0 0 1-.67-.01C7.5 20.5 4 18 4 13V6a1 1 0 0 1 1-1c2 0 4.5-1.2 6.24-2.72a1.17 1.17 0 0 1 1.52 0C14.51 3.81 17 5 19 5a1 1 0 0 1 1 1z"/>',
};

export function icon(name, cls = '') {
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', '0 0 24 24');
  s.setAttribute('class', 'i ' + cls);
  s.innerHTML = P[name] || '';
  return s;
}

export function btn(variant, label, iconName, onClick, extra = {}) {
  return h('button.btn.' + variant, { type: 'button', onclick: onClick, ...extra },
    iconName ? icon(iconName) : null, label ? h('span.lbl', label) : null);
}

export function ibtn(iconName, title, onClick, cls = '') {
  return h('button.ibtn' + (cls ? '.' + cls : ''), { type: 'button', title, 'aria-label': title, onclick: onClick }, icon(iconName));
}

export function badge(state) {
  const map = { active: 'running', reloading: 'running', activating: 'activating', deactivating: 'activating', failed: 'failed' };
  const cls = map[state] || 'stopped';
  const label = { active: 'running', failed: 'failed', activating: 'starting', deactivating: 'stopping', reloading: 'reloading' }[state] || (state || 'inactive');
  return h('span.badge.' + cls, label);
}

// ---- formatting ----

export function bytes(n, digits = 1) {
  if (!n && n !== 0) return '—';
  const u = ['B', 'KB', 'MB', 'GB', 'TB'];
  let i = 0;
  while (n >= 1024 && i < u.length - 1) { n /= 1024; i++; }
  return (i === 0 ? Math.round(n) : n.toFixed(n >= 100 ? 0 : digits)) + ' ' + u[i];
}

export function rate(bps) {
  return bytes(bps, 1).replace(' ', '\u202f') + '/s';
}

export function ago(date) {
  if (!date) return '—';
  const t = typeof date === 'number' ? date * 1000 : new Date(date).getTime();
  if (!t || t < 0 || new Date(t).getFullYear() < 2000) return '—';
  return dur((Date.now() - t) / 1000);
}

export function dur(s) {
  s = Math.max(0, Math.floor(s));
  const d = Math.floor(s / 86400), hh = Math.floor((s % 86400) / 3600), m = Math.floor((s % 3600) / 60);
  if (d) return `${d}d ${hh}h`;
  if (hh) return `${hh}h ${m}m`;
  if (m) return `${m}m`;
  return `${s}s`;
}

export function daysUntil(date) {
  if (!date) return null;
  const t = new Date(date).getTime();
  if (!t || new Date(t).getFullYear() < 2000) return null;
  return Math.floor((t - Date.now()) / 86400000);
}

export function time(d) {
  const x = new Date(d);
  return x.toLocaleTimeString([], { hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
}

export function dateTime(d) {
  const x = new Date(d);
  return x.toLocaleString([], { month: 'short', day: 'numeric', hour: '2-digit', minute: '2-digit', hour12: false });
}

export function pct(a, b) { return b ? Math.min(100, Math.max(0, (a / b) * 100)) : 0; }

// ---- toasts / modals ----

export function toast(msg, kind = '', detail = '') {
  const box = document.getElementById('toasts');
  const el = h('div.toast' + (kind ? '.' + kind : ''),
    kind === 'err' ? icon('x', 'err') : kind === 'ok' ? h('span.dot', { style: { marginTop: '6px' } }) : null,
    h('div.grow', h('div', msg), detail ? h('pre', detail) : null));
  box.append(el);
  setTimeout(() => el.remove(), kind === 'err' ? 9000 : 3500);
  el.addEventListener('click', () => el.remove());
}

export function confirmBox({ title, text, ok = 'Confirm', danger = false }) {
  return new Promise((resolve) => {
    const close = (v) => { bd.remove(); document.removeEventListener('keydown', onKey); resolve(v); };
    const onKey = (e) => { if (e.key === 'Escape') close(false); if (e.key === 'Enter') close(true); };
    const bd = h('div.backdrop', { onclick: (e) => { if (e.target === bd) close(false); } },
      h('div.modal',
        h('div.h2', title),
        text ? h('div.muted', text) : null,
        h('div.acts', btn('ghost', 'Cancel', null, () => close(false)), btn(danger ? 'danger' : 'primary', ok, null, () => close(true)))));
    document.body.append(bd);
    document.addEventListener('keydown', onKey);
    bd.querySelector('.btn.' + (danger ? 'danger' : 'primary')).focus();
  });
}

export function promptBox({ title, label, value = '', ok = 'OK', mono = true }) {
  return new Promise((resolve) => {
    const input = h('input.input' + (mono ? '.mono' : ''), { value, spellcheck: false, autocapitalize: 'off', autocomplete: 'off' });
    const close = (v) => { bd.remove(); resolve(v); };
    const bd = h('div.backdrop', { onclick: (e) => { if (e.target === bd) close(null); } },
      h('form.modal', { onsubmit: (e) => { e.preventDefault(); close(input.value.trim() || null); } },
        h('div.h2', title),
        h('label.field', h('span', label), input),
        h('div.acts', btn('ghost', 'Cancel', null, () => close(null)), h('button.btn.primary', { type: 'submit' }, ok))));
    document.body.append(bd);
    input.focus();
    input.setSelectionRange(value.length, value.length);
  });
}

export function menu(anchor, items) {
  document.querySelectorAll('.menu').forEach((m) => m.remove());
  const m = h('div.menu', items.filter(Boolean).map(([label, ic, fn, cls]) =>
    h('button' + (cls ? '.' + cls : ''), { type: 'button', onclick: () => { m.remove(); fn(); } }, icon(ic), label)));
  anchor.parentElement.style.position = 'relative';
  anchor.parentElement.append(m);
  setTimeout(() => document.addEventListener('click', function off(e) {
    if (!m.contains(e.target)) { m.remove(); document.removeEventListener('click', off); }
  }), 0);
}

// Tiny SVG sparkline.
export function sparkline(values, max, color = 'var(--accent)') {
  const w = 200, hgt = 28;
  const s = document.createElementNS('http://www.w3.org/2000/svg', 'svg');
  s.setAttribute('viewBox', `0 0 ${w} ${hgt}`);
  s.setAttribute('preserveAspectRatio', 'none');
  s.setAttribute('class', 'spark');
  if (values.length < 2) return s;
  const m = max || Math.max(...values, 1);
  const pts = values.map((v, i) => [(i / (values.length - 1)) * w, hgt - 2 - (Math.min(v, m) / m) * (hgt - 4)]);
  const d = pts.map((p, i) => (i ? 'L' : 'M') + p[0].toFixed(1) + ' ' + p[1].toFixed(1)).join(' ');
  s.innerHTML = `<path d="${d} L${w} ${hgt} L0 ${hgt} Z" fill="${color}" opacity=".08"/><path d="${d}" fill="none" stroke="${color}" stroke-width="1.5" vector-effect="non-scaling-stroke"/>`;
  return s;
}

const loaded = {};
export function loadScript(src) {
  if (!loaded[src]) {
    loaded[src] = new Promise((res, rej) => {
      const s = document.createElement('script');
      s.src = src; s.onload = res; s.onerror = () => rej(new Error('failed to load ' + src));
      document.head.append(s);
    });
  }
  return loaded[src];
}

export function loadCSS(href) {
  if (document.querySelector(`link[href="${href}"]`)) return;
  document.head.append(h('link', { rel: 'stylesheet', href }));
}

export function debounce(fn, ms) {
  let t;
  return (...a) => { clearTimeout(t); t = setTimeout(() => fn(...a), ms); };
}
