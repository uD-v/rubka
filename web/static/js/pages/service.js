import { h, clear, icon, ibtn, btn, badge, bytes, ago, dateTime, toast, menu, daysUntil } from '../ui.js';
import { get, post, put, q } from '../api.js';
import { page, go } from '../app.js';
import { logView } from '../logview.js';
import { createEditor } from '../editor.js';
import { unitAction } from './services.js';

export function render(main, { match }) {
  const name = decodeURIComponent(match[1]);
  let tab = 'logs';
  let destroyTab = null;
  let data = null;

  const actions = h('div.row');
  const { content, top } = page(main, {
    title: name,
    crumb: h('a', { href: '#/services' }, 'Services /'),
    sub: '…',
    actions: [actions],
    fill: true,
  });
  const facts = h('div.facts');
  const tabs = h('div.tabs');
  const body = h('div.col', { style: { flex: 1, minHeight: 0, gap: '12px' } });
  clear(content, facts, tabs, body);

  function paintHead() {
    const u = data.unit;
    const up = ['active', 'reloading', 'activating'].includes(u.active_state);
    top.querySelector('.sub').textContent = u.fragment_path || '';
    const more = ibtn('more', 'More', (e) => menu(e.currentTarget, [
      u.unit_file_state === 'enabled' ? ['Disable autostart', 'stop', () => unitAction(name, 'disable', load), 'danger'] : ['Enable autostart', 'play', () => unitAction(name, 'enable', load)],
      ['Reload (SIGHUP / ExecReload)', 'restart', () => unitAction(name, 'reload', load)],
      u.active_state === 'failed' ? ['Reset failed state', 'restart', () => unitAction(name, 'reset-failed', load)] : null,
      ['daemon-reload', 'restart', async () => { try { await post('/daemon-reload'); toast('systemd reloaded', 'ok'); } catch (e) { toast('Failed', 'err', e.message); } }],
    ]));
    clear(actions,
      u.fragment_path ? btn('ghost', 'Edit unit', 'edit', () => { tab = 'unit'; paintTabs(); }) : null,
      up ? btn('danger', 'Stop', 'stop', () => unitAction(name, 'stop', load)) : btn('secondary', 'Start', 'play', () => unitAction(name, 'start', load)),
      btn('primary', 'Restart', 'restart', () => unitAction(name, 'restart', load)),
      h('div', more));
    const site = data.sites?.[0];
    const fact = (label, value, sub, cls = '') => h('div.card.fact', h('span.label', label), value, h('span.mono-s.muted.truncate', sub));
    clear(facts,
      fact('Status', badge(u.active_state), up ? 'since ' + dateTime(u.active_since) + ' · ' + ago(u.active_since) : (u.result && u.result !== 'success' ? 'result: ' + u.result : u.sub_state)),
      fact('Main PID', h('span.title', u.main_pid ? String(u.main_pid) : '—'), u.exec_start || '—'),
      fact('Memory', h('span.title', u.memory_bytes ? bytes(u.memory_bytes) : '—'), u.user ? 'user ' + u.user : 'user root'),
      fact('Autostart', h('span.title', u.unit_file_state || '—'), u.working_dir || 'no WorkingDirectory'),
      fact('Route', site ? h('a.mono-m.info.truncate', { href: '#/domains?d=' + encodeURIComponent(site.domain) }, site.domain) : h('span.title', u.ports?.length ? ':' + u.ports.join(' :') : '—'),
        site ? (site.ssl ? 'https' : 'http') + ' → :' + (site.upstreams.find((x) => x.unit === name)?.port || '') : u.ports?.length ? 'listening, no domain' : 'not listening'));
  }

  function paintTabs() {
    clear(tabs, [['logs', 'Logs'], ['unit', 'Unit file'], ['status', 'Status'], ['route', 'Route']].map(([k, l]) =>
      h('button' + (tab === k ? '.on' : ''), { type: 'button', onclick: () => { tab = k; paintTabs(); } }, l)));
    if (destroyTab) { destroyTab(); destroyTab = null; }
    clear(body);
    if (tab === 'logs') {
      const v = logView({ unit: name });
      body.append(v.el);
      destroyTab = v.destroy;
    } else if (tab === 'unit') {
      unitTab();
    } else if (tab === 'status') {
      body.append(h('div.card', { style: { flex: 1, minHeight: 0, display: 'flex' } }, h('pre.out', { style: { flex: 1 } }, data.status || '')));
    } else if (tab === 'route') {
      routeTab();
    }
  }

  async function unitTab() {
    const path = data.unit.fragment_path;
    if (!path) { body.append(h('div.empty', 'This unit has no file on disk.')); return; }
    const files = [path, ...(data.dropins || [])];
    let current = path;
    let cm = null;
    let file = null;
    const host = h('div.cm-wrap');
    const st = h('span.grow');
    const save = btn('primary', 'Save, reload & restart', 'save', () => doSave(true));
    const saveOnly = btn('secondary', 'Save', 'save', () => doSave(false));
    const pick = h('select.mini-select', { onchange: () => open(pick.value) }, files.map((f) => h('option', { value: f }, f)));
    const card = h('div.card.editor', { style: { flex: 1, minHeight: 0 } },
      h('div.toolbar', pick, h('span.grow'), h('a.btn', { href: '#/files?path=' + encodeURIComponent(path) }, h('span.lbl', 'Open in Files'), icon('arrow'))),
      host,
      h('div.statusbar', st, saveOnly, save));
    body.append(card);
    async function open(p) {
      current = p;
      try { file = await get('/files/content' + q({ path: p })); } catch (e) { toast('Cannot read ' + p, 'err', e.message); return; }
      clear(host);
      cm = await createEditor(host, { value: file.content, language: 'systemd', onSave: () => doSave(false) });
      st.textContent = `${p} · ${file.owner}:${file.group} · ${file.mode}`;
    }
    async function doSave(apply) {
      if (!cm) return;
      try {
        const r = await put('/files/content' + q({ path: current }), { content: cm.getValue(), mtime: file.mtime });
        file.mtime = r.entry.mtime;
        const c = r.checks?.[0];
        if (c && !c.ok) toast('Saved, but verify reported problems', 'err', c.output);
        else toast('Saved' + (r.backup ? ' · backup kept' : ''), 'ok');
        if (apply) {
          await post('/daemon-reload');
          await post(`/services/${encodeURIComponent(name)}/restart`);
          toast(name + ' restarted', 'ok');
          load();
        }
      } catch (e) {
        toast('Save failed', 'err', e.status === 409 ? 'The file changed on disk. Reload the page to see the new version.' : (e.body?.output || e.message));
      }
    }
    open(path);
    destroyTab = () => {};
  }

  function routeTab() {
    const sites = data.sites || [];
    if (!sites.length) {
      body.append(h('div.card.card-b.muted', data.unit.ports?.length
        ? `Listening on :${data.unit.ports.join(', :')} but no nginx server_name points to it.`
        : 'This service does not listen on a TCP port that nginx proxies to.'));
      return;
    }
    for (const s of sites) {
      const up = s.upstreams.find((x) => x.unit === name) || s.upstreams[0] || {};
      const days = daysUntil(s.cert_until);
      const node = (label, ic, val, sub, cls = '') => h('div.node' + cls, h('div.row', icon(ic), h('span.label', label)), h('span.mono-m.truncate', val), h('span.mono-s.muted.truncate', sub));
      body.append(h('div.card.card-b.col', { style: { gap: '16px' } },
        h('div.row', h('span.label', 'Route'), h('span.mono-m.info', s.domain), h('span.grow'), days != null ? h('span.mono-s.' + (days < 14 ? 'warn' : 'muted'), `SSL ${days}d · ${s.cert_issuer || ''}`) : null),
        h('div.flow',
          node('Nginx', 'server', (s.listen || []).join(' · ') || '—', s.file.replace('/etc/nginx/', '')), h('span.arr', icon('arrow')),
          node('Upstream', 'arrow', up.host ? `${up.host}:${up.port}` : up.socket || '—', up.target || ''), h('span.arr', icon('arrow')),
          node('Process', 'terminal', up.pid ? 'pid ' + up.pid : '—', data.unit.exec_start || ''), h('span.arr', icon('arrow')),
          node('Service', 'services', name, data.unit.active_state, '.hl'))));
    }
  }

  async function load() {
    try {
      data = await get('/services/' + encodeURIComponent(name));
    } catch (e) {
      if (e.status === 404) { clear(content, h('div.empty', 'Unit not found. ', h('a.accent', { href: '#/services' }, 'Back to services'))); }
      return;
    }
    const first = !facts.childElementCount;
    paintHead();
    if (first) paintTabs();
  }

  load();
  const iv = setInterval(() => { if (data) get('/services/' + encodeURIComponent(name)).then((d) => { data = d; paintHead(); }).catch(() => {}); }, 8000);
  return () => { clearInterval(iv); destroyTab && destroyTab(); };
}
