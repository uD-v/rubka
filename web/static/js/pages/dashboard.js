import { h, clear, icon, ibtn, badge, bytes, rate, pct, sparkline, daysUntil, time, toast, confirmBox } from '../ui.js';
import { get, post } from '../api.js';
import { page, setCounts, go, state } from '../app.js';
import { serviceRow } from './services.js';

export function render(main) {
  const { content } = page(main, {
    title: 'Dashboard',
    sub: state.me?.server_name || '',
  });
  const stats = h('div.stats');
  const attention = h('div');
  const svcCard = h('div.card');
  const domCard = h('div.card');
  const errCard = h('div.card');
  clear(content, stats, attention, h('div.dash', h('div.col', { style: { gap: '16px', minWidth: 0 } }, svcCard, attention), h('div.side', domCard, errCard)));

  const statEls = {};
  for (const [k, label] of [['cpu', 'CPU'], ['mem', 'Memory'], ['disk', 'Disk /'], ['net', 'Network']]) {
    const v = h('b', '—'), sub = h('span'), bar = h('div.bar', h('i', { style: { width: '0%' } })), spark = h('div');
    statEls[k] = { v, sub, bar, spark };
    stats.append(h('div.card.stat', h('div.label', label), h('div.v', v, sub), k === 'net' || k === 'cpu' ? spark : bar));
  }

  function paintMetrics(m, hist, host) {
    if (!m || !m.time) return;
    statEls.cpu.v.textContent = Math.round(m.cpu_pct) + '%';
    statEls.cpu.sub.textContent = `${host?.cpus || ''} vCPU · load ${m.load[0].toFixed(2)}`;
    clear(statEls.cpu.spark, sparkline(hist.map((x) => x.cpu_pct), 100));
    statEls.mem.v.textContent = bytes(m.mem_used);
    statEls.mem.sub.textContent = 'of ' + bytes(m.mem_total) + (m.swap_total ? ' · swap ' + bytes(m.swap_used, 0) : '');
    setBar(statEls.mem.bar, pct(m.mem_used, m.mem_total));
    statEls.disk.v.textContent = bytes(m.disk_used, 0);
    statEls.disk.sub.textContent = 'of ' + bytes(m.disk_total, 0) + ' · ' + bytes(m.disk_total - m.disk_used, 0) + ' free';
    setBar(statEls.disk.bar, pct(m.disk_used, m.disk_total));
    statEls.net.v.textContent = rate(m.net_rx_bps + m.net_tx_bps);
    statEls.net.sub.textContent = `↓ ${rate(m.net_rx_bps)}  ↑ ${rate(m.net_tx_bps)}`;
    clear(statEls.net.spark, sparkline(hist.map((x) => x.net_rx_bps + x.net_tx_bps), 0, 'var(--info)'));
  }
  function setBar(bar, p) {
    bar.firstChild.style.width = p.toFixed(1) + '%';
    bar.classList.toggle('warn', p > 75 && p <= 90);
    bar.classList.toggle('err', p > 90);
  }

  async function load() {
    let d;
    try { d = await get('/overview'); } catch (e) { if (e.status !== 401) toast('Failed to load overview', 'err', e.message); return; }
    paintMetrics(d.metrics, d.history || [], d.host);
    setCounts(d.summary);
    renderServices(d);
    renderDomains(d);
    renderErrors(d.errors || []);
    renderAttention(d);
  }

  function renderServices(d) {
    const units = d.units || [];
    const s = d.summary || {};
    clear(svcCard,
      h('div.card-h',
        h('span.title', 'Services'),
        h('span.mono-s.dim.hide-sm', `${s.custom ?? 0} custom · ${s.hidden ?? 0} system hidden`),
        h('span.grow'),
        s.failed ? h('span.badge.failed', s.failed + ' failed') : null,
        h('span.badge.running', (s.running ?? 0) + ' running'),
        h('a.btn', { href: '#/services' }, h('span.lbl', 'View all'), icon('arrow'))),
      units.length ? units.slice(0, 10).map((u) => serviceRow(u, load, true)) :
        h('div.empty', 'No custom services yet. Units you create in /etc/systemd/system show up here.'));
  }

  function renderDomains(d) {
    const sites = d.sites || [];
    clear(domCard,
      h('div.card-h', h('span.title', 'Domains'), h('span.mono-s.dim.hide-sm', d.web_server === 'nginx' ? 'from nginx -T' : 'no nginx found'), h('span.grow'), ibtn('arrow', 'All domains', () => go('#/domains'))),
      sites.length ? sites.slice(0, 8).map((s) => {
        const days = daysUntil(s.cert_until);
        const up = (s.upstreams || [])[0];
        const bad = s.status === 'broken';
        const target = up ? (up.port ? ':' + up.port : up.socket || up.target) + (up.unit ? ' · ' + up.unit.replace(/\.service$/, '') : bad ? ' · nothing listening' : '') : s.redirect ? '→ ' + s.redirect : s.root || 'static';
        return h('div.srow',
          icon(bad ? 'globe' : 'lock', bad ? 'err' : s.ssl ? 'ok' : 'dim'),
          h('div.nm.grow', h('a.mono-m.info.truncate', { href: '#/domains?d=' + encodeURIComponent(s.domain) }, s.domain), h('span.mono-s.truncate.' + (bad ? 'err' : 'dim'), target)),
          days != null ? h('span.mono-s.' + (days < 7 ? 'err' : days < 21 ? 'warn' : 'muted'), 'SSL ' + days + 'd') : null);
      }) : h('div.empty', d.web_server === 'nginx' ? 'No server_name blocks found.' : 'Install nginx to see domains here.'));
  }

  function renderErrors(errs) {
    clear(errCard,
      h('div.card-h', h('span.title', 'Recent errors'), h('span.mono-s.dim.hide-sm', 'journalctl -p err, 24h'), h('span.grow'), ibtn('arrow', 'Logs', () => go('#/logs?priority=err&since=-24h'))),
      errs.length ? h('div.lines', { style: { maxHeight: '320px', background: 'var(--surface-2)' } },
        errs.slice().reverse().map((e) => h('div.l.e', h('span.t', time(e.time) + ' '), h('span.p' + e.priority, (e.ident || e.unit || '').slice(0, 14) + ' '), h('span.m', e.message)))) :
        h('div.empty', 'No errors in the last 24 hours.'));
  }

  function renderAttention(d) {
    const items = [];
    for (const u of d.units || []) {
      if (u.active_state === 'failed') items.push(['err', u.name, 'failed' + (u.result && u.result !== 'success' ? ' · ' + u.result : ''), 'play', () => act(u.name, 'restart')]);
    }
    for (const s of d.sites || []) {
      const days = daysUntil(s.cert_until);
      if (days != null && days < 14) items.push([days < 7 ? 'err' : 'warn', s.domain, `SSL expires in ${days} days`, 'restart', null]);
      if (s.status === 'broken') items.push(['err', s.domain, 'upstream is not listening', 'arrow', () => go('#/domains?d=' + encodeURIComponent(s.domain))]);
    }
    if (!items.length) { clear(attention); return; }
    clear(attention, h('div.card', { style: { borderColor: 'rgba(248,113,113,.4)' } },
      h('div.card-h', h('span.title', 'Needs attention'), h('span.grow'), h('span.mono-s.err', String(items.length))),
      items.map(([c, t, m, ic, fn]) => h('div.srow',
        h('span.dot', { style: { background: `var(--${c})` } }),
        h('div.nm.grow', h('span.title.truncate', t), h('span.mono-s.' + c, m)),
        fn ? ibtn(ic, 'Fix', fn) : null))));
  }

  async function act(name, action) {
    if (!(await confirmBox({ title: `${action} ${name}?`, ok: action }))) return;
    try { await post(`/services/${encodeURIComponent(name)}/${action}`); toast(`${name}: ${action} ok`, 'ok'); load(); }
    catch (e) { toast(`${name}: ${action} failed`, 'err', e.body?.output || e.message); }
  }

  load();
  const iv = setInterval(async () => {
    try { const m = await get('/metrics'); paintMetrics(m.latest, m.history || [], m.host); } catch {}
  }, 3000);
  const iv2 = setInterval(load, 20000);
  return () => { clearInterval(iv); clearInterval(iv2); };
}
