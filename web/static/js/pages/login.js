import { h, clear, icon } from '../ui.js';
import { post } from '../api.js';
import { state } from '../app.js';

export function renderLogin(root, params) {
  const user = h('input.input.mono', { name: 'username', autocomplete: 'username', autocapitalize: 'off', spellcheck: false, required: true, value: localStorage.getItem('rubka.user') || '' });
  const pass = h('input.input.mono', { name: 'password', type: 'password', autocomplete: 'current-password', required: true });
  const show = h('button.btn', { type: 'button', style: { position: 'absolute', right: '4px', top: '3px', fontSize: '12px', minHeight: '32px' },
    onclick: () => { pass.type = pass.type === 'password' ? 'text' : 'password'; show.textContent = pass.type === 'password' ? 'show' : 'hide'; } }, 'show');
  const digits = Array.from({ length: 6 }, (_, i) => h('input', {
    inputmode: 'numeric', maxlength: 1, autocomplete: i === 0 ? 'one-time-code' : 'off', 'aria-label': 'digit ' + (i + 1),
  }));
  const remember = h('input', { type: 'checkbox' });
  const err = h('div.alert.hidden');
  const submit = h('button.btn.primary.block', { type: 'submit' }, h('span', 'Sign in'), icon('arrow'));

  digits.forEach((d, i) => {
    d.addEventListener('input', () => {
      const v = d.value.replace(/\D/g, '');
      if (v.length > 1) { fill(v); return; }
      d.value = v;
      if (v && i < 5) digits[i + 1].focus();
      if (i === 5 && v) form.requestSubmit();
    });
    d.addEventListener('keydown', (e) => {
      if (e.key === 'Backspace' && !d.value && i > 0) { digits[i - 1].focus(); digits[i - 1].value = ''; }
      if (e.key === 'ArrowLeft' && i > 0) digits[i - 1].focus();
      if (e.key === 'ArrowRight' && i < 5) digits[i + 1].focus();
    });
    d.addEventListener('paste', (e) => {
      const t = (e.clipboardData.getData('text') || '').replace(/\D/g, '');
      if (t) { e.preventDefault(); fill(t); }
    });
  });
  function fill(v) {
    v = v.slice(0, 6);
    digits.forEach((d, i) => { d.value = v[i] || ''; });
    (digits[Math.min(v.length, 5)]).focus();
    if (v.length === 6) form.requestSubmit();
  }

  const form = h('form', { onsubmit: async (e) => {
    e.preventDefault();
    err.classList.add('hidden');
    submit.disabled = true;
    try {
      await post('/login', { username: user.value.trim(), password: pass.value, code: digits.map((d) => d.value).join(''), remember: remember.checked });
      localStorage.setItem('rubka.user', user.value.trim());
      state.me = null;
      location.hash = params.get('next') || '#/';
    } catch (ex) {
      err.textContent = ex.message;
      err.classList.remove('hidden');
      digits.forEach((d) => { d.value = ''; });
      if (ex.status !== 429) (pass.value ? digits[0] : pass).focus();
    } finally {
      submit.disabled = false;
    }
  } },
    h('div.col', { style: { gap: '8px' } },
      h('h1.h1', 'Sign in'),
      h('div.muted', 'Root-level access to this server. Every action is written to the audit log.')),
    err,
    h('label.field', h('span', 'Username'), user),
    h('label.field', h('span', 'Password'), h('div', { style: { position: 'relative' } }, pass, show)),
    h('div.field', h('span', 'Authenticator code'), h('div.otp', digits.slice(0, 3), h('span.sep', '–'), digits.slice(3))),
    h('label.check', remember, 'Trust this device for 30 days'),
    submit,
    location.protocol === 'https:'
      ? h('div.netnote', icon('lock'), 'Encrypted connection · ' + location.host)
      : h('div.netnote.warn', icon('lock'), 'Not HTTPS — use only over a private network'));

  const visual = h('div.visual',
    h('h2.big', h('span', 'one panel.'), h('br'), h('span.accent', 'every unit.'), h('br'), h('span.dim', 'no ssh juggling.')),
    h('div.win',
      h('div.wh', h('i', { style: { background: '#f87171cc' } }), h('i', { style: { background: '#fb923ccc' } }), h('i', { style: { background: '#4ade80cc' } }),
        h('span.grow'), h('span.mono-s.dim', 'rubka status --all'), h('span.grow')),
      h('div.lines', { style: { overflow: 'hidden' } },
        line('ok', 'nginx.service', 'running'),
        line('ok', 'your-bot.service', 'running'),
        line('ok', 'your-api.service', 'running'),
        line('err', 'worker.service', 'failed'),
        line('dim', 'backup.timer', 'inactive'))));
  function line(c, name, st) {
    return h('div.l', h('span.' + c, c === 'dim' ? '○ ' : '● '), name.padEnd(22, ' '), h('span.' + c, st));
  }

  clear(root, h('div.login',
    h('div.auth',
      h('div.row', { style: { gap: '10px' } }, h('div.logo', { style: { width: '32px', height: '32px' } }, icon('terminal', 'lg')), h('span', { style: { fontSize: '22px', fontWeight: 600 } }, 'rubka')),
      form,
      h('div.row', { style: { marginTop: '24px' } },
        h('div.credit', 'crafted by', h('a.mu', { href: 'https://mudev.agency', target: '_blank', rel: 'noopener' }, 'μDev'), h('a.mono-s', { href: 'https://mudev.agency', target: '_blank', rel: 'noopener' }, 'mudev.agency')))),
    visual));
  (user.value ? pass : user).focus();
  return null;
}
