// index.js: the gallery. Every direction at the same step, side by side.
(function () {
  const R = window.REX;
  const STEPS = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];
  const SIZES = [[120, 40], [80, 24]];
  const round = Number(document.body.dataset.round || 3);
  const showBase = document.body.dataset.base !== 'off';
  const dirs = R.dirs.filter((d) => (d.baseline && showBase) || (!d.baseline && (d.round || 1) === round)).sort((a, b) => a.n - b.n);
  const q = new URLSearchParams(location.search);
  let step = STEPS.includes(q.get('step')) ? q.get('step') : 'agent';
  let size = SIZES.find(([c, r]) => c + 'x' + r === q.get('size')) || SIZES[0];
  let theme = q.get('theme') === 'light' ? 'light' : 'dark';

  // pageFor maps a step to the page that shows it in a direction.
  function pageFor(d, s) {
    if (d.id === 'compose') return s === 'task' || s === 'review' ? 'compose' : s;
    if (d.id === 'current') return s === 'effort' ? 'model' : s;
    return s;
  }

  function seg(id, items, isOn, onPick) {
    const box = document.getElementById(id);
    box.innerHTML = '';
    for (const it of items) {
      const b = document.createElement('button');
      b.textContent = it.label;
      b.setAttribute('aria-pressed', String(isOn(it)));
      b.addEventListener('click', () => { onPick(it); render(); });
      box.appendChild(b);
    }
  }

  function li(ul, t) { const e = document.createElement('li'); e.textContent = t; ul.appendChild(e); }

  function render() {
    document.documentElement.dataset.theme = theme;
    seg('step', STEPS.map((s) => ({ label: s, s })), (it) => it.s === step, (it) => { step = it.s; });
    seg('size', SIZES.map((s) => ({ label: s.join('×'), s })), (it) => it.s === size, (it) => { size = it.s; });
    seg('theme', [{ label: 'dark', t: 'dark' }, { label: 'light', t: 'light' }], (it) => it.t === theme, (it) => { theme = it.t; });
    const u = new URL(location.href);
    u.searchParams.set('step', step); u.searchParams.set('size', size.join('x')); u.searchParams.set('theme', theme);
    history.replaceState(null, '', u);

    const grid = document.getElementById('grid');
    grid.innerHTML = '';
    for (const d of dirs) {
      const card = document.createElement('article');
      card.className = 'card' + (d.baseline ? ' base' : '');
      const head = document.createElement('header');
      const num = document.createElement('span');
      num.className = 'num';
      num.textContent = d.baseline ? 'TODAY' : '0' + d.n;
      const h = document.createElement('h2');
      h.textContent = d.name;
      head.append(num, h);
      const tag = document.createElement('p');
      tag.className = 'tag';
      tag.textContent = d.tagline;

      const page = pageFor(d, step);
      const href = 'view.html?d=' + d.id + '&r=' + round + '&page=' + page + '&size=' + size.join('x') + '&theme=' + theme;
      const shot = document.createElement('a');
      shot.className = 'shot';
      shot.href = href;
      shot.setAttribute('aria-label', 'Open ' + d.name + ' click-through');
      const t = document.createElement('div');
      shot.appendChild(t);

      const st = R.initState(d);
      if (d.tabs.includes(page)) R.go(d, st, page);
      if (d.id === 'compose' && step === 'review') st.focus = 'launch';
      if (step === 'review') st.cur.review = R.REVIEW_ROWS.length;
      const g = new R.Grid(size[0], size[1]);
      d.draw(g, st);
      R.mount(t, g, theme);

      card.append(head, tag, shot);
      if (d.fixes.length) {
        const pc = document.createElement('div');
        pc.className = 'pc';
        const a = document.createElement('div');
        a.innerHTML = '<strong>Fixes</strong>';
        const ua = document.createElement('ul');
        d.fixes.forEach((x) => li(ua, x));
        a.appendChild(ua);
        const c = document.createElement('div');
        c.innerHTML = '<strong>Costs</strong>';
        const uc = document.createElement('ul');
        d.costs.forEach((x) => li(uc, x));
        c.appendChild(uc);
        pc.append(a, c);
        card.appendChild(pc);
      }
      const open = document.createElement('a');
      open.className = 'open';
      open.href = href;
      open.textContent = 'Open the click-through ›';
      card.appendChild(open);
      grid.appendChild(card);
    }
    fit();
  }

  // fit sizes each terminal's font so the whole grid fits its card.
  function fit() {
    const shots = Array.from(document.querySelectorAll('.card .shot'));
    // shrink every terminal first so no card is stretched while measuring
    for (const s of shots) s.firstChild.style.setProperty('--fs', '2px');
    const widths = shots.map((s) => s.clientWidth);
    shots.forEach((s, i) => {
      const t = s.firstChild;
      t.style.setProperty('--fs', '10px');
      const natural = t.offsetWidth;
      t.style.setProperty('--fs', '2px');
      t.dataset.fit = Math.max(4, Math.min(13, (10 * (widths[i] - 2)) / natural)).toFixed(2);
    });
    for (const s of shots) s.firstChild.style.setProperty('--fs', s.firstChild.dataset.fit + 'px');
  }

  window.addEventListener('resize', fit);
  render();
})();
