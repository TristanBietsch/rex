// Direction 2: Sidebar. Built like the settings and help pages: a STEPS
// pane on the left that shows every answer, the current step's rows on the
// right, and a details strip across the bottom for the highlighted row.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const ORDER = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];

  const HINTS = {
    task: [['enter', 'continue'], ['ctrl+j', 'new line'], ['@', 'file'], ['ctrl+o', 'import'], ['[ ]', 'step'], ['esc', 'back']],
    skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'continue'], ['[ ]', 'step'], ['esc', 'back'], ['?', 'help']],
    context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'import'], ['enter', 'continue'], ['[ ]', 'step'], ['esc', 'back']],
    review: [['j/k', 'move'], ['enter', 'change or launch'], ['[ ]', 'step'], ['esc', 'back'], ['?', 'help']],
  };
  const DEFAULT_HINTS = [['j/k', 'move'], ['enter', 'choose'], ['[ ]', 'step'], ['esc', 'back'], ['?', 'help']];

  const QUESTION = {
    agent: 'Which agent runs this session?',
    model: (st) => 'Which model should ' + R.agent(st).name + ' use?',
    effort: 'How hard should it think?',
    skills: 'Load skills into this session (optional).',
    task: 'What should it do?',
    context: 'Files, folders and pastes to send with the task (optional).',
    trust: 'Answer the folder-trust dialog for you?',
    review: 'Everything the launch sends. enter on a row changes it.',
  };

  function stepsPane(g, st, x, y, w, maxY, two) {
    g.put(x + 2, y, 'STEPS', 'dim b');
    y += two ? 2 : 1;
    const idx = ORDER.indexOf(st.page);
    ORDER.forEach((p, i) => {
      if (y > maxY) return;
      const cur = i === idx;
      const done = i < idx;
      const skip = R.skipped(st, p);
      if (cur) g.bar(0, y, w);
      const mark = cur ? '▸' : done && !skip ? '✓' : skip ? '–' : ' ';
      g.put(x + 2, y, mark, cur ? 'acc b' : done ? 'done' : 'mut');
      g.put(x + 4, y, R.PAGES[p].title, cur ? 'acc b' : done ? 'fg' : 'dim');
      if (two && p !== 'review') {
        const v = skip ? 'not available' : R.val[p](st);
        g.put(x + 4, y + 1, R.trunc(v, w - x - 6), cur ? 'dim' : 'mut');
        y += 3;
      } else y += two ? 2 : 1;
    });
  }

  // row draws one settings-style row: full-width selection bar, ▸, an
  // optional ●/○ mark and icon, the label, and a value flush right.
  function row(g, x, w, y, o) {
    if (o.sel) { g.bar(x - 2, y, w + 2); g.put(x - 1, y, '▸', 'acc b'); }
    let cx = x + 1;
    if (o.mark !== undefined) cx = g.put(cx, y, (o.mark ? '●' : '○') + ' ', o.mark ? 'acc b' : 'mut') + 1;
    if (o.icon) { g.put(cx, y, o.icon, o.dim ? 'mut' : 'c:' + o.color + ' b'); cx += 3; }
    cx = g.put(cx, y, o.label, o.dim ? 'mut' : o.sel ? 'fg b' : o.labelStyle || 'dim');
    if (o.tag) g.put(cx + 2, y, o.tag, 'mut');
    if (o.value) g.right(x + w - 1, y, R.trunc(o.value, Math.max(4, w - (cx - x) - 6)), o.valueStyle || (o.sel ? 'fg' : 'fg'));
  }

  function rows(g, x, w, y, maxY, items, two) {
    for (const o of items) {
      if (y > maxY) break;
      if (o.group) { y += two ? 1 : 0; g.put(x + 1, y, o.group, 'mut b'); y += 1; continue; }
      row(g, x, w, y, o);
      y += two ? 2 : 1;
    }
    return y;
  }

  // info is the strip under the panes, as on the settings page: a key/value
  // line, an options line, and help text.
  function info(g, y, W, lines) {
    lines.forEach((l, i) => {
      if (Array.isArray(l)) {
        const end = g.segs(2, y + i, l);
        if (end > W - 2) { g.put(W - 3, y + i, '…', 'dim'); g.put(W - 2, y + i, '  ', ''); }
      }
      else g.put(2, y + i, R.trunc(l, W - 4), 'dim');
    });
  }

  function kv(pairs) {
    const out = [];
    pairs.forEach(([k, v], i) => { if (i) out.push(['  ·  ', 'mut']); out.push([k + ' ', 'dim'], [v, 'fg']); });
    return out;
  }

  function strip(opts, on) {
    const out = [];
    opts.forEach((o, i) => { if (i) out.push(['  ', '']); out.push([o, i === on ? 'acc b' : 'dim']); });
    return out;
  }

  function draw(g, st) {
    const W = g.cols;
    const tall = g.rows >= 30;
    const p = st.page;
    const ag = R.agent(st);
    const lw = W >= 100 ? 24 : 18;
    const ih = tall ? 6 : 4;
    const hl = highlighted(st);
    const b = R.chrome(g, {
      middle: R.PAGES[p].title + (hl ? ' › ' + hl : ''), right: D.folder,
      hints: HINTS[p] || DEFAULT_HINTS,
    });
    const iy = b.y1 - ih + 1; // the info divider row
    g.vline(lw, b.y0, iy - b.y0);
    g.hline(0, iy, W);
    g.put(lw, iy, '┴', 'bd');
    stepsPane(g, st, 0, b.y0, lw, iy - 1, tall);

    const x = lw + 4;
    const w = W - x - 3;
    let y = b.y0;
    g.put(x, y, R.PAGES[p].title, 'fg b');
    const qn = typeof QUESTION[p] === 'function' ? QUESTION[p](st) : QUESTION[p];
    g.put(x, y + 1, R.trunc(qn, w), 'dim');
    y += tall ? 3 : 2;
    const maxY = iy - 2;
    const lines = [];

    if (p === 'agent') {
      const items = D.agents.map((a, i) => ({ sel: st.cur.agent === i, mark: st.agent === i, icon: a.icon, color: a.color,
        label: a.name, labelStyle: 'fg', value: a.vendor, valueStyle: 'dim' }));
      items.push({ group: 'NOT INSTALLED' });
      for (const a of D.missing) items.push({ icon: a.icon, label: a.name, dim: true, value: 'not on PATH', valueStyle: 'mut' });
      rows(g, x, w, y, maxY, items, tall && y + items.length * 2 <= maxY);
      const a = D.agents[st.cur.agent];
      lines.push(kv([['id', a.id], ['path', a.path], ['state', a.state], ['last used', a.last]]));
      lines.push(strip(a.models.map((m) => m.id), -1));
      lines.push(a.vendor + ' · ' + a.note + '. Pick it with enter; the model step lists what it reported.');
    }

    if (p === 'model') {
      const items = ag.models.map((m, i) => ({ sel: st.cur.model === i, mark: st.model === i, label: m.id, labelStyle: 'fg',
        tag: m.detected ? 'detected' : '', value: m.name, valueStyle: 'dim' }));
      rows(g, x, w, y, maxY, items, tall);
      const m = ag.models[st.cur.model];
      lines.push(kv([['id', m.id], ['name', m.name], ['efforts', m.efforts.length ? m.efforts.length + ' levels' : 'none']]));
      lines.push(m.efforts.length ? strip(m.efforts, -1) : [['no effort levels: the effort step is skipped', 'mut']]);
      lines.push(m.name + ': ' + m.note + '. Detected means ' + ag.name + ' reported it itself.');
    }

    if (p === 'effort') {
      const ef = R.efforts(st);
      const items = ef.map((e, i) => ({ sel: st.cur.effort === i, mark: Math.min(st.effort, ef.length - 1) === i, label: e,
        labelStyle: 'fg', value: D.effortNotes[e], valueStyle: 'dim' }));
      rows(g, x, w, y, maxY, items, tall);
      lines.push(kv([['model', R.model(st).id], ['default', 'medium'], ['flag', '--effort=' + ef[st.cur.effort]]]));
      lines.push(strip(ef, st.cur.effort));
      lines.push('Higher effort thinks longer: slower and more tokens. ←→ also work.');
    }

    if (p === 'skills') {
      const items = D.skills.map((s, i) => ({ sel: st.cur.skills === i, mark: st.skills.has(s.id), label: s.id, labelStyle: 'fg',
        value: s.note, valueStyle: 'dim' }));
      rows(g, x, w, y, maxY, items, tall);
      const s = D.skills[st.cur.skills];
      lines.push(kv([['skill', s.id], ['from', '~/.config/rex/skills/' + s.id], ['selected', String(st.skills.size)]]));
      s.head.forEach((h, i) => lines.push([[h, i ? 'dim' : 'fg']]));
    }

    if (p === 'task') {
      const eh = Math.max(4, maxY - y + 1);
      g.box(x, y, w, eh, 'bdf');
      const text = R.wrap(st.task, w - 4).slice(-(eh - 2));
      text.forEach((l, i) => g.put(x + 2, y + 1 + i, l, 'fg'));
      const last = text.length - 1;
      g.put(x + 2 + R.len(text[last]), y + 1 + last, '█', 'acc blink');
      lines.push(kv([['prompt', R.promptSize(st) + ' of 96 KB'], ['context', R.val.context(st)]]));
      lines.push([['@', 'fg b'], [' adds a file  ', 'dim'], ['paste', 'fg b'], [' over 8 lines becomes context  ', 'dim'], ['ctrl+e', 'fg b'], [' opens $EDITOR', 'dim']]);
    }

    if (p === 'context') {
      const items = st.ctx.map((c, i) => ({ sel: st.cur.context === i, label: R.pad(c.kind, 7) + c.name, labelStyle: 'fg',
        value: c.size, valueStyle: 'dim' }));
      items.push({ sel: st.cur.context === st.ctx.length, label: '+ add files and folders', labelStyle: 'acc', value: 'ctrl+o', valueStyle: 'mut' });
      rows(g, x, w, y, maxY, items, tall);
      const c = st.ctx[st.cur.context];
      if (!c) lines.push('ctrl+o opens the import picker: type to match, space marks, enter adds.', 'Paths must be inside ' + D.folder + '. Names that look like secrets ask first.');
      else if (c.kind === 'paste') lines.push(kv([['paste', c.name], ['size', c.size]]), [['"' + c.quote + '"', 'fg']], 'Sent in full inside a <pasted> block.');
      else lines.push(kv([[c.kind, c.name], ['size', c.size]]), [[D.fileHead[0] + '  ' + D.fileHead[2], 'dim']], 'Sent as a path; the agent reads it itself.');
    }

    if (p === 'trust') {
      const items = D.trust.map((t, i) => ({ sel: st.cur.trust === i, mark: st.trust === i, label: t.label, labelStyle: 'fg',
        value: t.short, valueStyle: 'dim' }));
      rows(g, x, w, y, maxY, items, tall);
      const t = D.trust[st.cur.trust];
      lines.push(kv([['folder', D.folder], ['writes', t.writes]]));
      lines.push(t.note);
    }

    if (p === 'review') {
      const items = R.REVIEW_ROWS.map((r, i) => ({ sel: st.cur.review === i, label: r, value: R.val[r](st),
        valueStyle: 'fg', icon: r === 'agent' ? null : null }));
      const two = tall;
      let yy = rows(g, x, w, y, maxY - 2, items, two);
      const on = st.cur.review === R.REVIEW_ROWS.length;
      const label = st.launched === 1 ? R.spinner[0] + ' starting…' : st.launched === 2 ? '✓ launched' : '▶ Launch';
      if (on) { g.bar(x - 2, yy, w + 2, 'bgacc'); g.put(x - 1, yy, '▸', 'bgc b'); }
      g.put(x + 1, yy, label, on ? 'bgc b' : 'acc b');
      g.right(x + w - 1, yy, st.launched === 2 ? 'on the board' : 'enter', on ? 'bgc' : 'mut');
      lines.push([['$ ', 'mut'], [R.trunc('rex new -tool ' + ag.id + ' -model ' + R.model(st).id + ' -effort ' + R.val.effort(st) +
        ' -skill go-testing -trust -cwd ' + D.folder + " '" + R.slug(st) + "…'", W - 20), 'dim'], ['  # + context', 'mut']]);
      lines.push(kv([['prompt', R.promptSize(st) + ' of 96 KB'], ['name on the board', R.slug(st)]]));
      lines.push('Context and an always-trust have no flag, so the command leaves them out.');
    }

    info(g, iy + 1, W, lines.slice(0, ih - 1));
  }

  function highlighted(st) {
    const p = st.page;
    if (p === 'agent') return D.agents[st.cur.agent].name;
    if (p === 'model') return R.agent(st).models[st.cur.model].id;
    if (p === 'effort') return R.efforts(st)[st.cur.effort];
    if (p === 'skills') return D.skills[st.cur.skills].id;
    if (p === 'trust') return D.trust[st.cur.trust].short;
    return '';
  }

  R.dirs.push({
    id: 'sidebar', n: 2, name: 'Sidebar',
    tagline: 'Built like Settings and Help: a STEPS pane that shows every answer, the step\'s rows on the right, a details strip for the highlighted row.',
    fixes: ['Matches the settings and help pages', 'Every answer stays visible, so no pile of finished steps', 'Details explain the highlighted row, not the whole step'],
    costs: ['Busier than one question per page', 'Sidebar costs 18 to 24 columns'],
    order: ORDER, tabs: ORDER, draw, contextEnterNext: true,
    onKey(st, e) {
      if (st.page === 'task') return false;
      if (e.key === ']') { R.next(this, st); return true; }
      if (e.key === '[') { R.back(this, st); return true; }
      return false;
    },
  });
})();
