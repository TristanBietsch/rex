// term.js: a character-grid renderer for terminal-accurate rex mockups.
// Every screen is drawn into a cols x rows grid of single-width cells with
// theme tokens (the same Palette fields rex uses), so a mockup can only show
// what Bubble Tea + lipgloss can draw.
(function () {
  const THEMES = {
    // internal/catalog/theme/builtin.go: default (dark) and paper (light)
    dark: {
      label: 'default (dark)', bg: '#0F1115', fg: '#E6E8EE', dim: '#8B91A1', mut: '#5A6070',
      sel: '#1D212C', bd: '#2B303C', bdf: '#AEB4C2', acc: '#B392F0', info: '#6EA8FE',
      ok: '#4BE37F', done: '#4E9E6E', err: '#F26B6B', warn: '#F5B94A',
    },
    light: {
      label: 'paper (light)', bg: '#FBFAF7', fg: '#1C1D21', dim: '#5D6270', mut: '#9A9EA8',
      sel: '#EEECE6', bd: '#D9D7D0', bdf: '#3A3D45', acc: '#6E4BD8', info: '#2B5CC0',
      ok: '#14853B', done: '#3D6650', err: '#C23B3B', warn: '#966200',
    },
  };
  // Brand colors too dark for the dark theme get rex's contrast-adjusted stand-in.
  const BRAND_ON_DARK = { '#1F2937': '#9CA3AF', '#6F42C1': '#A78BFA' };

  const FG = new Set(['fg', 'dim', 'mut', 'acc', 'info', 'ok', 'done', 'err', 'warn', 'bd', 'bdf', 'bgc']);
  const BG = new Set(['sel', 'bgacc', 'bgfg']);

  const chars = (s) => Array.from(String(s));
  const len = (s) => chars(s).length;

  function mergeStyle(old, add) {
    const a = add.split(/\s+/).filter(Boolean);
    const hasBg = a.some((t) => BG.has(t) || t.startsWith('k:'));
    const keep = hasBg ? [] : old.split(/\s+/).filter((t) => BG.has(t) || t.startsWith('k:'));
    return keep.concat(a).join(' ');
  }

  class Grid {
    constructor(cols, rows) {
      this.cols = cols;
      this.rows = rows;
      this.ch = [];
      this.st = [];
      for (let y = 0; y < rows; y++) {
        this.ch.push(new Array(cols).fill(' '));
        this.st.push(new Array(cols).fill(''));
      }
    }
    put(x, y, text, style = '') {
      if (y < 0 || y >= this.rows) return x + len(text);
      for (const c of chars(text)) {
        if (x >= 0 && x < this.cols) {
          this.ch[y][x] = c;
          this.st[y][x] = mergeStyle(this.st[y][x], style);
        }
        x++;
      }
      return x;
    }
    // segs draws [[text, style], ...] left to right and returns the end column.
    segs(x, y, list) {
      for (const [t, s] of list) x = this.put(x, y, t, s);
      return x;
    }
    // bar paints a background over w cells without touching their text.
    bar(x, y, w, style = 'sel') {
      if (y < 0 || y >= this.rows) return;
      for (let i = x; i < x + w && i < this.cols; i++) {
        if (i >= 0) this.st[y][i] = mergeStyle(this.st[y][i], style);
      }
    }
    hline(x, y, w, style = 'bd', ch = '─') { this.put(x, y, ch.repeat(Math.max(0, w)), style); }
    vline(x, y, h, style = 'bd', ch = '│') { for (let i = 0; i < h; i++) this.put(x, y + i, ch, style); }
    box(x, y, w, h, style = 'bd', round = true) {
      const [tl, tr, bl, br] = round ? ['╭', '╮', '╰', '╯'] : ['┌', '┐', '└', '┘'];
      this.put(x, y, tl + '─'.repeat(w - 2) + tr, style);
      for (let i = 1; i < h - 1; i++) {
        this.put(x, y + i, '│', style);
        this.put(x + w - 1, y + i, '│', style);
      }
      this.put(x, y + h - 1, bl + '─'.repeat(w - 2) + br, style);
    }
    right(xEnd, y, text, style = '') { return this.put(xEnd - len(text), y, text, style); }
    segsRight(xEnd, y, list) {
      const w = list.reduce((n, [t]) => n + len(t), 0);
      return this.segs(xEnd - w, y, list);
    }
    center(x, w, y, text, style = '') { return this.put(x + Math.floor((w - len(text)) / 2), y, text, style); }
  }

  function esc(c) {
    return c === '<' ? '&lt;' : c === '>' ? '&gt;' : c === '&' ? '&amp;' : c === '"' ? '&quot;' : c;
  }

  function spanFor(style, theme) {
    const cls = [];
    const css = [];
    for (const t of style.split(/\s+/).filter(Boolean)) {
      if (t.startsWith('c:')) {
        let col = t.slice(2);
        if (theme === 'dark' && BRAND_ON_DARK[col]) col = BRAND_ON_DARK[col];
        css.push('color:' + col);
      } else if (t.startsWith('k:')) css.push('background:' + t.slice(2));
      else cls.push(t);
    }
    return '<span' + (cls.length ? ' class="' + cls.join(' ') + '"' : '') + (css.length ? ' style="' + css.join(';') + '"' : '') + '>';
  }

  // render returns the grid as HTML rows. Non-ASCII cells sit in a 1ch box so
  // a fallback font can never shift the columns after them.
  function render(g, theme) {
    const out = [];
    for (let y = 0; y < g.rows; y++) {
      let html = '';
      let x = 0;
      while (x < g.cols) {
        const s = g.st[y][x];
        let run = '';
        while (x < g.cols && g.st[y][x] === s) {
          const c = g.ch[y][x];
          run += c.charCodeAt(0) < 128 ? esc(c) : '<i>' + esc(c) + '</i>';
          x++;
        }
        html += s ? spanFor(s, theme) + run + '</span>' : run;
      }
      out.push('<div class="r">' + html + '</div>');
    }
    return out.join('');
  }

  function themeVars(name) {
    const t = THEMES[name] || THEMES.dark;
    return Object.entries(t).filter(([k]) => k !== 'label').map(([k, v]) => '--' + k + ':' + v).join(';');
  }

  // mount draws a grid into el as a terminal of the given theme.
  function mount(el, g, theme) {
    el.className = 'term';
    el.setAttribute('style', themeVars(theme) + ';--cols:' + g.cols + ';--rows:' + g.rows + (el.dataset.fs ? ';--fs:' + el.dataset.fs : ''));
    el.innerHTML = render(g, theme);
  }

  // ---- shared rex chrome (internal/surface/tui/page.go) ----

  // hints draws the footer hint row: key bold, action dim, " · " muted.
  // Hints that do not fit end in "· ? more" instead of disappearing.
  function hints(g, x, y, w, list) {
    let cx = x;
    for (let i = 0; i < list.length; i++) {
      const [k, a] = list[i];
      const piece = (i ? ' · ' : '') + k + ' ' + a;
      const rest = i < list.length - 1 ? len(' · ? more') : 0;
      if (cx + len(piece) + rest > x + w) {
        g.segs(cx, y, [[' · ', 'mut'], ['?', 'fg b'], [' more', 'dim']]);
        return;
      }
      if (i) cx = g.put(cx, y, ' · ', 'mut');
      cx = g.put(cx, y, k, 'fg b');
      cx = g.put(cx, y, ' ' + a, 'dim');
    }
  }

  // chrome draws the page header and footer every rex page shares and
  // returns the body rows [y0, y1] (inclusive).
  function chrome(g, o) {
    const W = g.cols;
    const H = g.rows;
    let x = g.put(2, 1, '∴ REX', 'fg b');
    x = g.put(x, 1, ' › ' + (o.title || 'NEW AGENT'), 'dim');
    const rightW = o.right ? len(o.right) : 0;
    if (o.middle && W >= 60) {
      const room = W - 2 - rightW - 2 - (x + 4);
      if (room > 4) g.put(x + 4, 1, trunc(o.middle, room), 'dim');
    }
    if (o.right) g.right(W - 2, 1, o.right, o.rightStyle || 'dim');
    g.hline(0, 2, W);
    g.hline(0, H - 2, W);
    hints(g, 2, H - 1, W - 4, o.hints || []);
    return { y0: 3, y1: H - 3 };
  }

  function trunc(s, w) {
    const c = chars(s);
    if (c.length <= w) return s;
    if (w <= 1) return '…'.slice(0, w);
    return c.slice(0, w - 1).join('') + '…';
  }

  // wrap breaks text into lines at most w wide, on word boundaries.
  function wrap(text, w) {
    const out = [];
    for (const para of String(text).split('\n')) {
      let line = '';
      for (const word of para.split(/ +/)) {
        if (!line) line = word;
        else if (len(line) + 1 + len(word) <= w) line += ' ' + word;
        else { out.push(line); line = word; }
        while (len(line) > w) { out.push(chars(line).slice(0, w).join('')); line = chars(line).slice(w).join(''); }
      }
      out.push(line);
    }
    return out;
  }

  function pad(s, w) { return s + ' '.repeat(Math.max(0, w - len(s))); }

  window.REX = window.REX || {};
  Object.assign(window.REX, { THEMES, Grid, render, mount, chrome, hints, trunc, wrap, pad, len, dirs: [] });
})();
