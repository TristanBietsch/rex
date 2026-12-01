// Direction 3: Compose. The task comes first: one page with the editor,
// the options it will launch with, and a Launch button. Each option opens
// its own full page and comes back here. The fast path is type, enter, enter.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const OPTS = ['agent', 'model', 'effort', 'skills', 'context', 'trust'];
  const TABS = ['compose', 'agent', 'model', 'effort', 'skills', 'context', 'trust'];

  const ASK = {
    agent: 'Which agent?',
    model: 'Which model?',
    effort: 'How hard should it think?',
    skills: 'Load any skills? (optional)',
    context: 'Send files or pastes with it? (optional)',
    trust: 'Trust ' + D.folder + '?',
  };

  function composeHints(st) {
    if (st.focus === 'opts') return [['←→', 'move'], ['enter', 'change'], ['tab', 'launch button'], ['esc', 'back to task']];
    if (st.focus === 'launch') return [['enter', 'launch'], ['tab', 'task'], ['↑', 'options'], ['esc', 'back to task']];
    return [['enter', 'ready to launch'], ['tab', 'options'], ['ctrl+j', 'new line'], ['@', 'file'], ['ctrl+o', 'import'], ['esc', 'close']];
  }

  function drawCompose(g, st) {
    const W = g.cols;
    const tall = g.rows >= 30;
    const b = R.chrome(g, { middle: D.folder, right: 'draft kept', hints: composeHints(st) });
    const cw = Math.min(88, W - 10);
    const cx = Math.floor((W - cw) / 2);
    let y = b.y0 + (tall ? 3 : 1);

    g.segs(cx, y, [['λ', 'acc b'], ['  What should it do?', 'fg b']]);
    y += tall ? 2 : 1;
    const eh = tall ? 9 : 5;
    const ef = st.focus === 'editor';
    g.box(cx, y, cw, eh, ef ? 'bdf' : 'bd');
    const text = R.wrap(st.task, cw - 4).slice(-(eh - 2));
    text.forEach((l, i) => g.put(cx + 2, y + 1 + i, l, 'fg'));
    if (ef) { const last = text.length - 1; g.put(cx + 2 + R.len(text[last]), y + 1 + last, '█', 'acc blink'); }
    y += eh;
    g.segs(cx + 2, y, [['@', 'fg b'], [' file · ', 'dim'], ['paste', 'fg b'], [' adds context · ', 'dim'], ['ctrl+e', 'fg b'], [' $EDITOR', 'dim']]);
    g.right(cx + cw - 2, y, st.task.length + ' chars', 'mut');
    y += tall ? 3 : 2;

    g.put(cx, y, 'LAUNCH WITH', 'dim b');
    g.right(cx + cw, y, st.focus === 'opts' ? 'enter changes the highlighted one' : 'tab to change', 'mut');
    y += tall ? 2 : 1;
    const cols = W >= 100 ? 3 : 2;
    const cellw = Math.floor(cw / cols);
    const rowH = tall ? 3 : 1;
    const ag = R.agent(st);
    OPTS.forEach((o, i) => {
      const r = Math.floor(i / cols);
      const c = i % cols;
      const ox = cx + c * cellw;
      const oy = y + r * rowH;
      const on = st.focus === 'opts' && st.cur.compose === i;
      const lines = tall ? 2 : 1;
      if (on) for (let k = 0; k < lines; k++) { g.bar(ox, oy + k, cellw - 2); g.put(ox, oy + k, '▌', 'acc'); }
      const v = R.val[o](st);
      if (tall) {
        g.put(ox + 2, oy, o, on ? 'acc b' : 'mut');
        let vx = ox + 2;
        if (o === 'agent') { g.put(vx, oy + 1, ag.icon, 'c:' + ag.color + ' b'); vx += 2; }
        g.put(vx, oy + 1, R.trunc(v, cellw - 6), on ? 'fg b' : 'fg');
      } else {
        g.put(ox + 2, oy, o, on ? 'acc b' : 'mut');
        g.put(ox + 11, oy, R.trunc(v, cellw - 14), on ? 'fg b' : 'fg');
      }
    });
    y += Math.ceil(OPTS.length / cols) * rowH + (tall ? 1 : 1);

    const lon = st.focus === 'launch';
    const label = st.launched === 1 ? R.spinner[0] + '  starting…' : st.launched === 2 ? '✓  launched' : '▶  Launch';
    const bw = 22;
    const bx = cx + cw - bw;
    if (tall) {
      g.box(bx, y, bw, 3, lon ? 'acc' : 'bd');
      if (lon) g.bar(bx + 1, y + 1, bw - 2, 'bgacc');
      g.center(bx, bw, y + 1, label, lon ? 'bgc b' : 'acc b');
      g.put(cx, y + 1, st.launched === 2 ? 'on the board as ' + R.slug(st) : R.promptSize(st) + ' prompt · starts in ' + D.folder, st.launched === 2 ? 'done' : 'dim');
    } else {
      if (lon) g.bar(bx, y, bw, 'bgacc');
      g.center(bx, bw, y, label, lon ? 'bgc b' : 'acc b');
      g.put(cx, y, R.promptSize(st) + ' prompt', 'dim');
    }
  }

  // a detail page: one question, a single-line list with room around it.
  function drawDetail(g, st) {
    const W = g.cols;
    const tall = g.rows >= 30;
    const p = st.page;
    const hints = {
      skills: [['j/k', 'move'], ['space', 'toggle'], ['enter', 'done'], ['esc', 'back to task']],
      context: [['j/k', 'move'], ['x', 'remove'], ['ctrl+o', 'import'], ['enter', 'done'], ['esc', 'back to task']],
      effort: [['←→', 'choose'], ['enter', 'pick'], ['esc', 'back to task']],
    }[p] || [['j/k', 'move'], ['enter', 'pick'], ['esc', 'back to task']];
    const b = R.chrome(g, { middle: 'task › ' + p, right: D.folder, hints });
    const cw = Math.min(64, W - 12);
    const cx = Math.floor((W - cw) / 2);
    let y = b.y0 + (tall ? 5 : 2);
    g.put(cx, y, p.toUpperCase(), 'acc b');
    g.put(cx, y + 1, ASK[p], 'fg b');
    y += tall ? 4 : 3;
    const gap = tall ? 2 : 1;
    const ag = R.agent(st);
    let items = [];
    if (p === 'agent') items = D.agents.map((a, i) => ({ on: st.agent === i, icon: a.icon, color: a.color, label: a.name, meta: a.vendor }));
    if (p === 'model') items = ag.models.map((m, i) => ({ on: st.model === i, label: m.id, meta: m.name + (m.detected ? ' · detected' : '') }));
    if (p === 'effort') items = R.efforts(st).map((e, i) => ({ on: Math.min(st.effort, R.efforts(st).length - 1) === i, label: e, meta: D.effortNotes[e] }));
    if (p === 'skills') items = D.skills.map((s) => ({ on: st.skills.has(s.id), label: s.id, meta: s.note }));
    if (p === 'trust') items = D.trust.map((t, i) => ({ on: st.trust === i, label: t.label, meta: t.short }));
    if (p === 'context') {
      items = st.ctx.map((c) => ({ label: R.pad(c.kind, 7) + c.name, meta: c.size, noMark: true }));
      items.push({ label: '+ add files and folders', meta: 'ctrl+o', noMark: true, add: true });
    }
    const fit = Math.floor((b.y1 - 2 - y) / gap) + 1;
    const g2 = items.length <= fit ? gap : 1;
    items.forEach((o, i) => {
      if (y > b.y1 - 2) return;
      const sel = st.cur[p] === i;
      if (sel) { g.bar(cx - 2, y, cw + 4); g.put(cx - 1, y, '▸', 'acc b'); }
      let x = cx + 1;
      if (!o.noMark) x = g.put(x, y, (o.on ? '●' : '○') + '  ', o.on ? 'acc b' : 'mut');
      if (o.icon) { g.put(x, y, o.icon, 'c:' + o.color + ' b'); x += 3; }
      g.put(x, y, o.label, o.add ? 'acc' : sel ? 'fg b' : 'fg');
      g.right(cx + cw, y, R.trunc(o.meta, cw - 24), 'dim');
      y += g2;
    });
    if (p === 'trust') g.segs(cx + 1, b.y1 - 1, [['writes  ', 'mut'], [D.trust[st.cur.trust].writes, 'dim']]);
  }

  function draw(g, st) {
    if (st.page === 'compose') drawCompose(g, st);
    else drawDetail(g, st);
  }

  R.dirs.push({
    id: 'compose', n: 3, name: 'Compose',
    tagline: 'Task first. One page holds the editor, what it launches with, and a Launch button; each option opens its own full page and returns.',
    fixes: ['n opens on the task, as today, without "step 4/7"', 'Fast path: type, enter, enter', 'Optional steps cost nothing unless you open them'],
    costs: ['Options are easy to skip past without a review', 'tab to reach the options is one more thing to learn'],
    order: ['compose'], tabs: TABS, draw, contextEnterNext: true,
    onKey(st, e, redraw) {
      const k = e.key;
      if (st.page !== 'compose') {
        if (!st.from) st.from = 'compose';
        return false;
      }
      if (st.focus === 'editor') {
        if (k === 'Enter' && !e.shiftKey) { st.focus = 'launch'; return true; }
        if (k === 'Enter' && e.shiftKey) { st.task += '\n'; return true; }
        if (k === 'Tab') { st.focus = e.shiftKey ? 'launch' : 'opts'; return true; }
        if (k === 'Escape') { st.closed = true; return true; }
        return R.typeInto(st, 'task', e);
      }
      if (st.focus === 'opts') {
        const n = OPTS.length;
        if (k === 'ArrowRight' || k === 'l' || k === 'ArrowDown' || k === 'j') { st.cur.compose = Math.min(n - 1, st.cur.compose + 1); return true; }
        if (k === 'ArrowLeft' || k === 'h' || k === 'ArrowUp' || k === 'k') { st.cur.compose = Math.max(0, st.cur.compose - 1); return true; }
        if (k === 'Enter') { R.jump(this, st, OPTS[st.cur.compose], 'compose'); return true; }
        if (k === 'Tab') { st.focus = e.shiftKey ? 'editor' : 'launch'; return true; }
        if (k === 'Escape') { st.focus = 'editor'; return true; }
        return true;
      }
      if (st.focus === 'launch') {
        if (k === 'Enter') { R.launch(st, redraw); return true; }
        if (k === 'Tab') { st.focus = e.shiftKey ? 'opts' : 'editor'; return true; }
        if (k === 'ArrowUp' || k === 'k') { st.focus = 'opts'; return true; }
        if (k === 'Escape') { st.focus = 'editor'; return true; }
        return true;
      }
      return false;
    },
  });
})();
