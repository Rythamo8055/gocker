// Jobs elsewhere that call an address when they are done. Gocker tells people when the call stays away.
import { get, post, put, del } from '../api.js';
import { t, ago, dateTime, duration } from '../i18n.js';
import { h, btn, card, note, check, command, confirm, dialog, field, form, status } from '../ui.js';

const minute = 60, hour = 3600, day = 86400;
const often = () => [[5 * minute, t('5 minutes', '5 dakika')], [15 * minute, t('15 minutes', '15 dakika')], [hour, t('1 hour', '1 saat')], [6 * hour, t('6 hours', '6 saat')], [day, t('1 day', '1 gün')], [7 * day, t('1 week', '1 hafta')], [31 * day, t('1 month', '1 ay')]];
const late = () => [[5 * minute, t('5 minutes', '5 dakika')], [30 * minute, t('30 minutes', '30 dakika')], [hour, t('1 hour', '1 saat')], [6 * hour, t('6 hours', '6 saat')], [day, t('1 day', '1 gün')]];
const options = (list, now) => list.map(([v, l]) => [String(v), l]).concat(list.some(([v]) => v === now) ? [] : [[String(now), duration(now * 1000)]]);
const mood = (x) => !x.enabled ? status('', t('Paused', 'Duraklatıldı')) : x.status === 'down' ? status('bad', t('In trouble', 'Sorunlu')) : x.status === 'up' ? status('ok', t('Reports in', 'Haber veriyor')) : status('', t('Waiting', 'Bekleniyor'));
const facts = (x) => !x.enabled ? '' : x.error ? x.error : x.dueAt ? [x.lastAt > 0 && t('last call {0}', 'son çağrı {0}', ago(x.lastAt)), t('the next one by {0}', 'bir sonraki en geç {0}', dateTime(x.dueAt))].filter(Boolean).join(' · ') : t('Nobody has called yet', 'Henüz çağıran olmadı');

export async function signsCard({ signal, refresh }) {
  const v = await get('/signs', { signal });

  const edit = (x) => dialog(x ? t('Change', 'Değiştir') : t('New job', 'Yeni iş'), (close) => form({ footClass: 'dlg-foot', cancel: () => close(), onsubmit: async (f) => {
    const b = { name: f.name, every: Number(f.every), grace: Number(f.grace), enabled: x ? f.enabled : true };
    const made = await (x ? put('/signs/' + x.id, b) : post('/signs', b));
    close(); refresh();
    if (!x) show(made);
  } },
  field('name', t('Name', 'Ad'), { value: x?.name || '', maxlength: 80, required: true, placeholder: t('Night backup of the shop', 'Mağazanın gece yedeği') }),
  h('div', { class: 'cols' }, field('every', t('It runs every', 'Çalışma aralığı'), { value: String(x?.every || day), options: options(often(), x?.every || day) }),
    field('grace', t('It may be late by', 'En çok gecikme'), { value: String(x?.grace || hour), options: options(late(), x?.grace || hour), help: t('Also count how long the job takes.', 'İşin ne kadar sürdüğünü de hesaba katın.') })),
  x && check('enabled', t('On', 'Açık'), x.enabled)));

  const show = (made) => {
    const url = made.url || location.origin + made.path;
    return dialog(t('The address of this job', 'Bu işin adresi'), () => h('div', { class: 'stack' },
      note('warn', t('This is shown only once. Keep it as you would a password.', 'Yalnızca bir kez gösterilir. Bir parola gibi saklayın.')),
      command(url, t('Address', 'Adres')),
      command(`your-command && curl -fsS -m 10 "${url}"`, t('The job calls it only when all went well:', 'İş, yalnızca her şey yolunda gittiyse onu çağırır:')),
      command(`curl -fsS -m 10 "${url}/fail"`, t('To say at once that something went wrong:', 'Bir şeyin ters gittiğini hemen bildirmek için:')),
      h('p', { class: 'small muted' }, t('Another Gocker can report here too: enter the address there under Sites as its sign of life, and choose 5 minutes here.', 'Başka bir Gocker da buraya haber verebilir: adresi orada, Siteler sayfasında yaşam işareti olarak girin, burada da 5 dakikayı seçin.')),
      !v.public && note('info', t('This panel is private. Only computers that can open it can call the address.', 'Bu panel dışarıya kapalı. Adresi yalnızca paneli açabilen bilgisayarlar çağırabilir.'))));
  };
  const move = async (x) => { if (await confirm(t('Make a new address?', 'Yeni adres oluşturulsun mu?'), t('The old one stops working at once. Put the new one in every place that calls it.', 'Eskisi hemen geçersiz olur. Yenisini, onu çağıran her yere yazın.'), t('New address', 'Yeni adres'))) show(await post(`/signs/${x.id}/address`)); };
  const remove = async (x) => { if (await confirm(t('Delete {0}?', '{0} silinsin mi?', x.name), t('Its address stops working. The job itself is not touched.', 'Adresi geçersiz olur. İşin kendisine dokunulmaz.'), t('Delete', 'Sil'), { danger: true })) { await del('/signs/' + x.id); refresh(); } };

  return card(t('Jobs that report in', 'Haber veren işler'), h('div', { class: 'stack' },
    h('p', { class: 'muted' }, t('For a backup, an import or anything else that runs by itself, also on another machine. It calls an address when it is done, and Gocker tells you when the call stays away.', 'Başka bir makinede bile olsa kendiliğinden çalışan bir yedek, aktarım ya da başka bir iş için. İş bitince bir adresi çağırır, çağrı gelmezse Gocker size haber verir.')),
    v.items.length > 0 && h('div', { class: 'list' }, v.items.map((x) => h('div', null,
      h('div', { class: 'grow' }, h('strong', { class: 'break' }, x.name), h('div', { class: 'small muted break' }, facts(x))), mood(x),
      btn(t('Change', 'Değiştir'), () => edit(x), { kind: 's' }), btn(t('New address', 'Yeni adres'), () => move(x), { kind: 's quiet' }),
      btn('', () => remove(x), { icon: 'trash', kind: 's quiet icon', aria: t('Delete {0}', '{0} öğesini sil', x.name) })))),
    h('div', { class: 'row' }, btn(t('Add a job', 'İş ekle'), () => edit(null), { kind: 's', icon: 'plus' }))));
}
