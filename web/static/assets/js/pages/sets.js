// Packages of variables: a whole .env under a name, written once and used by several projects and apps.
import { get, post, put, del } from '../api.js';
import { t } from '../i18n.js';
import { h, fill, btn, form, field, check, dialog, confirm, toast } from '../ui.js';
import { envEditor } from '../parts.js';
import { can } from '../main.js';
import { late } from './projects.js';

const names = (list) => list.map((k, i) => [i > 0 && ', ', h('span', { class: 'mono' }, k)]);
const keysOf = (v) => (v.keys.length ? names(v.keys) : t('no variables yet', 'henüz değişken yok'));
const href = (u, p) => (u.kind === 'app' ? `#/apps/${u.id}/variables` : '#/projects/' + (u.kind === 'project' ? u.id : p.get(u.id)));

// placesField is the list of all projects, their environments and their apps. What stands inside a chosen place has it
// too, so its boxes are on and cannot be changed. An app that takes only chosen variables of its project is asked by itself.
function placesField(projects, apps, used) {
  const on = new Set(used), rows = [], list = h('div', { class: 'stack-s places' });
  const row = (id, name, depth, above, about) => {
    const el = check('', h('span', { class: 'break' }, name, h('span', { class: 'small muted' }, ' · ', about)), false), input = el.querySelector('input'), r = { id, name, above, el, input };
    el.style.paddingInlineStart = depth * 1.7 + 'rem';
    input.onchange = () => { if (input.checked) on.add(id); else on.delete(id); draw(); };
    rows.push(r);
    return r;
  };
  const inside = (r) => r.above && (on.has(r.above.id) || inside(r.above));
  const draw = () => { for (const r of rows) { const covered = inside(r); r.input.checked = covered || on.has(r.id); r.input.disabled = !!covered; } };
  const own = apps.filter((a) => a.level === 'manage' && !a.preview?.of && !a.follows);
  for (const p of projects) {
    const top = row(p.id, p.name, 0, null, t('Project', 'Proje'));
    for (const e of p.environments) {
      const env = row(e.id, e.name, 1, top, t('Environment', 'Ortam'));
      for (const a of own.filter((x) => x.environmentId === e.id)) {
        const some = !a.takes.includes('*');
        row(a.id, a.name, 2, some ? null : env, some ? t('App, takes only chosen variables of its project', 'Uygulama, projesinden yalnızca seçilen değişkenleri alıyor') : t('App', 'Uygulama')).under = env;
      }
    }
  }
  for (const a of own.filter((x) => !projects.some((p) => p.environments.some((e) => e.id === x.environmentId)))) row(a.id, a.name, 0, null, t('App', 'Uygulama'));
  const none = h('p', { class: 'muted' }, t('Nothing found.', 'Bir şey bulunamadı.'));
  // What is found keeps the places above it, so that one sees where it belongs.
  const show = (q) => {
    const hit = new Set();
    for (const r of rows) if (r.name.toLocaleLowerCase().includes(q)) for (let x = r; x; x = x.above || x.under) hit.add(x);
    for (const r of rows) r.el.hidden = !hit.has(r);
    none.hidden = hit.size > 0;
  };
  fill(list, rows.map((r) => r.el), none);
  draw(); show('');
  const search = rows.length > 8 && h('input', { class: 'input', type: 'search', placeholder: t('Search', 'Ara'), 'aria-label': t('Search projects and apps', 'Proje ve uygulama ara'), oninput: (e) => show(e.target.value.trim().toLocaleLowerCase()) });
  const el = rows.length ? h('div', { class: 'stack-s', role: 'group', 'aria-label': t('Where it is used', 'Nerede kullanılsın') }, search, list)
    : h('p', { class: 'muted' }, t('There is no project and no app yet. You can choose them here later.', 'Henüz proje ya da uygulama yok. Sonra buradan seçebilirsiniz.'));
  return { el, get: () => rows.filter((r) => on.has(r.id) && !inside(r)).map((r) => r.id) };
}

// saved tells what has to be published again after a change.
const saved = async (apps) => { if (apps.length) await late(apps); else toast(t('Saved', 'Kaydedildi')); };

async function edit(v) {
  const [{ items }, { items: projects }, { items: apps }] = await Promise.all([v ? get('/variable-sets/' + v.id) : { items: [] }, get('/projects'), get('/apps')]);
  const editor = envEditor(items, true, true), places = placesField(projects, apps, v ? v.uses.map((u) => u.id) : []);
  const r = await dialog(v ? v.name : t('Add a package', 'Paket ekle'), (close) => form({ footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (f) => {
    const body = { name: f.name, items: editor.get(), uses: places.get() };
    close(await (v ? put('/variable-sets/' + v.id, body) : post('/variable-sets', body)));
  } },
    field('name', t('Name', 'Ad'), { required: true, maxlength: 40, value: v?.name || '', placeholder: t('Mail server', 'Posta sunucusu') }),
    h('div', { class: 'stack-s' }, h('h3', null, t('Variables', 'Değişkenler')), editor.el),
    h('div', { class: 'stack-s' }, h('h3', null, t('Where it is used', 'Nerede kullanılsın')),
      h('p', { class: 'small muted' }, t('Choose as many as you like. Every app in a chosen project gets all variables of this package. A value that stands in the project or the app itself counts more.', 'İstediğiniz kadar seçin. Seçilen projedeki her uygulama bu paketin bütün değişkenlerini alır. Projenin ya da uygulamanın kendisinde yazan değer daha önceliklidir.')), places.el)), { wide: true });
  if (r) await saved(r.apps);
  return r;
}

