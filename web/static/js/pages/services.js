import { h, clear, icon, ibtn, btn, badge, bytes, ago, toast, confirmBox, menu } from '../ui.js';
import { get, post, q } from '../api.js';
import { page, setCounts, go, parseHash } from '../app.js';

export async function unitAction(name, action, after) {
  const risky = action === 'stop' || action === 'disable';
  if (risky && !(await confirmBox({ title: `${action} ${name}?`, text: action === 'disable' ? 'The unit will be stopped and will not start on boot.' : 'The service will stop until you start it again.', ok: action, danger: true }))) return;
  try {
    await post(`/services/${encodeURIComponent(name)}/${action}`);
    toast(`${name}: ${action} done`, 'ok');
  } catch (e) {
    toast(`${name}: ${action} failed`, 'err', e.body?.output || e.message);
  }
  after && after();
}

function isUp(u) { return ['active', 'reloading', 'activating'].includes(u.active_state); }

// Compact row used on the dashboard; full=false renders the table row.
export function serviceRow(u, reload, compact = false) {
  const up = isUp(u);
  const href = '#/services/' + encodeURIComponent(u.name);
  const meta = (u.domains?.[0] || (u.ports?.length ? ':' + u.ports.join(', :') : '') || u.description || '').trim();
  if (compact) {
    return h('div.srow' + (u.active_state === 'failed' ? '.failed' : ''),
      h('div.nm.grow', h('a.title.truncate', { href }, u.name), h('span.mono-s.dim.truncate', meta || '—')),
      badge(u.active_state),
      h('span.mono-s.muted', { style: { width: '110px', textAlign: 'right' }, class: 'hide-sm' }, up ? `${u.memory_bytes ? bytes(u.memory_bytes, 0) : '—'}` : '—'),
      up ? ibtn('restart', 'Restart', () => unitAction(u.name, 'restart', reload)) : ibtn('play', 'Start', () => unitAction(u.name, 'start', reload), 'ok'));
  }
  const more = ibtn('more', 'More', (e) => menu(e.currentTarget, [
    ['Open', 'arrow', () => go(href)],
    ['Edit unit file', 'edit', () => go('#/files?path=' + encodeURIComponent(u.fragment_path))],
    u.unit_file_state === 'enabled' ? ['Disable (stop + no autostart)', 'stop', () => unitAction(u.name, 'disable', reload), 'danger'] : ['Enable (start + autostart)', 'play', () => unitAction(u.name, 'enable', reload)],
    u.active_state === 'failed' ? ['Reset failed state', 'restart', () => unitAction(u.name, 'reset-failed', reload)] : null,
  ]));
  return h('div.trow.svc-grid' + (u.active_state === 'failed' ? '.failed' : ''),
    h('div.c-name.nm', { style: { display: 'flex', flexDirection: 'column', gap: '2px', minWidth: 0 } },
      h('a.title.truncate', { href }, u.name),
      h('span.small.muted.truncate', u.description || u.exec_start || '')),
    h('div.c-status', badge(u.active_state)),
    h('span.c-port.mono-s.muted.truncate', u.ports?.length ? ':' + u.ports.join(' :') : '—'),
    h('span.c-dom.mono-s.truncate.' + (u.domains?.length ? 'info' : 'dim'), u.domains?.length ? u.domains.join(', ') : '—'),
    h('span.c-cpu.mono-s.muted', up && u.cpu_nanos ? (u.cpu_nanos / 1e9 / 60).toFixed(0) + 'm' : '—'),
    h('span.c-mem.mono-s.muted', up && u.memory_bytes ? bytes(u.memory_bytes, 0) : '—'),
    h('span.c-up.mono-s.muted', up ? ago(u.active_since) : u.next_run && new Date(u.next_run).getFullYear() > 2000 ? 'next ' + new Date(u.next_run).toLocaleTimeString([], { hour: '2-digit', minute: '2-digit' }) : '—'),
    h('div.c-act.cell-actions',
      up ? ibtn('restart', 'Restart', () => unitAction(u.name, 'restart', reload)) : ibtn('play', 'Start', () => unitAction(u.name, 'start', reload), 'ok'),
      up ? ibtn('stop', 'Stop', () => unitAction(u.name, 'stop', reload), 'err') : null,
      ibtn('logs', 'Logs', () => go(href)),
      h('div', more)));
}

