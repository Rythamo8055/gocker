// An app that is only for a while: it is stopped at its end, and deleted a day later.
import { put } from '../api.js';
import { t, dateTime } from '../i18n.js';
import { h, btn, card, note, form, field, confirm, toast } from '../ui.js';

export const lifetimes = () => [[0, t('Never', 'Asla')], [1, t('After a day', 'Bir gün sonra')], [3, t('After {0} days', '{0} gün sonra', 3)], [7, t('After a week', 'Bir hafta sonra')], [30, t('After {0} days', '{0} gün sonra', 30)]];

const DAY = 864e5;

export function endsCard(a, refresh) {
  const save = async (at) => { await put(`/apps/${a.id}/end`, { at }); toast(t('Saved', 'Kaydedildi')); refresh(); };
  return card(t('Only for a while', 'Yalnızca bir süre için'),
    a.endsAt ? h('div', { class: 'between' }, h('p', null, a.endsTold ? t('Its time is over. It is deleted with its data on {0}.', 'Süresi doldu. {0} tarihinde verileriyle birlikte silinecek.', dateTime(a.endsTold + DAY)) : t('It stops on {0}, and a day later it is deleted with its data.', '{0} tarihinde durur, bir gün sonra verileriyle birlikte silinir.', dateTime(a.endsAt))), btn(t('Keep it', 'Kalsın'), () => save(0), { kind: 's' }))
      : form({ class: 'narrow', onsubmit: async (v) => {
        const days = Number(v.days);
        if (days && await confirm(t('Delete {0} by itself?', '{0} kendiliğinden silinsin mi?', a.name), t('It stops on {0}, and a day later it is deleted with its data.', '{0} tarihinde durur, bir gün sonra verileriyle birlikte silinir.', dateTime(Date.now() + days * DAY)), t('Yes', 'Evet'), { danger: true })) await save(Date.now() + days * DAY);
      } }, h('p', { class: 'muted' }, t('For trials and demos that nobody should forget. You get a message when it stops, and a day to change your mind.', 'Unutulup kalmaması gereken denemeler ve tanıtımlar için. Durduğunda size haber verilir, vazgeçmek için bir gününüz olur.')),
      field('days', t('Delete it by itself', 'Kendiliğinden silinsin'), { value: 0, options: lifetimes() })));
}

// endsNote stands on top of every page of the app.
export const endsNote = (a) => a.endsTold > 0 && note('warn', h('strong', null, t('The time of this app is over.', 'Bu uygulamanın süresi doldu.')), ' ', t('It is deleted with its data on {0}. To keep it, start it again.', '{0} tarihinde verileriyle birlikte silinecek. Kalmasını istiyorsanız yeniden başlatın.', dateTime(a.endsTold + DAY)));
