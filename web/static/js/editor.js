// Lazy CodeMirror 5 loader with modes for config files.
import { loadScript, loadCSS } from './ui.js';

const V = 'vendor/cm/';
let ready = null;

export function loadEditor() {
  if (!ready) {
    loadCSS(V + 'codemirror.css');
    ready = (async () => {
      await loadScript(V + 'codemirror.js');
      await Promise.all(['addon/active-line.js', 'addon/matchbrackets.js', 'addon/searchcursor.js', 'addon/simple.js'].map((f) => loadScript(V + f)));
      await Promise.all(['nginx', 'shell', 'python', 'javascript', 'yaml', 'toml', 'properties', 'dockerfile', 'css', 'xml', 'go', 'sql', 'markdown']
        .map((m) => loadScript(`${V}mode/${m}/${m}.js`)));
      // Minimal systemd unit-file mode.
      window.CodeMirror.defineSimpleMode('systemd', {
        start: [
          { regex: /^\s*[#;].*/, token: 'comment' },
          { regex: /^\s*\[[^\]]+\]/, token: 'header' },
          { regex: /^\s*[A-Za-z0-9]+(?==)/, token: 'property' },
          { regex: /=/, token: 'operator', next: 'value' },
        ],
        value: [
          { regex: /$/, token: null, next: 'start' },
          { regex: /\b(yes|no|true|false|on|off|always|on-failure|simple|forking|oneshot|notify|exec)\b/, token: 'atom' },
          { regex: /\$\{?[A-Za-z_][A-Za-z0-9_]*\}?/, token: 'variable-2' },
          { regex: /\/[^\s]*/, token: 'string' },
          { regex: /\d+[a-z]*/, token: 'number' },
          { regex: /./, token: null },
        ],
      });
      return window.CodeMirror;
    })();
  }
  return ready;
}

const MODES = {
  nginx: 'nginx', systemd: 'systemd', python: 'python', javascript: 'javascript', shell: 'shell', yaml: 'yaml',
  toml: 'toml', properties: 'properties', dockerfile: 'dockerfile', css: 'css', xml: 'xml', go: 'go', sql: 'text/x-sql', markdown: 'markdown', text: null,
};

export async function createEditor(host, { value = '', language = 'text', onSave, onChange, readOnly = false } = {}) {
  const CM = await loadEditor();
  const cm = CM(host, {
    value,
    mode: MODES[language] ?? null,
    lineNumbers: true,
    styleActiveLine: true,
    matchBrackets: true,
    indentUnit: 4,
    tabSize: 4,
    indentWithTabs: false,
    lineWrapping: false,
    readOnly,
    inputStyle: 'contenteditable',
    spellcheck: false,
    autocorrect: false,
    autocapitalize: false,
    extraKeys: {
      'Ctrl-S': () => onSave && onSave(),
      'Cmd-S': () => onSave && onSave(),
      Tab: (c) => (c.somethingSelected() ? c.indentSelection('add') : c.replaceSelection(' '.repeat(c.getOption('indentUnit')), 'end')),
    },
  });
  if (onChange) cm.on('change', () => onChange(cm));
  setTimeout(() => cm.refresh(), 0);
  return cm;
}
