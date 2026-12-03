// view.js: the click-through viewer for one direction.
(function () {
  const R = window.REX;
  const SIZES = [[120, 40], [80, 24]];
  const q = new URLSearchParams(location.search);
  const asked = R.dirs.find((d) => d.id === q.get('d'));
  const rq = Number(q.get('r'));
  const round = asked && !asked.baseline ? (asked.round || 1) : [1, 2, 3].includes(rq) ? rq : 3;
  const dirs = R.dirs.filter((d) => d.baseline || (d.round || 1) === round).sort((a, b) => a.n - b.n);
  let dir = asked || dirs.find((d) => d.n === 1) || dirs[0];
  document.getElementById('back').href = { 1: 'round1.html', 2: 'round2.html' }[round] || 'index.html';
  let size = SIZES.find(([c, r]) => c + 'x' + r === q.get('size')) || SIZES[0];
  let theme = q.get('theme') === 'light' ? 'light' : 'dark';
  let st = R.initState(dir);
  if (q.get('page') && dir.tabs.includes(q.get('page'))) R.go(dir, st, q.get('page'));

  const el = document.getElementById('t');

  function closed(g) {
    R.chrome(g, { title: 'NEW AGENT', middle: R.DATA.folder, hints: [['any key', 'reopen']] });
    const y = Math.floor(g.rows / 2) - 1;
    g.center(0, g.cols, y, 'page closed · draft kept', 'fg b');
    g.center(0, g.cols, y + 1, 'n on the board opens it again where you left off', 'dim');
  }

  function draw() {
    const g = new R.Grid(size[0], size[1]);
    if (st.closed) closed(g);
    else dir.draw(g, st);
    R.mount(el, g, theme);
    el.focus({ preventScroll: true });
    document.documentElement.dataset.theme = theme;
    document.title = 'New agent: ' + dir.name;
    tabs();
    const u = new URL(location.href);
    u.searchParams.set('d', dir.id);
    u.searchParams.set('r', String(round));
    u.searchParams.set('page', st.page);
    u.searchParams.set('size', size.join('x'));
    u.searchParams.set('theme', theme);
    history.replaceState(null, '', u);
  }

  function seg(id, items, isOn, onPick) {
    const box = document.getElementById(id);
    box.innerHTML = '';
    for (const it of items) {
      const b = document.createElement('button');
      b.textContent = it.label;
      b.setAttribute('aria-pressed', String(isOn(it)));
      b.addEventListener('click', () => { onPick(it); controls(); draw(); });
      box.appendChild(b);
    }
  }

  function controls() {
    seg('dirs', dirs.map((d) => ({ label: d.n + ' ' + d.name, d })), (it) => it.d === dir, (it) => {
      const page = st.page;
      dir = it.d; st = R.initState(dir); notes();
      if (dir.tabs.includes(page)) R.go(dir, st, page);
    });
    seg('size', SIZES.map((s) => ({ label: s.join('×'), s })), (it) => it.s === size, (it) => { size = it.s; });
    seg('theme', [{ label: 'dark', t: 'dark' }, { label: 'light', t: 'light' }], (it) => it.t === theme, (it) => { theme = it.t; });
  }

  function tabs() {
    const box = document.getElementById('tabs');
    box.innerHTML = '';
    for (const p of dir.tabs) {
      const b = document.createElement('button');
      b.textContent = (R.PAGES[p] || { label: p }).label;
      b.setAttribute('aria-pressed', String(st.page === p));
      b.addEventListener('click', () => { st.closed = false; R.jump(dir, st, p, null); draw(); });
      box.appendChild(b);
    }
  }

  function list(title, items) {
    const d = document.createElement('div');
    const h = document.createElement('h2');
    h.textContent = title;
    d.appendChild(h);
    const ul = document.createElement('ul');
    for (const t of items) { const li = document.createElement('li'); li.textContent = t; ul.appendChild(li); }
    d.appendChild(ul);
    return d;
  }

  function notes() {
    const box = document.getElementById('notes');
    box.innerHTML = '';
    const a = document.createElement('div');
    const h = document.createElement('h2');
    h.textContent = dir.n + ' · ' + dir.name;
    const p = document.createElement('p');
    p.style.color = 'var(--ui-dim)';
    p.style.marginTop = '6px';
    p.textContent = dir.tagline;
    const k = document.createElement('p');
    k.style.marginTop = '10px';
    const keys = 'Keys work on the terminal: <span class="kbd">enter</span> <span class="kbd">esc</span> <span class="kbd">j</span>/<span class="kbd">k</span> or arrows, <span class="kbd">space</span>, <span class="kbd">tab</span>';
    k.innerHTML = keys + (round >= 2 && !dir.baseline
      ? '. On the task page vim has the keys: type, then <span class="kbd">esc</span> <span class="kbd">:wq</span> <span class="kbd">enter</span> to go on, or <span class="kbd">esc</span> <span class="kbd">:q!</span> <span class="kbd">enter</span> to go back.'
      : '; type on the task page (<span class="kbd">shift+enter</span> stands in for ctrl+j).');
    a.append(h, p, k);
    box.appendChild(a);
    if (dir.fixes.length) box.appendChild(list('What it fixes', dir.fixes));
    if (dir.costs.length) box.appendChild(list('What it costs', dir.costs));
  }

  document.addEventListener('keydown', (e) => {
    if (e.metaKey || (e.ctrlKey && e.key !== 'j')) return;
    if (R.key(dir, st, e, draw)) { e.preventDefault(); draw(); }
  });

  controls();
  notes();
  draw();
})();
