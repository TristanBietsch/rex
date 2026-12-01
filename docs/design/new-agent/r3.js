// r3.js: round 3, the last two. Merge and Stage combined and cut down:
// Stage's progress bar on top, Merge's pages under it, and no made-up
// descriptions (model notes, vendor tags, effort notes, help lines). Each
// page is the question and its choices. The two differ in the rail, the
// marks on the lists, the vim box and the launch button.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const ORDER = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];

  const TASK = [
    'fix the flaky login test and add a regression test',
    '',
    'TestLogin fails about 1 run in 20 on CI with a 401.',
    'Find the race, fix it, and add a test that fails without the fix.',
    'Run go test ./internal/auth/... -count=50 before you finish.',
  ].join('\n');

  const ASK = {
    agent: 'Which agent?',
    model: 'Which model?',
    effort: 'How hard should it think?',
    skills: 'Load any skills?',
    task: 'What should it do?',
    context: 'Send files or pastes with it?',
    trust: 'Trust ' + D.folder + '?',
    review: 'Ready to launch',
  };

  const HINTS = {
    agent: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'close']],
    model: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back']],
    effort: [['←→', 'choose'], ['enter', 'continue'], ['esc', 'back']],
    skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'continue'], ['esc', 'back']],
    context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'add'], ['enter', 'continue'], ['esc', 'back']],
    trust: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back']],
    review: [['j/k', 'move'], ['enter', 'change or launch'], ['esc', 'back']],
  };

  // On the task page vim has the keyboard, so the footer only names the
  // vim commands that leave the page.
  function hintsFor(st) {
    if (st.page === 'task') {
      const m = st.vim ? st.vim.mode : 'insert';
      if (m === 'cmd') return [['enter', 'run'], ['esc', 'cancel']];
      return [[m === 'insert' ? 'esc' : 'i', m === 'insert' ? 'stop typing' : 'type'], [':wq', 'save and continue'], [':q!', 'back without saving']];
    }
    const h = HINTS[st.page];
    return st.from === 'review' ? h.map(([k, a]) => [k, k === 'esc' ? 'back to review' : a]) : h;
  }

  // The list column is centered; the rail and the vim box share a wider
  // span so the box lines up with the progress bar.
  function frame(g) {
    const cw = Math.min(64, g.cols - 12);
    const rw = Math.min(g.cols - 8, 96);
    return { cx: Math.floor((g.cols - cw) / 2), cw, rx: Math.floor((g.cols - rw) / 2), rw };
  }

  function stepStyle(st, i, idx) {
    if (R.skipped(st, ORDER[i])) return 'mut';
    return i < idx ? 'dim' : i === idx ? 'acc b' : 'mut';
  }

  // track is Stage's rail: each step's name centered over its own stretch
  // of one bar, filled up to the page you are on. Two rows.
  function track(g, y, st, fr) {
    const idx = ORDER.indexOf(st.page);
    const colW = Math.floor(fr.rw / ORDER.length);
    const x0 = fr.rx + Math.floor((fr.rw - colW * ORDER.length) / 2);
    ORDER.forEach((p, i) => {
      const x = x0 + i * colW;
      g.put(x + Math.floor((colW - R.len(p)) / 2), y, p, stepStyle(st, i, idx));
      g.hline(x, y + 1, colW, i <= idx ? 'acc' : 'bd', i <= idx ? '━' : '─');
    });
    return 2;
  }

  // line is the Focus breadcrumbs strung on Stage's bar: the stretch
  // between two steps fills once you reach the second. One row.
  function line(g, y, st, fr) {
    const idx = ORDER.indexOf(st.page);
    const words = ORDER.reduce((n, p) => n + R.len(p), 0);
    const gaps = ORDER.length - 1;
    const base = Math.floor((fr.rw - words) / gaps);
    let extra = fr.rw - words - base * gaps;
    let x = fr.rx;
    ORDER.forEach((p, i) => {
      x = g.put(x, y, p, stepStyle(st, i, idx));
      if (i === gaps) return;
      const w = base + (extra-- > 0 ? 1 : 0);
      g.hline(x + 1, y, w - 2, i < idx ? 'acc' : 'bd', i < idx ? '━' : '─');
      x += w;
    });
    return 1;
  }

  function selRow(g, fr, y, sel) {
    if (!sel) return;
    g.bar(fr.cx - 2, y, fr.cw + 4);
    g.put(fr.cx - 1, y, '▸', 'acc b');
  }

  // list draws one choice per line. A mark (● picked, ○ not) only when
  // the item asks for one; facts like a file size sit flush right.
  function list(g, st, fr, y, maxY, items) {
    const p = st.page;
    const gap = y + (items.length - 1) * 2 <= maxY ? 2 : 1;
    items.forEach((o, i) => {
      if (y > maxY) return;
      const sel = st.cur[p] === i;
      selRow(g, fr, y, sel);
      let x = fr.cx + 1;
      if (o.mark) x = g.put(x, y, (o.on ? '●' : '○') + '  ', o.on ? 'acc b' : 'mut');
      if (o.icon) { g.put(x, y, o.icon, 'c:' + o.color + ' b'); x += 3; }
      const end = g.put(x, y, o.label, o.add ? 'acc' : sel ? 'fg b' : 'fg');
      if (o.size) g.right(fr.cx + fr.cw, y, R.trunc(o.size, fr.cx + fr.cw - end - 4), 'dim');
      y += gap;
    });
  }

  // items lists a page's choices: names only, nothing made up. V.marks is
  // 'all' (● on every list) or 'multi' (only on skills, where you pick
  // several; on the others the cursor opens on the current choice).
  function items(st, V) {
    const p = st.page;
    const one = V.marks === 'all';
    if (p === 'agent') return D.agents.map((a, i) => ({ mark: one, on: st.agent === i, icon: a.icon, color: a.color, label: a.name }));
    if (p === 'model') return R.agent(st).models.map((m, i) => ({ mark: one, on: st.model === i, label: m.name }));
    if (p === 'skills') return D.skills.map((s) => ({ mark: true, on: st.skills.has(s.id), label: s.id }));
    if (p === 'trust') return D.trust.map((t, i) => ({ mark: one, on: st.trust === i, label: t.label }));
    if (p === 'context') {
      const out = st.ctx.map((c) => ({ label: R.pad(c.kind, 7) + c.name, size: c.size }));
      out.push({ label: '+ add files and folders', add: true });
      return out;
    }
    return [];
  }

  // effort is the Focus slider: ○━━●━━○ with the levels under it.
  function effort(g, st, fr, y) {
    const ef = R.efforts(st);
    const c = Math.min(st.cur.effort, ef.length - 1);
    const step = Math.floor((fr.cw - 8) / Math.max(ef.length - 1, 1));
    const x0 = fr.cx + 4;
    for (let i = 0; i < ef.length; i++) {
      const x = x0 + i * step;
      if (i < ef.length - 1) g.hline(x + 1, y + 1, step - 1, i < c ? 'acc' : 'bd', '━');
      g.put(x, y + 1, i === c ? '●' : '○', i <= c ? 'acc b' : 'mut');
      g.put(x - Math.floor(R.len(ef[i]) / 2), y + 3, ef[i], i === c ? 'acc b' : 'dim');
    }
  }

  function ensureVim(st) {
    if (!st.vim) st.vim = R.vim.open(st.task);
    return st.vim;
  }

  // task is the vim page: a box as wide as the rail that takes every row
  // left on the page.
  function task(g, st, V, fr, b, y, tall) {
    const v = ensureVim(st);
    const titled = V.vim.title === 'question';
    if (!titled) { g.put(fr.rx + 2, y, ASK.task, 'fg b'); y += tall ? 2 : 1; }
    R.vim.draw(g, fr.rx, y, fr.rw, b.y1 - y + 1, v, {
      round: true, border: 'bdf', title: titled ? ASK.task : '', titleStyle: 'fg b',
      tildes: false, status: V.vim.status,
    });
  }

  // review is the Focus review: one row per answer, enter on a row opens
  // that page and comes back, and Launch under them.
  function review(g, st, V, fr, b, y, tall) {
    const ag = R.agent(st);
    const { cx, cw } = fr;
    R.REVIEW_ROWS.forEach((r, i) => {
      const sel = st.cur.review === i;
      selRow(g, fr, y, sel);
      g.put(cx + 1, y, r, 'mut');
      let vx = cx + 12;
      if (r === 'agent') { g.put(vx, y, ag.icon, 'c:' + ag.color + ' b'); vx += 2; }
      const v = r === 'model' ? R.model(st).name : R.val[r](st);
      let more = '';
      if (r === 'task') { const n = st.task.split('\n').filter((l) => l.trim()).length - 1; if (n > 0) more = '+' + n + (n === 1 ? ' line' : ' lines'); }
      const room = cw - (vx - cx) - 2 - (more ? R.len(more) + 2 : 0);
      const e = g.put(vx, y, R.trunc(v, room), sel ? 'fg b' : 'fg');
      if (more) g.put(e + 2, y, more, 'mut');
      y += 1;
    });
    y += tall ? 2 : 1;
    const on = st.cur.review === R.REVIEW_ROWS.length;
    const label = st.launched === 1 ? R.spinner[0] + '  starting…' : st.launched === 2 ? '✓  launched' : '▶  Launch';
    const bw = 22;
    const bx = cx + Math.floor((cw - bw) / 2);
    if (tall && V.button === 'box') {
      g.box(bx, y, bw, 3, on ? 'acc' : 'bd');
      if (on) g.bar(bx + 1, y + 1, bw - 2, 'bgacc');
      g.center(bx, bw, y + 1, label, on ? 'bgc b' : 'acc b');
      y += 4;
    } else {
      if (on) g.bar(bx, y, bw, 'bgacc');
      g.center(bx, bw, y, label, on ? 'bgc b' : 'acc b');
      y += 2;
    }
    if (st.launched === 2 && y <= b.y1) g.center(cx, cw, y, 'on the board as ' + R.slug(st), 'done');
  }

  function make(V) {
    function draw(g, st) {
      const tall = g.rows >= 30;
      const p = st.page;
      const b = R.chrome(g, { right: D.folder, hints: hintsFor(st) });
      const fr = frame(g);
      let y = b.y0 + 1;
      y += V.rail === 'track' ? track(g, y, st, fr) : line(g, y, st, fr);
      y += tall ? 3 : 1;

      if (p === 'task') { task(g, st, V, fr, b, y, tall); return; }
      g.put(fr.cx, y, ASK[p], 'fg b');
      y += tall ? 3 : 2;
      if (p === 'effort') { effort(g, st, fr, y); return; }
      if (p === 'review') { review(g, st, V, fr, b, y, tall); return; }
      list(g, st, fr, y, b.y1 - 1, items(st, V));
      // Trust has one fact worth a line: "always" writes to rex's config.
      const t = D.trust[st.cur.trust];
      if (p === 'trust' && V.trustNote && t.id === 'always') g.put(fr.cx + 1, b.y1 - 1, t.writes, 'dim');
    }

    return Object.assign({
      round: 3, order: ORDER, tabs: ORDER, draw, task: TASK, contextEnterNext: true,
      onKey(st, e) {
        if (st.page !== 'task') return false;
        const v = ensureVim(st);
        const r = R.vim.key(v, e);
        if (r === 'next' || r === 'back') {
          st.task = v.saved.replace(/\s+$/, '');
          st.vim = null;
          if (r === 'next') R.next(this, st);
          else R.back(this, st);
        }
        return true;
      },
    }, V);
  }

  const VARIANTS = [
    {
      id: 'track', n: 1, name: 'Track',
      tagline: 'Stage\'s two-row progress track over Merge\'s pages, with every description and help line taken out. Each page is a question and its choices.',
      rail: 'track', marks: 'all', button: 'box', trustNote: true,
      vim: { title: 'none', status: 'border' },
      fixes: [
        'The bar fills as you go, with each step named over its own stretch',
        'Agents, models and skills show their names and nothing else',
        'The vim box spans the track, so its edges line up with the bar',
        'vim\'s mode and cursor sit in the box border, so the box holds only your text',
      ],
      costs: [
        'Two rows of rail on every page',
        'rex has to know vim\'s mode to draw it in the border (an autocmd can report it)',
        'With names only, a new user can\'t tell Fable from Opus on this page',
      ],
    },
    {
      id: 'line', n: 2, name: 'Line',
      tagline: 'One row on top: Focus\'s breadcrumbs strung on Stage\'s progress line. The cursor is the only mark on single-choice lists, and vim keeps its own status line.',
      rail: 'line', marks: 'multi', button: 'line', trustNote: false,
      vim: { title: 'question', status: 'inside' },
      fixes: [
        'The breadcrumbs and the progress bar are one row',
        'One mark per row: ● and ○ stay only on skills, where you pick several',
        'The question is the vim box title, so the box starts a row higher',
        'vim draws its own status line, so rex doesn\'t need to know vim\'s mode',
      ],
      costs: [
        'Move the cursor off the current choice and nothing shows which one it was',
        'At 80 columns the gaps between steps shrink to two dashes',
        'Nothing on the trust page says "always" writes to rex\'s config',
      ],
    },
  ];

  for (const V of VARIANTS) R.dirs.push(make(Object.assign({}, V, { id: 'r3-' + V.id })));
})();
