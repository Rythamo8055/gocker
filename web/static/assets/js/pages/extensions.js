// Extensions: parts of Gocker that not everybody needs. Off means that nothing of it runs.
import { get, put, post, del, ensureConfirmed } from '../api.js';
import { t, tx, ago, bytes, num } from '../i18n.js';
import { h, fill, btn, card, check, choices, command, confirm, dialog, empty, field, form, head, note, status, toast } from '../ui.js';
import { icon } from '../icons.js';
import google, { ISSUER } from './google.js';

const known = () => ({ google: { icon: 'key', name: t('Sign in with Google', 'Google ile giriş'), text: t('People with an account here get in with one click. A short guide sets it up.', 'Burada hesabı olanlar tek tıkla girer. Kısa bir rehberle kurulur.') }, repos: { icon: 'code', name: t('Copies of your repositories', 'Depolarınızın kopyası'), text: t('Keeps the connected repositories on this machine as a backup: every branch and tag, with the whole history.', 'Bağlı depoları yedek olarak bu makinede tutar: bütün dallar ve etiketler, tüm geçmişiyle.') } });

export default async function extensions(o) {
  if (o.params.id === 'repos') return repos(o);
  if (o.params.id === 'google') return google(o);
  if (o.params.id) throw Object.assign(new Error(t('This page does not exist.', 'Böyle bir sayfa yok.')), { status: 404 });
  const [{ items }, p] = await Promise.all([get('/extensions', { signal: o.signal }), get('/settings/oidc', { signal: o.signal })]), all = known();
  items.push({ id: 'google', on: p.on && p.issuer === ISSUER }); // a sign-in of the settings, so the server lists it there
  return [
    head(t('Extensions', 'Eklentiler'), t('Things not everybody needs. While one is off, nothing of it runs and it takes no memory.', 'Herkesin ihtiyaç duymadığı özellikler. Kapalı bir eklentinin hiçbir parçası çalışmaz, bellek kullanmaz.')),
    h('section', { class: 'card flush' }, h('div', { class: 'list' }, items.filter((i) => all[i.id]).map((i) => h('a', { href: '#/extensions/' + i.id }, icon(all[i.id].icon), h('div', { class: 'grow' }, h('strong', null, all[i.id].name), h('div', { class: 'small muted' }, all[i.id].text)), i.on ? status('ok', t('On', 'Açık')) : status('', t('Off', 'Kapalı')), icon('next'))))),
  ];
}

