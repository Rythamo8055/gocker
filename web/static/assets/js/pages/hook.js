// An address that publishes an app when something calls it: a pipeline after its tests, or a registry with a new image.
import { get, post, del } from '../api.js';
import { t, tx, ago } from '../i18n.js';
import { h, btn, card, note, confirm, dialog, status, command } from '../ui.js';

export async function hookCard(a, signal) {
  const path = `/apps/${a.id}/hook`, git = a.source === 'git', box = h('div');
  draw((await get(path, { signal })).item);
  return box;

  function draw(v) {
    const make = async () => {
      if (v.on && !await confirm(t('Make a new address?', 'Yeni adres oluşturulsun mu?'), t('The old one stops working at once. Put the new one in every place that calls it.', 'Eskisi hemen geçersiz olur. Yenisini, onu çağıran her yere yazın.'), t('New address', 'Yeni adres'))) return;
      const made = await post(path);
      draw(made.item);
      await show(made);
    };
    const off = async () => {
      if (!await confirm(t('Turn this address off?', 'Bu adres kapatılsın mı?'), t('Whatever calls it gets an error from then on. The app stays as it is.', 'Onu çağıranlar bundan sonra hata alır. Uygulama olduğu gibi kalır.'), t('Turn off', 'Kapat'))) return;
      await del(path);
      draw((await get(path, { signal })).item);
    };
    box.replaceChildren(card(t('Publish from outside (webhook)', 'Dışarıdan yayınlama (webhook)'), h('div', { class: 'stack' },
      h('p', { class: 'muted' }, t('A secret address that publishes this app when something calls it, for example your pipeline after its tests. Whoever has it can do only that.', 'Çağrılınca bu uygulamayı yayınlayan gizli bir adres. Örneğin testleriniz bitince onu çağırabilirsiniz. Adresi bilen kişi yalnızca bunu yapabilir.')),
      v.problem && note(v.on ? 'warn' : 'info', tx(v.problem)),
      v.on && status('ok', v.usedAt ? t('On, last called {0}', 'Açık, son çağrı {0}', ago(v.usedAt)) : t('On, not called yet', 'Açık, henüz çağrılmadı')),
      v.on && git && a.autoDeploy && note('warn', t('New code also goes live by itself, so it does not wait for your tests. Turn off “Publish new code by itself” above.', 'Yeni kod şu anda kendiliğinden de yayına çıkıyor, yani testlerinizi beklemiyor. Yukarıdaki “Yeni kodu kendiliğinden yayınla” seçeneğini kapatın.')),
      h('div', { class: 'row' }, !v.problem && btn(v.on ? t('New address', 'Yeni adres') : t('Create the address', 'Adresi oluştur'), make, { kind: 's' }), v.on && btn(t('Turn off', 'Kapat'), off, { kind: 's quiet' })))));
  }

  function show(made) {
    const url = made.url || location.origin + made.path, commit = git && !a.tagPattern;
    return dialog(t('The address of this app', 'Bu uygulamanın adresi'), () => h('div', { class: 'stack' },
      note('warn', t('This is shown only once. Keep it as you would a password.', 'Yalnızca bir kez gösterilir. Bir parola gibi saklayın.')),
      command(url, t('Address', 'Adres')),
      command(`curl -fsS -X POST "${url}"`, t('To try it out. This publishes the app.', 'Denemek için. Bu, uygulamayı yayınlar.')),
      command(`- name: Publish\n  run: curl -fsS -X POST "$DEPLOY_URL${commit ? '?commit=$GITHUB_SHA' : ''}"\n  env:\n    DEPLOY_URL: \${{ secrets.GOCKER_DEPLOY_URL }}`, t('For GitHub Actions, as the last step. Save the address there as the secret GOCKER_DEPLOY_URL.', 'GitHub Actions için, son adım olarak. Adresi orada GOCKER_DEPLOY_URL adlı gizli değer olarak kaydedin.')),
      !git && h('p', { class: 'small muted' }, t('Docker Hub and other registries can call the address too: enter it there as a webhook.', 'Docker Hub ve başka imaj depoları da bu adresi çağırabilir: orada webhook olarak girin.')),
      !made.item.public && note('info', git ? t('This panel is private. Only computers that can open it can call the address, not the ones of GitHub. Without the address, Gocker finds new code by itself.', 'Bu panel dışarıya kapalı. Adresi yalnızca paneli açabilen bilgisayarlar çağırabilir, GitHub’ınkiler çağıramaz. Bu adres olmadan da Gocker yeni kodu kendiliğinden bulur.')
        : t('This panel is private. Only computers that can open it can call the address, not the ones of GitHub or Docker Hub.', 'Bu panel dışarıya kapalı. Adresi yalnızca paneli açabilen bilgisayarlar çağırabilir, GitHub ya da Docker Hub çağıramaz.'))));
  }
}
