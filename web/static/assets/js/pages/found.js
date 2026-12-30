// The lines a search in the output found.
import { t, lang } from '../i18n.js';
import { h, fill, note, logView } from '../ui.js';

// found shows an answer of the search. who names the app or version of a line; gap says what could not be read.
export function found(who, gap) {
  const log = logView(t('What was found', 'Bulunanlar')), msg = h('div', { role: 'status', class: 'stack-s' }), el = h('div', { hidden: true, class: 'stack-s' }, msg, log.el), when = new Intl.DateTimeFormat(lang(), { dateStyle: 'short', timeStyle: 'medium' });
  return { el, show({ items, more, missing }) {
    log.clear();
    for (const l of items) log.add([l.at ? when.format(l.at) : '', who(l), l.line].join('  '));
    fill(msg, !items.length && h('p', { class: 'muted' }, t('No line was found.', 'Hiçbir satır bulunamadı.')), more && note('info', t('These are the newest {0} lines. Choose a shorter time or more exact words to see older ones.', 'Bunlar en yeni {0} satır. Daha eskilerini görmek için daha kısa bir zaman ya da daha belirli sözcükler seçin.', items.length)), (Array.isArray(missing) ? missing.length > 0 : missing) && note('warn', gap(missing)));
    el.hidden = false;
    log.el.hidden = !items.length;
  } };
}
