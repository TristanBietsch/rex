// flow.js: mock data and the shared state machine every direction uses.
// Mock data only: the rex repo is public.
(function () {
  const R = window.REX;

  const DATA = {
    folder: '~/dev/rex',
    agents: [
      { id: 'claude', name: 'Claude Code', icon: '✻', color: '#D97757', vendor: 'Anthropic', last: '2h ago',
        note: 'hooks report each turn, resume, skills', path: '/opt/homebrew/bin/claude', state: 'hooks (exact)',
        models: [
          { id: 'fable', name: 'Fable 5.2', note: 'hardest, longest work', detected: true, efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
          { id: 'opus', name: 'Opus 5.5', note: 'deep reasoning, big changes', detected: true, efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
          { id: 'sonnet', name: 'Sonnet 5.5', note: 'everyday coding', detected: true, efforts: ['low', 'medium', 'high', 'xhigh', 'max'] },
          { id: 'haiku', name: 'Haiku 5.5', note: 'fastest, cheapest', detected: true, efforts: ['low', 'medium'] },
        ], defaultModel: 1 },
      { id: 'codex', name: 'Codex', icon: '❀', color: '#10A37F', vendor: 'OpenAI', last: 'yesterday',
        note: 'inline or full-screen', path: '/opt/homebrew/bin/codex', state: 'screen',
        models: [
          { id: 'gpt-6.2-sol', name: 'GPT-6.2 Sol', note: 'everyday coding', detected: true, efforts: ['low', 'medium', 'high', 'xhigh'] },
          { id: 'gpt-6.2-astra', name: 'GPT-6.2 Astra', note: 'hardest projects', detected: true, efforts: ['low', 'medium', 'high', 'xhigh'] },
          { id: 'gpt-6.1-terra', name: 'GPT-6.1 Terra', note: 'fast, efficient', detected: true, efforts: ['low', 'medium', 'high'] },
          { id: 'gpt-6-luna', name: 'GPT-6 Luna', note: 'focused, high-volume tasks', detected: false, efforts: ['high', 'xhigh', 'max'] },
        ] },
      { id: 'antigravity', name: 'Antigravity', icon: '✧', color: '#4285F4', vendor: 'Google', last: '3d ago',
        note: 'status through OSC, resume', path: '/usr/local/bin/agy', state: 'OSC status',
        models: [
          { id: 'gemini-4-hydrogen', name: 'Gemini 4 Hydrogen', note: 'fast, the default', detected: true, efforts: [] },
          { id: 'gemini-4-carbon', name: 'Gemini 4 Carbon', note: 'strongest reasoning', detected: true, efforts: [] },
          { id: 'gemini-3.8-flash', name: 'Gemini 3.8 Flash', note: 'previous Flash', detected: true, efforts: [] },
        ] },
      { id: 'ollama', name: 'Ollama', icon: '⌂', color: '#B8A382', vendor: 'local', last: 'never',
        note: 'local models, one-line prompt', path: '/opt/homebrew/bin/ollama', state: 'screen',
        models: [
          { id: 'qwen3:32b', name: 'qwen3:32b', note: '20 GB', detected: true, efforts: [] },
          { id: 'llama4:scout', name: 'llama4:scout', note: '67 GB', detected: true, efforts: [] },
        ] },
      { id: 'cursor', name: 'Cursor CLI', icon: '◮', color: '#1F2937', vendor: 'Cursor', last: 'never',
        note: 'Cursor agent in the terminal', path: '~/.local/bin/cursor-agent', state: 'screen',
        models: [{ id: 'auto', name: 'auto', note: 'Cursor picks', detected: true, efforts: [] }] },
      { id: 'grok', name: 'Grok Build', icon: '⍁', color: '#E5544D', vendor: 'xAI', last: 'never',
        note: 'xAI coding agent', path: '~/.local/bin/grok', state: 'screen',
        models: [{ id: 'grok-build', name: 'grok-build', note: 'default', detected: true, efforts: [] }] },
    ],
    missing: [{ id: 'qwen', name: 'Qwen Code', icon: '❖', color: '#6F42C1', vendor: 'Alibaba' }],
    effortNotes: {
      low: 'quick answers, fewest tokens',
      medium: 'the tool\'s default',
      high: 'more thinking on hard problems',
      xhigh: 'long, careful runs',
      max: 'everything it has; slowest and priciest',
    },
    skills: [
      { id: 'go-testing', note: 'table-driven tests and goldens', head: ['# go-testing', 'Write table-driven tests. Keep goldens in', 'testdata/golden as txtar. Never touch $HOME.'] },
      { id: 'release', note: 'cut a release branch', head: ['# release', 'Cut release/<version> from master, write', 'docs/releases/<tag>.md, open the PR.'] },
      { id: 'tui-snapshots', note: 'update txtar goldens after a UI change', head: ['# tui-snapshots', 'Run go test -update on the tui package,', 'then read every changed golden.'] },
      { id: 'docs-voice', note: 'write docs in the repo\'s voice', head: ['# docs-voice', 'Short sentences. Name the key, the file,', 'the setting. No marketing words.'] },
    ],
    context: [
      { kind: 'file', name: 'internal/auth/auth_test.go', size: '4.2 KB' },
      { kind: 'dir', name: 'internal/auth/testdata/', size: '12 files' },
      { kind: 'paste', name: 'paste 1', quote: '--- FAIL: TestLogin (0.31s)', size: '38 lines · 1.8 KB' },
    ],
    files: [
      'internal/auth/auth.go', 'internal/auth/auth_test.go', 'internal/auth/session.go', 'internal/auth/testdata/',
      'internal/auth/token.go', 'internal/billing/invoice.go', 'internal/billing/invoice_test.go', 'cmd/server/main.go',
      'docs/auth.md', 'Makefile', 'go.mod', 'README.md',
    ],
    fileHead: ['package auth', '', 'func TestLogin(t *testing.T) {', '\tsrv := newTestServer(t)', '\tdefer srv.Close()', '', '\tresp := srv.Login("dev", "pw")', '\tif resp.Code != 200 {', '\t\tt.Fatalf("login: %d", resp.Code)', '\t}', '}'],
    trust: [
      { id: 'ask', label: 'Ask me', short: 'ask', note: 'The agent shows its own "trust this folder?" dialog. rex answers nothing.', writes: 'nothing' },
      { id: 'session', label: 'Trust for this session', short: 'this session', note: 'rex answers yes once, for this session only.', writes: 'nothing; the next session asks again' },
      { id: 'always', label: 'Always trust this folder', short: 'always', note: 'rex answers yes now and for every new session here.', writes: 'adds ~/dev/rex to trusted folders (auto_trust_dirs)' },
    ],
  };

  const PAGES = {
    agent: { label: 'agent', title: 'Agent' },
    model: { label: 'model', title: 'Model' },
    effort: { label: 'effort', title: 'Effort' },
    skills: { label: 'skills', title: 'Skills' },
    task: { label: 'task', title: 'Task' },
    context: { label: 'context', title: 'Context' },
    trust: { label: 'trust', title: 'Trust' },
    review: { label: 'review', title: 'Review' },
    compose: { label: 'task', title: 'Compose' },
  };

  // The review rows, in order; each jumps to its page.
  const REVIEW_ROWS = ['agent', 'model', 'effort', 'skills', 'task', 'context', 'trust'];

  const agent = (st) => DATA.agents[st.agent];
  const model = (st) => agent(st).models[st.model];
  const efforts = (st) => model(st).efforts;
  const effort = (st) => efforts(st)[Math.min(st.effort, efforts(st).length - 1)];

  function initState(dir) {
    const st = {
      dir: dir.id, page: dir.start || dir.order[0], from: null,
      agent: 0, model: DATA.agents[0].defaultModel || 0, effort: 4, skills: new Set(['go-testing']),
      task: dir.task || 'fix the flaky login test and add a regression test',
      ctx: DATA.context.slice(), trust: 1, launched: 0, closed: false,
      cur: { agent: 0, model: DATA.agents[0].defaultModel || 0, effort: 4, skills: 0, context: 0, trust: 1, review: REVIEW_ROWS.length, compose: 0 },
      filter: {}, focus: 'editor',
    };
    return st;
  }

  // listLen is how many rows a page's cursor walks.
  function listLen(st, p) {
    switch (p) {
      case 'agent': return DATA.agents.length;
      case 'model': return agent(st).models.length;
      case 'effort': return Math.max(efforts(st).length, 1);
      case 'skills': return DATA.skills.length;
      case 'context': return st.ctx.length + 1;
      case 'trust': return DATA.trust.length;
      case 'review': return REVIEW_ROWS.length + 1;
      default: return 0;
    }
  }

  function skipped(st, p) {
    return p === 'effort' && efforts(st).length === 0;
  }

  function pageOrder(dir) { return dir.order; }

  function go(dir, st, p) {
    st.page = p;
    if (p in st.cur && p !== 'review') {
      // the cursor opens on the current choice
      const now = { agent: st.agent, model: st.model, effort: Math.min(st.effort, Math.max(efforts(st).length - 1, 0)), trust: st.trust }[p];
      if (now !== undefined) st.cur[p] = now;
    }
  }

  function next(dir, st) {
    if (st.from) { const f = st.from; st.from = null; go(dir, st, f); return; }
    const order = pageOrder(dir);
    let i = order.indexOf(st.page) + 1;
    while (i < order.length && skipped(st, order[i])) i++;
    if (i < order.length) go(dir, st, order[i]);
  }

  function back(dir, st) {
    if (st.from) { const f = st.from; st.from = null; go(dir, st, f); return; }
    const order = pageOrder(dir);
    let i = order.indexOf(st.page) - 1;
    while (i >= 0 && skipped(st, order[i])) i--;
    if (i < 0) st.closed = true;
    else go(dir, st, order[i]);
  }

  function jump(dir, st, p, from) {
    st.from = from || null;
    go(dir, st, p);
  }

  function commit(dir, st, p) {
    const c = st.cur[p];
    if (p === 'agent' && c !== st.agent) { st.agent = c; st.model = DATA.agents[c].defaultModel || 0; st.effort = 1; }
    if (p === 'model' && c !== st.model) { st.model = c; st.effort = Math.min(st.effort, Math.max(efforts(st).length - 1, 0)); }
    if (p === 'effort') st.effort = c;
    if (p === 'trust') st.trust = c;
  }

  function launch(st, redraw) {
    st.launched = 1;
    setTimeout(() => { st.launched = 2; redraw(); }, 1100);
  }

  function typeInto(st, field, e) {
    if (e.key === 'Backspace') { st[field] = st[field].slice(0, -1); return true; }
    if (e.key.length === 1 && !e.ctrlKey && !e.metaKey && !e.altKey) { st[field] += e.key; return true; }
    return false;
  }

  // key is the default key handling: enter confirms and goes on, esc goes
  // back to where you came from, j/k or arrows move, space toggles or picks.
  function key(dir, st, e, redraw) {
    if (st.closed) { st.closed = false; return true; }
    if (dir.onKey && dir.onKey(st, e, redraw)) return true;
    const p = st.page;
    const k = e.key;
    if (p === 'task') {
      if (k === 'Enter' && !e.shiftKey) { next(dir, st); return true; }
      if (k === 'Enter' && e.shiftKey) { st.task += '\n'; return true; }
      if (k === 'Escape') { back(dir, st); return true; }
      if (k === 'Tab') { e.shiftKey ? back(dir, st) : next(dir, st); return true; }
      return typeInto(st, 'task', e);
    }
    const n = listLen(st, p);
    if (k === 'ArrowDown' || k === 'j' || (p === 'effort' && (k === 'ArrowRight' || k === 'l'))) { st.cur[p] = Math.min(n - 1, st.cur[p] + 1); return true; }
    if (k === 'ArrowUp' || k === 'k' || (p === 'effort' && (k === 'ArrowLeft' || k === 'h'))) { st.cur[p] = Math.max(0, st.cur[p] - 1); return true; }
    if (k === 'g') { st.cur[p] = 0; return true; }
    if (k === 'G') { st.cur[p] = n - 1; return true; }
    if (k === ' ' && p === 'skills') { const id = DATA.skills[st.cur.skills].id; st.skills.has(id) ? st.skills.delete(id) : st.skills.add(id); return true; }
    if (k === ' ' && p === 'trust') { st.trust = st.cur.trust; return true; }
    if ((k === 'x' || k === 'Backspace') && p === 'context' && st.cur.context < st.ctx.length) {
      st.ctx.splice(st.cur.context, 1); st.cur.context = Math.min(st.cur.context, st.ctx.length); return true;
    }
    if (k === 'Enter') {
      if (p === 'review') {
        if (st.cur.review === REVIEW_ROWS.length) launch(st, redraw);
        else jump(dir, st, REVIEW_ROWS[st.cur.review], 'review');
        return true;
      }
      if (p === 'context' && st.cur.context < st.ctx.length && !dir.contextEnterNext) return true;
      commit(dir, st, p);
      next(dir, st);
      return true;
    }
    if (k === 'Escape') { back(dir, st); return true; }
    if (k === 'Tab') { e.shiftKey ? back(dir, st) : next(dir, st); return true; }
    return false;
  }

  // ---- values for display ----
  const val = {
    agent: (st) => agent(st).name,
    model: (st) => model(st).id,
    effort: (st) => efforts(st).length ? effort(st) : 'n/a',
    skills: (st) => st.skills.size ? Array.from(st.skills).join(', ') : 'none',
    task: (st) => st.task.split('\n')[0],
    context: (st) => st.ctx.length ? st.ctx.length + (st.ctx.length === 1 ? ' item' : ' items') + ' · ' + ctxSize(st) : 'none',
    trust: (st) => DATA.trust[st.trust].short,
  };

  function ctxSize(st) {
    const kb = { file: 4.2, dir: 0.3, paste: 1.8 };
    const n = st.ctx.reduce((s, c) => s + (kb[c.kind] || 0), 0);
    return n.toFixed(1) + ' KB';
  }

  function promptSize(st) {
    const kb = st.task.length / 1024 + st.ctx.reduce((s, c) => s + (c.kind === 'paste' ? 1.8 : 0.05), 0);
    return (Math.max(kb, 0.1)).toFixed(1) + ' KB';
  }

  function slug(st) {
    return st.task.toLowerCase().replace(/[^a-z0-9 ]/g, '').split(/\s+/).filter(Boolean).slice(0, 5).join('-') || 'new-session';
  }

  function promptLines(st) {
    const out = st.task.split('\n');
    if (st.ctx.length) {
      out.push('', 'Context from rex (read before starting):');
      for (const c of st.ctx) {
        if (c.kind === 'file') out.push('- file: ' + c.name);
        if (c.kind === 'dir') out.push('- dir: ' + c.name);
      }
      for (const c of st.ctx) {
        if (c.kind === 'paste') out.push('<pasted name="' + c.name + '" lines="38">', c.quote, '    auth_test.go:42: login: 401', '</pasted>');
      }
    }
    return out;
  }

  // fuzzy returns the matched character indices of q in s, or null.
  function fuzzy(s, q) {
    if (!q) return [];
    const idx = [];
    let j = 0;
    const ls = s.toLowerCase();
    const lq = q.toLowerCase();
    for (let i = 0; i < ls.length && j < lq.length; i++) if (ls[i] === lq[j]) { idx.push(i); j++; }
    return j === lq.length ? idx : null;
  }

  const spinner = '⠋⠙⠹⠸⠼⠴⠦⠧⠇⠏';

  Object.assign(R, {
    DATA, PAGES, REVIEW_ROWS, initState, listLen, key, next, back, jump, go, commit, launch, typeInto,
    agent, model, efforts, effort, val, ctxSize, promptSize, slug, promptLines, fuzzy, spinner, skipped,
  });
})();
