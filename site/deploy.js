// The page behind the button “Deploy on Gocker”: it hands the repository in the link over to the panel of the visitor.
const $ = (x) => document.querySelector(x), KEEP = 'gocker.panel';

// repository gives the address back in one clean form, or '' when it is none that a panel would take.
function repository(text) {
  try {
    const u = new URL(/^[a-z]+:/i.test(text) ? text : 'https://' + text);
    return u.protocol === 'https:' && !u.username && !u.password && u.pathname.length > 1 ? u.origin + u.pathname.replace(/\/+$/, '') : '';
  } catch { return ''; }
}

// panel reads what people type for their own panel, often without http:// in front.
function panel(text) {
  const bare = !/^[a-z]+:\/\//i.test(text), local = /^(localhost|[\d.]+|\[[\da-f:]+\])(:|\/|$)/i.test(text) || /^[^/]+:\d+/.test(text);
  try {
    const u = new URL(bare ? (local ? 'http://' : 'https://') + text : text);
    return /^https?:$/.test(u.protocol) && u.hostname ? u.origin : '';
  } catch { return ''; }
}

function show() {
  const link = new URLSearchParams(location.hash.slice(1)), repo = repository(link.get('repo') || '');
  $('#go').hidden = !repo; $('#make').hidden = !!repo;
  if (!repo) return;
  $('#repo').textContent = repo;
  try { $('#panel').value ||= localStorage.getItem(KEEP) || ''; } catch { /* a browser may forbid it */ }
  $('#go form').onsubmit = (e) => {
    e.preventDefault();
    const to = panel($('#panel').value.trim());
    $('#go .wrong').hidden = !!to;
    if (!to) return $('#panel').focus();
    try { localStorage.setItem(KEEP, to); } catch { /* then it is typed again next time */ }
    const want = new URLSearchParams({ from: repo });
    for (const k of ['branch', 'dir']) if (link.get(k)) want.set(k, link.get(k));
    location.assign(`${to}/#/apps/new?${want}`);
  };
}
addEventListener('hashchange', show); show();

$('#make form').onsubmit = (e) => e.preventDefault();
$('#mine').oninput = (e) => {
  const repo = repository(e.target.value.trim()) || 'https://github.com/you/app';
  $('#badge').textContent = `[![Deploy on Gocker](https://gocker.org/img/deploy.svg)](https://gocker.org/deploy/#repo=${repo})`;
};
