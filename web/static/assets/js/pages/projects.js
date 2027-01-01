// Projects: apps that belong together, and the places where they run.
import { get, post, put, patch, del } from '../api.js';
import { t, tx } from '../i18n.js';
import { h, fill, btn, card, head, note, form, field, check, dialog, confirm, toast, empty, meter, status } from '../ui.js';
import { icon } from '../icons.js';
import { can } from '../main.js';
import { envEditor } from '../parts.js';
import { packagesField } from './sets.js';
import { appCard, watchApps, watchUsage } from './home.js';
import { withoutPreviews } from './previews.js';

const nameIt = (title, value, label, save) => dialog(title, (close) => form({ label, footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (v) => { await save(v.name); close(true); } },
  field('name', t('Name', 'Ad'), { value, maxlength: 40 })));

export const allProjects = (signal) => get('/projects', { signal }).then((r) => r.items);

// environmentField asks where an app belongs. It is there only when there is something to choose.
export function environmentField(items, now, o = {}) {
  const open = items.flatMap((p) => p.environments.filter((e) => e.level === 'manage' || e.id === now).map((e) => [e.id, `${p.name} / ${e.name}`]));
  return open.length > 0 && field('environmentId', t('Project', 'Proje'), { value: now, options: [['', t('In no project', 'Hiçbir projede')], ...open], help: t('It gets the variables that are written there.', 'Orada yazılı değişkenleri alır.'), ...o });
}

// givenList shows the variables an app or an environment has from a project.
export const givenList = (list, text) => list.length > 0 && h('div', { class: 'stack-s', style: 'margin-bottom:1rem' }, h('p', { class: 'muted' }, text),
  h('div', { class: 'list' }, list.map((v) => h('div', null, h('span', { class: 'mono break grow' }, v.key, v.secret ? '' : ' = ' + v.value), v.secret && h('span', { class: 'tag' }, t('secret', 'gizli'))))));

// takesField lets a person choose which of these variables an app gets. vars: [{key, value, secret}], takes: names or ['*'].
// pick() gives the same list back. A name that is not there yet stays in it: the app gets that variable once somebody adds it.
export function takesField(vars, takes, own = []) {
  const every = takes.includes('*'), later = every ? [] : takes.filter((k) => !vars.some((v) => v.key === k));
  const about = (v) => (own.includes(v.key) ? t('The app has a value of its own for it.', 'Uygulamanın bunun için kendi değeri var.') : v.secret ? t('secret', 'gizli') : v.value);
  const boxes = [...vars.map((v) => [v.key, check('', h('span', { class: 'mono break' }, v.key), every || takes.includes(v.key), about(v))]),
    ...later.map((k) => [k, check('', h('span', { class: 'mono break' }, k), true, t('The project does not have it yet.', 'Projede henüz yok.'))])];
  const list = h('div', { class: 'stack-s picks', role: 'group', 'aria-label': t('Variables of the project', 'Projenin değişkenleri'), hidden: every }, boxes.map(([, el]) => el));
  const all = check('', t('All variables of its project', 'Projesinin bütün değişkenleri'), every, t('Also those that are added later. Turn it off to give this app only what it needs.', 'Sonradan eklenenler de dahil. Bu uygulamaya yalnızca gerekeni vermek için kapatın.'));
  const on = all.querySelector('input');
  on.onchange = () => { list.hidden = on.checked; };
  return { el: h('div', { class: 'stack-s' }, all, list), pick: () => (on.checked ? ['*'] : boxes.filter(([, el]) => el.querySelector('input').checked).map(([k]) => k)) };
}

// late names the apps that run with older values, and publishes them again.
export const late = (apps) => dialog(t('Saved', 'Kaydedildi'), (close) => {
  const mine = apps.filter((a) => a.level !== 'view');
  return h('div', { class: 'stack' }, h('p', null, t('These apps get the new values when they are published again:', 'Şu uygulamalar yeni değerleri yeniden yayınlanınca alır:')),
    h('ul', { style: 'margin:0;padding-inline-start:1.2rem' }, apps.map((a) => h('li', null, h('a', { href: '#/apps/' + a.id }, a.name)))),
    h('div', { class: 'dlg-foot' }, btn(t('Later', 'Sonra'), () => close()), mine.length > 0 && btn(t('Publish them now', 'Şimdi yayınla'), async () => {
      const failed = [];
      for (const a of mine) await post(`/apps/${a.id}/deploy`, {}).catch((e) => failed.push(`${a.name}: ${e.message}`));
      close();
      if (failed.length) dialog(t('Not all of them', 'Hepsi olmadı'), () => note('warn', failed.map((f) => h('p', null, f)))); else toast(t('They are being published', 'Yayınlanıyorlar'));
    }, { kind: 'primary' })));
});

