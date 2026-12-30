// The quick search: apps, their parts and every page of the panel in one list.
import { get } from './api.js';
import { t, lang } from './i18n.js';
import { h, fill, dialog } from './ui.js';
import { icon } from './icons.js';
import { can } from './main.js';

export const searchKeys = /Mac|iP(hone|ad)/.test(navigator.platform) ? '⌘ K' : 'Ctrl K';
const most = 12; // more would only be scrolled past
const plain = (s) => s.normalize('NFD').replace(/\p{M}/gu, '').toLocaleLowerCase(lang()).replaceAll('ı', 'i');

// places are the parts of the pages in the menu: [title, address, menu id, whether this person may].
const places = () => [
  [t('Move in from another panel', 'Başka bir panelden taşın'), '/apps/movein', 'apps', can('settings.manage')], [t('New app', 'Yeni uygulama'), '/apps/new', 'apps', can('apps.create')], [t('Projects', 'Projeler'), '/projects', 'apps', true],
  [t('Checks', 'Kontroller'), '/sites/checks', 'sites', can('alerts.manage')], [t('Redirects', 'Yönlendirmeler'), '/sites/redirects', 'sites', can('settings.manage')],
  [t('Attacks', 'Saldırılar'), '/firewall', 'firewall', can('network.manage')], [t('Countries', 'Ülkeler'), '/firewall/countries', 'firewall', can('network.manage')], [t('Ports', 'Portlar'), '/firewall/ports', 'firewall', can('network.manage')],
  [t('What the apps write', 'Uygulamaların yazdıkları'), '/logs/apps', 'logs', true], [t('Stopped by the firewall', 'Güvenlik duvarının durdurdukları'), '/logs', 'logs', can('*')], [t('Requests', 'İstekler'), '/logs/requests', 'logs', can('*')], [t('Gocker itself', "Gocker'ın kendisi"), '/logs/panel', 'logs', can('*')],
  [t('My devices (tunnel)', 'Cihazlarım (tünel)'), '/access/devices', 'access', can('network.manage')], [t('My servers', 'Sunucularım'), '/access/servers', 'access', can('*')],
  [t('Roles', 'Roller'), '/people/roles', 'people', can('users.manage')], [t('Activity', 'Hareketler'), '/people/activity', 'people', can('audit.view')],
  [t('Mail account', 'E-posta hesabı'), '/notifications/mail', 'notifications', can('mail.manage')], [t('Sent mail', 'Giden kutusu'), '/notifications/outbox', 'notifications', can('mail.manage')], [t('Alerts', 'Uyarılar'), '/notifications/channels', 'notifications', can('alerts.manage')], [t('Last messages', 'Son mesajlar'), '/notifications/messages', 'notifications', can('alerts.manage')],
  [t('My account', 'Hesabım'), '/settings/profile', 'settings', true], [t('Devices and keys', 'Oturumlar ve anahtarlar'), '/settings/sessions', 'settings', true], [t('Connect Claude', "Claude'u bağla"), '/settings/assistants', 'settings', true],
  [t('Panel', 'Panel'), '/settings/panel', 'settings', can('settings.manage')], [t('Shared variables', 'Ortak değişkenler'), '/settings/variables', 'settings', can('settings.manage')], [t('Private images', 'Özel imajlar'), '/settings/registries', 'settings', can('settings.manage')], [t('Domains', 'Alan adları'), '/settings/domains', 'settings', can('settings.manage')], [t('Logs and numbers', 'Günlükler ve ölçümler'), '/settings/logs', 'settings', can('settings.manage')],
];
// parts are the pages of one app: they come up once a second word is typed, such as "shop logs".
const parts = (a) => [[t('Versions', 'Sürümler'), 'versions', true], [t('Live output', 'Canlı çıktı') + ' ' + t('Logs', 'Günlükler'), 'logs', true], [t('Visits', 'Ziyaretler'), 'visits', a.web], [t('Variables', 'Değişkenler'), 'variables', a.level === 'manage'], [t('Addresses', 'Adresler'), 'addresses', a.web], [t('Settings', 'Ayarlar'), 'settings', a.level !== 'view']];

