// More processes from the code of one app, such as a worker or a clock. They always run the same version.
import { post } from '../api.js';
import { t, tx } from '../i18n.js';
import { h, btn, note, form, field, dialog, toast } from '../ui.js';
import { appState } from '../parts.js';
import { can } from '../main.js';

// withTheirs puts the processes of an app under it, so that a list shows one card for all of them. One whose app is not
// in the list stays by itself.
export function withTheirs(items) {
  const apps = new Map(items.filter((a) => !a.follows).map((a) => [a.id, { ...a, more: [] }]));
  const alone = items.filter((a) => a.follows && !apps.get(a.follows)?.more.push(a));
  return [...apps.values(), ...alone];
}

// processCount is the line about them on the card of their app.
export function processCount(a) {
  if (!a.more?.length) return null;
  const bad = a.more.filter((p) => ['crashed', 'failed'].includes(p.state));
  if (bad.length) return h('div', { class: 'small break', style: 'color:var(--bad)' }, t('Does not run: {0}', 'Çalışmıyor: {0}', bad.map((p) => p.name).join(', ')));
  return h('div', { class: 'small muted' }, a.more.length === 1 ? t('and 1 process', 've 1 süreç') : t('and {0} processes', 've {0} süreç', a.more.length));
}

// processNote stands at the top of a process.
export const processNote = (of) => of && note('info', h('strong', { class: 'break' }, t('A process of', 'Bağlı olduğu uygulama:'), ' ', h('a', { href: '#/apps/' + of.id }, of.name)),
  h('p', null, t('It always runs the same version and gets the same variables and files. New versions come from the page of that app.', 'Hep onunla aynı sürümü çalıştırır, aynı değişkenleri ve dosyaları alır. Yeni sürümler o uygulamanın sayfasından gelir.')));

export function processesCard(a, items, refresh) {
  const may = a.level === 'manage' && can('apps.create');
  if (!items.length && !may) return null;
  const row = (p) => h('div', null, h('a', { class: 'grow', href: '#/apps/' + p.id, style: 'color:inherit;text-decoration:none' }, h('strong', { class: 'break' }, p.name), h('div', { class: 'small muted break' }, h('code', null, p.runCmd), p.copies > 1 && ' · ' + t('{0} copies', '{0} kopya', p.copies), p.serverName !== a.serverName && ' · ' + (p.serverName || t("the panel's machine", 'panelin makinesi'))),
    ['crashed', 'failed'].includes(p.state) && h('div', { class: 'small break', style: 'color:var(--bad)' }, tx(p.health))), appState(p));
  return h('section', { class: 'card flush' }, h('div', { class: 'stack-s', style: 'padding:1.25rem' }, h('h2', null, t('Processes', 'Süreçler')),
    h('p', { class: 'muted' }, t('A queue worker or a clock from the same code, with its own command, copies, limits and log. The version is built once, and it goes live only when all of them work with it.', 'Aynı koddan bir kuyruk işçisi ya da zamanlayıcı; kendi komutu, kopyaları, sınırları ve günlüğüyle. Sürüm bir kez hazırlanır ve ancak hepsi onunla çalışınca yayına girer.'))),
    items.length > 0 && h('div', { class: 'list', style: 'border-top:1px solid var(--line)' }, items.map(row)),
    may && h('div', { style: `padding:${items.length ? '1rem' : '0'} 1.25rem 1.25rem;${items.length ? 'border-top:1px solid var(--line)' : ''}` }, btn(t('Add a process', 'Süreç ekle'), () => add(a, refresh), { icon: 'plus', kind: 's' })));
}

function add(a, refresh) {
  return dialog(t('Add a process to {0}', '{0} için yeni süreç', a.name), (close) => form({ label: t('Add', 'Ekle'), footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (v) => {
    const r = await post(`/apps/${a.id}/processes`, { name: v.name, runCmd: v.runCmd, copies: v.copies, memoryMb: v.memoryMb });
    close();
    toast(r.deployment ? t('It is starting', 'Başlatılıyor') : t('Added. It starts together with the app.', 'Eklendi. Uygulamayla birlikte başlar.'));
    refresh();
  } },
  field('name', t('Name', 'Ad'), { maxlength: 30, required: true, placeholder: 'worker' }),
  field('runCmd', t('Start command', 'Başlatma komutu'), { mono: true, required: true, placeholder: 'node worker.js' }),
  h('div', { class: 'cols' }, field('copies', t('Copies', 'Kopyalar'), { type: 'number', min: 1, max: 10, value: 1 }), field('memoryMb', t('Memory limit (MB)', 'Bellek sınırı (MB)'), { type: 'number', min: 0, value: 0, help: t('0 = no limit', '0 = sınırsız') })),
  h('p', { class: 'small muted' }, t('Folders that the app keeps are not shared with it. If it does the same work twice when two copies run, leave it at one.', 'Uygulamanın saklanan klasörleri onunla paylaşılmaz. İki kopya çalışınca aynı işi iki kez yapıyorsa bir kopyada bırakın.'))));
}