// variables edits what every app in a project or an environment gets.
async function variables(path, title, whole) {
  const { items, given = [], sets } = await get(path + '/env'), editor = envEditor(items, true, true), packs = await packagesField(path.split('/').pop(), sets);
  const r = await dialog(title, (close) => form({ footClass: 'dlg-foot', cancel: () => close(), onsubmit: async () => {
    const { apps } = await put(path + '/env', { items: editor.get() }), more = await packs?.save() || [];
    close({ apps: [...apps, ...more.filter((a) => !apps.some((x) => x.id === a.id))] });
  } },
    h('p', { class: 'muted' }, whole ? t('Every app in this project gets them, in all of its environments. What stands in an environment or in the app itself counts more.', 'Bu projedeki her uygulama, tüm ortamlarda bunları alır. Ortamda ya da uygulamanın kendisinde yazan daha önceliklidir.')
      : t('Every app in this environment gets them. What stands in the app itself counts more.', 'Bu ortamdaki her uygulama bunları alır. Uygulamanın kendisinde yazan daha önceliklidir.')),
    givenList(given.filter((v) => !items.some((i) => i.key === v.key)), whole ? t('These come from its packages:', 'Bunlar paketlerinden geliyor:') : t('These come from the whole project or from packages:', 'Bunlar projenin tamamından ya da paketlerden geliyor:')), editor.el, packs?.el), { wide: true });
  if (!r) return;
  if (r.apps.length) await late(r.apps); else toast(t('Saved', 'Kaydedildi'));
}

const hostsNote = (hosts) => hosts.length > 0 && note('warn', h('p', null, t('These apps run without a container, directly on the machine, so they cannot be kept apart: {0}', 'Şu uygulamalar konteynersiz, doğrudan makinede çalıştığı için ayrı tutulamaz: {0}', hosts.join(', '))));
const looseNote = (loose) => loose && note('warn', h('p', null, t('On a machine of this project, Docker or Podman does not separate networks completely. That is so with Docker Desktop, and for compose apps with Podman. There the apps no longer find each other by name, but a way over an address may stay open.', 'Bu projenin bir makinesinde Docker ya da Podman ağları tam olarak ayırmıyor. Docker Desktop\'ta ve Podman ile çalışan compose uygulamalarında durum böyledir. Orada uygulamalar birbirini adıyla bulamaz, ama bir adres üzerinden yol açık kalabilir.')));

