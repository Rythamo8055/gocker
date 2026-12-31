// The repository of a project that ran before Gocker took it over: linked afterwards, so that new code goes live by itself.
import { get, put, del } from '../api.js';
import { t } from '../i18n.js';
import { h, fill, btn, card, note, form, field, check, confirm, skeleton, toast } from '../ui.js';
import { can } from '../main.js';

export function repositoryCard(a, { locked, lockedNote }, signal, refresh) {
  const path = `/apps/${a.id}/repository`, title = t('Code from a repository', 'Kod bir depodan gelsin'), box = h('div', { class: 'stack' });
  if (a.source === 'git') linked(); else start();
  return card(title, box);

  function linked() {
    const end = async () => {
      if (!await confirm(t('Publish without the repository again?', 'Yeniden depo olmadan mı yayınlansın?'), t('New code does not reach this project any more. It goes on with the files that lie in {0} now, and nothing there is changed.', 'Yeni kod artık bu projeye gelmez. Proje, şu anda {0} klasöründe duran dosyalarla devam eder; orada hiçbir şey değişmez.', a.compose.folder), t('Unlink', 'Bağı kaldır'))) return;
      await del(path);
      toast(t('Saved', 'Kaydedildi'));
      refresh();
    };
    fill(box, h('p', { class: 'muted break' }, t('Each new version lays the files of {0} into the folder {1}. Your .env and files that only the machine has stay. Of a file that is replaced, the old one is kept in the folder .gocker there.', 'Her yeni sürüm {0} deposundaki dosyaları {1} klasörüne koyar. .env dosyanız ve yalnızca makinede bulunan dosyalar yerinde kalır. Yerine yenisi gelen bir dosyanın eskisi oradaki .gocker klasöründe saklanır.', a.repoName, a.compose.folder)),
      locked ? lockedNote() : h('div', { class: 'row' }, btn(t('Unlink the repository', 'Depo bağını kaldır'), end, { kind: 's' })));
  }

  function start() {
    fill(box, h('p', { class: 'muted' }, t('Gocker publishes this project from its folder on the machine. Link the repository its code comes from, and new code can go online by itself.', 'Gocker bu projeyi makinedeki klasöründen yayınlıyor. Kodunun geldiği depoyu bağlayın; yeni kod kendiliğinden yayına çıkabilsin.')),
      locked ? lockedNote() : h('div', { class: 'row' }, btn(t('Link a repository', 'Depo bağla'), pick, { icon: 'code', kind: 's' })));
  }

  async function pick() {
    const repos = (await get('/repos', { signal })).items.filter((r) => r.level !== 'view' && r.ready);
    if (!repos.length) return fill(box, note('info', can('repos.manage') ? [t('No code connected yet', 'Henüz bağlı kod yok'), ' · ', h('a', { href: '#/repos' }, t('Add a repository', 'Depo ekleyin'))] : t('Ask an administrator to give your role a repository.', 'Bir yöneticiden rolünüze bir depo vermesini isteyin.')));
    const branch = h('div', { style: 'display:contents' }); // so that it takes no room while it is empty
    let turn = 0; // only the newest question may draw
    const branches = async (id) => {
      const my = ++turn, repo = repos.find((r) => r.id === id);
      if (!repo) return fill(branch);
      fill(branch, skeleton());
      const b = await get(`/repos/${id}/branches`, { signal }).catch((e) => ({ items: [], problem: e.message }));
      if (my !== turn || signal.aborted) return;
      const names = b.items.map((x) => x.name), main = b.defaultBranch || repo.defaultBranch;
      fill(branch, b.problem && note('bad', b.problem), field('branch', t('Branch', 'Dal'), names.length ? { value: names.includes(main) ? main : names[0], options: names.map((n) => [n, n]) } : { value: main, mono: true }));
    };
    fill(box, form({ class: 'narrow', guard: true, label: t('Link', 'Bağla'), cancel: start, onsubmit: link },
      note('warn', t('This project may use the machine itself. Whoever can change the code in the repository can then do anything on the machine. Link only a repository whose people you trust that much.', 'Bu proje makinenin kendisini kullanabilir. Depodaki kodu değiştirebilen herkes bundan sonra makinede her şeyi yapabilir. Yalnızca yazanlarına bu kadar güvendiğiniz bir depoyu bağlayın.')),
      field('repoId', t('Repository', 'Depo'), { options: [['', t('Choose…', 'Seçin…')], ...repos.map((r) => [r.id, r.fullName])], onchange: (e) => branches(e.target.value), help: can('repos.manage') && [t('Is it not in the list?', 'Listede yok mu?'), ' ', h('a', { href: '#/repos' }, t('Add a repository', 'Depo ekleyin'))] }),
      branch,
      field('rootDir', t('Folder', 'Klasör'), { mono: true, placeholder: t('top of the repository', 'deponun en üstü'), help: h('span', { class: 'break' }, t('The folder of the repository that belongs into {0}.', 'Depoda, {0} klasörüne karşılık gelen klasör.', a.compose.folder)) }),
      field('composeFile', t('Compose file', 'Compose dosyası'), { mono: true, help: t('Leave it empty and Gocker goes on with the one it has, which you can change on this page. With a name, the one in the repository counts.', 'Boş bırakırsanız Gocker elindekini kullanmayı sürdürür; onu bu sayfada değiştirebilirsiniz. Bir ad yazarsanız depodaki geçerli olur.') }),
      check('autoDeploy', t('Publish new code by itself', 'Yeni kodu kendiliğinden yayınla'), true),
      h('p', { class: 'small muted' }, t('Gocker compares the repository with the folder first. Nothing there changes before the next version starts.', 'Gocker önce depoyu klasörle karşılaştırır. Sonraki sürüm başlayana kadar orada hiçbir şey değişmez.'))));
  }

  async function link(v) {
    try {
      await put(path, v);
    } catch (e) {
      if (e.code !== 'files_differ') throw e;
      if (!await confirm(t('Replace these files?', 'Bu dosyalar değiştirilsin mi?'), e.message, t('Link and replace', 'Bağla ve değiştir'))) return;
      await put(path, { ...v, replace: true });
    }
    toast(t('Linked. The next version comes from the repository.', 'Bağlandı. Bir sonraki sürüm depodan gelir.'));
    refresh();
  }
}