// packages is the card in the settings.
export async function packages(signal, refresh) {
  const [{ items }, { items: projects }] = await Promise.all([get('/variable-sets', { signal }), get('/projects', { signal })]);
  const of = new Map(projects.flatMap((p) => p.environments.map((e) => [e.id, p.id])));
  const change = async (v) => { if (await edit(v)) refresh(); };
  const remove = async (v) => {
    const n = v.uses.length + v.hidden;
    if (n) return dialog(t('{0} is still used', '{0} hâlâ kullanılıyor', v.name), (close) => h('div', { class: 'stack' }, h('p', null, t('Take it away from all projects and apps first. They keep their present values until they are published again.', 'Önce bütün projelerden ve uygulamalardan ayırın. Yeniden yayınlanana kadar şimdiki değerleriyle çalışırlar.')),
      h('div', { class: 'dlg-foot' }, btn(t('Cancel', 'Vazgeç'), () => close()), btn(t('Choose where it is used', 'Nerede kullanılacağını seç'), () => { close(); change(v); }, { kind: 'primary' }))));
    if (await confirm(t('Delete {0}?', '{0} silinsin mi?', v.name), t('This cannot be undone.', 'Bu geri alınamaz.'), t('Delete', 'Sil'), { danger: true })) { await del('/variable-sets/' + v.id); refresh(); }
  };
  return h('section', { class: 'card flush' }, h('div', { class: 'between' }, h('h2', null, t('Packages of variables', 'Değişken paketleri')), btn(t('Add', 'Ekle'), () => change(), { icon: 'plus', kind: 's', aria: t('Add a package', 'Paket ekle') })),
    h('p', { class: 'muted', style: 'padding:0 1.25rem .8rem' }, t('Put what belongs together under one name, such as everything about your mail server, or paste a whole .env file. Then choose the projects and apps that get it. You change a value here once, for all of them.', 'Birbirine ait olanları tek ad altında toplayın; örneğin posta sunucunuzla ilgili her şeyi. Bütün bir .env dosyasını da yapıştırabilirsiniz. Sonra onu alacak projeleri ve uygulamaları seçin. Bir değeri burada bir kez değiştirirsiniz, hepsi için geçerli olur.')),
    h('div', { class: 'list' }, items.map((v) => h('div', null, h('div', { class: 'grow' }, h('strong', { class: 'break' }, v.name), h('div', { class: 'small muted break' }, keysOf(v)),
      h('div', { class: 'small muted break' }, v.uses.length + v.hidden ? [t('connected to', 'bağlı olduğu yerler:'), ' ', v.uses.map((u, i) => [i > 0 && ', ', h('a', { href: href(u, of) }, u.name)]), v.hidden > 0 && ` +${v.hidden}`] : t('not connected yet', 'henüz bir yere bağlı değil'))),
      btn(t('Change', 'Değiştir'), () => change(v), { kind: 's quiet', aria: t('Change {0}', '{0} değiştir', v.name) }), btn('', () => remove(v), { icon: 'trash', kind: 's quiet icon', aria: t('Delete {0}', '{0} sil', v.name) })))));
}

// packagesField shows the packages of one project, environment or app, and lets people choose who manage them.
// save() connects and takes away what was changed, and returns the apps that have to be published again.
export async function packagesField(place, sets, signal) {
  const all = can('settings.manage') ? (await get('/variable-sets', { signal })).items : sets;
  if (!all.length) return null;
  const boxes = all.map((v) => [v.id, check('', h('span', { class: 'break' }, v.name), sets.some((x) => x.id === v.id), keysOf(v))]);
  const el = h('div', { class: 'stack-s' }, h('h3', null, t('Packages of variables', 'Değişken paketleri')), h('div', { class: 'stack-s', role: 'group', 'aria-label': t('Packages of variables', 'Değişken paketleri') }, boxes.map(([, box]) => box)),
    h('p', { class: 'small muted' }, can('settings.manage') ? [t('Their values are written once for all.', 'Değerleri herkes için bir kez yazılır.'), ' ', h('a', { href: '#/settings/variables' }, t('See the packages', 'Paketleri gör'))]
      : t('You can take one away here. Only somebody who manages the panel\'s settings can add one.', 'Buradan birini ayırabilirsiniz. Yenisini yalnızca panel ayarlarını yönetebilen biri ekleyebilir.')));
  return { el, async save() {
    const apps = new Map();
    for (const [id, box] of boxes) {
      const now = box.querySelector('input').checked, before = sets.some((x) => x.id === id), path = `/variable-sets/${id}/uses/${place}`;
      if (now !== before) for (const a of (await (now ? put(path, {}) : del(path))).apps) apps.set(a.id, a);
    }
    return [...apps.values()];
  } };
}
