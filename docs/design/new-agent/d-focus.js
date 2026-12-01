// Direction 1: Focus. A classic wizard: one question per page in a centered
// column, a step rail under the header, roomy two-line choices, and one
// primary action per page.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const ORDER = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];

  const HINTS = {
    agent: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'close'], ['?', 'help']],
    model: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back'], ['?', 'help']],
    effort: [['←→', 'choose'], ['enter', 'continue'], ['esc', 'back'], ['?', 'help']],
    skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'continue'], ['esc', 'back'], ['?', 'help']],
    task: [['enter', 'continue'], ['ctrl+j', 'new line'], ['@', 'file'], ['ctrl+o', 'import'], ['esc', 'back']],
    context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'import'], ['enter', 'continue'], ['esc', 'back']],
    trust: [['j/k', 'move'], ['enter', 'choose'], ['esc', 'back'], ['?', 'help']],
    review: [['j/k', 'move'], ['enter', 'change or launch'], ['esc', 'back'], ['?', 'help']],
  };

  // rail is the step rail: finished steps in the done color, the current
  // one accent and underlined, the rest muted.
  function rail(g, y, st) {
    const idx = ORDER.indexOf(st.page);
    const parts = [];
    ORDER.forEach((p, i) => {
      if (i) parts.push([' · ', 'mut']);
      const style = i < idx ? 'done' : i === idx ? 'acc b u' : 'mut';
      parts.push([p, R.skipped(st, p) ? 'mut' : style]);
    });
    const w = parts.reduce((n, [t]) => n + R.len(t), 0);
    g.segs(Math.floor((g.cols - w) / 2), y, parts);
  }

  // choice draws one option: a full-width selection bar with an accent
  // edge on the cursor, an optional ●/○ mark, icon, label, a muted tag, a
  // note under it (two-line) or beside it, and meta flush right.
  function choice(g, x, w, y, o, two) {
    const rows = two ? 2 : 1;
    if (o.sel) for (let i = 0; i < rows; i++) { g.bar(x, y + i, w); g.put(x, y + i, '▌', 'acc'); }
    let cx = x + 3;
    if (o.mark !== undefined) cx = g.put(cx, y, (o.mark ? '●' : '○') + '  ', o.mark ? 'acc b' : 'mut');
    if (o.icon) { g.put(cx, y, o.icon, o.dim ? 'mut' : 'c:' + o.color + ' b'); cx += 3; }
    const lx = cx;
    cx = g.put(cx, y, o.label, o.dim ? 'mut' : o.sel ? 'fg b' : 'fg');
    if (o.tag) cx = g.put(cx + 2, y, o.tag, 'dim');
    if (o.meta) g.right(x + w - 2, y, o.meta, o.metaStyle || 'mut');
    if (o.note) {
      if (two) g.put(lx, y + 1, R.trunc(o.note, w - (lx - x) - 2), o.dim ? 'mut' : 'dim');
      else {
        const nx = Math.max(cx + 3, x + 28);
        const room = x + w - 2 - nx - (o.meta ? R.len(o.meta) + 2 : 0);
        if (room > 6) g.put(nx, y, R.trunc(o.note, room), 'dim');
      }
    }
    return rows;
  }

  // list lays out choices two-line with a blank row between when they fit,
  // else one line each.
  function list(g, x, w, y, maxY, items) {
    const twoNeed = items.length * 3 - 1;
    const two = y + twoNeed <= maxY;
    for (const o of items) {
      y += choice(g, x, w, y, o, two);
      if (two) y += 1;
    }
    return two ? y - 1 : y;
  }

  function primary(g, x, w, y, label) {
    g.segsRight(x + w, y, [['enter', 'fg b'], ['  ' + label + ' ›', 'acc']]);
  }

  function header(g, st) {
    const idx = ORDER.indexOf(st.page);
    return R.chrome(g, { middle: D.folder, right: 'step ' + (idx + 1) + '/' + ORDER.length, hints: HINTS[st.page] });
  }

  function draw(g, st) {
    const tall = g.rows >= 30;
    const b = header(g, st);
    const cw = Math.min(72, g.cols - 12);
    const cx = Math.floor((g.cols - cw) / 2);
    rail(g, b.y0 + 1, st);

    const p = st.page;
    const ag = R.agent(st);
    const copy = {
      agent: ['Which agent?', 'Agents found on your PATH. Last used: ' + D.agents[0].name + ', ' + D.agents[0].last + '.'],
      model: ['Which model?', ag.name + ' reported these models. Effort comes next.'],
      effort: ['How hard should it think?', R.model(st).name + ': higher effort is slower and uses more tokens.'],
      skills: ['Load any skills?', 'Optional. Skills load into this session only.'],
      task: ['What should it do?', 'Describe the task. @ adds a file; a long paste becomes context.'],
      context: ['Add context?', 'Optional. Files and folders go as paths the agent reads; pastes go in full.'],
      trust: ['Trust ' + D.folder + '?', ag.name + ' asks before it works in a new folder. rex can answer for you.'],
      review: ['Ready to launch', 'Check the answers. enter on a row changes it.'],
    }[p];

    let y = b.y0 + (tall ? 5 : 3);
    g.put(cx, y, p.toUpperCase(), 'acc b');
    y += tall ? 2 : 1;
    g.put(cx, y, copy[0], 'fg b');
    y += 1;
    for (const line of R.wrap(copy[1], cw).slice(0, 2)) g.put(cx, y++, line, 'dim');
    y += tall ? 2 : 1;
    const ay = tall ? b.y1 - 1 : b.y1;
    const maxY = ay - (tall ? 2 : 1);

    if (p === 'agent') {
      const items = D.agents.map((a, i) => ({ sel: st.cur.agent === i, icon: a.icon, color: a.color, label: a.name,
        note: a.vendor + ' · ' + a.note, meta: a.last === 'never' ? '' : a.last }));
      y = list(g, cx, cw, y, maxY - 3, items);
      y += 1;
      g.put(cx + 3, y++, 'NOT INSTALLED', 'mut b');
      for (const a of D.missing) choice(g, cx, cw, y++, { icon: a.icon, label: a.name, dim: true, note: 'install it and it shows up here within 30 s' }, false);
      primary(g, cx, cw, ay, 'choose');
    }

    if (p === 'model') {
      const items = ag.models.map((m, i) => ({ sel: st.cur.model === i, label: m.id, tag: m.name, note: m.note,
        meta: m.detected ? 'detected' : '' }));
      list(g, cx, cw, y, maxY, items);
      primary(g, cx, cw, ay, 'choose');
    }

    if (p === 'effort') {
      const ef = R.efforts(st);
      const c = Math.min(st.cur.effort, ef.length - 1);
      const step = Math.floor((cw - 8) / Math.max(ef.length - 1, 1));
      const x0 = cx + 4;
      for (let i = 0; i < ef.length; i++) {
        const x = x0 + i * step;
        if (i < ef.length - 1) g.hline(x + 1, y + 1, step - 1, i < c ? 'acc' : 'bd', '━');
        g.put(x, y + 1, i === c ? '●' : '○', i <= c ? 'acc b' : 'mut');
        const lab = ef[i];
        g.put(x - Math.floor(R.len(lab) / 2), y + 3, lab, i === c ? 'acc b' : 'dim');
      }
      y += tall ? 7 : 5;
      g.put(cx + 2, y, ef[c], 'fg b');
      g.put(cx + 2 + R.len(ef[c]) + 2, y, D.effortNotes[ef[c]], 'dim');
      if (ef[c] === 'medium') g.right(cx + cw - 2, y, 'default', 'mut');
      primary(g, cx, cw, ay, 'continue');
    }

    if (p === 'skills') {
      const items = D.skills.map((s, i) => ({ sel: st.cur.skills === i, mark: st.skills.has(s.id), label: s.id, note: s.note }));
      y = list(g, cx, cw, y, maxY - 2, items);
      g.put(cx + 3, y + 1, st.skills.size + ' selected', 'dim');
      primary(g, cx, cw, ay, 'continue');
    }

    if (p === 'task') {
      const lines = R.wrap(st.task, cw - 4);
      const rows = Math.max(3, Math.min(lines.length + 1, tall ? 8 : 4));
      const shown = lines.slice(-rows);
      shown.forEach((l, i) => g.put(cx + 2, y + i, l, 'fg'));
      const last = shown.length - 1;
      g.put(cx + 2 + R.len(shown[last]), y + last, '█', 'acc blink');
      y += rows;
      g.hline(cx, y, cw, 'acc');
      y += 1;
      g.segs(cx + 2, y, [['@', 'fg b'], [' file · ', 'dim'], ['ctrl+o', 'fg b'], [' import · ', 'dim'], ['ctrl+e', 'fg b'], [' $EDITOR', 'dim']]);
      g.right(cx + cw - 2, y, st.task.length + ' chars', 'mut');
      primary(g, cx, cw, ay, 'continue');
    }

    if (p === 'context') {
      if (!st.ctx.length) {
        g.put(cx + 3, y, 'Nothing added. That is fine: most tasks need none.', 'dim');
        y += 2;
      }
      st.ctx.forEach((c, i) => {
        const sel = st.cur.context === i;
        if (sel) { g.bar(cx, y, cw); g.put(cx, y, '▌', 'acc'); }
        g.put(cx + 3, y, c.kind, 'mut');
        g.put(cx + 11, y, R.trunc(c.name + (c.quote ? '  "' + c.quote + '"' : ''), cw - 32), sel ? 'fg b' : 'fg');
        g.right(cx + cw - 2, y, c.size, 'dim');
        y += tall ? 2 : 1;
      });
      const addSel = st.cur.context === st.ctx.length;
      if (addSel) { g.bar(cx, y, cw); g.put(cx, y, '▌', 'acc'); }
      g.segs(cx + 3, y, [['+', 'acc b'], ['  add files and folders', addSel ? 'fg b' : 'dim'], ['   ctrl+o', 'mut']]);
      if (st.ctx.length) g.right(cx + cw - 2, ay - (tall ? 2 : 1), R.val.context(st), 'dim');
      primary(g, cx, cw, ay, 'continue');
    }

    if (p === 'trust') {
      const items = D.trust.map((t, i) => ({ sel: st.cur.trust === i, mark: st.trust === i, label: t.label, note: t.note }));
      y = list(g, cx, cw, y, maxY - 2, items);
      g.segs(cx + 3, y + 1, [['writes  ', 'mut'], [D.trust[st.cur.trust].writes, 'dim']]);
      primary(g, cx, cw, ay, 'choose');
    }

    if (p === 'review') {
      const rows = R.REVIEW_ROWS;
      rows.forEach((r, i) => {
        const sel = st.cur.review === i;
        if (sel) { g.bar(cx, y, cw); g.put(cx, y, '▌', 'acc'); }
        g.put(cx + 3, y, r, 'mut');
        let v = R.val[r](st);
        if (r === 'agent') { g.put(cx + 14, y, ag.icon, 'c:' + ag.color + ' b'); v = '  ' + v; }
        g.put(r === 'agent' ? cx + 15 : cx + 14, y, R.trunc(v, cw - 26), sel ? 'fg b' : 'fg');
        if (sel) g.right(cx + cw - 2, y, 'change', 'dim');
        y += 1;
        if (tall && r === 'context') {
          for (const c of st.ctx) g.put(cx + 16, y++, R.trunc(c.kind + '  ' + c.name, cw - 20), 'mut');
        }
      });
      y += tall ? 2 : 1;
      const bw = 22;
      const bx = cx + Math.floor((cw - bw) / 2);
      const on = st.cur.review === rows.length;
      const label = st.launched === 1 ? R.spinner[0] + '  starting…' : st.launched === 2 ? '✓  launched' : '▶  Launch';
      if (tall) {
        g.box(bx, y, bw, 3, on ? 'acc' : 'bd');
        if (on) g.bar(bx + 1, y + 1, bw - 2, 'bgacc');
        g.center(bx, bw, y + 1, label, on ? 'bgc b' : 'acc b');
        y += 4;
      } else {
        if (on) g.bar(bx, y, bw, 'bgacc');
        g.center(bx, bw, y, label, on ? 'bgc b' : 'acc b');
        y += 2;
      }
      const note = st.launched === 2 ? 'on the board as ' + R.slug(st) : R.promptSize(st) + ' prompt · starts in ' + D.folder;
      if (y <= b.y1) g.center(cx, cw, y, note, st.launched === 2 ? 'done' : 'dim');
    }
  }

  R.dirs.push({
    id: 'focus', n: 1, name: 'Focus',
    tagline: 'One question per page in a centered column. A step rail on top, roomy two-line choices, one primary action.',
    fixes: ['Fills the screen on purpose: a centered column with space around it', 'The question is the loudest line', 'enter always chooses, esc always goes back'],
    costs: ['8 pages to the end; the fast path is many enters', 'The rail gets long at 80 columns'],
    order: ORDER, tabs: ORDER, draw, contextEnterNext: true,
  });
})();
