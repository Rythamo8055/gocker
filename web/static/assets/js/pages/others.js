// The containers of a machine that Gocker did not make: what they are and what they use. Nothing here changes them.
import { get } from '../api.js';
import { t, bytes, percent } from '../i18n.js';
import { h, fill, btn, status } from '../ui.js';

const state = (b) => b.state === 'running' ? status('ok', t('Running', 'Çalışıyor')) : b.state === 'restarting' ? status('bad', t('Starts again and again', 'Sürekli yeniden başlıyor')) : status('', t('Stopped', 'Durmuş'));

// others returns a box that fills itself. Measuring takes a moment, so the page does not wait. It stays empty without such containers.
export function others(server, signal) {
  const box = h('div', { hidden: true });
  const look = async () => {
    let r;
    try { r = await get('/drivers/others?server=' + encodeURIComponent(server), { signal, quiet: true }); } catch { return; } // no Docker there, or it does not answer: the page says that elsewhere
    if (!r.items.length) return void (box.hidden = true);
    const used = r.items.reduce((sum, b) => sum + b.memoryBytes, 0), open = r.items.filter((b) => b.state === 'running' && b.ports.some((p) => !/^(127\.|\[?::1)/.test(p)));
    fill(box, h('section', { class: 'card flush' }, h('div', { class: 'between' }, h('h2', null, t('Other containers on this machine', 'Bu makinedeki diğer konteynerler')), btn(t('Measure again', 'Yeniden ölç'), look, { kind: 's', icon: 'restart' })),
      h('p', { class: 'muted', style: 'padding:.2rem 1.25rem .4rem' }, t('Not made by Gocker. It only shows them and never touches them. Together they use {0} of memory.', "Gocker'ın kurmadıkları. Yalnızca gösterir, hiçbirine dokunmaz. Birlikte {0} bellek kullanıyorlar.", bytes(used))),
      open.length > 0 && h('p', { class: 'small muted', style: 'padding:0 1.25rem .6rem' }, t('Ports without an address in front can be reached from other machines, unless a firewall stops that.', 'Önünde adres yazmayan portlara, bir güvenlik duvarı engellemiyorsa, başka makinelerden ulaşılabilir.')),
      h('div', { class: 'list' }, r.items.map((b) => h('div', null, h('div', { class: 'grow' }, h('strong', { class: 'break' }, b.name), h('div', { class: 'small muted break' }, [b.group && b.group !== b.name && b.group, b.image].filter(Boolean).join(' · ')), b.ports.length > 0 && h('div', { class: 'small muted break' }, t('Open: {0}', 'Açık: {0}', b.ports.join(', ')))),
        b.state === 'running' && h('span', { class: 'small muted num' }, [b.memoryBytes > 0 && bytes(b.memoryBytes), b.cpu >= 0 && percent(b.cpu)].filter(Boolean).join(' · ')), state(b))))));
    box.hidden = false;
  };
  look();
  return box;
}