// keepApart says what happens before it changes the network of a project.
async function keepApart(p) {
  const on = !p.apart, v = on ? (await get(`/projects/${p.id}/apart`)).item : null;
  return dialog(on ? t('Keep {0} apart?', '{0} ayrı tutulsun mu?', p.name) : t('Let {0} back to the others?', '{0} diğerlerinin yanına dönsün mü?', p.name), (close) => h('div', { class: 'stack' },
    h('p', null, on ? t('The apps of this project get a network of their own. They reach each other as before, under the same short names. Apps of other projects no longer reach them there, and the other way round. Visitors, tasks, backups and gocker connect go on working.', 'Bu projenin uygulamaları kendilerine ait bir ağ alır. Birbirlerine eskisi gibi, aynı kısa adlarla ulaşırlar. Başka projelerin uygulamaları onlara orada artık ulaşamaz, onlar da diğerlerine ulaşamaz. Ziyaretçiler, görevler, yedekler ve gocker connect çalışmaya devam eder.')
      : t('The apps of this project share the network with all other apps again. They reach each other, and everybody else in that network.', 'Bu projenin uygulamaları ağı yeniden bütün diğer uygulamalarla paylaşır. Birbirlerine ve o ağdaki herkese ulaşırlar.')),
    h('p', null, t('Running apps change their network without a restart. Connections that are open at that moment break, and a page may not answer for a few seconds. In rare cases Docker loses the port of an app; then that app is started again.', 'Çalışan uygulamalar yeniden başlatılmadan ağ değiştirir. O anda açık olan bağlantılar kopar, bir sayfa birkaç saniye yanıt vermeyebilir. Docker nadiren bir uygulamanın portunu kaybeder; o zaman o uygulama yeniden başlatılır.')),
    on && (v.cuts.length > 0 || v.unseen > 0) && note('warn', h('p', null, t('These apps seem to use each other and will no longer reach each other:', 'Şu uygulamalar birbirini kullanıyor gibi görünüyor ve artık birbirine ulaşamayacak:')),
      h('ul', { style: 'margin:0;padding-inline-start:1.2rem' }, v.cuts.map((c) => h('li', null, `${c.from} → ${c.to}`)), v.unseen > 0 && h('li', null, t('and {0} more with apps that you may not see', 've göremediğiniz uygulamalarla {0} tane daha', v.unseen)))),
    on && hostsNote(v.hosts), on && looseNote(v.loose),
    on && h('p', { class: 'small muted' }, t('This separates networks, not machines. Containers of one machine still share its kernel, so it does not replace a machine of its own for people you do not trust.', 'Bu, makineleri değil ağları ayırır. Bir makinedeki konteynerler aynı çekirdeği paylaşmaya devam eder; bu yüzden güvenmediğiniz kişiler için ayrı bir makinenin yerini tutmaz.')),
    h('div', { class: 'dlg-foot' }, btn(t('Cancel', 'Vazgeç'), () => close()), btn(on ? t('Keep it apart', 'Ayrı tut') : t('Share the network', 'Ağı paylaş'), async () => { await put(`/projects/${p.id}/apart`, { apart: on }); close(true); }, { kind: 'primary' }))));
}

// The limits of a project: what they are, how much is used, and how they are written.
const bounds = [
  { key: 'memoryMb', name: () => t('Memory', 'Bellek'), show: (n) => `${n} MB` },
  { key: 'cpuMilli', name: () => t('Processor', 'İşlemci'), show: (n) => t('{0} cores', '{0} çekirdek', n / 1000) },
  { key: 'apps', name: () => t('Apps', 'Uygulamalar'), show: (n) => String(n) },
];

const setLimits = (p) => dialog(t('Limits for {0}', '{0} için sınırlar', p.name), (close) => form({ footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (v) => {
  await put(`/projects/${p.id}/limits`, { memoryMb: Number(v.memoryMb) || 0, cpuMilli: Number(v.cpuMilli) || 0, apps: Number(v.apps) || 0 });
  close(true);
} }, h('p', { class: 'muted' }, t('For all apps of this project together, with their copies and previews. 0 = no limit.', 'Bu projenin bütün uygulamaları için, kopyaları ve önizlemeleriyle birlikte. 0 = sınırsız.')),
field('memoryMb', t('Memory (MB)', 'Bellek (MB)'), { type: 'number', min: 0, value: p.limits.memoryMb }),
field('cpuMilli', t('Processor', 'İşlemci'), { type: 'number', min: 0, step: 100, value: p.limits.cpuMilli, help: t('1000 = one core, 0 = no limit', '1000 = bir çekirdek, 0 = sınırsız') }),
field('apps', t('Number of apps', 'Uygulama sayısı'), { type: 'number', min: 0, value: p.limits.apps }),
h('p', { class: 'small muted' }, t('With a limit for memory or processor, every app of the project needs one of its own, and only apps in a single container fit in. Apps that are there already go on running, also above a new limit.', 'Bellek ya da işlemci sınırı varsa projedeki her uygulamanın kendi sınırı olmalı ve yalnızca tek konteynerli uygulamalar eklenebilir. Zaten var olan uygulamalar, yeni sınırın üstünde kalsalar da çalışmaya devam eder.'))));

