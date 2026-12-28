// The newest requests, those that were stopped, and what Gocker itself writes. All of it comes from memory.
import { get, put } from '../api.js';
import { t, num, lang } from '../i18n.js';
import { h, btn, fill, head, tabs, check, note, logView, toast } from '../ui.js';
import { can } from '../main.js';

export default async function logs({ params, signal }) {
  const tab = ['requests', 'panel'].includes(params.tab) ? params.tab : 'stopped';
  const top = [head(t('Logs', 'Günlükler'), t('The newest lines, straight from memory. After a restart of Gocker the lists begin anew.', 'En yeni satırlar, doğrudan bellekten. Gocker yeniden başlayınca listeler baştan başlar.')),
    tabs([['stopped', t('Stopped by the firewall', 'Güvenlik duvarının durdurdukları'), '#/logs'], ['requests', t('Requests', 'İstekler'), '#/logs/requests'], ['panel', t('Gocker itself', "Gocker'ın kendisi"), '#/logs/panel']], tab, t('Logs', 'Günlükler'))];
  const names = tab === 'panel' ? {} : Object.fromEntries((await get('/apps', { signal })).items.map((a) => [a.id, a.name]));
  const when = new Intl.DateTimeFormat(lang(), { month: '2-digit', day: '2-digit', hour: '2-digit', minute: '2-digit', second: '2-digit', hour12: false });
  const why = { banned: t('address is blocked', 'adres engelli'), country: t('country is closed', 'ülke kapalı'), fast: t('too many requests', 'çok fazla istek'), check: t('browser was checked', 'tarayıcı denetlendi') };
  const asked = (x) => `${x.method} ${x.host}${x.path}`, app = (x) => names[x.appId] || (x.appId ? t('deleted app', 'silinmiş uygulama') : t('no app', 'uygulama yok'));
  const line = {
    stopped: (x) => [why[x.stopped], x.address, app(x), asked(x)],
    requests: (x) => [x.status || t('left early', 'erken ayrıldı'), t('{0} ms', '{0} ms', num(x.ms)), x.address || '-', app(x), asked(x), x.stopped && why[x.stopped]],
    panel: (x) => [x.level.toUpperCase(), x.text],
  }[tab];
  const log = logView({ stopped: t('Requests that were stopped', 'Durdurulan istekler'), requests: t('Requests', 'İstekler'), panel: t('What Gocker writes', "Gocker'ın yazdıkları") }[tab]);
  const nothing = h('p', { class: 'muted', hidden: true }), trouble = h('div', { role: 'status' });
  const search = h('input', { class: 'input', type: 'search', style: 'max-width:300px', placeholder: t('Show only lines with…', 'Yalnızca şunu içeren satırlar…'), 'aria-label': t('Filter the lines', 'Satırları süz'), spellcheck: 'false', oninput: () => log.filter(search.value) });
  let last = 0, since = 0, on = true, any = false, busy = false;
  const read = async () => {
    if (busy) return;
    busy = true;
    try {
      const r = await get(`/logs/${tab}?after=${last}&since=${since}`, { signal });
      if (r.since !== since) { log.clear(); any = false; }
      ({ last, since } = r);
      if (tab === 'requests') on = r.on;
      for (const x of r.items) log.add([when.format(x.at), ...line(x).filter((v) => v !== '' && v != null && v !== false)].join('  '));
      any ||= r.items.length > 0;
      fill(trouble);
    } catch (e) {
      if (e.name !== 'AbortError') fill(trouble, note('warn', t('The newest lines cannot be read right now. Gocker keeps trying.', 'En yeni satırlar şu anda okunamıyor. Gocker denemeye devam ediyor.')));
    } finally { busy = false; }
    nothing.textContent = tab === 'stopped' ? t('Nobody was stopped since Gocker started.', 'Gocker başladığından beri kimse durdurulmadı.') : tab === 'requests' ? t('No request has come in yet.', 'Henüz istek gelmedi.') : t('Gocker has written nothing yet.', 'Gocker henüz bir şey yazmadı.');
    nothing.hidden = any || !on;
    log.el.hidden = search.hidden = !any;
  };
  const keep = tab === 'requests' && check('on', t('Keep the newest requests', 'En yeni istekleri tut'), false, t('Off at first, because the list shows the addresses of your visitors. Up to 2,000 requests stay in memory and nothing is written to the disk. Turning it off empties the list. What follows the “?” of an address is left out, because it can hold keys.', 'Başta kapalıdır, çünkü listede ziyaretçilerinizin adresleri görünür. En fazla 2.000 istek bellekte durur, diske hiçbir şey yazılmaz. Kapatınca liste boşalır. Adresin “?” işaretinden sonrası yazılmaz, çünkü orada anahtar olabilir.'));
  await read();
  if (keep) {
    const box = keep.querySelector('input');
    box.checked = on;
    box.addEventListener('change', async () => {
      box.disabled = true;
      try { ({ on } = await put('/logs/requests', { on: box.checked })); if (!on) { log.clear(); any = false; } await read(); } catch (e) { box.checked = !box.checked; toast(e.message, 'bad'); } finally { box.disabled = false; }
    });
  }
  const timer = setInterval(() => { if (!document.hidden && on) read(); }, 3000);
  signal.addEventListener('abort', () => clearInterval(timer));
  const about = {
    stopped: t('The last 500 requests to your sites that the firewall did not let through. Whom it blocks and why is under Firewall.', 'Güvenlik duvarının sitelerinize ulaştırmadığı son 500 istek. Kimi neden engellediği Güvenlik duvarı sayfasındadır.'),
    requests: t('Visitors who come through this machine. A server that receives its visitors itself does not send them here, and opening the panel is not in the list.', 'Bu makine üzerinden gelen ziyaretçiler. Ziyaretçilerini kendi karşılayan bir sunucu onları buraya göndermez; panelin açılması da listede yoktur.'),
    panel: t('The last 1,000 lines since Gocker started. Your system keeps the older ones.', 'Gocker başladığından beri yazılan son 1.000 satır. Daha eskilerini sisteminiz saklar.'),
  }[tab];
  return [...top, h('div', { class: 'stack' }, h('p', { class: 'muted' }, about), keep && h('section', { class: 'card' }, keep), trouble, nothing, search, log.el,
    can('settings.manage') && h('p', { class: 'small muted' }, t('To keep the logs of your apps for longer: ', 'Uygulamalarınızın günlüklerini daha uzun saklamak için: '), h('a', { href: '#/settings/logs' }, t('Send logs to another service', 'Günlükleri başka bir servise gönderin'))))];
}
