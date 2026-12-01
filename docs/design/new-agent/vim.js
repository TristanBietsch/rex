// vim.js: a small vim for the task page mockup. rex would run the user's
// $EDITOR (vim) on a temp file in a PTY and draw its screen in the box; this
// fakes enough of vim to click through: insert and normal mode, a few
// motions, and the :w / :wq / :q / :q! commands.
(function () {
  const R = window.REX;
  const FILE = 'task.md';

  // open starts vim on text the way rex would: `vim +startinsert! task.md`,
  // so the cursor sits at the end, ready to type.
  function open(text) {
    const lines = String(text).split('\n');
    const r = lines.length - 1;
    return { lines, r, c: lines[r].length, mode: 'insert', cmd: '', msg: '', err: false, pend: '', saved: lines.join('\n'), top: 0 };
  }

  const line = (v) => v.lines[v.r];
  const text = (v) => v.lines.join('\n');
  const dirty = (v) => text(v) !== v.saved;
  const info = (v) => '"' + FILE + '" ' + v.lines.length + 'L, ' + (text(v).length + 1) + 'B';

  function clamp(v) {
    v.r = Math.max(0, Math.min(v.lines.length - 1, v.r));
    const max = v.mode === 'insert' ? line(v).length : Math.max(0, line(v).length - 1);
    v.c = Math.max(0, Math.min(max, v.c));
  }

  function say(v, msg, err) { v.msg = msg; v.err = !!err; }

  function wordFwd(v) {
    let { r, c } = v;
    let l = v.lines[r];
    while (c < l.length && l[c] !== ' ') c++;
    while (c < l.length && l[c] === ' ') c++;
    if (c >= l.length && r < v.lines.length - 1) { r++; l = v.lines[r]; c = 0; while (c < l.length && l[c] === ' ') c++; }
    v.r = r; v.c = c;
  }

  function wordBack(v) {
    let { r, c } = v;
    if (c === 0 && r > 0) { r--; c = v.lines[r].length; }
    const l = v.lines[r];
    c--;
    while (c > 0 && l[c] === ' ') c--;
    while (c > 0 && l[c - 1] !== ' ') c--;
    v.r = r; v.c = Math.max(0, c);
  }

  // run executes an ex command and returns true, 'next' or 'back'.
  function run(v, c) {
    if (!c) return true;
    if (c === 'w') { v.saved = text(v); say(v, info(v) + ' written'); return true; }
    if (c === 'wq' || c === 'x' || c === 'wq!' || c === 'x!') { v.saved = text(v); return 'next'; }
    if (c === 'q') { if (dirty(v)) { say(v, 'E37: No write since last change (add ! to override)', true); return true; } return 'back'; }
    if (c === 'q!') return 'back';
    if (/^\d+$/.test(c)) { v.r = Number(c) - 1; v.c = 0; clamp(v); return true; }
    say(v, 'E492: Not an editor command: ' + c, true);
    return true;
  }

  const printable = (e) => e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey;

  // key feeds one keypress to vim. It returns true, or 'next' after :wq /
  // ZZ, or 'back' after :q / :q! / ZQ. The task is whatever was last written.
  function key(v, e) {
    const k = e.key;
    if (v.mode === 'insert') {
      if (k === 'Escape') { v.mode = 'normal'; v.c--; clamp(v); return true; }
      if (k === 'Enter') { const l = line(v); v.lines.splice(v.r, 1, l.slice(0, v.c), l.slice(v.c)); v.r++; v.c = 0; return true; }
      if (k === 'Backspace') {
        if (v.c > 0) { const l = line(v); v.lines[v.r] = l.slice(0, v.c - 1) + l.slice(v.c); v.c--; }
        else if (v.r > 0) { const prev = v.lines[v.r - 1]; v.lines.splice(v.r - 1, 2, prev + line(v)); v.r--; v.c = prev.length; }
        return true;
      }
      if (k === 'ArrowLeft') v.c--;
      else if (k === 'ArrowRight') v.c++;
      else if (k === 'ArrowUp') v.r--;
      else if (k === 'ArrowDown') v.r++;
      else if (k === 'Tab') { const l = line(v); v.lines[v.r] = l.slice(0, v.c) + '  ' + l.slice(v.c); v.c += 2; }
      else if (printable(e)) { const l = line(v); v.lines[v.r] = l.slice(0, v.c) + k + l.slice(v.c); v.c++; }
      clamp(v);
      return true;
    }
    if (v.mode === 'cmd') {
      if (k === 'Escape') { v.mode = 'normal'; v.cmd = ''; return true; }
      if (k === 'Backspace') { if (!v.cmd) v.mode = 'normal'; else v.cmd = v.cmd.slice(0, -1); return true; }
      if (k === 'Enter') { const c = v.cmd.trim(); v.cmd = ''; v.mode = 'normal'; return run(v, c); }
      if (printable(e)) v.cmd += k;
      return true;
    }
    // normal mode
    if (v.pend) {
      const p = v.pend + k;
      v.pend = '';
      if (p === 'dd') { v.lines.splice(v.r, 1); if (!v.lines.length) v.lines = ['']; clamp(v); return true; }
      if (p === 'gg') { v.r = 0; v.c = 0; return true; }
      if (p === 'ZZ') { v.saved = text(v); return 'next'; }
      if (p === 'ZQ') return 'back';
      return true;
    }
    const insert = () => { v.mode = 'insert'; say(v, ''); };
    switch (k) {
      case 'd': case 'g': case 'Z': v.pend = k; return true;
      case 'i': insert(); break;
      case 'a': insert(); v.c++; break;
      case 'A': insert(); v.c = line(v).length; break;
      case 'I': insert(); v.c = line(v).length - line(v).trimStart().length; break;
      case 'o': v.lines.splice(v.r + 1, 0, ''); v.r++; v.c = 0; insert(); break;
      case 'O': v.lines.splice(v.r, 0, ''); v.c = 0; insert(); break;
      case 'h': case 'ArrowLeft': case 'Backspace': v.c--; break;
      case 'l': case 'ArrowRight': case ' ': v.c++; break;
      case 'j': case 'ArrowDown': case 'Enter': v.r++; break;
      case 'k': case 'ArrowUp': v.r--; break;
      case '0': v.c = 0; break;
      case '$': v.c = line(v).length; break;
      case 'w': wordFwd(v); break;
      case 'b': wordBack(v); break;
      case 'x': { const l = line(v); v.lines[v.r] = l.slice(0, v.c) + l.slice(v.c + 1); break; }
      case 'G': v.r = v.lines.length - 1; v.c = 0; break;
      case ':': v.mode = 'cmd'; v.cmd = ''; say(v, ''); return true;
      default: break;
    }
    clamp(v);
    return true;
  }

  // draw paints vim inside a box at x,y of w x h.
  // o.round, o.border, o.title, o.titleStyle: the box
  // o.numbers: `set number`; o.tildes: ~ on rows past the end
  // o.status: 'inside' (vim's own last line) or 'border' (in the bottom edge)
  function draw(g, x, y, w, h, v, o) {
    o = o || {};
    g.box(x, y, w, h, o.border || 'bdf', o.round !== false);
    if (o.title) g.put(x + 2, y, ' ' + o.title + ' ', o.titleStyle || 'dim');
    const ix = x + 2;
    const iw = w - 4;
    const iy = y + 1;
    const ih = h - 2 - (o.status === 'border' ? 0 : 1);
    const gut = o.numbers ? Math.max(3, String(v.lines.length).length) + 1 : 0;
    const tw = iw - gut;

    // rex starts vim with `-c 'setlocal linebreak'`, so long lines wrap at
    // a space instead of mid-word.
    const vis = [];
    v.lines.forEach((l, li) => {
      let off = 0;
      do {
        let end = Math.min(l.length, off + tw);
        if (end < l.length) { const sp = l.lastIndexOf(' ', end - 1); if (sp > off) end = sp + 1; }
        vis.push({ li, off, t: l.slice(off, end), first: off === 0 });
        off = end;
      } while (off < l.length);
    });
    let cvr = 0;
    vis.forEach((q, i) => { if (q.li === v.r && q.off <= v.c) cvr = i; });
    const vc = Math.min(v.c - vis[cvr].off, tw - 1);
    if (cvr < v.top) v.top = cvr;
    if (cvr >= v.top + ih) v.top = cvr - ih + 1;

    for (let i = 0; i < ih; i++) {
      const q = vis[v.top + i];
      const yy = iy + i;
      if (!q) { if (o.tildes) g.put(ix, yy, '~', 'mut'); continue; }
      if (gut && q.first) g.put(ix, yy, String(q.li + 1).padStart(gut - 1), q.li === v.r ? 'fg' : 'mut');
      g.put(ix + gut, yy, q.t, 'fg');
    }
    if (v.mode !== 'cmd') {
      const ch = line(v)[v.c] || ' ';
      g.put(ix + gut + vc, iy + cvr - v.top, ch, v.mode === 'insert' ? 'bgacc bgc' : 'bgfg bgc');
    }

    const ruler = (v.r + 1) + ',' + (v.c + 1);
    const where = vis.length <= ih ? 'All' : v.top === 0 ? 'Top' : v.top + ih >= vis.length ? 'Bot' : Math.round((100 * v.top) / (vis.length - ih)) + '%';
    if (o.status === 'border') {
      const by = y + h - 1;
      let parts;
      if (v.mode === 'cmd') parts = [[' :' + v.cmd, 'fg'], [' ', 'bgfg'], [' ', '']];
      else if (v.msg) parts = [[' ' + R.trunc(v.msg, iw - 16) + ' ', v.err ? 'err' : 'dim']];
      else if (v.mode === 'insert') parts = [[' INSERT ', 'acc b']];
      else parts = [[' NORMAL ', 'dim b']];
      g.segs(x + 2, by, parts);
      g.right(x + w - 2, by, ' ' + ruler + '  ' + where + ' ', 'mut');
      return;
    }
    const sy = y + h - 2;
    if (v.mode === 'cmd') { const e = g.put(ix, sy, ':' + v.cmd, 'fg'); g.put(e, sy, ' ', 'bgfg'); }
    else if (v.msg) g.put(ix, sy, R.trunc(v.msg, iw - 18), v.err ? 'err' : 'dim');
    else if (v.mode === 'insert') g.put(ix, sy, '-- INSERT --', 'fg b');
    g.put(x + w - 18, sy, ruler, 'mut');
    g.right(x + w - 3, sy, where, 'mut');
  }

  Object.assign(R, { vim: { open, key, draw, FILE } });
})();
