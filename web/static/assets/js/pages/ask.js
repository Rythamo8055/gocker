// A version that did not go live, as a question for any assistant: Gocker sends nothing, people copy it themselves.
import { get } from '../api.js';
import { t, tx } from '../i18n.js';
import { h, btn, copy, dialog } from '../ui.js';

const MOST = 120; // lines
// The server hides the values of secret variables in the log. These are for secrets that nobody marked as one.
const veil = (s) => s.replace(/(:\/\/[^/\s:@]*:)[^/\s@]+@/g, '$1•••@').replace(/\b(bearer|basic)\s+[\w.+/=~-]{8,}/gi, '$1 •••').replace(/([\w-]*(?:password|passwd|secret|token|api[_-]?key|private[_-]?key)["']?\s*[=:]\s*)(?!•)("[^"]*"|'[^']*'|[^\s,;&]+)/gi, '$1•••').replace(/\b(?:gh[pousr]_|github_pat_|glpat-|sk-|xox[abprs]-|AKIA)[\w-]{10,}/g, '•••').replace(/\beyJ[\w-]+\.[\w-]+\.[\w-]+/g, '•••');

export function question(a, d, lines, keys) {
  const facts = [[t('Source', 'Kaynak'), a.source], [t('Runs', 'Çalışma biçimi'), a.driver], [t('Build', 'Hazırlama'), a.buildMethod], ['Dockerfile', a.buildMethod === 'dockerfile' && a.dockerfile], [t('Folder', 'Klasör'), a.rootDir], [t('Image', 'İmaj'), a.source === 'image' && a.image],
    [t('Build command', 'Derleme komutu'), a.buildCmd], [t('Command before the start', 'Başlamadan önceki komut'), a.beforeCmd], [t('Start command', 'Başlatma komutu'), a.runCmd], [t('Port', 'Port'), a.port], [t('Health page', 'Sağlık sayfası'), a.healthPath], [t('Memory limit (MB)', 'Bellek sınırı (MB)'), a.memoryMb], [t('Variables, names only', 'Değişkenler, yalnızca adları'), keys.join(', ')]];
  return veil([t('I publish an app with Gocker, a self-hosted deployment panel. This version did not go live. What is wrong, and what do I change?', 'Uygulamamı kendi sunucumda çalışan Gocker paneliyle yayınlıyorum. Bu sürüm yayına giremedi. Sorun ne ve neyi değiştirmeliyim?'),
    tx(d.error) && t('Gocker says: {0}', 'Gocker’ın açıklaması: {0}', tx(d.error)),
    facts.filter(([, v]) => v).map(([k, v]) => `- ${k}: ${v}`).join('\n'),
    t('The end of the log:', 'Günlüğün sonu:') + '\n```\n' + lines.slice(-MOST).join('\n').replaceAll('```', "'''") + '\n```'].filter(Boolean).join('\n\n'));
}

export const askNote = (a, d, lines) => h('div', { class: 'row', style: 'margin-top:.6rem' }, btn(t('Ask an assistant', 'Asistana sor'), async () => {
  const keys = await get(`/apps/${a.id}/env`).then((r) => r.items.map((v) => v.key), () => []);
  const text = question(a, d, lines, keys), box = h('textarea', { class: 'input mono', rows: 14, readonly: true, 'aria-label': t('The question', 'Soru') });
  box.value = text;
  return dialog(t('Ask an assistant', 'Asistana sor'), (close) => h('div', { class: 'stack' },
    h('p', null, t('Copy this into Claude, ChatGPT or another assistant. Gocker sends nothing by itself.', 'Bunu Claude, ChatGPT ya da başka bir asistana yapıştırın. Gocker kendiliğinden hiçbir şey göndermez.')),
    box, h('p', { class: 'small muted' }, t('Secret values are taken out as far as Gocker knows them. Look through the text before you pass it on.', 'Gizli değerler, Gocker’ın bildiği kadarıyla çıkarıldı. Paylaşmadan önce metne bir göz atın.')),
    h('div', { class: 'dlg-foot' }, btn(t('Close', 'Kapat'), () => close()), btn(t('Copy', 'Kopyala'), async () => { await copy(box.value); close(); }, { kind: 'primary', icon: 'copy' }))));
}, { kind: 's' }));
