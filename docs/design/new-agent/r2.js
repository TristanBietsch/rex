// r2.js: round 2. Five takes on one flow built from the round 1 picks:
// the Focus step rail on top; Compose's single-line pages for agent, model,
// skills, context and trust; the Focus effort slider and review; and the
// task written in vim, in a box that fills the page.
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

  function sub(st, p) {
    return {
      agent: 'Found on your PATH. Last used: ' + D.agents[0].name + ', ' + D.agents[0].last + '.',
      model: R.agent(st).name + ' reported these models. Effort comes next.',
      effort: R.model(st).name + ': higher effort is slower and uses more tokens.',
      skills: 'Optional. Skills load into this session only.',
      task: 'Write it in vim. :wq saves it and moves on.',
      context: 'Optional. Files and folders go as paths; pastes go in full.',
      trust: R.agent(st).name + ' asks before it works in a new folder. rex can answer.',
      review: 'Check the answers. enter on a row changes it.',
    }[p];
  }

  const HINTS = {
    agent: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'close']],
    model: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back']],
    effort: [['←→', 'choose'], ['enter', 'continue'], ['esc', 'back']],
    skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'continue'], ['esc', 'back']],
    context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'import'], ['enter', 'continue'], ['esc', 'back']],
    trust: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back']],
    review: [['j/k', 'move'], ['enter', 'change or launch'], ['esc', 'back']],
  };

  // On the task page vim has the keyboard, so the footer only names the
  // vim commands that leave the page.
  function hintsFor(st) {
    if (st.page === 'task') {
      const m = st.vim ? st.vim.mode : 'insert';
      if (m === 'insert') return [['esc', 'stop typing'], [':wq', 'save and continue'], [':q!', 'back without saving']];
      if (m === 'cmd') return [['enter', 'run'], ['esc', 'cancel']];
      return [['i', 'type'], [':wq', 'save and continue'], [':q!', 'back without saving']];
    }
    const h = HINTS[st.page];
    return st.from === 'review' ? h.map(([k, a]) => [k, k === 'esc' ? 'back to review' : a]) : h;
  }

  function frame(V, g) {
    const W = g.cols;
    if (V.align === 'left') {
      const cx = W >= 100 ? 8 : 4;
      return { cx, cw: Math.min(76, W - cx - 4) };
    }
    const cw = Math.min(64, W - 12);
    return { cx: Math.floor((W - cw) / 2), cw };
  }

  // ---- rails: each returns how many rows it used ----

  function stepStyle(st, i, idx, done, cur, todo) {
    if (R.skipped(st, ORDER[i])) return 'mut';
    return i < idx ? done : i === idx ? cur : todo;
  }

  function railInline(g, y, st, fr, V, sep, done, cur, todo, numbered) {
    const idx = ORDER.indexOf(st.page);
    const parts = [];
    ORDER.forEach((p, i) => {
      if (i) parts.push([sep, 'mut']);
      const s = stepStyle(st, i, idx, done, cur, todo);
      if (numbered) {
        if (i < idx && !R.skipped(st, p)) parts.push(['✓ ', 'done']);
        else parts.push([(i + 1) + ' ', i === idx ? 'acc b' : 'mut']);
        parts.push([p, i === idx ? 'fg b' : s]);
      } else parts.push([p, s]);
    });
    const w = parts.reduce((n, [t]) => n + R.len(t), 0);
    const x = V.align === 'left' ? fr.cx : Math.floor((g.cols - w) / 2);
    g.segs(x, y, parts);
    return 1;
  }

  function shortVal(st, p) {
    switch (p) {
      case 'agent': return R.agent(st).id;
      case 'model': return R.model(st).id;
      case 'effort': return R.val.effort(st);
      case 'skills': return st.skills.size === 0 ? 'none' : st.skills.size === 1 ? Array.from(st.skills)[0] : st.skills.size + ' skills';
      case 'task': return st.task.trim() ? st.task.split('\n')[0] : 'empty';
      case 'context': return st.ctx.length ? st.ctx.length + ' items' : 'none';
      case 'trust': return D.trust[st.trust].short;
      default: return 'launch';
    }
  }

  // railColumns lays the steps out in equal columns; under each name it
  // draws either the answer (ledger) or a progress segment (progress).
  function railColumns(g, y, st, kind) {
    const idx = ORDER.indexOf(st.page);
    const rw = Math.min(g.cols - 8, 96);
    const x0 = Math.floor((g.cols - rw) / 2);
    const colW = Math.floor(rw / ORDER.length);
    ORDER.forEach((p, i) => {
      const x = x0 + i * colW;
      const skip = R.skipped(st, p);
      if (kind === 'ledger') {
        g.put(x, y, p, stepStyle(st, i, idx, 'dim', 'acc b', 'mut'));
        const v = R.trunc(skip ? 'n/a' : shortVal(st, p), colW - 2);
        g.put(x, y + 1, v, skip ? 'mut' : i < idx ? 'fg' : i === idx ? 'acc' : 'mut');
      } else {
        g.put(x + Math.floor((colW - R.len(p)) / 2), y, p, stepStyle(st, i, idx, 'dim', 'acc b', 'mut'));
        g.hline(x, y + 1, colW, i <= idx ? 'acc' : 'bd', i <= idx ? '━' : '─');
      }
    });
    return 2;
  }

  function rail(g, y, st, fr, V) {
    const W = g.cols;
    if (V.rail === 'dots') return railInline(g, y, st, fr, V, ' · ', 'done', 'acc b u', 'mut');
    if (V.rail === 'quiet') return railInline(g, y, st, fr, V, '   ', 'dim', 'acc b', 'mut');
    if (V.rail === 'numbers') return railInline(g, y, st, fr, V, W >= 100 ? '    ' : '  ', 'dim', 'fg b', 'mut', true);
    return railColumns(g, y, st, V.rail);
  }

  // ---- page parts ----

  function head(g, st, V, x, w, y) {
    if (V.kicker) g.put(x, y++, st.page.toUpperCase(), 'acc b');
    g.put(x, y++, ASK[st.page], 'fg b');
    if (V.sub) for (const l of R.wrap(sub(st, st.page), w).slice(0, 2)) g.put(x, y++, l, 'dim');
    return y;
  }

  function selRow(g, V, fr, y, sel) {
    if (!sel) return;
    if (V.sel === 'edge') { g.bar(fr.cx - 2, y, fr.cw + 4); g.put(fr.cx - 2, y, '▌', 'acc'); return; }
    if (V.sel === 'bar') g.bar(fr.cx - 2, y, fr.cw + 4);
    g.put(fr.cx - 1, y, '▸', 'acc b');
  }

  // list is the Compose page list: one line per choice, ●/○ for what is
  // picked, a note flush right (or in a column when V.metaCol is set), and
  // a blank row between choices whenever they fit.
  function list(g, st, V, fr, y, maxY, items) {
    const p = st.page;
    const two = y + (items.length - 1) * 2 <= maxY;
    const gap = two ? 2 : 1;
    const start = (o) => 1 + (o.noMark ? 0 : 3) + (o.icon ? 3 : 0);
    const metaX = V.metaCol ? fr.cx + Math.max(V.metaCol, ...items.map((o) => start(o) + R.len(o.label) + 3)) : 0;
    items.forEach((o, i) => {
      if (y > maxY) return;
      const sel = st.cur[p] === i;
      selRow(g, V, fr, y, sel);
      let x = fr.cx + 1;
      if (!o.noMark) x = g.put(x, y, (o.on ? '●' : '○') + '  ', o.on ? 'acc b' : 'mut');
      if (o.icon) { g.put(x, y, o.icon, 'c:' + o.color + ' b'); x += 3; }
      const end = g.put(x, y, o.label, o.add ? 'acc' : sel ? 'fg b' : 'fg');
      if (o.meta) {
        if (metaX) g.put(metaX, y, R.trunc(o.meta, fr.cx + fr.cw - metaX), 'dim');
        else g.right(fr.cx + fr.cw, y, R.trunc(o.meta, fr.cx + fr.cw - end - 4), 'dim');
      }
      y += gap;
    });
    return y;
  }

  function items(st, V) {
    const p = st.page;
    const ag = R.agent(st);
    const wide = !!V.metaCol;
    if (p === 'agent') return D.agents.map((a, i) => ({ on: st.agent === i, icon: a.icon, color: a.color, label: a.name, meta: wide ? a.vendor + ' · ' + a.note : a.vendor }));
    if (p === 'model') return ag.models.map((m, i) => ({ on: st.model === i, label: m.id, meta: m.name + ' · ' + m.note }));
    if (p === 'skills') return D.skills.map((s) => ({ on: st.skills.has(s.id), label: s.id, meta: s.note }));
    if (p === 'trust') return D.trust.map((t, i) => ({ on: st.trust === i, label: t.label, meta: wide ? t.note : t.short }));
    if (p === 'context') {
      const out = st.ctx.map((c) => ({ label: R.pad(c.kind, 7) + c.name, meta: c.size, noMark: true }));
      out.push({ label: '+ add files and folders', meta: 'ctrl+o', noMark: true, add: true });
      return out;
    }
    return [];
  }

  // effort is the Focus slider: ○━━●━━○ with the levels under it and the
  // picked level's note below.
  function effort(g, st, fr, y, tall) {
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
    y += tall ? 7 : 5;
    g.put(fr.cx + 2, y, ef[c], 'fg b');
    g.put(fr.cx + 2 + R.len(ef[c]) + 2, y, D.effortNotes[ef[c]], 'dim');
    if (ef[c] === 'medium') g.right(fr.cx + fr.cw - 2, y, 'default', 'mut');
  }

  function ensureVim(st) {
    if (!st.vim) st.vim = R.vim.open(st.task);
    return st.vim;
  }

  // task is the vim page: the box takes every row the page has left.
  function task(g, st, V, fr, b, y) {
    const v = ensureVim(st);
    const o = V.vim;
    let bx;
    let bw;
    if (o.full) { bx = fr.cx - 2; bw = g.cols - bx - (V.align === 'left' ? 4 : bx); }
    else { bw = Math.min(100, g.cols - 8); bx = Math.floor((g.cols - bw) / 2); }
    if (o.title !== 'question') y = head(g, st, V, bx + (o.full ? 2 : 0), bw, y) + 1;
    const title = o.title === 'question' ? ASK.task : R.vim.FILE;
    R.vim.draw(g, bx, y, bw, b.y1 - y + 1, v, {
      round: o.round !== false, border: o.border || 'bdf', title,
      titleStyle: o.title === 'question' ? 'fg b' : 'dim', numbers: o.numbers, tildes: o.tildes, status: o.status,
    });
  }

  // review is the Focus review: one row per answer, enter on a row opens
  // that page and comes back, and a Launch button under them.
  function review(g, st, V, fr, b, y, tall) {
    const ag = R.agent(st);
    const { cx, cw } = fr;
    R.REVIEW_ROWS.forEach((r, i) => {
      const sel = st.cur.review === i;
      selRow(g, V, fr, y, sel);
      g.put(cx + 1, y, r, 'mut');
      let vx = cx + 12;
      if (r === 'agent') { g.put(vx, y, ag.icon, 'c:' + ag.color + ' b'); vx += 2; }
      let v = r === 'model' ? R.model(st).name : R.val[r](st);
      let more = '';
      if (r === 'task') { const n = st.task.split('\n').filter((l) => l.trim()).length - 1; if (n > 0) more = '+' + n + (n === 1 ? ' line' : ' lines'); }
      const room = cw - (vx - cx) - 8 - (more ? R.len(more) + 2 : 0);
      const e = g.put(vx, y, R.trunc(v, room), sel ? 'fg b' : 'fg');
      if (more) g.put(e + 2, y, more, 'mut');
      if (sel) g.right(cx + cw, y, 'change', 'dim');
      y += 1;
      if (tall && r === 'context') for (const c of st.ctx) g.put(cx + 14, y++, R.trunc(c.kind + '  ' + c.name, cw - 16), 'mut');
    });
    y += tall ? 2 : 1;
    const on = st.cur.review === R.REVIEW_ROWS.length;
    const label = st.launched === 1 ? R.spinner[0] + '  starting…' : st.launched === 2 ? '✓  launched' : '▶  Launch';
    const bw = 22;
    const bx = V.align === 'left' ? cx - 2 : cx + Math.floor((cw - bw) / 2);
    if (tall && V.button === 'box') {
      g.box(bx, y, bw, 3, on ? 'acc' : 'bd');
      if (on) g.bar(bx + 1, y + 1, bw - 2, 'bgacc');
      g.center(bx, bw, y + 1, label, on ? 'bgc b' : 'acc b');
      y += 4;
    } else {
      if (on) g.bar(bx, y, bw, 'bgacc');
      else if (V.button === 'box') g.bar(bx, y, bw, 'sel');
      g.center(bx, bw, y, label, on ? 'bgc b' : 'acc b');
      y += 2;
    }
    const note = st.launched === 2 ? 'on the board as ' + R.slug(st) : R.promptSize(st) + ' prompt · starts in ' + D.folder;
    if (y <= b.y1) {
      if (V.align === 'left') g.put(bx, y, note, st.launched === 2 ? 'done' : 'dim');
      else g.center(cx, cw, y, note, st.launched === 2 ? 'done' : 'dim');
    }
  }

  function make(V) {
    function draw(g, st) {
      const tall = g.rows >= 30;
      const p = st.page;
      const b = R.chrome(g, { right: D.folder, hints: hintsFor(st) });
      const fr = frame(V, g);
      let y = b.y0 + 1;
      y += rail(g, y, st, fr, V);
      y += tall ? 3 : 1;

      if (p === 'task') { task(g, st, V, fr, b, y); return; }
      y = head(g, st, V, fr.cx, fr.cw, y);
      y += tall ? 2 : 1;
      if (p === 'effort') { effort(g, st, fr, y, tall); return; }
      if (p === 'review') { review(g, st, V, fr, b, y, tall); return; }
      const maxY = b.y1 - (p === 'trust' ? 3 : 1);
      list(g, st, V, fr, y, maxY, items(st, V));
      if (p === 'trust') g.segs(fr.cx + 1, b.y1 - 1, [['writes  ', 'mut'], [D.trust[st.cur.trust].writes, 'dim']]);
    }

    return Object.assign({
      round: 2, order: ORDER, tabs: ORDER, draw, task: TASK, contextEnterNext: true,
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
      id: 'merge', n: 1, name: 'Merge',
      tagline: 'Your picks as they are: the Focus rail, Compose pages for the lists, the Focus slider and review, and the task in vim.',
      rail: 'dots', align: 'center', kicker: true, sel: 'bar', button: 'box',
      vim: { title: 'file', tildes: true, status: 'inside' },
      fixes: ['Every page is a kicker, a question and one list', 'The rail shows where you are without "step 4/7"', 'vim owns the task page, so there are no new keys to learn'],
      costs: ['Eight pages to the end, even when the defaults are fine', 'The task box is wider than the column above it'],
    },
    {
      id: 'ledger', n: 2, name: 'Ledger',
      tagline: 'The rail carries your answers: each step shows its value under its name, so every page shows the whole agent so far.',
      rail: 'ledger', align: 'center', kicker: false, sel: 'bar', button: 'box',
      vim: { title: 'question', numbers: true, tildes: true, status: 'inside' },
      fixes: ['Answers stay on screen, so review is a check, not a surprise', 'Later steps show their defaults in gray: you see what enter will accept', 'The question is the box title: one less line on the task page'],
      costs: ['Two rows of rail, and values cut off at 80 columns', 'Line numbers are noise on a five-line task'],
    },
    {
      id: 'quiet', n: 3, name: 'Quiet',
      tagline: 'The least ink: board-style ▸ rows with no highlight bar, a plain rail, and a square vim box with only your text in it.',
      rail: 'quiet', align: 'center', kicker: false, sel: 'plain', button: 'line',
      vim: { title: 'question', tildes: false, status: 'inside', border: 'bd', round: false },
      fixes: ['Rows look like the board: ▸ and bold, no background bar', 'Only the question and the choices on the page', 'vim with no tildes or chrome: a plain text box'],
      costs: ['The cursor row is easy to lose on a busy screen', 'Done steps get no color on the rail'],
    },
    {
      id: 'wide', n: 4, name: 'Wide',
      tagline: 'Left-aligned like the board and settings pages: a numbered rail, notes in a column beside each choice, and vim across the full width.',
      rail: 'numbers', align: 'left', kicker: true, sel: 'edge', button: 'box', metaCol: 30,
      vim: { title: 'file', full: true, tildes: true, status: 'inside' },
      fixes: ['Lines up with the board\'s left edge, so nothing jumps between pages', 'Notes read as a column instead of scattered at the right edge', 'The widest vim box: long tasks wrap less'],
      costs: ['Empty right half on list pages at 120+ columns', 'Numbers on the rail repeat what the order already says'],
    },
    {
      id: 'stage', n: 5, name: 'Stage',
      tagline: 'More guidance: a progress line under the rail, one line of help under every question, and vim with its mode in the box border.',
      rail: 'progress', align: 'center', kicker: true, sub: true, sel: 'bar', button: 'box',
      vim: { title: 'file', tildes: true, status: 'border', border: 'acc' },
      fixes: ['First-time users get one line of help on every page', 'Progress reads at a glance from across the room', 'vim\'s mode sits in the border, so the box holds only your text'],
      costs: ['The help line is noise once you know the flow', 'An accent border is the loudest thing on the page'],
    },
  ];

  for (const V of VARIANTS) R.dirs.push(make(Object.assign({}, V, { id: 'r2-' + V.id })));
})();
