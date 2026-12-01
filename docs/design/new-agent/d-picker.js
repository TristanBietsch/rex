// Direction 5: Picker. Every step is a filterable list with a preview pane,
// like fzf or a command palette: type to narrow, arrows to move, enter to
// pick. The preview explains the highlighted item in full.
(function () {
  const R = window.REX;
  const D = R.DATA;
  const ORDER = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust', 'review'];
  const MULTI = new Set(['skills', 'context']);

  function items(st, p) {
    const ag = R.agent(st);
    if (p === 'agent') {
      const out = D.agents.map((a, i) => ({ label: a.name, real: i, icon: a.icon, color: a.color, meta: a.vendor }));
      for (const a of D.missing) out.push({ label: a.name, real: -1, icon: a.icon, dim: true, meta: 'not installed' });
      return out;
    }
    if (p === 'model') return ag.models.map((m, i) => ({ label: m.id, real: i, meta: m.name, on: st.model === i }));
    if (p === 'effort') return R.efforts(st).map((e, i) => ({ label: e, real: i, meta: e === 'medium' ? 'default' : '', on: Math.min(st.effort, R.efforts(st).length - 1) === i }));
    if (p === 'skills') return D.skills.map((s, i) => ({ label: s.id, real: i, mark: st.skills.has(s.id), meta: '' }));
    if (p === 'trust') return D.trust.map((t, i) => ({ label: t.label, real: i, on: st.trust === i, meta: '' }));
    if (p === 'context') {
      const names = new Set(st.ctx.map((c) => c.name));
      const out = st.ctx.map((c) => ({ label: c.kind === 'paste' ? c.name : c.name, real: c.name, mark: true, meta: c.size, ctx: c }));
      for (const f of D.files) if (!names.has(f)) out.push({ label: f, real: f, mark: false, meta: f.endsWith('/') ? 'dir' : '' });
      return out;
    }
    if (p === 'review') {
      const out = R.REVIEW_ROWS.map((r, i) => ({ label: r, real: i, meta: R.val[r](st) }));
      out.push({ label: st.launched === 1 ? R.spinner[0] + ' starting…' : st.launched === 2 ? '✓ launched' : '▶ launch', real: 'launch', launch: true, meta: '' });
      return out;
    }
    return [];
  }

  function filtered(st, p) {
    const q = st.filter[p] || '';
    const out = [];
    for (const it of items(st, p)) {
      const m = it.launch ? (q ? null : []) : R.fuzzy(it.label, q);
      if (m) out.push({ ...it, hit: new Set(m) });
    }
    return out;
  }

  function pcur(st, p, list) {
    st.pc = st.pc || {};
    if (st.pc[p] === undefined) {
      const now = { agent: st.agent, model: st.model, effort: st.effort, trust: st.trust }[p];
      const i = list.findIndex((it) => it.real === now);
      st.pc[p] = p === 'review' ? list.length - 1 : i >= 0 ? i : 0;
    }
    st.pc[p] = Math.max(0, Math.min(st.pc[p], list.length - 1));
    return st.pc[p];
  }

  function kv(g, x, y, w, k, v, vs) {
    g.put(x, y, R.pad(k, 11), 'mut');
    g.put(x + 11, y, R.trunc(v, w - 11), vs || 'fg');
  }

  function previewPane(g, st, p, it, x, y, w, maxY) {
    const ag = R.agent(st);
    const para = (text, yy, style) => { for (const l of R.wrap(text, w)) { if (yy > maxY) break; g.put(x, yy++, l, style || 'dim'); } return yy; };
    if (!it) { g.put(x, y, 'no match', 'mut'); return; }
    if (p === 'agent') {
      if (it.dim) { g.put(x, y, it.label, 'fg b'); para('Not on your PATH. Install it and it shows up here within 30 s, or open Settings › Onboarding for the install command.', y + 2); return; }
      const a = D.agents[it.real];
      g.segs(x, y, [[a.icon, 'c:' + a.color + ' b'], ['  ' + a.name, 'fg b']]);
      y += 2;
      kv(g, x, y++, w, 'path', a.path); kv(g, x, y++, w, 'state', a.state); kv(g, x, y++, w, 'models', a.models.map((m) => m.id).join(' · '));
      kv(g, x, y++, w, 'last used', a.last); y += 1;
      para(a.vendor + ' · ' + a.note + '.', y);
    }
    if (p === 'model') {
      const m = ag.models[it.real];
      g.segs(x, y, [[m.id, 'fg b'], ['  ' + m.name, 'dim']]);
      y += 2;
      kv(g, x, y++, w, 'efforts', m.efforts.length ? m.efforts.join(' · ') : 'none'); kv(g, x, y++, w, 'reported', m.detected ? 'yes, by ' + ag.name : 'no, from rex\'s list');
      kv(g, x, y++, w, 'flag', '--model ' + m.id, 'dim'); y += 1;
      para(m.note + '.', y);
    }
    if (p === 'effort') {
      const ef = R.efforts(st);
      const i = it.real;
      g.put(x, y, ef[i], 'fg b');
      y += 2;
      g.segs(x, y++, [['▰'.repeat(i + 1), 'acc'], ['▱'.repeat(ef.length - i - 1), 'mut']]);
      y += 1;
      kv(g, x, y++, w, 'flag', '--effort=' + ef[i], 'dim'); y += 1;
      para(D.effortNotes[ef[i]] + '.', y);
    }
    if (p === 'skills') {
      const s = D.skills[it.real];
      g.put(x, y, s.id, 'fg b');
      y += 2;
      kv(g, x, y++, w, 'from', '~/.config/rex/skills/' + s.id); kv(g, x, y++, w, 'loads', 'into this session only'); y += 1;
      s.head.forEach((h, j) => { if (y <= maxY) g.put(x, y++, R.trunc(h, w), j ? 'dim' : 'fg'); });
    }
    if (p === 'context') {
      if (it.ctx && it.ctx.kind === 'paste') {
        g.put(x, y, it.ctx.name, 'fg b'); y += 2;
        kv(g, x, y++, w, 'size', it.ctx.size); y += 1;
        [it.ctx.quote, '    auth_test.go:42: login: 401', 'FAIL  internal/auth  0.31s'].forEach((l) => { if (y <= maxY) g.put(x, y++, R.trunc(l, w), 'dim'); });
        return;
      }
      g.put(x, y, R.trunc(it.label, w), 'fg b'); y += 2;
      kv(g, x, y++, w, 'sent as', 'a path the agent reads'); y += 1;
      D.fileHead.forEach((l, j) => {
        if (y > maxY) return;
        g.put(x, y, String(j + 1).padStart(3, ' '), 'mut');
        g.put(x + 5, y++, R.trunc(l.replace(/\t/g, '    '), w - 5), 'dim');
      });
    }
    if (p === 'trust') {
      const t = D.trust[it.real];
      g.put(x, y, t.label, 'fg b'); y += 2;
      kv(g, x, y++, w, 'folder', D.folder); kv(g, x, y++, w, 'writes', t.writes); y += 1;
      para(t.note, y);
    }
    if (p === 'review') {
      g.put(x, y, 'What the agent gets', 'fg b'); y += 2;
      for (const l of R.promptLines(st)) { if (y > maxY - 3) break; g.put(x, y++, R.trunc(l, w), 'dim'); }
      y += 1;
      for (const l of R.wrap('$ rex new -tool ' + ag.id + ' -model ' + R.model(st).id + ' -effort ' + R.val.effort(st) + ' -skill go-testing -trust', w)) {
        if (y > maxY) break;
        g.put(x, y++, l, 'mut');
      }
    }
  }

  function draw(g, st) {
    const W = g.cols;
    const tall = g.rows >= 30;
    const p = st.page;
    const idx = ORDER.indexOf(p);
    const multi = MULTI.has(p);
    const hints = p === 'task'
      ? [['enter', 'continue'], ['ctrl+j', 'new line'], ['@', 'file'], ['esc', 'back']]
      : p === 'review'
        ? [['↑↓', 'move'], ['enter', 'change or launch'], ['esc', 'back']]
        : [['↑↓', 'move'], ['type', 'filter'], multi ? ['space', 'mark'] : null, ['enter', multi ? 'continue' : 'pick'], ['esc', 'back']].filter(Boolean);
    const b = R.chrome(g, { middle: D.folder, right: 'step ' + (idx + 1) + '/' + ORDER.length, hints });
    const lw = Math.floor(W * 0.42);
    const px = lw + 4;
    const pw = W - px - 3;

    const q = st.filter[p] || '';
    let x = g.put(2, b.y0 + 1, p + ' ›', 'acc b');
    if (p !== 'task' && p !== 'review') {
      x = g.put(x + 2, b.y0 + 1, q, 'fg');
      g.put(x, b.y0 + 1, '█', 'acc blink');
      if (!q) g.put(x + 2, b.y0 + 1, 'type to filter', 'mut');
    } else {
      g.put(x + 2, b.y0 + 1, p === 'task' ? 'What should it do?' : 'Check it, then launch.', 'fg');
    }
    g.hline(0, b.y0 + 2, W);
    g.vline(lw + 1, b.y0 + 3, b.y1 - b.y0 - 2);
    g.put(lw + 1, b.y0 + 2, '┬', 'bd');
    g.put(lw + 1, b.y1 + 1, '┴', 'bd');
    const top = b.y0 + (tall ? 4 : 3);

    if (p === 'task') {
      const lines = R.wrap(st.task, lw - 8);
      lines.forEach((l, i) => {
        g.put(2, top + i, String(i + 1).padStart(2, ' '), 'mut');
        g.put(6, top + i, l, 'fg');
      });
      const last = lines.length - 1;
      g.put(6 + R.len(lines[last]), top + last, '█', 'acc blink');
      for (let i = lines.length; top + i <= b.y1 - 2; i++) g.put(3, top + i, '~', 'bd');
      g.put(px, top, 'What the agent gets', 'fg b');
      let y = top + 2;
      for (const l of R.promptLines(st)) { if (y > b.y1) break; g.put(px, y++, R.trunc(l, pw), 'dim'); }
      return;
    }

    const list = filtered(st, p);
    const all = items(st, p).length;
    if (p !== 'review') g.right(lw - 1, b.y0 + 1, list.length + '/' + all, 'mut');
    const c = pcur(st, p, list);
    const gap = tall && list.length * 2 <= b.y1 - top ? 2 : 1;
    let y = top;
    list.forEach((it, i) => {
      if (y > b.y1) return;
      const sel = i === c;
      if (it.launch) {
        if (sel) g.bar(0, y, lw + 1, 'bgacc');
        g.put(1, y, sel ? '▸' : ' ', sel ? 'bgc b' : 'acc b');
        g.put(3, y, it.label, sel ? 'bgc b' : 'acc b');
        y += gap;
        return;
      }
      if (sel) { g.bar(0, y, lw + 1); g.put(1, y, '▸', 'acc b'); }
      let cx = 3;
      if (it.mark !== undefined) cx = g.put(cx, y, (it.mark ? '●' : '○') + ' ', it.mark ? 'acc b' : 'mut');
      else if (it.on !== undefined) cx = g.put(cx, y, (it.on ? '●' : '○') + ' ', it.on ? 'acc b' : 'mut');
      if (it.icon) { g.put(cx, y, it.icon, it.dim ? 'mut' : 'c:' + it.color + ' b'); cx += 2; }
      const room = lw - cx - (it.meta ? Math.min(R.len(it.meta), 18) + 3 : 1);
      Array.from(R.trunc(it.label, room)).forEach((ch, j) => {
        g.put(cx + j, y, ch, it.dim ? 'mut' : it.hit.has(j) ? 'acc b' : sel ? 'fg b' : 'fg');
      });
      if (it.meta) g.right(lw - 1, y, R.trunc(it.meta, 18), p === 'review' ? (sel ? 'fg b' : 'fg') : 'mut');
      y += gap;
    });
    previewPane(g, st, p, list[c], px, top, pw, b.y1);
  }

  R.dirs.push({
    id: 'picker', n: 5, name: 'Picker',
    tagline: 'Every step is a filterable list with a preview pane, like fzf or a command palette: type to narrow, arrows to move, enter to pick.',
    fixes: ['Fast with many models or files: type three letters', 'The preview explains each choice in full', 'The task page shows exactly what the agent gets'],
    costs: ['Letters filter, so j/k cannot move (arrows only)', 'Two panes feel denser than one question per page'],
    order: ORDER, tabs: ORDER, draw,
    onKey(st, e, redraw) {
      const p = st.page;
      if (p === 'task') return false;
      const k = e.key;
      const list = filtered(st, p);
      const c = pcur(st, p, list);
      const it = list[c];
      if (k === 'ArrowDown') { st.pc[p] = Math.min(list.length - 1, c + 1); return true; }
      if (k === 'ArrowUp') { st.pc[p] = Math.max(0, c - 1); return true; }
      if (k === 'Tab') { e.shiftKey ? R.back(this, st) : R.next(this, st); return true; }
      if (k === 'Escape') {
        if (st.filter[p]) { st.filter[p] = ''; return true; }
        R.back(this, st); return true;
      }
      if (k === 'Backspace') { st.filter[p] = (st.filter[p] || '').slice(0, -1); return true; }
      if (k === ' ' && it && MULTI.has(p)) {
        if (p === 'skills') { const id = D.skills[it.real].id; st.skills.has(id) ? st.skills.delete(id) : st.skills.add(id); }
        if (p === 'context') {
          const i = st.ctx.findIndex((x) => x.name === it.real);
          if (i >= 0) st.ctx.splice(i, 1);
          else st.ctx.push({ kind: it.real.endsWith('/') ? 'dir' : 'file', name: it.real, size: it.real.endsWith('/') ? '4 files' : '2.1 KB' });
        }
        return true;
      }
      if (k === 'Enter') {
        if (p === 'review') {
          if (it && it.launch) R.launch(st, redraw);
          else if (it) R.jump(this, st, R.REVIEW_ROWS[it.real], 'review');
          return true;
        }
        if (!MULTI.has(p)) {
          if (!it || it.real === -1) return true;
          st.cur[p] = it.real;
          R.commit(this, st, p);
        }
        st.filter[p] = '';
        R.next(this, st);
        if (st.pc) delete st.pc[st.page];
        return true;
      }
      if (k.length === 1 && k !== ' ' && p !== 'review') { st.filter[p] = (st.filter[p] || '') + k; st.pc[p] = 0; return true; }
      return true;
    },
  });
})();