async function repos({ signal }) {
  let v = await get('/extensions/repos', { signal }), timer;
  const list = h('div'), top = h('div', { class: 'row' }), settings = h('div');
  const working = () => v.on && (v.doing || v.waiting > 0 || v.items.some((i) => i.active && i.repoId && !i.triedAt && !v.problem.en));

  // Only the list is drawn again while copies are made, so half-changed settings stay as they are.
  async function reload() {
    clearTimeout(timer);
    const n = document.hidden ? null : await get('/extensions/repos', { signal }).catch(() => null);
    if (signal.aborted) return;
    if (n) { v = n; draw(); }
    if (!n || working()) timer = setTimeout(reload, 2500);
  }
  signal.addEventListener('abort', () => clearTimeout(timer));
  const got = (n) => { v = n; draw(); clearTimeout(timer); if (working()) timer = setTimeout(reload, 1500); };

  const download = async (i) => { if (await ensureConfirmed()) h('a', { href: `/api/v1/extensions/repos/copies/${i.id}/download`, download: true }).click(); };
  const remove = async (i) => { if (await confirm(t('Delete this copy?', 'Bu kopya silinsin mi?'), t('The copy of {0} is deleted from this machine with its whole history. This cannot be undone. The repository on the Git server is not touched.', '{0} deposunun bu makinedeki kopyası tüm geçmişiyle silinir. Bu geri alınamaz. Git sunucusundaki depoya dokunulmaz.', i.name), t('Delete', 'Sil'), { danger: true })) got(await del('/extensions/repos/copies/' + i.id)); };
  const back = (i) => dialog(t('Get {0} back', '{0} deposunu geri getir', i.name), (close) => h('div', { class: 'stack' },
    h('p', { class: 'muted' }, t('The copy is a normal Git repository. On this machine you can work with it at once:', 'Kopya, normal bir Git deposudur. Bu makinede hemen kullanabilirsiniz:')),
    command(`git clone "${i.place}"`),
    h('p', { class: 'muted' }, t('To put everything into a new, empty repository, for example at another company:', 'Her şeyi, örneğin başka bir şirketteki yeni ve boş bir depoya koymak için:')),
    command(`git -C "${i.place}" push NEW-ADDRESS "refs/heads/*" "refs/tags/*"`),
    i.kept > 0 && [h('p', { class: 'muted' }, t('{0} earlier states of deleted or rewritten branches and tags are only here. This lists them; “git branch rescued NAME” in the copy makes one a branch again:', 'Silinen ya da geçmişi değiştirilen dal ve etiketlerin {0} eski hâli yalnızca burada. Bu komut onları listeler; kopyanın içinde “git branch kurtarilan AD” yazınca biri yeniden dal olur:', num(i.kept))), command(`git -C "${i.place}" for-each-ref refs/kept`)],
    h('p', { class: 'small muted' }, t('“Download” gives you all of it as one file. On another computer, “git clone” works with that file just as with an address.', '“İndir” hepsini tek dosya olarak verir. Başka bir bilgisayarda “git clone” bu dosyayla da bir adresle olduğu gibi çalışır.')),
    h('div', { class: 'dlg-foot' }, btn(t('Download', 'İndir'), () => download(i)), btn(t('Close', 'Kapat'), () => close(), { kind: 'primary' }))));

  const state = (i) => v.doing === i.id ? ['busy', t('Copying', 'Kopyalanıyor')]
    : !i.repoId ? ['', t('Not connected any more', 'Artık bağlı değil')]
      : !i.active || !v.on ? ['', t('Not renewed', 'Yenilenmiyor')]
        : tx(i.error) ? ['bad', t('Failed', 'Başarısız')]
          : i.okAt ? ['ok', t('Up to date', 'Güncel')] : ['busy', t('Waiting', 'Bekliyor')];
  const facts = (i) => i.okAt ? [t('copied {0}', 'kopyalandı: {0}', ago(i.okAt)), bytes(i.size), t('{0} branches, {1} tags', '{0} dal, {1} etiket', num(i.branches), num(i.tags)), i.kept > 0 && t('{0} earlier states kept', '{0} eski hâl saklandı', num(i.kept))].filter(Boolean).join(' · ') : t('No copy yet', 'Henüz kopya yok');

  function draw() {
    fill(top, v.on && btn(t('Copy now', 'Şimdi kopyala'), async () => { got(await post('/extensions/repos/run')); toast(t('Started', 'Başladı')); }, { kind: 'primary', icon: 'archive' }));
    fill(list, v.on && tx(v.problem) && note('bad', tx(v.problem)),
      v.items.length > 0 ? h('section', { class: 'card flush' }, h('div', { class: 'list' }, v.items.map((i) => h('div', null, icon('code'), h('div', { class: 'grow' }, h('strong', { class: 'break' }, i.name), h('div', { class: 'small muted break' }, facts(i)),
        tx(i.error) && i.repoId && i.active && v.on && h('div', { class: 'small break', style: 'color:var(--bad)' }, tx(i.error)),
        i.large && h('div', { class: 'small muted' }, t('Large files kept with Git LFS are not in the copy.', 'Git LFS ile tutulan büyük dosyalar kopyada yok.'))),
      status(...state(i)), i.okAt > 0 && btn(t('Get it back', 'Geri getir'), () => back(i), { kind: 's' }),
      (!i.active || !i.repoId || !v.on) && v.doing !== i.id && btn('', () => remove(i), { icon: 'trash', kind: 's quiet icon', aria: t('Delete the copy of {0}', '{0} kopyasını sil', i.name) })))))
        : v.on && h('div', { class: 'card' }, empty(t('Nothing to copy yet', 'Henüz kopyalanacak bir şey yok'), v.repos.length ? t('Choose at least one repository above.', 'Yukarıdan en az bir depo seçin.') : t('Connect your GitHub account or a repository first.', 'Önce GitHub hesabınızı ya da bir depo bağlayın.'), !v.repos.length && btn(t('Connect', 'Bağla'), null, { href: '#/repos', kind: 'primary' }))));
  }

  function drawSettings() {
    const chosen = new Set(v.items.filter((i) => i.active && i.repoId).map((i) => i.repoId));
    const some = h('fieldset', { class: 'bare stack-s', hidden: v.all }, v.repos.map((r) => check('repo_' + r.id, r.name, chosen.has(r.id))));
    const rest = h('div', { class: 'form', hidden: !v.on },
      choices('which', t('Which repositories', 'Hangi depolar'), [{ value: 'all', title: t('All connected ones', 'Bağlı olanların hepsi'), text: t('Also those you connect later.', 'Sonradan bağladıklarınız da.') }, { value: 'some', title: t('Only some', 'Yalnızca bazıları'), text: t('You choose them.', 'Siz seçersiniz.') }], v.all ? 'all' : 'some', (x) => { some.hidden = x === 'all'; }),
      some,
      field('hours', t('How often', 'Ne sıklıkla'), { value: v.hours, options: [[1, t('Every hour', 'Her saat')], [6, t('Every 6 hours', '6 saatte bir')], [24, t('Every day', 'Her gün')], [168, t('Every week', 'Her hafta')]], help: t('Only what is new is downloaded.', 'Yalnızca yeni olanlar indirilir.') }),
      field('folder', t('Folder', 'Klasör'), { value: v.folder, placeholder: v.usual, mono: true, help: t('Empty means Gocker’s own folder. A folder on another disk also helps when this disk breaks. After a change the copies are made again there; the old ones stay where they are.', 'Boş bırakırsanız Gocker’ın kendi klasörü kullanılır. Başka bir diskteki klasör, bu disk bozulursa da işe yarar. Değiştirince kopyalar orada yeniden alınır, eskileri yerinde kalır.') }));
    const on = check('on', t('Keep copies of my repositories', 'Depolarımın kopyasını tut'), v.on, t('Off at first. Gocker needs the program “git” for it.', 'Başta kapalıdır. Gocker bunun için “git” programını kullanır.'));
    on.querySelector('input').addEventListener('change', (e) => { rest.hidden = !e.target.checked; });
    fill(settings, card(null, form({ class: 'narrow', onsubmit: async (x) => {
      const ids = v.repos.filter((r) => x['repo_' + r.id]).map((r) => r.id);
      got(await put('/extensions/repos', { on: x.on, all: x.which === 'all', hours: Number(x.hours), folder: x.folder.trim(), repoIds: ids }));
      drawSettings();
      toast(t('Saved', 'Kaydedildi'));
    } }, on, rest)));
  }
  const all = known().repos;
  drawSettings();
  got(v);
  return [head(all.name, all.text, top, ['#/extensions', t('Extensions', 'Eklentiler')]), settings, list,
    h('p', { class: 'small muted' }, t('When a branch is deleted or its history rewritten on the Git server, the state before stays in the copy. Issues, pull requests and settings of GitHub are not part of a repository, so they are not copied.', 'Git sunucusunda bir dal silinir ya da geçmişi değiştirilirse önceki hâli kopyada kalır. GitHub’daki issue’lar, pull request’ler ve ayarlar deponun parçası değildir, bu yüzden kopyalanmaz.'))];
}
