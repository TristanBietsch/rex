// Direction 4: Live card. Every step page uses the board's own language
// (section titles with counts, ▸ rows) and keeps a live preview at the
// bottom: the card exactly as the board will show it, and the prompt.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const ORDER = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];

  const HINTS = {
    agent: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'close'], ['?', 'help']],
    effort: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back'], ['?', 'help']],
    skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'continue'], ['esc', 'back']],
    task: [['enter', 'continue'], ['ctrl+j', 'new line'], ['@', 'file'], ['ctrl+o', 'import'], ['esc', 'back']],
    context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'import'], ['enter', 'continue'], ['esc', 'back']],
    review: [['j/k', 'move'], ['enter', 'change or launch'], ['esc', 'back']],
  };
  const DEFAULT_HINTS = [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back'], ['?', 'help']];

  const ASK = {
    agent: 'Which agent runs it?',
    model: 'Which model?',
    effort: 'How hard should it think?',
    skills: 'Load any skills? Optional.',
    task: 'What should it do?',
    context: 'Send files or pastes along? Optional.',
    trust: 'Answer "trust this folder?" for you?',
    review: 'Looks right? enter on a row changes it.',
  };

  function crumbs(g, x, y, st) {
    const idx = ORDER.indexOf(st.page);
    const parts = [];
    ORDER.forEach((p, i) => {
      if (i) parts.push([' › ', 'mut']);
      parts.push([p, i < idx ? 'done' : i === idx ? 'acc b' : 'mut']);
    });
    g.segs(x, y, parts);
  }

  // boardRow is a board row: cursor, glyph, name, text, meta, age.
  function boardRow(g, y, W, o) {
    if (o.sel) g.put(1, y, '▸', 'acc b');
    if (o.glyph) g.put(4, y, o.glyph, o.glyphStyle || 'mut');
    g.put(7, y, R.trunc(o.name, 18), o.dim ? 'mut' : o.sel ? 'fg b' : 'fg');
    const metaW = o.meta ? R.len(o.meta) + 2 : 0;
    if (o.text) g.put(27, y, R.trunc(o.text, W - 27 - metaW - 6), o.textStyle || 'dim');
    if (o.meta) g.right(W - 4, y, o.meta, o.metaStyle || 'dim');
  }

  function preview(g, st, y0, y1) {
    const W = g.cols;
    const tall = y1 - y0 >= 9;
    g.hline(0, y0, W);
    g.put(2, y0, ' PREVIEW ', 'dim b');
    g.right(W - 3, y0, ' the new card, as the board will show it ', 'mut');
    let y = y0 + (tall ? 2 : 1);
    const ag = R.agent(st);
    g.segs(2, y, [['WORKING', 'info b'], ['  1', 'dim']]);
    y += 1;
    const sp = st.launched === 2 ? '⠙' : R.spinner[0];
    boardRow(g, y, W, { glyph: sp, glyphStyle: 'info b', name: R.slug(st), text: st.task.split('\n')[0], textStyle: 'fg',
      meta: ag.icon + ' ' + R.model(st).id + (R.efforts(st).length ? ' · ' + R.val.effort(st) : '') + '    now' });
    g.put(4, y, sp, 'info b');
    const mx = W - 4 - R.len(R.model(st).id + (R.efforts(st).length ? ' · ' + R.val.effort(st) : '') + '    now') - 2;
    g.put(mx, y, ag.icon, 'c:' + ag.color + ' b');
    y += tall ? 2 : 1;
    g.segs(2, y, [['PROMPT', 'dim b'], ['  ' + R.promptSize(st) + ' of 96 KB', 'mut']]);
    if (st.skills.size) g.right(W - 4, y, 'skills: ' + Array.from(st.skills).join(', '), 'mut');
    y += 1;
    for (const line of R.promptLines(st)) {
      if (y > y1) break;
      g.put(4, y++, R.trunc(line, W - 10), 'dim');
    }
  }

  function draw(g, st) {
    const W = g.cols;
    const tall = g.rows >= 30;
    const p = st.page;
    const idx = ORDER.indexOf(p);
    const b = R.chrome(g, { middle: D.folder, right: 'step ' + (idx + 1) + '/' + ORDER.length, hints: HINTS[p] || DEFAULT_HINTS });
    const ph = tall ? 12 : 5;
    const py = b.y1 - ph + 1;
    preview(g, st, py, b.y1);

    crumbs(g, 2, b.y0 + 1, st);
    let y = b.y0 + (tall ? 4 : 3);
    const ag = R.agent(st);
    const items = rowsFor(st);
    const count = items.filter((o) => !o.group && !o.dim).length;
    g.segs(2, y, [[p.toUpperCase(), 'acc b'], [p === 'task' || p === 'review' ? '' : '  ' + count, 'dim']]);
    g.put(2 + R.len(p) + 6, y, ASK[p], 'fg');
    y += tall ? 2 : 1;
    const maxY = py - 2;

    if (p === 'task') {
      const lines = R.wrap(st.task, W - 12);
      const shown = lines.slice(-(maxY - y));
      shown.forEach((l, i) => {
        if (i === 0) g.put(4, y, 'λ', 'acc b');
        g.put(6, y + i, l, 'fg');
      });
      const last = shown.length - 1;
      g.put(6 + R.len(shown[last]), y + last, '█', 'acc blink');
      y += shown.length + 1;
      if (y <= maxY) g.segs(6, y, [['@', 'fg b'], [' file · ', 'dim'], ['paste', 'fg b'], [' adds context · ', 'dim'], ['ctrl+e', 'fg b'], [' $EDITOR', 'dim']]);
      return;
    }

    const room = maxY - y + 1;
    const gap = items.length * 2 - 1 <= room ? 2 : 1;
    for (const o of items) {
      if (y > maxY) break;
      if (o.group) { g.segs(2, y, [[o.group, 'mut b']]); y += 1; continue; }
      if (o.launch) {
        if (o.sel) g.bar(1, y, W - 4, 'bgacc');
        g.put(1, y, o.sel ? '▸' : ' ', o.sel ? 'bgc b' : 'acc b');
        g.put(4, y, o.name, o.sel ? 'bgc b' : 'acc b');
        if (o.text) g.put(27, y, o.text, o.sel ? 'bgc' : 'dim');
        y += gap;
        continue;
      }
      boardRow(g, y, W, o);
      if (o.icon) g.put(4, y, o.icon, 'c:' + o.color + ' b');
      y += gap;
    }
    void ag;
  }

  function rowsFor(st) {
    const p = st.page;
    const ag = R.agent(st);
    const mark = (on) => ({ glyph: on ? '●' : '○', glyphStyle: on ? 'acc b' : 'mut' });
    if (p === 'agent') {
      const out = D.agents.map((a, i) => ({ sel: st.cur.agent === i, icon: a.icon, color: a.color, name: a.name, text: a.vendor + ' · ' + a.note, meta: a.last === 'never' ? '' : 'used ' + a.last }));
      out.push({ group: 'NOT INSTALLED' });
      for (const a of D.missing) out.push({ glyph: a.icon, name: a.name, dim: true, text: 'install it and it shows up within 30 s', textStyle: 'mut' });
      return out;
    }
    if (p === 'model') return ag.models.map((m, i) => ({ sel: st.cur.model === i, ...mark(st.model === i), name: m.id, text: m.name + ' · ' + m.note, meta: m.detected ? 'detected' : '' }));
    if (p === 'effort') return R.efforts(st).map((e, i) => ({ sel: st.cur.effort === i, ...mark(Math.min(st.effort, R.efforts(st).length - 1) === i), name: e, text: D.effortNotes[e], meta: e === 'medium' ? 'default' : '' }));
    if (p === 'skills') return D.skills.map((s, i) => ({ sel: st.cur.skills === i, ...mark(st.skills.has(s.id)), name: s.id, text: s.note }));
    if (p === 'context') {
      const out = st.ctx.map((c, i) => ({ sel: st.cur.context === i, glyph: c.kind === 'paste' ? '¶' : c.kind === 'dir' ? '▤' : '▢', name: c.kind === 'paste' ? c.name : c.name.split('/').filter(Boolean).pop(), text: c.kind === 'paste' ? '"' + c.quote + '"' : c.name, meta: c.size }));
      out.push({ sel: st.cur.context === st.ctx.length, glyph: '+', glyphStyle: 'acc b', name: 'add files', text: 'ctrl+o opens the import picker', textStyle: 'mut' });
      return out;
    }
    if (p === 'trust') return D.trust.map((t, i) => ({ sel: st.cur.trust === i, ...mark(st.trust === i), name: t.short, text: t.note }));
    if (p === 'review') {
      const out = R.REVIEW_ROWS.map((r, i) => ({ sel: st.cur.review === i, name: r, text: R.val[r](st), textStyle: 'fg', meta: st.cur.review === i ? 'change' : '' }));
      const label = st.launched === 1 ? R.spinner[0] + ' starting…' : st.launched === 2 ? '✓ launched' : '▶ launch';
      out.push({ launch: true, sel: st.cur.review === R.REVIEW_ROWS.length, name: label, text: st.launched === 2 ? 'it is on the board now' : 'the card below goes on the board' });
      return out;
    }
    return [];
  }

  R.dirs.push({
    id: 'livecard', n: 4, name: 'Live card',
    tagline: 'Board language on every page (section title with count, ▸ rows) and a live preview of the card and the prompt along the bottom.',
    fixes: ['Looks like the board you came from', 'You see what the launch will put on the board while you choose', 'The prompt the agent gets is never a surprise'],
    costs: ['The preview takes a third of the screen', 'At 80×24 the preview shows only the card and one prompt line'],
    order: ORDER, tabs: ORDER, draw, contextEnterNext: true,
  });
})();
