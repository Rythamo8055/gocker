// Colours for the text boxes that hold a compose file or variables, and mistakes while somebody types.
// The box stays an ordinary textarea. Its own text is see-through, and the coloured copy lies behind it.
import { t } from './i18n.js';
import { h, fill } from './ui.js';
import { post } from './api.js';

const LONGEST = 60000; // a longer text stays plain, so typing never becomes slow
const VAR = String.raw`\$\$|\$\{[^}\n]*\}|\$[A-Za-z_]\w*`;
const inside = new RegExp(VAR, 'g');
// Strings before comments, so a # between quotes is no comment.
const yaml = new RegExp(String.raw`(?<str>"(?:[^"\\\n]|\\.)*"|'(?:[^'\n]|'')*')|(?<rem>(?<![^\s])#.*)|(?<var>${VAR})|(?<num>(?<![^\s\[,{])(?:true|false|null|~|-?\d+(?:\.\d+)?)(?=\s*(?:$|[,\]}]|\s#)))`, 'g');
const yamlKey = /^(\s*(?:-\s+)*)("[^"\n]*"|'[^'\n]*'|[^\s#"'[{&*!|>%@`-][^\n#:]*|[^\s#"'[{&*!|>%@`][^\s:#]*)(\s*:)(?=\s|$)/;
const envKey = /^(\s*(?:export\s+)?)([A-Za-z_]\w*)(\s*=)/;

const span = (kind, text) => h('span', { class: 'c-' + kind }, text);
function pieces(line, of) {
  const out = [];
  let at = 0;
  for (const m of line.matchAll(of)) {
    out.push(line.slice(at, m.index));
    const kind = m.groups ? Object.keys(m.groups).find((k) => m.groups[k] !== undefined) : 'var';
    out.push(kind === 'str' ? h('span', { class: 'c-str' }, pieces(m[0], inside)) : span(kind, m[0]));
    at = m.index + m[0].length;
  }
  out.push(line.slice(at));
  return out;
}
function colour(line, kind) {
  if (/^\s*#/.test(line)) return [span('rem', line)];
  const m = line.match(kind === 'env' ? envKey : yamlKey);
  const rest = m ? line.slice(m[0].length) : line;
  return [m && [m[1], span('key', m[2]), m[3]], pieces(rest, kind === 'env' ? inside : yaml)];
}

// strayLines are the lines of a .env file that are no variable and would be left out, counted from 1.
export function strayLines(text) {
  // A value between quotes may have several lines. They keep their number, but only the first one is looked at.
  const flat = text.replace(/^([ \t]*(?:export[ \t]+)?[A-Za-z_]\w*[ \t]*=[ \t]*)(?:"(?:[^"\\]|\\[^])*"|'[^']*')/gm, (all, name) => name + all.slice(name.length).replace(/[^\n]+/g, '#'));
  return flat.split('\n').flatMap((l, i) => !l.trim() || /^\s*#/.test(l) || envKey.test(l) ? [] : [i + 1]);
}

const checks = {
  env: async (text) => { const [n] = strayLines(text); return n && { line: n, text: t('Line {0} is no variable and will be left out. Write NAME=value.', '{0}. satır bir değişken değil ve atlanacak. AD=değer biçiminde yazın.', n) }; },
  // The panel reads the file as it does later, so both always agree. That a file has no services yet is no mistake
  // while somebody types, and whoever may not create apps is told when saving.
  yaml: async (text, signal) => {
    try { await post('/compose/read', { text }, { signal, quiet: true }); } catch (e) {
      if (e.name === 'AbortError') throw e;
      if (['bad_compose', 'bad_service', 'compose_too_long'].includes(e.code)) return { line: e.code === 'bad_compose' ? Number(e.message.match(/\d+/)?.[0]) : 0, text: e.message };
    }
  },
};

// coded gives the textarea in box its colours. kind: yaml or env. box is what field() made, or any element around it.
export function coded(box, kind) {
  const area = box.querySelector('textarea'), back = h('pre', { class: 'input mono', 'aria-hidden': 'true' }), said = h('div', { class: 'error', role: 'status' });
  const wrap = h('div', { class: 'code' });
  let wrong = 0, timer, asking;
  area.wrap = 'off';
  area.replaceWith(wrap);
  wrap.append(back, area);
  const follow = () => { back.scrollTop = area.scrollTop; back.scrollLeft = area.scrollLeft; };
  const paint = () => {
    const plain = area.value.length > LONGEST;
    wrap.classList.toggle('plain', plain);
    fill(back, !plain && area.value.split('\n').map((l, i) => h('span', { class: 'line' + (i + 1 === wrong ? ' wrong' : '') }, colour(l, kind), '\n')));
    follow();
  };
  const look = async () => {
    asking?.abort();
    asking = new AbortController();
    const { signal } = asking;
    try {
      const bad = area.value.trim() && await checks[kind](area.value, signal);
      if (signal.aborted || !area.isConnected) return;
      const help = document.getElementById(area.id + 'h');
      help?.querySelectorAll('.error').forEach((x) => x.remove());
      wrong = bad?.line || 0;
      if (bad) { fill(said, bad.text); (help || box).append(said); } else said.remove();
      if (bad) area.setAttribute('aria-invalid', 'true'); else area.removeAttribute('aria-invalid');
      paint();
    } catch { /* a newer question is on its way */ }
  };
  area.addEventListener('input', () => { wrong = 0; paint(); asking?.abort(); clearTimeout(timer); timer = setTimeout(look, 700); });
  area.addEventListener('scroll', follow, { passive: true });
  paint();
  return box;
}