// limitFields ask for the limits of an app that its project wants to know.
export function limitFields(p) {
  const want = p ? bounds.filter((b) => b.key !== 'apps' && p.limits[b.key] > 0) : [], left = (b) => b.show(Math.max(p.limits[b.key] - p.used[b.key], 0));
  return want.map((b) => field(b.key, b.key === 'cpuMilli' ? t('Processor limit (1000 = one core)', 'İşlemci sınırı (1000 = bir çekirdek)') : t('Memory limit (MB)', 'Bellek sınırı (MB)'),
    { type: 'number', min: 0, help: t('The project {0} has a limit, so the app needs one too. {1} are left.', '{0} projesinin sınırı var, bu yüzden uygulamanın da olmalı. Kalan: {1}.', p.name, left(b)) }));
}

const counted = (n) => t(n === 1 ? '1 variable' : '{0} variables', '{0} değişken', n);
const above = (p) => bounds.some((b) => p.limits[b.key] > 0 && p.used[b.key] > p.limits[b.key]);

export default async function projects({ params, signal, refresh }) {
  const items = await allProjects(signal);
  if (params.id) return one(items.find((p) => p.id === params.id), signal, refresh);
  const create = () => dialog(t('New project', 'Yeni proje'), (close) => form({ label: t('Create', 'Oluştur'), footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (v) => { const { item } = await post('/projects', { name: v.name, environments: v.environments.split(',').map((x) => x.trim()).filter(Boolean) }); close(); location.hash = '#/projects/' + item.id; } },
    field('name', t('Name', 'Ad'), { maxlength: 40, placeholder: t('Shop', 'Mağaza') }),
    field('environments', t('Its environments', 'Ortamları'), { value: t('Live, Test', 'Canlı, Test'), help: t('The places where its apps run, with commas between them. You can change this later.', 'Uygulamalarının çalıştığı yerler, virgülle ayrılmış. Sonra değiştirebilirsiniz.') })));
  const facts = (p) => {
    const apps = p.environments.reduce((n, e) => n + e.used, 0), vars = p.environments.reduce((n, e) => n + e.variables, p.variables);
    return [t(apps === 1 ? '1 app' : '{0} apps', '{0} uygulama', apps), t(p.environments.length === 1 ? '1 environment' : '{0} environments', '{0} ortam', p.environments.length), p.level === 'manage' && counted(vars)].filter(Boolean).join(' · ');
  };
  const row = (p) => h('a', { href: '#/projects/' + p.id }, h('span', { class: 'tile' }, icon('stack')), h('div', { class: 'grow' }, h('strong', { class: 'break' }, p.name), h('div', { class: 'small muted' }, facts(p))),
    above(p) && status('warn', t('Above its limit', 'Sınırının üstünde')), p.apart && h('span', { class: 'tag' }, t('kept apart', 'ayrı tutuluyor')), icon('next'));
  const list = h('div', { class: 'list' });
  const draw = (q) => { const found = items.filter((p) => [p.name, ...p.environments.map((e) => e.name)].join(' ').toLocaleLowerCase().includes(q)); fill(list, found.length ? found.map(row) : h('p', { class: 'muted' }, t('Nothing found.', 'Bir şey bulunamadı.'))); };
  draw('');
  const add = can('settings.manage') && btn(t('New project', 'Yeni proje'), create, { icon: 'plus', kind: 'primary' });
  return [
    head(t('Projects', 'Projeler'), t('Keep apps together that belong together, and tests apart from what your visitors see.', 'Birbirine ait uygulamaları bir arada, denemeleri ziyaretçilerinizin gördüğünden ayrı tutun.'), items.length ? add : null),
    items.length > 8 && h('input', { class: 'input', type: 'search', style: 'max-width:340px', placeholder: t('Search', 'Ara'), 'aria-label': t('Search projects', 'Projelerde ara'), oninput: (e) => draw(e.target.value.trim().toLocaleLowerCase()) }),
    items.length ? [h('div', { class: 'card flush' }, list), h('p', { class: 'small muted' }, t('You choose where an app belongs in its settings. There you can also make a copy of it, for example for tests.', 'Bir uygulamanın nereye ait olduğunu ayarlarında seçersiniz. Orada kopyasını da çıkarabilirsiniz, örneğin denemeler için.'))]
      : card(null, empty(t('No projects yet', 'Henüz proje yok'), t('You do not need one for a few apps. A project helps when several belong together, or when you want to try new versions beside the live ones: it has environments such as Live and Test, and each keeps its own variables.', 'Birkaç uygulama için gerekmez. Birçok uygulama birbirine aitse ya da yeni sürümleri canlının yanında denemek istiyorsanız işe yarar: projenin Canlı ve Test gibi ortamları olur, her biri kendi değişkenlerini tutar.'), add, true)),
  ];
}

