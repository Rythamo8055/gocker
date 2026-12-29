// The search of the documentation. It runs in the browser: site.js loads this file and the index when somebody opens it.
import index from './search-index.js';

const flat = (s) => s.normalize('NFD').replace(/\p{M}/gu, '').toLowerCase();
const parts = index.map(([href, page, heading, text]) => ({ href, page, heading, text, p: flat(page), h: flat(heading), t: flat(text) }));

// A word counts most in a heading, and more at the start of a word than inside one.
function weigh(part, word) {
  const at = (s, n) => { const i = s.indexOf(word); return i < 0 ? 0 : (s.startsWith(word) || new RegExp('[^\\p{L}\\p{N}]' + word.replace(/[.*+?^${}()|[\]\\]/g, '\\$&'), 'u').test(s)) ? n : n / 3; };
  return at(part.h, 12) + at(part.p, part.heading ? 4 : 14) + at(part.t, 3);
}
export function find(question) {
  const words = [...new Set(flat(question).split(/\s+/).filter((w) => /[\p{L}\p{N}]/u.test(w)))];
  if (!words.length) return [];
  const all = parts.map((part) => {
    const w = words.map((x) => weigh(part, x));
    return { ...part, words, met: w.filter(Boolean).length, score: w.reduce((a, b) => a + b, 0) + (words.length > 1 && (part.h + ' ' + part.t).includes(words.join(' ')) ? 8 : 0) };
  }).filter((x) => x.met);
  const most = Math.max(0, ...all.map((x) => x.met)); // when no part has every word, those with the most of them
  return all.filter((x) => x.met === most).sort((a, b) => b.score - a.score).slice(0, 12);
}

const make = (tag, props = {}, ...children) => { const e = Object.assign(document.createElement(tag), props); e.append(...children); return e; };
function marked(text, words) {
  const low = flat(text);
  if (low.length !== text.length) return [text]; // the places would not fit
  const out = [];
  for (let i = 0; i < text.length;) {
    const next = words.map((w) => [low.indexOf(w, i), w.length]).filter(([at]) => at >= 0).sort((a, b) => a[0] - b[0] || b[1] - a[1])[0];
    if (!next) { out.push(text.slice(i)); break; }
    out.push(text.slice(i, next[0]), make('mark', { textContent: text.slice(next[0], next[0] + next[1]) }));
    i = next[0] + next[1];
  }
  return out;
}
function around(part) {
  const first = Math.min(...part.words.map((w) => part.t.indexOf(w)).filter((i) => i >= 0), part.text.length);
  let from = first === part.text.length || first < 60 ? 0 : first - 50;
  if (from) from = part.text.indexOf(' ', from) + 1;
  let to = from + 150;
  if (to < part.text.length) to = Math.max(part.text.lastIndexOf(' ', to), from + 100);
  return (from ? '… ' : '') + part.text.slice(from, to).trim() + (to < part.text.length ? ' …' : '');
}

const box = make('input', { type: 'search', placeholder: 'Search the documentation', autocomplete: 'off', spellcheck: false, enterKeyHint: 'go' });
const list = make('ul', { id: 'found' }), said = make('p', { className: 'said' });
const close = make('button', { type: 'button', textContent: 'Close', onclick: () => dialog.close() });
const dialog = make('dialog', { className: 'search' }, make('div', { className: 'ask' }, box, close), said, list);
box.setAttribute('aria-label', 'Search the documentation');
dialog.setAttribute('aria-label', 'Search');
said.setAttribute('role', 'status');
document.body.append(dialog);

function show() {
  const found = find(box.value);
  list.replaceChildren(...found.map((x) => {
    const a = make('a', { href: x.href }, make('b', {}, ...marked(x.heading || x.page, x.words)), ...(x.heading ? [make('small', { textContent: x.page })] : []), make('span', {}, ...marked(around(x), x.words)));
    a.onclick = () => dialog.close(); // a part of the page that is open already
    return make('li', {}, a);
  }));
  said.textContent = !box.value.trim() ? 'Type a word, such as backup, domain or gocker.yaml.' : found.length ? '' : `Nothing found for “${box.value.trim()}”. Try another word.`;
  list.scrollTop = 0;
}
box.oninput = show;
dialog.onclick = (e) => { if (e.target === dialog) dialog.close(); };
dialog.onkeydown = (e) => {
  const links = [...list.querySelectorAll('a')], now = links.indexOf(document.activeElement);
  if (e.key === 'ArrowDown' || e.key === 'ArrowUp') {
    e.preventDefault();
    const to = now + (e.key === 'ArrowDown' ? 1 : -1);
    (to < 0 ? box : links[Math.min(to, links.length - 1)] || box).focus();
  } else if (e.key === 'Enter' && document.activeElement === box) { e.preventDefault(); links[0]?.click(); }
};
export function open() { if (!dialog.open) { show(); dialog.showModal(); box.select(); } }
