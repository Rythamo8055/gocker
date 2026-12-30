// Signing in with Google, step by step. It is the sign-in provider of the settings, with everything filled in that is
// always the same for Google.
import { get, put, post, del } from '../api.js';
import { t } from '../i18n.js';
import { h, btn, card, command, confirm, field, form, head, note, status, toast } from '../ui.js';
import { state } from '../main.js';

export const ISSUER = 'https://accounts.google.com';

// refused says why Google would not lead people back to this address, or null.
function refused(callback) {
  const { protocol, hostname: host } = new URL(callback);
  if (['localhost', '127.0.0.1', '[::1]'].includes(host)) return null;
  if (/^[\d.]+$/.test(host) || host.startsWith('[')) return t('Google only leads back to a name, not to a number such as {0}. Open the panel under a domain with https first, then come back to this page.', 'Google yalnızca bir ada geri yönlendirir, {0} gibi bir sayıya yönlendirmez. Önce paneli https’li bir alan adıyla açın, sonra bu sayfaya dönün.', host);
  if (protocol !== 'https:') return t('Google only leads back to an address with https. Open the panel that way first, then come back to this page.', 'Google yalnızca https’li bir adrese geri yönlendirir. Önce paneli öyle açın, sonra bu sayfaya dönün.');
  if (!host.includes('.') || /\.(local|lan|internal|home|localhost|test)$/.test(host)) return t('Google does not know names such as {0}. Open the panel under a real domain first, then come back to this page.', 'Google {0} gibi adları tanımaz. Önce paneli gerçek bir alan adıyla açın, sonra bu sayfaya dönün.', host);
  return null;
}

