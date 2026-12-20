import { h, clear, icon, ibtn, btn, toast, daysUntil, menu } from '../ui.js';
import { get, post, q } from '../api.js';
import { page, parseHash, go } from '../app.js';

export function render(main) {
  const { params } = parseHash();
  let selected = params.get('d') || '';
  let rep = null;

  const { content } = page(main, {
    title: 'Domains',
    sub: 'Parsed from nginx -T · linked to services through listening ports',
    actions: [
      btn('secondary', 'Re-scan', 'restart', () => load(true)),
      btn('secondary', 'Test & reload nginx', 'play', reload),
      btn('primary', 'Add site', 'plus', addSite),
    ],
  });
  const routeBox = h('div');
  const table = h('div.card');
  const foot = h('div');
  clear(content, routeBox, table, foot);

  function sslCell(s) {
    const d = daysUntil(s.cert_until);
    if (!s.ssl) return h('span.mono-s.dim', 'no TLS');
    if (d == null) return h('span.mono-s.muted', 'TLS');
    return h('span.mono-s.' + (d < 7 ? 'err' : d < 21 ? 'warn' : 'muted'), { title: s.cert_issuer || '' }, (s.cert_issuer?.includes("Let's Encrypt") ? 'LE' : 'TLS') + ' · ' + d + 'd');
  }

  function targetOf(s) {
    const up = s.upstreams?.[0];
    if (up) return up.host ? `${up.host}:${up.port}` : up.socket ? 'unix:' + up.socket : up.target;
    if (s.redirect) return '→ ' + s.redirect.replace(/^30[12] /, '');
    return s.root ? 'static ' + s.root : 'static';
  }

  function paintRoute() {
    const s = rep.sites.find((x) => x.domain === selected) || rep.sites[0];
    if (!s) { clear(routeBox); return; }
    selected = s.domain;
    const up = s.upstreams?.[0] || {};
    const broken = s.status === 'broken';
    const node = (label, ic, val, sub, cls = '') => h('div.node' + cls,
      h('div.row', icon(ic, cls.includes('bad') ? 'err' : cls.includes('hl') ? 'accent' : ''), h('span.label', label)),
      h('span.mono-m.truncate', val), h('span.mono-s.muted.truncate', sub));
    const nodes = [
      node('Domain', 'globe', s.domain, s.aliases?.length ? '+ ' + s.aliases.join(', ') : 'server_name'),
      node('Nginx', 'server', (s.listen || []).slice(0, 2).join(' · ') || '—', s.file.replace('/etc/nginx/', '') + ':' + s.line),
    ];
    if (s.upstreams?.length) {
      nodes.push(node('Upstream', 'arrow', targetOf(s), (s.locations || []).filter((l) => l.proxy_pass).map((l) => l.path).join(', ') || 'proxy_pass', broken ? '.bad' : ''));
      nodes.push(node('Process', 'terminal', up.pid ? 'pid ' + up.pid : broken ? 'nothing listening' : '—', up.unit ? '' : broken ? 'start the app or fix the port' : '', broken ? '.bad' : ''));
      nodes.push(up.unit ? h('a.node.hl', { href: '#/services/' + encodeURIComponent(up.unit) }, h('div.row', icon('services', 'accent'), h('span.label', 'Service')), h('span.mono-m.truncate', up.unit), h('span.mono-s.muted', 'open service →'))
        : node('Service', 'services', '—', up.local ? 'not a systemd service' : 'remote upstream'));
    } else {
      nodes.push(node(s.redirect ? 'Redirect' : 'Static', s.redirect ? 'arrow' : 'folder', targetOf(s), ''));
    }
    const flow = h('div.flow');
    nodes.forEach((n, i) => { flow.append(n); if (i < nodes.length - 1) flow.append(h('span.arr', icon('arrow'))); });
    clear(routeBox, h('div.card.card-b.col', { style: { gap: '16px' } },
      h('div.row', h('span.label', 'Route'), h('span.mono-m.info', s.domain), h('span.grow'),
        broken ? h('span.badge.failed', 'broken') : s.status === 'ok' ? h('span.badge.running', 'healthy') : h('span.badge.stopped', s.status),
        h('a.btn', { href: '#/files?path=' + encodeURIComponent(s.file) }, icon('edit'), h('span.lbl', 'Edit config'))),
      flow));
  }

  function paintTable() {
    clear(table,
      h('div.thead.dom-grid', ['Domain', 'Listen', 'Upstream', 'Service', 'SSL', 'Config'].map((t) => h('span.label', t)), h('span')),
      rep.sites.length ? rep.sites.map((s) => {
        const up = s.upstreams?.[0] || {};
        const broken = s.status === 'broken';
        const r = h('div.trow.dom-grid' + (s.domain === selected ? '.sel' : '') + (broken ? '.failed' : ''), { style: { cursor: 'pointer' }, onclick: () => { selected = s.domain; history.replaceState(null, '', '#/domains?d=' + encodeURIComponent(s.domain)); paintRoute(); paintTable(); } },
          h('div.c-dom.row', { style: { minWidth: 0 } }, icon(broken ? 'globe' : s.ssl ? 'lock' : 'globe', broken ? 'err' : s.ssl ? 'ok' : 'dim'), h('span.mono-m.info.truncate', s.domain)),
          h('span.c-listen.mono-s.muted.truncate', (s.listen || []).join(' · ')),
          h('span.c-up.mono-s.truncate.' + (broken ? 'err' : 'muted'), targetOf(s)),
          h('span.c-svc.mono-s.truncate.' + (up.unit ? '' : broken ? 'err' : 'dim'), up.unit || (broken ? 'nothing listening' : '—')),
          h('div.c-ssl', sslCell(s)),
          h('span.c-cfg.mono-s.dim.truncate', s.file.replace('/etc/nginx/', '')),
          h('div.cell-actions', ibtn('edit', 'Edit config', (e) => { e.stopPropagation(); go('#/files?path=' + encodeURIComponent(s.file)); })));
        return r;
      }) : h('div.empty', rep.server === 'nginx' ? 'No server blocks with a server_name.' : 'nginx is not installed on this server.'));
    const soon = rep.sites.filter((s) => { const d = daysUntil(s.cert_until); return d != null && d < 14; });
    clear(foot, rep.error ? h('div.alert', rep.error) : null,
      soon.length ? h('div.card.card-b.row', icon('lock', 'warn'), h('span.small.muted.grow', `${soon.length} certificate(s) expire within 14 days: ${soon.map((s) => s.domain).join(', ')}. Run certbot renew from the terminal.`),
        btn('ghost', 'Open terminal', 'terminal', () => go('#/terminal'))) : null);
  }

  async function load(refresh = false) {
    try {
      rep = await get('/domains' + q({ refresh: refresh ? 1 : '' }));
      paintRoute();
      paintTable();
      if (refresh) toast('Re-scanned nginx config', 'ok');
    } catch (e) { if (e.status !== 401) clear(table, h('div.empty.err', e.message)); }
  }

  async function reload() {
    try { await post('/nginx/reload'); toast('nginx -t ok, reloaded', 'ok'); load(true); }
    catch (e) { toast('nginx reload failed', 'err', e.body?.output || e.message); }
  }

  function addSite() {
    const tpl = `server {
    listen 80;
    server_name example.com;

    location / {
        proxy_pass http://127.0.0.1:8080;
        proxy_http_version 1.1;
        proxy_set_header Host $host;
        proxy_set_header X-Real-IP $remote_addr;
        proxy_set_header X-Forwarded-For $proxy_add_x_forwarded_for;
        proxy_set_header X-Forwarded-Proto $scheme;
        proxy_set_header Upgrade $http_upgrade;
        proxy_set_header Connection "upgrade";
    }
}
# After saving: reload nginx, then get a certificate from the terminal:
#   certbot --nginx -d example.com
`;
    const path = '/etc/nginx/sites-enabled/example.com.conf';
    sessionStorage.setItem('rubka.newfile', JSON.stringify({ path, content: tpl }));
    go('#/files?path=' + encodeURIComponent(path) + '&new=1');
  }

  load();
  return null;
}
