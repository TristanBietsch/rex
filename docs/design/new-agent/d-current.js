// Direction 0: today's page, drawn from the styled golden renders (default
// theme colors mapped back to tokens so the light theme works too).
(function () {
  const R = window.REX;
  const PAGES = ['agent', 'model', 'skills', 'task', 'context', 'trust', 'review'];
  const TOKENS = {
    '#e6e8ee': 'fg', '#8b91a1': 'dim', '#5a6070': 'mut', '#596070': 'mut', '#2b303c': 'bd', '#aeb4c2': 'bdf',
    '#b392f0': 'acc', '#6ea8fe': 'info', '#4be37f': 'ok', '#4e9e6e': 'done', '#f26b6b': 'err', '#f5b94a': 'warn',
    '#0f1115': 'bgc',
  };
  const BGS = { '#1d212c': 'sel', '#1d202c': 'sel' };
  const hex = (r, g, b) => '#' + [r, g, b].map((n) => Number(n).toString(16).padStart(2, '0')).join('');

  function sgr(params, cur) {
    const p = params === '' ? [0] : params.split(';').map(Number);
    let toks = cur ? cur.split(' ') : [];
    for (let i = 0; i < p.length; i++) {
      const c = p[i];
      if (c === 0) toks = [];
      else if (c === 1) toks.push('b');
      else if (c === 4) toks.push('u');
      else if ((c === 38 || c === 48) && p[i + 1] === 2) {
        const h = hex(p[i + 2], p[i + 3], p[i + 4]);
        i += 4;
        if (c === 38) toks.push(TOKENS[h] || 'c:' + h);
        else toks.push(BGS[h] || 'k:' + h);
      }
    }
    return toks.filter(Boolean).join(' ');
  }

  function drawAnsi(g, lines) {
    lines.forEach((line, y) => {
      const re = /␛\[([0-9;]*)m/g;
      let x = 0;
      let last = 0;
      let style = '';
      let m;
      while ((m = re.exec(line))) {
        x = g.put(x, y, line.slice(last, m.index), style);
        style = sgr(m[1], style);
        last = re.lastIndex;
      }
      g.put(x, y, line.slice(last), style);
    });
  }

  function draw(g, st) {
    const page = st.page === 'effort' ? 'model' : st.page;
    const set = (window.REX_CURRENT || {})[page] || {};
    const lines = set[g.cols + 'x' + g.rows] || set['120x40'] || [];
    drawAnsi(g, lines);
  }

  R.dirs.push({
    id: 'current', n: 0, name: 'Today',
    tagline: 'The page as it ships now, drawn from its test snapshots. Fixed mock data; keys only move between steps.',
    fixes: [], costs: [],
    order: PAGES, tabs: PAGES, draw, baseline: true,
    onKey(st, e) {
      const i = PAGES.indexOf(st.page);
      if (e.key === 'Enter' || e.key === 'Tab') { st.page = PAGES[Math.min(i + 1, PAGES.length - 1)]; return true; }
      if (e.key === 'Escape') { st.page = PAGES[Math.max(i - 1, 0)]; return true; }
      return true;
    },
  });
})();
