// A database for tests that is filled from the backup of another one. Commands of the person take out what nobody should see.
import { get, put } from '../api.js';
import { t, tx, dateTime } from '../i18n.js';
import { h, fill, btn, card, note, form, field, check, confirm, toast } from '../ui.js';

const kinds = /postg|pgvector|timescale|mysql|mariadb/;

export function testDataCard(a, signal) {
  if (!kinds.test(a.templateId || '') && !kinds.test(a.image || '')) return null;
  const box = h('section', { class: 'card stack', hidden: true });
  const draw = async () => {
    const { sources, item } = await get(`/backups/test-data?app=${a.id}`, { signal });
    box.hidden = !sources.length && !item;
    if (box.hidden) return;
    const edit = () => {
      const from = field('from', t('From the last backup of', 'Şunun son yedeğinden'), { value: item?.from, options: sources.map((s) => [s.id, `${s.name} · ${dateTime(s.at)}`]) });
      return form({ label: t('Fill now', 'Şimdi doldur'), onsubmit: async (v) => {
        const source = sources.find((s) => s.id === v.from);
        if (!await confirm(t('Replace the data of {0}?', '{0} verileri değiştirilsin mi?', a.name), t('Everything in {0} is replaced with the data of {1}. A backup of what it holds now is made first.', '{0} içindeki her şeyin yerine {1} verileri gelir. Şu anki hâlinin önce bir yedeği alınır.', a.name, source.name), t('Replace', 'Değiştir'), { danger: true })) return;
        await put('/backups/test-data', { appId: a.id, from: v.from, sql: v.sql, asIs: !!v.asIs, nightly: !!v.nightly });
        toast(t('The data is being loaded', 'Veriler yükleniyor'));
        await draw();
      } }, from,
      field('sql', t('Then run these commands', 'Ardından şu komutları çalıştır'), { value: item?.sql, rows: 5, mono: true, placeholder: "UPDATE users SET email = 'user' || id || '@example.com', phone = NULL;", help: t('They take out or replace what belongs to real people: names, addresses, keys. If one of them fails, the data from before comes back.', 'Gerçek kişilere ait olanı çıkarır ya da değiştirir: adlar, adresler, anahtarlar. Biri hata verirse önceki veriler geri gelir.') }),
      check('asIs', t('There is no personal data in it', 'İçinde kişisel veri yok'), item?.asIs),
      check('nightly', t('Again after every new backup', 'Her yeni yedekten sonra yeniden'), item?.nightly),
      note('info', t('Until your commands have run, a few moments, the real data is in this database. Disconnect test apps that nobody else may see.', 'Komutlarınız bitene kadar, kısa bir süre, gerçek veriler bu veritabanındadır. Başkalarının görebildiği deneme uygulamalarının bağlantısını kesin.')));
    };
    const off = async () => { await put('/backups/test-data', { appId: a.id, from: '' }); toast(t('Saved', 'Kaydedildi')); await draw(); };
    fill(box, h('h2', null, t('Data for tests', 'Test verisi')),
      h('p', { class: 'muted' }, t('Fill this database from the backup of another one, without touching that one.', 'Bu veritabanını, başka birinin yedeğinden, ona hiç dokunmadan doldurun.')),
      item && h('div', { class: 'between' }, h('p', null, item.busy ? t('The data is being loaded.', 'Veriler yükleniyor.') : item.at ? t('Holds data of {0} since {1}.', '{0} verilerini taşıyor, yüklenme zamanı: {1}.', item.fromName || '?', dateTime(item.at)) : ''), btn(t('Stop doing this', 'Artık yapma'), off, { kind: 's' })),
      item && tx(item.error) && !item.busy && note('bad', tx(item.error)),
      sources.length > 0 && edit());
    if (item?.busy) setTimeout(() => { if (!signal.aborted) draw().catch(() => {}); }, 2000);
  };
  draw().catch(() => {}); // without an answer the card stays away
  return box;
}