export function render(main) {
  const { params } = parseHash();
  let filter = params.get('f') || 'all';
  let showAll = params.get('all') === '1';
  let query = '';
  let units = [];
  let hidden = 0;

  const { content } = page(main, {
    title: 'Services',
    sub: 'Units from /etc/systemd/system · vendor units hidden',
    actions: [
      btn('secondary', 'daemon-reload', 'restart', async () => {
        try { await post('/daemon-reload'); toast('systemd reloaded', 'ok'); load(); } catch (e) { toast('daemon-reload failed', 'err', e.message); }
      }),
      btn('primary', 'New unit', 'plus', newUnit),
    ],
  });

  const seg = h('div.seg');
  const sw = h('label.switch', { onclick: () => { showAll = !showAll; sw.classList.toggle('on', !showAll); load(); } }, h('i'), h('span.swl'));
  const search = h('input', { placeholder: 'Filter…', oninput: (e) => { query = e.target.value.toLowerCase(); paint(); } });
  const table = h('div.card');
  const foot = h('div.small.dim');
  clear(content,
    h('div.row', { style: { flexWrap: 'wrap', gap: '12px' } }, seg, h('div.search', { style: { width: '220px' } }, icon('search'), search), h('span.grow'), sw),
    table, foot);
  sw.classList.toggle('on', !showAll);

  function paint() {
    const counts = { all: units.length, running: 0, failed: 0, inactive: 0 };
    for (const u of units) {
      if (u.active_state === 'failed') counts.failed++;
      else if (isUp(u)) counts.running++;
      else counts.inactive++;
    }
    clear(seg, [['all', 'All'], ['running', 'Running'], ['failed', 'Failed'], ['inactive', 'Inactive']].map(([k, l]) =>
      h('button' + (filter === k ? '.on' : ''), { type: 'button', onclick: () => { filter = k; paint(); } }, l, h('span.n', String(counts[k])))));
    sw.querySelector('.swl').textContent = `Hide system units (${hidden})`;
    const list = units.filter((u) => {
      if (filter === 'running' && !isUp(u)) return false;
      if (filter === 'failed' && u.active_state !== 'failed') return false;
      if (filter === 'inactive' && (isUp(u) || u.active_state === 'failed')) return false;
      if (query && !(u.name + ' ' + u.description + ' ' + (u.domains || []).join(' ')).toLowerCase().includes(query)) return false;
      return true;
    });
    clear(table,
      h('div.thead.svc-grid', ['Unit', 'Status', 'Port', 'Domain', 'CPU', 'Memory', 'Uptime'].map((t, i) =>
        h('span.label', { class: ['c-name', 'c-status', 'c-port', 'c-dom', 'c-cpu', 'c-mem', 'c-up'][i] }, t)), h('span.label.c-act', { style: { textAlign: 'right' } }, 'Actions')),
      list.length ? list.map((u) => serviceRow(u, load)) : h('div.empty', units.length ? 'Nothing matches.' : 'No custom units in /etc/systemd/system yet. Create one with “New unit”.'));
    foot.textContent = `${units.length} units` + (showAll ? '' : ` · ${hidden} vendor units hidden`) + ' · auto-refresh 10s';
  }

  async function load() {
    try {
      const r = await get('/services' + q({ all: showAll ? 1 : '' }));
      units = r.units || [];
      hidden = r.hidden || 0;
      if (!showAll) setCounts({ custom: units.length, failed: units.filter((u) => u.active_state === 'failed').length });
      paint();
    } catch (e) {
      if (e.status !== 401) clear(table, h('div.empty.err', e.message));
    }
  }

  async function newUnit() {
    const { promptBox } = await import('../ui.js');
    let name = await promptBox({ title: 'New systemd unit', label: 'Unit name', value: 'myapp.service' });
    if (!name) return;
    if (!/\.(service|timer)$/.test(name)) name += '.service';
    const path = '/etc/systemd/system/' + name;
    const tpl = `[Unit]
Description=${name.replace(/\.service$/, '')}
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
User=root
WorkingDirectory=/opt/${name.replace(/\.service$/, '')}
ExecStart=/usr/bin/python3 main.py
Restart=on-failure
RestartSec=3
EnvironmentFile=-/opt/${name.replace(/\.service$/, '')}/.env

[Install]
WantedBy=multi-user.target
`;
    sessionStorage.setItem('rubka.newfile', JSON.stringify({ path, content: tpl }));
    go('#/files?path=' + encodeURIComponent(path) + '&new=1');
  }

  load();
  const iv = setInterval(load, 10000);
  return () => clearInterval(iv);
}