export function quickSearch(menu) {
  return dialog(t('Search', 'Ara'), (close) => {
    const pages = menu.filter((m) => typeof m !== 'string' && m[3]), byId = new Map(pages.map((m) => [m[0], m]));
    const entry = (title, below, address, sign, more = '', deep = false) => ({ title, below, address, sign, deep, text: plain([title, below, more].join(' ')), name: plain(title) });
    let all = [...pages.map(([id, sign, label]) => entry(label, '', id === 'home' ? '/' : '/' + id, sign)), ...places().filter((p) => p[3]).map(([title, address, id]) => entry(title, byId.get(id)?.[2] || '', address, byId.get(id)?.[1] || 'open'))];
    let found = [], at = 0;
    const list = h('div', { class: 'found', role: 'listbox', id: 'found', 'aria-label': t('Found', 'Bulunanlar') }), none = h('p', { class: 'muted', role: 'status', hidden: true }, t('Nothing found.', 'Bir şey bulunamadı.'));
    const input = h('input', { class: 'input', type: 'search', autofocus: true, role: 'combobox', 'aria-expanded': 'true', 'aria-controls': 'found', 'aria-autocomplete': 'list', 'aria-label': t('Search', 'Ara'), placeholder: t('An app, a page or a setting', 'Bir uygulama, sayfa ya da ayar'), spellcheck: 'false', autocomplete: 'off', oninput: () => { at = 0; draw(); }, onkeydown: (e) => {
      const step = { ArrowDown: 1, ArrowUp: -1 }[e.key];
      if (step && found.length) { e.preventDefault(); at = (at + step + found.length) % found.length; mark(); } else if (e.key === 'Enter' && !e.isComposing && found[at]) { e.preventDefault(); list.children[at].click(); }
    } });
    const mark = () => { [...list.children].forEach((e, i) => e.setAttribute('aria-selected', String(i === at))); const cur = list.children[at]; if (cur) { input.setAttribute('aria-activedescendant', cur.id); cur.scrollIntoView({ block: 'nearest' }); } else input.removeAttribute('aria-activedescendant'); };
    // What begins with the word comes first. The apps stand in front of the pages in the list, so they also do here.
    const rank = (x, words) => (x.name.startsWith(words[0]) ? 0 : x.name.split(' ').some((w) => w.startsWith(words[0])) ? 1 : 2);
    const draw = () => {
      const words = plain(input.value).split(/\s+/).filter(Boolean);
      found = words.length ? all.filter((x) => (!x.deep || words.length > 1) && words.every((w) => x.text.includes(w))).sort((x, y) => rank(x, words) - rank(y, words)).slice(0, most) : all.filter((x) => !x.deep).slice(0, most);
      // A link, so that a middle click opens another tab.
      fill(list, found.map((x, i) => h('a', { id: 'found-' + i, role: 'option', tabindex: '-1', href: '#' + x.address, onclick: (e) => { if (e.metaKey || e.ctrlKey || e.shiftKey) return; close(); } }, icon(x.sign), h('span', { class: 'grow' }, h('strong', { class: 'break' }, x.title), x.below && h('span', { class: 'small muted' }, ' · ', x.below)))));
      none.hidden = found.length > 0;
      mark();
    };
    draw();
    get('/apps', { quiet: true }).then(({ items }) => {
      const kind = t('App', 'Uygulama');
      all = [...items.map((a) => entry(a.name, a.preview.of ? t('Preview', 'Önizleme') : kind, '/apps/' + a.id, 'box', [a.slug, a.url, a.repoName, ...a.tags].join(' '))), ...items.flatMap((a) => parts(a).filter((p) => p[2]).map(([title, tab]) => entry(a.name, title, `/apps/${a.id}/${tab}`, 'box', '', true))), ...all];
      draw();
    }).catch(() => {}); // the pages can be found all the same
    return [input, list, none];
  });
}
