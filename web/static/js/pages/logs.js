import { clear } from '../ui.js';
import { get } from '../api.js';
import { page, parseHash } from '../app.js';
import { logView } from '../logview.js';

export function render(main) {
  const { params } = parseHash();
  const { content } = page(main, { title: 'Logs', sub: 'systemd journal · all units', fill: true });
  const units = get('/services?all=1').then((r) => r.units || []);
  const v = logView({
    unit: params.get('unit') || '',
    priority: params.get('priority') || '',
    since: params.get('since') || '',
    grep: params.get('grep') || '',
    showUnit: true,
    units,
  });
  clear(content, v.el);
  return v.destroy;
}
