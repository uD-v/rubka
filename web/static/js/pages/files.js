import { h, clear, icon, ibtn, btn, bytes, toast, confirmBox, promptBox, menu } from '../ui.js';
import { get, post, put, q, api } from '../api.js';
import { page, parseHash } from '../app.js';
import { createEditor, loadEditor } from '../editor.js';

const QUICK = ['/etc/systemd/system', '/etc/nginx/sites-enabled', '/opt', '/srv', '/home', '/var/log', '/root'];

function dirname(p) { const i = p.lastIndexOf('/'); return i <= 0 ? '/' : p.slice(0, i); }
function basename(p) { return p.slice(p.lastIndexOf('/') + 1) || '/'; }
function join(a, b) { return (a === '/' ? '' : a) + '/' + b; }

export function render(main) {
  const { params } = parseHash();
  let dir = localStorage.getItem('rubka.dir') || '/etc';
  const tabs = []; // {path, file, doc, dirty, isNew}
  let active = null;
  let cm = null;

  const saveBtn = btn('primary', 'Save', 'save', () => save());
  const reloadNginx = btn('secondary', 'Save & reload nginx', 'restart', () => save({ nginx: true }));
  const { content } = page(main, {
    title: 'Files',
    sub: 'Any file on the server · backups kept before every save',
    actions: [reloadNginx, saveBtn],
    fill: true,
  });

  const crumbs = h('div.crumbs.grow');
  const list = h('div.list');
  const tree = h('div.card.tree',
    h('div.toolbar', crumbs,
      ibtn('up', 'Parent folder', () => openDir(dirname(dir))),
      ibtn('plus', 'New…', (e) => menu(e.currentTarget, [
        ['New file', 'file', newFile],
        ['New folder', 'folder', newFolder],
        ['Go to path…', 'arrow', gotoPath],
      ]))),
    h('div.chips', QUICK.map((p) => h('button.chip', { type: 'button', onclick: () => openDir(p) }, p))),
    list);

  const etabs = h('div.etabs');
  const host = h('div.cm-wrap');
  const sbLeft = h('span.row', { style: { gap: '12px', flexWrap: 'wrap' } });
  const sbRight = h('span.row', { style: { gap: '12px' } });
  const pathBar = h('div.toolbar.pathbar',
    h('button.ibtn.menu-back', { type: 'button', title: 'Back to files', onclick: () => wrap.classList.remove('editing') }, icon('back')),
    h('span.mono-s.muted.truncate.grow.epath'), h('span.mono-s.dim.emeta'),
    ibtn('download', 'Download', () => active && (location.href = '/api/files/download' + q({ path: active.path }))),
    ibtn('more', 'File actions', (e) => active && menu(e.currentTarget, [
      ['Rename / move', 'edit', () => renamePath(active.path)],
      ['Revert to disk', 'restart', () => reopen(active)],
      ['Move to trash', 'trash', () => removePath(active.path), 'danger'],
    ])));
  const placeholder = h('div.empty', { style: { margin: 'auto' } }, 'Open a file from the tree.');
  const editor = h('div.card.editor', etabs, pathBar, host, h('div.statusbar', sbLeft, h('span.grow'), sbRight));
  const wrap = h('div.files', tree, editor);
  clear(content, wrap);
  host.append(placeholder);

  // ---------- tree ----------
  function paintCrumbs() {
    const parts = dir.split('/').filter(Boolean);
    const out = [h('a', { role: 'button', onclick: () => openDir('/') }, '/')];
    let acc = '';
    parts.forEach((p, i) => {
      acc += '/' + p;
      const target = acc;
      out.push(h('a', { role: 'button', onclick: () => openDir(target) }, p + (i < parts.length - 1 ? '/' : '')));
    });
    clear(crumbs, out);
  }

  async function openDir(p) {
    dir = p;
    localStorage.setItem('rubka.dir', p);
    paintCrumbs();
    clear(list, h('div.empty', h('span.spinner')));
    try {
      const r = await get('/files' + q({ path: p }));
      if (!r.is_dir) { openFile(p); return openDir(dirname(p)); }
      clear(list,
        p !== '/' ? h('div.fitem.dir', { onclick: () => openDir(dirname(p)) }, icon('up'), '..') : null,
        r.entries.length ? r.entries.map((e) => {
          const isDir = e.type === 'dir' || e.target_dir;
          const it = h('div.fitem' + (isDir ? '.dir' : '') + (active?.path === e.path ? '.sel' : ''), {
            title: `${e.mode} ${e.owner}:${e.group}` + (e.target ? ' → ' + e.target : ''),
            onclick: () => (isDir ? openDir(e.path) : openFile(e.path)),
            oncontextmenu: (ev) => { ev.preventDefault(); menu(it.querySelector('.sz') || it, [
              ['Rename / move', 'edit', () => renamePath(e.path)],
              !isDir ? ['Download', 'download', () => { location.href = '/api/files/download' + q({ path: e.path }); }] : null,
              ['Move to trash', 'trash', () => removePath(e.path), 'danger'],
            ]); },
          }, icon(isDir ? 'folder' : 'file', isDir ? 'accent' : ''), h('span.truncate', e.name + (e.type === 'link' ? ' →' : '')), h('span.sz', isDir ? '' : bytes(e.size, 0)));
          return it;
        }) : h('div.empty', 'Empty folder'));
    } catch (e) {
      clear(list, h('div.empty.err', e.message));
    }
  }

  // ---------- editor ----------
  function paintTabs() {
    clear(etabs, tabs.map((t) => h('div.etab' + (t === active ? '.on' : ''), { onclick: () => activate(t), title: t.path },
      icon('file', t === active ? 'accent' : ''), basename(t.path),
      t.dirty ? h('span.mod') : null,
      h('span.x', { onclick: (e) => { e.stopPropagation(); closeTab(t); } }, icon('x')))));
    const isNginx = active && active.path.startsWith('/etc/nginx/');
    reloadNginx.classList.toggle('hidden', !isNginx);
    saveBtn.disabled = !active || active.file?.binary || active.file?.too_large;
    wrap.classList.toggle('editing', !!active);
    if (active) {
      pathBar.querySelector('.epath').textContent = active.path;
      const f = active.file || {};
      pathBar.querySelector('.emeta').textContent = f.owner ? `${f.owner}:${f.group} · ${f.mode} · ${bytes(f.size, 0)}` : 'new file';
    }
    pathBar.classList.toggle('hidden', !active);
  }

  function setStatus(checks = [], extra = null) {
    clear(sbLeft,
      checks.map((c) => h('span.' + (c.ok ? 'ok' : 'err'), { title: c.output }, (c.ok ? '● ' : '✕ ') + c.name + ': ' + (c.ok ? 'ok' : (c.output.split('\n').find((l) => /emerg|error|fail/i.test(l)) || c.output.split('\n')[0] || 'failed')))),
      active?.dirty ? h('span.warn', '● unsaved · backup will be created') : null,
      extra);
  }

  function paintCursor() {
    if (!cm || !active) { clear(sbRight); return; }
    const c = cm.getCursor();
    clear(sbRight, h('span', `Ln ${c.line + 1}, Col ${c.ch + 1}`), h('span', active.file?.language || 'text'), h('span', 'UTF-8'));
  }

  async function ensureCM(first) {
    if (cm) return cm;
    host.replaceChildren();
    cm = await createEditor(host, { value: '', language: 'text', onSave: () => save() });
    cm.on('cursorActivity', paintCursor);
    return cm;
  }

  async function openFile(path, preset) {
    let t = tabs.find((x) => x.path === path);
    if (!t) {
      let file;
      if (preset) {
        file = { path, content: preset, language: path.endsWith('.service') || path.endsWith('.timer') ? 'systemd' : 'text', mtime: null };
      } else {
        try { file = await get('/files/content' + q({ path })); }
        catch (e) { toast('Cannot open ' + path, 'err', e.message); return; }
      }
      if (file.binary) { toast(basename(path) + ' is a binary file', 'err', 'Use Download instead.'); return; }
      if (file.too_large) { toast(basename(path) + ' is too large to edit (> 5 MB)', 'err'); return; }
      const CM = await loadEditor();
      const mode = { nginx: 'nginx', systemd: 'systemd', python: 'python', javascript: 'javascript', shell: 'shell', yaml: 'yaml', toml: 'toml', properties: 'properties', dockerfile: 'dockerfile', css: 'css', xml: 'xml', go: 'go', sql: 'text/x-sql', markdown: 'markdown' }[file.language] || null;
      t = { path, file, doc: CM.Doc(file.content || '', mode), dirty: !!preset, isNew: !!preset };
      t.doc.on('change', () => { if (!t.dirty) { t.dirty = true; paintTabs(); setStatus(); } });
      tabs.push(t);
    }
    activate(t);
    if (dirname(path) !== dir && !preset) openDir(dirname(path));
  }

  async function activate(t) {
    active = t;
    await ensureCM();
    cm.swapDoc(t.doc);
    cm.refresh();
    cm.focus();
    paintTabs();
    setStatus(t.checks || []);
    paintCursor();
    list.querySelectorAll('.fitem.sel').forEach((n) => n.classList.remove('sel'));
  }

  async function closeTab(t) {
    if (t.dirty && !(await confirmBox({ title: 'Discard changes?', text: basename(t.path) + ' has unsaved changes.', ok: 'Discard', danger: true }))) return;
    const i = tabs.indexOf(t);
    tabs.splice(i, 1);
    if (active === t) {
      active = tabs[i] || tabs[i - 1] || null;
      if (active) activate(active);
      else { cm && cm.swapDoc((await loadEditor()).Doc('')); host.replaceChildren(placeholder); cm = null; paintTabs(); setStatus(); paintCursor(); }
    } else paintTabs();
  }

  async function reopen(t) {
    try {
      const file = await get('/files/content' + q({ path: t.path }));
      t.file = file; t.doc.setValue(file.content); t.dirty = false; t.isNew = false;
      paintTabs(); setStatus();
    } catch (e) { toast('Reload failed', 'err', e.message); }
  }

  async function save({ nginx = false, force = false } = {}) {
    const t = active;
    if (!t || !cm) return;
    saveBtn.disabled = true;
    try {
      const r = await put('/files/content' + q({ path: t.path }), { content: t.doc.getValue(), mtime: t.isNew || force ? null : t.file.mtime, force });
      t.file = { ...t.file, ...r.entry, mtime: r.entry.mtime };
      t.dirty = false; t.isNew = false; t.checks = r.checks || [];
      paintTabs();
      const bad = t.checks.find((c) => !c.ok);
      if (bad) toast(`Saved, but ${bad.name} failed`, 'err', bad.output);
      else toast('Saved ' + basename(t.path) + (r.backup ? ' · backup kept' : ''), 'ok');
      let extra = null;
      if (t.path.startsWith('/etc/systemd/system/')) {
        extra = btn('ghost', 'daemon-reload', 'restart', async () => { try { await post('/daemon-reload'); toast('systemd reloaded', 'ok'); } catch (e) { toast('daemon-reload failed', 'err', e.message); } });
      }
      setStatus(t.checks, extra);
      if (nginx) {
        if (bad) { toast('Not reloading nginx: config test failed', 'err'); }
        else {
          try { await post('/nginx/reload'); toast('nginx reloaded', 'ok'); } catch (e) { toast('nginx reload failed', 'err', e.body?.output || e.message); }
        }
      }
      if (dirname(t.path) === dir) openDir(dir);
    } catch (e) {
      if (e.status === 409) {
        if (await confirmBox({ title: 'File changed on disk', text: 'Someone (or something) modified this file after you opened it. Overwrite with your version?', ok: 'Overwrite', danger: true })) return save({ nginx, force: true });
      } else toast('Save failed', 'err', e.message);
    } finally {
      saveBtn.disabled = false;
    }
  }

  // ---------- file ops ----------
  async function newFile() {
    const p = await promptBox({ title: 'New file', label: 'Path', value: join(dir, '') });
    if (!p) return;
    try { await post('/files/create', { path: p }); toast('Created ' + p, 'ok'); await openDir(dirname(p)); openFile(p); }
    catch (e) { toast('Create failed', 'err', e.message); }
  }
  async function newFolder() {
    const p = await promptBox({ title: 'New folder', label: 'Path', value: join(dir, '') });
    if (!p) return;
    try { await post('/files/mkdir', { path: p }); openDir(p); } catch (e) { toast('mkdir failed', 'err', e.message); }
  }
  async function gotoPath() {
    const p = await promptBox({ title: 'Go to', label: 'Absolute path', value: dir });
    if (p) openDir(p);
  }
  async function renamePath(from) {
    const to = await promptBox({ title: 'Rename / move', label: 'New path', value: from, ok: 'Move' });
    if (!to || to === from) return;
    try {
      await post('/files/rename', { from, to });
      toast('Moved to ' + to, 'ok');
      const t = tabs.find((x) => x.path === from);
      if (t) { t.path = to; paintTabs(); }
      openDir(dir);
    } catch (e) { toast('Move failed', 'err', e.message); }
  }
  async function removePath(p) {
    if (!(await confirmBox({ title: 'Move to trash?', text: p + ' will be moved to /var/lib/rubka/trash. You can restore it from there.', ok: 'Move to trash', danger: true }))) return;
    try {
      await post('/files/delete', { path: p });
      toast('Moved to trash', 'ok');
      const t = tabs.find((x) => x.path === p);
      if (t) { t.dirty = false; closeTab(t); }
      openDir(dir);
    } catch (e) { toast('Delete failed', 'err', e.message); }
  }

  // ---------- init ----------
  const onKey = (e) => { if ((e.ctrlKey || e.metaKey) && e.key === 's') { e.preventDefault(); save(); } };
  window.addEventListener('keydown', onKey);
  const onBeforeUnload = (e) => { if (tabs.some((t) => t.dirty)) { e.preventDefault(); e.returnValue = ''; } };
  window.addEventListener('beforeunload', onBeforeUnload);

  paintTabs();
  setStatus();
  const want = params.get('path');
  if (want && params.get('new') === '1') {
    const pre = JSON.parse(sessionStorage.getItem('rubka.newfile') || 'null');
    sessionStorage.removeItem('rubka.newfile');
    openDir(dirname(want));
    // if it already exists, open it; otherwise preset template
    get('/files/content' + q({ path: want })).then(() => openFile(want)).catch(() => openFile(want, pre?.path === want ? pre.content : '\n'));
  } else if (want) {
    get('/files' + q({ path: want })).then((r) => { if (r.is_dir) openDir(want); else { openDir(dirname(want)); openFile(want); } })
      .catch((e) => { toast(e.message, 'err'); openDir(dir); });
  } else {
    openDir(dir);
  }

  return () => {
    window.removeEventListener('keydown', onKey);
    window.removeEventListener('beforeunload', onBeforeUnload);
  };
}
