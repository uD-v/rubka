import { h, clear, dateTime } from '../ui.js';
import { get } from '../api.js';
import { page } from '../app.js';

export function render(main) {
  const { content } = page(main, { title: 'Audit log', sub: 'Every sign-in and change made through rubka · /var/lib/rubka/audit.log' });
  const card = h('div.card');
  clear(content, card);
  get('/audit?n=300').then((rows) => {
    clear(card,
      h('div.thead', { style: { gridTemplateColumns: '130px 90px 140px minmax(0,1fr) 130px' } }, ['Time', 'User', 'Action', 'Target', 'IP'].map((t) => h('span.label', t))),
      rows.length ? rows.map((r) => h('div.trow', { style: { gridTemplateColumns: '130px 90px 140px minmax(0,1fr) 130px' }, title: r.detail || '' },
        h('span.mono-s.muted', dateTime(r.time)),
        h('span.mono-s', r.user || '—'),
        h('span.mono-s.' + (r.ok ? 'ok' : 'err'), r.action),
        h('span.mono-s.muted.truncate', r.target || ''),
        h('span.mono-s.dim', r.ip))) : h('div.empty', 'Nothing logged yet.'));
  }).catch((e) => clear(card, h('div.empty.err', e.message)));
  return null;
}