export default async function google({ signal, refresh }) {
  const [p, mine] = await Promise.all([get('/settings/oidc', { signal }), get('/me/oidc', { signal })]);
  const top = head(t('Sign in with Google', 'Google ile giriş'), t('One click on the sign-in page in place of a password.', 'Giriş sayfasında parola yerine tek tık.'), null, ['#/extensions', t('Extensions', 'Eklentiler')]);
  const settings = h('a', { href: '#/settings/panel' }, t('Settings → Panel', 'Ayarlar → Panel'));
  if (p.on && p.issuer !== ISSUER) return [top, card(t('Another sign-in is connected', 'Başka bir giriş bağlı'), h('p', { class: 'muted' }, t('People already sign in with {0} here, and there can be one such sign-in. To change it:', 'Burada zaten {0} ile giriş yapılıyor ve böyle tek bir giriş olabilir. Değiştirmek için:', p.name || p.issuer), ' ', settings))];
  if (state.me.roleId !== 'owner') return [top, card(null, h('div', { class: 'stack' }, status(p.on ? 'ok' : '', p.on ? t('On', 'Açık') : t('Off', 'Kapalı')), h('p', { class: 'muted' }, t('Only an owner can change this.', 'Bunu yalnızca bir sahip değiştirebilir.'))))];
  return p.on ? [top, on()] : [top, setup()];

  function setup() {
    const no = refused(p.callback);
    if (no) return note('warn', no);
    return h('div', { class: 'stack-l' },
      card(t('Register the panel at Google', 'Paneli Google’a tanıtın'), h('ol', { class: 'steps' },
        h('li', null, h('div', { class: 'stack-s' }, h('p', null, t('Open the page for clients at Google and choose or make a project. The first time, Google asks for a name and an e-mail address.', 'Google’da istemci sayfasını açın, bir proje seçin ya da oluşturun. Google ilk seferde bir ad ve e-posta adresi sorar.')), h('div', null, btn(t('Open Google', 'Google’ı aç'), null, { href: 'https://console.developers.google.com/auth/clients', icon: 'open', kind: 's', target: '_blank' })))),
        h('li', null, h('div', { class: 'stack-s' }, h('p', null, t('If it asks for the audience: “Internal” lets in only the accounts of your company, “External” every Google account. Gocker still lets in only the people you know.', 'Hedef kitleyi (audience) sorarsa: “Internal” yalnızca şirketinizin hesaplarını, “External” her Google hesabını kabul eder. Gocker yine de yalnızca tanıdığınız kişileri içeri alır.')))),
        h('li', null, h('div', { class: 'stack-s' }, h('p', null, t('Press “Create client” and choose “Web application”. Under “Authorized redirect URIs” enter this address:', '“Create client” düğmesine basıp “Web application” seçin. “Authorized redirect URIs” altına şu adresi yazın:')), command(p.callback))),
        h('li', null, h('div', { class: 'stack-s' }, h('p', null, t('Google now shows a client ID and a client secret. The secret is shown only this once.', 'Google şimdi bir istemci kimliği ile istemci sırrı gösterir. Sırrı yalnızca bu kez gösterir.')))))),
      card(t('Then enter both here', 'Sonra ikisini buraya yazın'), form({ class: 'narrow', label: t('Turn on', 'Aç'), onsubmit: async (v) => {
        await put('/settings/oidc', { issuer: ISSUER, name: 'Google', clientId: v.clientId, clientSecret: v.clientSecret });
        toast(t('Saved. The sign-in page now has a button for it.', 'Kaydedildi. Giriş sayfasında artık bir düğmesi var.')); refresh();
      } },
      field('clientId', t('Client ID', 'İstemci kimliği (client ID)'), { required: true, mono: true, autocomplete: 'off', placeholder: '….apps.googleusercontent.com' }),
      field('clientSecret', t('Client secret', 'İstemci sırrı (client secret)'), { type: 'password', required: true, autocomplete: 'off' }))));
  }

  function on() {
    const off = async () => {
      if (!await confirm(t('Turn off the sign-in with Google?', 'Google ile giriş kapatılsın mı?'), t('Everybody signs in with their password again. Whoever has none chooses one with “I forgot my password”, or you invite them again. Apps that ask for an account stay closed until you change that.', 'Herkes yeniden parolasıyla girer. Parolası olmayan “Parolamı unuttum” ile bir tane belirler ya da onu yeniden davet edersiniz. Hesap soran uygulamalar, siz bunu değiştirene kadar kapalı kalır.'), t('Turn off', 'Kapat'), { danger: true })) return;
      await del('/settings/oidc'); refresh();
    };
    return h('div', { class: 'stack-l' },
      card(t('Your own account', 'Sizin hesabınız'), h('div', { class: 'stack' }, mine.connected
        ? [status('ok', t('Connected', 'Bağlı')), h('p', { class: 'small muted break' }, mine.email)]
        : [h('p', { class: 'muted' }, t('Connect it once, and from then on one click brings you in. This is also how you see that everything is right.', 'Bir kez bağlayın, bundan sonra tek tıkla girin. Her şeyin doğru olduğunu da böyle görürsünüz.')), h('div', null, btn(t('Connect', 'Bağla'), async () => { location.assign((await post('/me/oidc/start')).url); }, { icon: 'key', kind: 'primary' }))])),
      card(t('Who gets in', 'Kimler girebilir'), h('div', { class: 'stack-s' }, h('p', { class: 'muted' }, t('Everybody who has an account here with the same e-mail address, and everybody you invited, with the role of the invitation.', 'Burada aynı e-posta adresiyle hesabı olan herkes ve davet ettikleriniz, davetteki rolle.'), ' ', p.domains.length || p.groups.length ? t('Some others too, because the settings say so.', 'Ayarlarda öyle yazdığı için başkaları da girebilir.') : t('Nobody else.', 'Başka kimse giremez.')),
        h('p', { class: 'muted' }, t('To let in a whole company, or to switch passwords off:', 'Bütün bir şirketi kabul etmek ya da parolaları kapatmak için:'), ' ', settings))),
      card(t('Turn off', 'Kapat'), h('div', { class: 'between' }, h('p', { class: 'muted' }, t('The button goes from the sign-in page, and people use their passwords.', 'Düğme giriş sayfasından kalkar, herkes parolasını kullanır.')), btn(t('Turn off', 'Kapat'), off, { kind: 'danger' }))));
  }
}
