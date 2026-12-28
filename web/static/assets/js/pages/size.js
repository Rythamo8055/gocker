// What the measurements of the last two weeks say about the memory limit of an app.
import { get, patch } from '../api.js';
import { t, num } from '../i18n.js';
import { h, btn, card, toast } from '../ui.js';

const mb = (n) => t('{0} MB', '{0} MB', num(n));

export async function sizeCard(a, database, signal) {
  const v = (await get('/metrics/advice?app=' + a.id, { signal })).item, title = t('The right memory limit', 'Doğru bellek sınırı');
  if (!v.known) return null; // it has not run for three days yet
  // A database fills whatever it gets with its cache, so a smaller limit would only make it slower.
  const verdict = database && v.verdict !== 'tight' ? '' : v.verdict;
  const text = {
    none: () => t('It has no limit. With {0} it has room to spare and cannot take the memory of your other apps when something goes wrong.', 'Sınırı yok. {0} ona fazlasıyla yeter; bir şey ters giderse de diğer uygulamalarınızın belleğini alamaz.', mb(v.wantMb)),
    wide: () => t('Its limit of {0} is much more than that. {1} would be enough, with room to spare.', 'Sınırı {0}, bunun çok üstünde. {1} fazlasıyla yeter.', mb(v.limitMb), mb(v.wantMb)),
    tight: () => t('That is close to its limit of {0}. When it needs more, the system ends it. {1} would be safer.', 'Bu, {0} olan sınırına yakın. Daha fazlası gerekirse sistem uygulamayı kapatır. {1} daha güvenli olur.', mb(v.limitMb), mb(v.wantMb)),
  }[verdict];
  const set = async () => {
    const r = await patch('/apps/' + a.id, { memoryMb: v.wantMb });
    Object.assign(a, r.item);
    toast(r.needsDeploy ? t('Saved. It counts from the next version on.', 'Kaydedildi. Bir sonraki sürümden itibaren geçerli olur.') : t('Saved', 'Kaydedildi'));
    const field = document.querySelector('input[name=memoryMb]');
    if (field) field.value = v.wantMb;
    box.remove();
  };
  const box = card(title, h('div', { class: 'between' },
    h('p', { class: 'muted' }, a.copies > 1 ? t('In the last {0} days each copy needed about {1} at most.', 'Son {0} günde her kopya en çok {1} kadar bellek kullandı.', num(v.days), mb(v.peakMb)) : t('In the last {0} days it needed about {1} at most.', 'Son {0} günde en çok {1} kadar bellek kullandı.', num(v.days), mb(v.peakMb)), ' ', text ? text() : v.limitMb ? t('Its limit of {0} fits.', '{0} olan sınırı uygun.', mb(v.limitMb)) : ''),
    text && btn(t('Set the limit to {0}', 'Sınırı {0} yap', mb(v.wantMb)), set, { kind: 's' })));
  return box;
}