// one is the page of a project: its apps by environment, and a card for everything that counts for all of them.
async function one(p, signal, refresh) {
  if (!p) throw Object.assign(new Error(t('This project does not exist, or you may not see it.', 'Böyle bir proje yok ya da görme izniniz yok.')), { status: 404 });
  const manage = p.level === 'manage', may = can('settings.manage'), path = '/projects/' + p.id;
  const [apps, apart] = await Promise.all([get('/apps', { signal }), p.apart && p.level !== 'none' ? get(path + '/apart', { signal }).then((r) => r.item, () => null) : null]);
  watchApps(signal, refresh, 1200);
  watchUsage(signal);
  const rename = async (at, name) => { if (await nameIt(t('Rename', 'Yeniden adlandır'), name, t('Save', 'Kaydet'), (v) => patch(at, { name: v }))) refresh(); };
  const remove = async (at, name) => {
    if (!await confirm(t('Delete {0}?', '{0} silinsin mi?', name), t('Its variables are deleted too. This only works when no app is in it.', 'Değişkenleri de silinir. Yalnızca içinde uygulama yoksa olur.'), t('Delete', 'Sil'), { danger: true })) return;
    await del(at);
    if (at === path) location.hash = '#/projects'; else refresh();
  };
  const edit = async (at, title, whole) => { await variables(at, title, whole); refresh(); };
  const titled = (title, action, ...body) => h('section', { class: 'card' }, h('div', { class: 'between' }, h('h2', null, title), action), h('div', { class: 'stack-s' }, body));

  const place = (e) => {
    const [mine] = withoutPreviews(apps.items.filter((a) => a.environmentId === e.id)), at = '/environments/' + e.id, own = e.level === 'manage';
    return h('section', { class: 'stack-s' }, h('div', { class: 'between' }, h('h2', { class: 'break' }, e.name), h('div', { class: 'row' },
      own && can('apps.create') && btn(t('New app here', 'Buraya yeni uygulama'), null, { href: '#/apps/new?in=' + e.id, icon: 'plus', kind: 's' }),
      own && btn(t('Rename', 'Yeniden adlandır'), () => rename(at, e.name), { kind: 's quiet', aria: t('Rename {0}', '{0} adını değiştir', e.name) }),
      manage && p.environments.length > 1 && !e.used && btn('', () => remove(at, e.name), { icon: 'trash', kind: 'quiet icon s', aria: t('Delete {0}', '{0} sil', e.name) }))),
    mine.length ? h('div', { class: 'grid' }, mine.map(appCard)) : h('div', { class: 'card muted' }, e.used ? t('Its apps are not open to you.', 'Uygulamaları size açık değil.') : t('No apps yet', 'Henüz uygulama yok')));
  };

  const set = (name, about, at, title, whole, n) => h('div', null, h('div', { class: 'grow' }, h('strong', { class: 'break' }, name), h('div', { class: 'small muted break' }, counted(n), about)), btn(t('Change', 'Değiştir'), () => edit(at, title, whole), { kind: 's', aria: t('Change the variables of {0}', '{0} değişkenlerini değiştir', name) }));
  const placed = p.environments.filter((e) => e.level === 'manage');
  const vars = placed.length > 0 && h('section', { class: 'card flush' }, h('div', { class: 'between' }, h('h2', null, t('Variables', 'Değişkenler'))), h('div', { class: 'list' },
    manage && set(t('For the whole project', 'Projenin tamamı için'), '', path, p.name, true, p.variables),
    placed.map((e) => { const some = e.apps.filter((a) => a.picks).map((a) => a.name); return set(e.name, some.length > 0 && ' · ' + t('these apps get only chosen ones: {0}', 'yalnızca seçilenleri alan uygulamalar: {0}', some.join(', ')), '/environments/' + e.id, `${p.name} / ${e.name}`, false, e.variables); })));

  const network = (p.apart || manage) && titled(t('Keep this project apart', 'Bu projeyi ayrı tut'),
    manage && btn(p.apart ? t('Turn off', 'Kapat') : t('Turn on', 'Aç'), async () => { if (await keepApart(p)) { toast(t('Saved. The apps follow within a few seconds.', 'Kaydedildi. Uygulamalar birkaç saniye içinde uyar.')); refresh(); } }, { kind: 's', aria: p.apart ? t('No longer keep {0} apart', '{0} artık ayrı tutulmasın', p.name) : t('Keep {0} apart', '{0} ayrı tutulsun', p.name) }),
    h('p', { class: 'muted' }, p.apart ? t('On: its apps and those of other projects do not reach each other in the network.', 'Açık: uygulamaları ve başka projelerin uygulamaları ağda birbirine ulaşamaz.') : t('Off: its apps share a network with all other apps.', 'Kapalı: uygulamaları ağı bütün diğer uygulamalarla paylaşıyor.')),
    apart && [apart.waiting.length > 0 && note('warn', apart.waiting.map((w) => h('p', null, tx(w)))), hostsNote(apart.hosts), looseNote(apart.loose)]);

  const bound = bounds.filter((b) => p.limits[b.key] > 0);
  const limits = (may || bound.length > 0) && titled(t('Limits for the whole project', 'Projenin tamamı için sınırlar'),
    may && btn(t('Change', 'Değiştir'), async () => { if (await setLimits(p)) { toast(t('Saved', 'Kaydedildi')); refresh(); } }, { kind: 's', aria: t('Change the limits of {0}', '{0} sınırlarını değiştir', p.name) }),
    !bound.length && h('p', { class: 'muted' }, t('None: its apps may take what the machine has.', 'Yok: uygulamaları makinede ne varsa kullanabilir.')),
    bound.map((b) => h('div', { class: 'small stack-xs' }, h('div', null, t('{0}: {1} of {2}', '{0}: {1} / {2}', b.name(), b.show(p.used[b.key]), b.show(p.limits[b.key]))), meter(Math.min(100, p.used[b.key] / p.limits[b.key] * 100), b.name()))),
    bound.some((b) => b.key !== 'apps') && h('p', { class: 'small muted' }, t('This counts what the settings of the apps allow, not what they use at the moment. Every copy counts.', 'Burada sayılan, uygulamaların o anda kullandığı değil, ayarlarının izin verdiği miktardır. Her kopya sayılır.')),
    above(p) && note('warn', h('p', null, t('The project is above its limit. Its apps go on running, but none can be added or made bigger.', 'Proje sınırının üstünde. Uygulamaları çalışmaya devam eder ama yenisi eklenemez, var olanlar büyütülemez.'))),
    p.used.bare > 0 && note('warn', h('p', null, t('Apps without a limit of their own: {0}. They go on running and may take more than the project is allowed. Give them a limit in their settings; apps with several containers or without one cannot have one here.', 'Kendi sınırı olmayan uygulama sayısı: {0}. Çalışmaya devam ederler ve projeye izin verilenden fazlasını kullanabilirler. Ayarlarından bir sınır verin; birkaç konteynerli ya da konteynersiz uygulamalara burada sınır verilemez.', p.used.bare))));

  const free = p.environments.every((e) => !e.used);
  return [
    head(p.name, null, manage && [btn(t('Rename', 'Yeniden adlandır'), () => rename(path, p.name), { kind: 'quiet', aria: t('Rename {0}', '{0} adını değiştir', p.name) }),
      btn(t('Add an environment', 'Ortam ekle'), async () => { if (await nameIt(t('Add an environment', 'Ortam ekle'), '', t('Add', 'Ekle'), (name) => post(path + '/environments', { name }))) refresh(); }, { icon: 'plus' })], ['#/projects', t('Projects', 'Projeler')]),
    p.environments.map(place), vars, network, limits,
    manage && titled(t('Delete this project', 'Bu projeyi sil'), btn(t('Delete', 'Sil'), () => remove(path, p.name), { kind: 'danger', icon: 'trash', disabled: !free }),
      h('p', { class: 'muted' }, free ? t('Its environments and variables go with it.', 'Ortamları ve değişkenleri de silinir.') : t('This works once no app is in it. Move its apps elsewhere in their settings, or delete them.', 'İçinde uygulama kalmayınca silinebilir. Uygulamalarını ayarlarından başka yere taşıyın ya da silin.'))),
  ];
}
