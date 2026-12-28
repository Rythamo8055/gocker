// An app as a folder that any Docker starts without Gocker.
import { get, post, ensureConfirmed } from '../api.js';
import { t } from '../i18n.js';
import { h, btn, card, note, form, dialog } from '../ui.js';

const wait = (ms) => new Promise((done) => setTimeout(done, ms));

export function takeoutCard(a) {
  const open = async () => {
    const plan = await get(`/backups/package?app=${a.id}`), others = plan.apps.slice(1), stops = plan.apps.filter((x) => x.stops);
    const name = (x) => h('strong', null, x.name || x), names = (list) => list.map((x, i) => [i ? ', ' : '', name(x)]);
    return dialog(t('Download {0} as a package', '{0} uygulamasını paket olarak indir', a.name), (close) => {
      const status = h('div', { role: 'status' });
      return form({ label: t('Prepare and download', 'Hazırla ve indir'), footClass: 'dlg-foot', cancel: () => close(), onsubmit: async () => {
        status.replaceChildren(h('p', { class: 'small muted' }, t('Copying the data. You may leave this window open and wait.', 'Veriler kopyalanıyor. Bu pencereyi açık bırakıp bekleyebilirsiniz.')));
        try {
          const { id } = await post('/backups/package', { appId: a.id });
          while (!(await get(`/backups/package/${id}`)).ready) { await wait(1000); if (!status.isConnected) return; }
          if (!await ensureConfirmed()) return;
          h('a', { href: `/api/v1/backups/package/${id}/file`, download: true }).click();
          close();
        } finally { status.replaceChildren(); }
      } },
      h('p', null, t('You get a .zip file with a compose file, the variables, the stored data and what was built here. On any computer with Docker, the app starts from it without Gocker. A README inside says how.', 'İçinde bir compose dosyası, değişkenler, saklanan veriler ve burada derlenenler olan bir .zip dosyası alırsınız. Uygulama, Docker olan her bilgisayarda ondan Gocker olmadan başlar. Nasıl yapılacağı içindeki README dosyasında yazar.')),
      others.length > 0 && h('p', null, t('Its variables lead to these apps, so they come along:', 'Değişkenleri şu uygulamalara gidiyor, bu yüzden onlar da pakete girer:'), ' ', names(others)),
      plan.left.length > 0 && note('warn', t('These cannot come along, so the app will not find them there:', 'Şunlar pakete giremiyor, bu yüzden uygulama onları orada bulamaz:'), ' ', names(plan.left)),
      stops.length > 0 && note('info', t('These stop while their data is copied, and start again by themselves:', 'Şunlar verileri kopyalanırken durur, sonra kendiliğinden yeniden başlar:'), ' ', names(stops)),
      note('warn', t('Passwords and keys are readable in the package. Keep it as safe as a password.', 'Paketteki parolalar ve anahtarlar açık olarak yazılıdır. Onu bir parola gibi saklayın.')), status);
    });
  };
  return card(t('Take it with you', 'Yanınızda götürün'), h('div', { class: 'between' }, h('p', { class: 'muted' }, t('The app with its data, in a form that runs on any Docker without Gocker.', 'Uygulama ve verileri, Gocker olmadan her Docker’da çalışan bir biçimde.')), btn(t('Download as a package', 'Paket olarak indir'), open, { kind: 's' })));
}
