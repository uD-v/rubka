// rubka SPA entry: routing, app shell and session state.
import { h, clear, icon, ibtn, menu, toast } from './ui.js';
import { get, post, setUnauthorizedHandler } from './api.js';
import { renderLogin } from './pages/login.js';

export const state = { me: null, summary: null };

const NAV = [
  ['Dashboard', 'dashboard', '#/', 'Home'],
  ['Services', 'services', '#/services', 'Services'],
  ['Logs', 'logs', '#/logs', 'Logs'],
  ['Files', 'folder', '#/files', 'Files'],
  ['Domains', 'globe', '#/domains'],
  ['Terminal', 'terminal', '#/terminal', 'Terminal'],
];

const ROUTES = [
  [/^\/$/, () => import('./pages/dashboard.js'), 'Dashboard'],
  [/^\/services$/, () => import('./pages/services.js'), 'Services'],
  [/^\/services\/(.+)$/, () => import('./pages/service.js'), 'Services'],
  [/^\/logs$/, () => import('./pages/logs.js'), 'Logs'],
  [/^\/files$/, () => import('./pages/files.js'), 'Files'],
  [/^\/domains$/, () => import('./pages/domains.js'), 'Domains'],
  [/^\/terminal$/, () => import('./pages/terminal.js'), 'Terminal'],
  [/^\/audit$/, () => import('./pages/audit.js'), ''],
];

let cleanup = null;
let shellEls = null;

if (matchMedia('(pointer: coarse)').matches) document.body.classList.add('touch');

setUnauthorizedHandler(() => {
  state.me = null;
  if (!location.hash.startsWith('#/login')) {
    const back = location.hash || '#/';
    location.hash = '#/login?next=' + encodeURIComponent(back);
  }
});

export function parseHash() {
  const raw = location.hash.slice(1) || '/';
  const [path, qs] = raw.split('?');
  return { path: decodeURIComponent(path) || '/', params: new URLSearchParams(qs || '') };
}

export function go(hash) {
  if (location.hash === hash) route(); else location.hash = hash;
}

function buildShell() {
  const counts = {};
  const navEls = NAV.map(([label, ic, href]) => {
    const c = h('span.count');
    counts[label] = c;
    return h('a.nav', { href, 'data-label': label, onclick: () => document.body.classList.remove('drawer') }, icon(ic, 'lg'), label, c);
  });
  const tabs = NAV.filter((n) => n[3]).map(([label, ic, href, short]) =>
    h('a', { href, 'data-label': label }, icon(ic, 'xl'), short));
  const userBtn = ibtn('more', 'Account', (e) => menu(e.currentTarget, [
    ['Audit log', 'shield', () => go('#/audit')],
    ['Sign out', 'logout', logout, 'danger'],
  ]));
  const sidebar = h('aside.sidebar',
    h('div.brand', h('div.logo', icon('terminal')), h('span.name', 'rubka'), h('span.grow'), h('span.mono-s.dim', state.me?.version || '')),
    h('div.server-pill', h('span.dot'), h('div.grow.col', h('span.title.truncate', state.me?.server_name || 'server'), h('span.mono-s.dim.truncate', state.me?.domain || location.host)), h('div', userBtn)),
    h('div.nav-sec.label', 'Manage'),
    navEls,
    h('div.host-info',
      h('div.small.muted', state.me?.user ? 'Signed in as ' + state.me.user : ''),
      h('div.credit', 'crafted by', h('a.mu', { href: 'https://mudev.agency', target: '_blank', rel: 'noopener' }, 'μDev'))));
  const main = h('main.main');
  const tabbar = h('nav.tabbar', tabs);
  const root = h('div.shell', sidebar, h('div.main', { style: { display: 'flex', flexDirection: 'column' } }, main, tabbar));
  return { root, main, navEls, tabs, counts };
}

// Page helper: standard top bar + content area.
export function page(main, { title, sub, crumb, actions = [], fill = false, cls = '' }) {
  const menuBtn = h('button.ibtn.menu-btn', { type: 'button', 'aria-label': 'Menu', onclick: toggleDrawer }, icon('menu', 'lg'));
  const top = h('header.topbar', menuBtn,
    h('div.t.grow.col',
      crumb ? h('div.crumb', crumb) : null,
      h('div.h2.truncate', title),
      sub ? h('div.sub.small.muted.truncate', sub) : null),
    actions);
  const content = h('section.content' + (fill ? '.fill' : '') + (cls ? '.' + cls : ''));
  clear(main, top, content);
  return { top, content };
}

function toggleDrawer() {
  const on = document.body.classList.toggle('drawer');
  if (on) {
    const bd = h('div.drawer-bd', { onclick: () => { document.body.classList.remove('drawer'); bd.remove(); } });
    document.body.append(bd);
    const obs = () => { if (!document.body.classList.contains('drawer')) { bd.remove(); window.removeEventListener('hashchange', obs); } };
    window.addEventListener('hashchange', () => { document.body.classList.remove('drawer'); bd.remove(); }, { once: true });
  }
}

async function logout() {
  try { await post('/logout'); } catch {}
  state.me = null;
  shellEls = null;
  location.hash = '#/login';
}

export function setCounts(summary) {
  if (!shellEls || !summary) return;
  state.summary = summary;
  const c = shellEls.counts.Services;
  c.textContent = summary.failed ? summary.failed + ' failed' : String(summary.custom ?? '');
  c.classList.toggle('bad', !!summary.failed);
}

async function route() {
  if (cleanup) { try { cleanup(); } catch {} cleanup = null; }
  const { path, params } = parseHash();
  const app = document.getElementById('app');

  if (path === '/login') {
    shellEls = null;
    cleanup = renderLogin(app, params);
    return;
  }
  if (!state.me) {
    try { state.me = await get('/me'); } catch { return; }
  }
  if (!shellEls) {
    shellEls = buildShell();
    clear(app, shellEls.root);
    get('/services').then((r) => {
      const u = r.units || [];
      setCounts({ custom: u.length, failed: u.filter((x) => x.active_state === 'failed').length });
    }).catch(() => {});
  }
  let match = null;
  for (const [re, loader, nav] of ROUTES) {
    const m = path.match(re);
    if (m) { match = { m, loader, nav }; break; }
  }
  for (const el of [...shellEls.navEls, ...shellEls.tabs]) {
    el.classList.toggle('active', match && el.dataset.label === match.nav);
    el.classList.toggle('on', match && el.dataset.label === match.nav);
  }
  if (!match) {
    page(shellEls.main, { title: 'Not found' }).content.append(h('div.empty', 'Nothing here. ', h('a.accent', { href: '#/' }, 'Go home')));
    return;
  }
  const token = (route.token = (route.token || 0) + 1);
  try {
    const mod = await match.loader();
    if (token !== route.token) return;
    cleanup = mod.render(shellEls.main, { match: match.m, params, state }) || null;
  } catch (e) {
    console.error(e);
    toast('Failed to open page', 'err', String(e.message || e));
  }
}

window.addEventListener('hashchange', route);
route();
