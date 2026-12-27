import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkView } from './view_linker.mjs';

class Node {
  constructor(tag, doc) { this.tagName = tag; this.doc = doc; this.children = []; this.listeners = new Map(); this.attrs = {}; this.dataset = {}; this.hidden = false; this.value = ''; }
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent = this; this.children.push(child); } }
  replaceChildren(...children) {
    // A browser blurs an element that leaves the page.
    if (this.doc.activeElement !== this && this.contains(this.doc.activeElement)) this.doc.activeElement = null;
    this.text = undefined; this.children = []; this.append(...children);
  }
  contains(node) { return node === this || this.children.some(c => typeof c !== 'string' && c.contains(node)); }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = v; if (k === 'class') this.className = v; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  addEventListener(k, fn) { this.listeners.set(k, fn); }
  dispatch(k) { return this.listeners.get(k)?.({ target: this }); }
  focus() { this.doc.activeElement = this; }
  querySelector(selector) { return this.querySelectorAll(selector)[0] ?? null; }
  querySelectorAll(selector) {
    const match = n => selector[0] === '#' ? n.id === selector.slice(1) : selector[0] === '.' ? n.className?.split(' ').includes(selector.slice(1)) : n.tagName === selector;
    return this.children.filter(c => typeof c !== 'string').flatMap(c => [...(match(c) ? [c] : []), ...c.querySelectorAll(selector)]);
  }
}
const flush = async () => { for (let i = 0; i < 3; i += 1) await new Promise(resolve => setImmediate(resolve)); };
const apiError = (status, code, message) => Object.assign(new Error(message), { status, code });

const NOTICES = {
  locked: { text: 'needs a passphrase.', link: 'Open Overview to unlock it.' },
  failed: { text: 'failed to load.', link: 'Open Overview for details.' },
};

// setup mounts the view with the shell's stack list. The list answers only when
// a test calls notify, as the shell does after GET /api/stacks.
async function setup({ states = { dev: 'ready', prod: 'ready' }, active = Object.keys(states)[0], activateError } = {}) {
  const document = new Node('document'); document.doc = document; document.activeElement = null;
  document.createElement = tag => new Node(tag, document);
  const context = vm.createContext({ document, AbortController, console });
  const app = new vm.SyntheticModule(['el'], function () {
    this.setExport('el', (tag, attrs = {}, ...children) => {
      const node = document.createElement(tag);
      for (const [k, v] of Object.entries(attrs)) {
        if (k === 'text') node.textContent = v; else if (k === 'class') node.className = v; else if (k === 'dataset') Object.assign(node.dataset, v); else node.setAttribute(k, v);
      }
      node.append(...children.flat());
      return node;
    });
  }, { context });
  await app.link(() => {}); await app.evaluate();
  const mod = new vm.SourceTextModule(await readFile(new URL('../static/views/compare.js', import.meta.url), 'utf8'), { context });
  await linkView(mod, app, context, 'compare'); await mod.evaluate();

  const calls = [];
  const api = { get(path, options) { return new Promise((resolve, reject) => calls.push({ path, options, resolve, reject })); } };
  const handlers = new Map();
  const stream = {
    on(name, fn) { if (!handlers.has(name)) handlers.set(name, new Set()); handlers.get(name).add(fn); return () => handlers.get(name).delete(fn); },
    emit(name, payload) { for (const fn of [...(handlers.get(name) ?? [])]) fn(payload); },
    count() { return [...handlers.values()].reduce((sum, set) => sum + set.size, 0); },
  };
  const listeners = new Set();
  const activated = [];
  let refreshes = 0;
  const stacks = {
    active: () => active,
    entries: () => Object.entries(states).map(([name, state]) => ({
      name, state, notice: NOTICES[state] ? { name, href: `#/s/${name}/overview`, ...NOTICES[state] } : null,
    })),
    async refresh() { refreshes += 1; },
    async activate(name) { activated.push(name); if (activateError) throw await activateError; },
    onChange(fn) { listeners.add(fn); return () => listeners.delete(fn); },
  };
  const container = document.createElement('div'); document.append(container);
  const mounted = mod.namespace.mount(container, { api, stream, stacks });
  const field = id => container.querySelector(`#${id}`);
  const notify = async (next = {}, ok = true) => { Object.assign(states, next); for (const fn of listeners) fn(ok); await flush(); };
  const answer = async (call, doc) => { call.resolve(doc); await flush(); };
  const tables = () => container.querySelectorAll('.table-wrap').filter(w => !w.hidden).map(w => ({
    caption: w.querySelector('caption').textContent,
    label: w.getAttribute('aria-label'),
    head: w.querySelector('thead').querySelectorAll('th').map(c => c.textContent),
    rows: w.querySelector('tbody').querySelectorAll('tr').map(tr => tr.children.map(c => c.textContent)),
  }));
  return {
    document, container, calls, mounted, stream, activated, listeners, field, notify, answer, tables,
    refreshes: () => refreshes,
    status: () => container.querySelector('.compare-status').textContent,
    results: () => container.querySelector('.compare-results'),
    async pick(id, value) { field(id).value = value; field(id).dispatch('change'); await flush(); },
  };
}

const comparison = (extra = {}) => ({
  project: 'shop', stackA: 'dev', stackB: 'prod', basis: 'projected', currency: 'USD',
  totalADisplay: '$50.00', totalBDisplay: '$160.00', gapDisplay: '+$110.00', ratioDisplay: '3.20x',
  pairedTotal: 2,
  // Deliberately not in numeric order: the view must keep the server's order.
  paired: [
    { key: 'urn:pulumi:::shop::aws:ec2/instance:Instance::<b>web</b>', costA: 1, costB: 2, delta: 1, costADisplay: '$10.00', costBDisplay: '$40.00', deltaDisplay: '+$30.00', shareDisplay: '23.1%', cumulativeShareDisplay: '23.1%' },
    { key: 'urn:pulumi:::shop::aws:ec2/instance:Instance::worker', costA: 9, costB: 99, delta: 90, costADisplay: '$10.00', costBDisplay: '$10.00', deltaDisplay: '$0.00', shareDisplay: '0.0%', cumulativeShareDisplay: '23.1%' },
  ],
  onlyInA: [{ key: 'k::debug', costDisplay: '$10.00' }],
  onlyInB: [{ key: 'k::standby', costDisplay: '$40.00' }, { key: 'k::dr', costDisplay: '$10.00' }],
  unpricedTotal: 3,
  unpriced: [
    { key: 'k::x', side: 'a', reason: 'Declined by aws-public' },
    { key: 'k::y', side: 'b' },
    { key: 'k::z', side: 'both', reason: 'no price' },
  ],
  ...extra,
});

test('a full comparison shows the server text in the server order', async () => {
  const t = await setup();
  assert.equal(t.calls.length, 0, 'the stack states are not known yet');
  assert.equal(t.refreshes(), 1);
  await t.notify();
  assert.deepEqual(t.calls.map(c => c.path), ['/api/stacks/compare?a=dev&b=prod']);
  assert.equal(t.calls[0].options.root, true, 'the route exists on the root only');
  await t.answer(t.calls[0], comparison());

  assert.equal(t.results().hidden, false);
  assert.equal(t.status(), 'Compared dev with prod.');
  assert.deepEqual(t.container.querySelector('.totals-bar').querySelectorAll('p').slice(0, 4).map(p => p.textContent),
    ['dev: $50.00', 'prod: $160.00', 'Gap (prod − dev): +$110.00', 'Ratio (prod ÷ dev): 3.20x']);
  assert.deepEqual(t.tables().map(({ caption, rows }) => [caption, rows]), [
    ['In both stacks, largest difference first (2)', [
      ['urn:pulumi:::shop::aws:ec2/instance:Instance::<b>web</b>', '$10.00', '$40.00', '+$30.00', '23.1%', '23.1%'],
      ['urn:pulumi:::shop::aws:ec2/instance:Instance::worker', '$10.00', '$10.00', '$0.00', '0.0%', '23.1%'],
    ]],
    ['Only in dev (1)', [['k::debug', '$10.00']]],
    ['Only in prod (2)', [['k::standby', '$40.00'], ['k::dr', '$10.00']]],
    ['Without a price, not in the totals (3)', [
      ['k::x', 'dev', 'Declined by aws-public'], ['k::y', 'prod', 'No reason given'], ['k::z', 'Both stacks', 'no price'],
    ]],
  ]);
  assert.deepEqual(t.tables()[0].head, ['Resource', 'dev', 'prod', 'Difference', 'Share', 'Running share']);
  assert.equal(t.container.querySelector('b'), null, 'names are text, never markup');
  assert.ok(t.tables().every(table => table.label), 'each scrolling table has a name');
});

test('lists with no entries are not shown', async () => {
  const t = await setup();
  await t.notify();
  await t.answer(t.calls[0], comparison({ paired: [], pairedTotal: 0, onlyInA: [], unpriced: [], unpricedTotal: 0 }));
  assert.deepEqual(t.tables().map(table => table.caption), ['Only in prod (2)']);
});

test('withheld totals show the note in place of the totals', async () => {
  const t = await setup();
  await t.notify();
  await t.answer(t.calls[0], comparison({
    totalsWithheld: true, note: 'totals withheld', currency: '',
    totalADisplay: undefined, totalBDisplay: undefined, gapDisplay: undefined, ratioDisplay: undefined,
  }));
  assert.equal(t.container.querySelector('.totals-bar').textContent, 'totals withheld');
  assert.equal(t.tables().length, 4, 'the resource lists stay');
});

test('an unloaded stack is loaded on request and compared without a reload', async () => {
  const t = await setup({ states: { dev: 'ready', prod: 'idle' } });
  await t.notify();
  assert.equal(t.calls.length, 0);
  assert.equal(t.activated.length, 0, 'opening the view starts nothing');
  assert.match(t.status(), /prod isn't loaded\./);
  const load = t.container.querySelector('.compare-status').querySelector('button');
  assert.equal(load.textContent, 'Load prod');
  load.focus();
  load.dispatch('click'); await flush();
  assert.deepEqual(t.activated, ['prod']);

  await t.notify({ prod: 'loading' });
  assert.equal(t.status(), 'prod is loading…');
  assert.equal(t.document.activeElement?.tagName, 'h2', 'focus moves off the removed button');
  const line = t.container.querySelector('.compare-status').children[0];
  await t.notify();
  assert.equal(t.container.querySelector('.compare-status').children[0], line, 'a repeated state is not announced again');

  await t.notify({ prod: 'ready' });
  assert.equal(t.calls.length, 1);
  await t.answer(t.calls[0], comparison());
  assert.equal(t.results().hidden, false);
  await t.notify();
  assert.equal(t.calls.length, 1, 'a repeated ready state does not compare again');
});

test('loading one of two idle stacks keeps focus on the other Load button', async () => {
  const t = await setup({ states: { dev: 'ready', prod: 'idle', qa: 'idle' }, active: 'prod' });
  await t.pick('compare-a', 'qa');
  await t.pick('compare-b', 'prod');
  await t.notify();
  const [first] = t.container.querySelector('.compare-status').querySelectorAll('button');
  assert.equal(first.textContent, 'Load qa');
  first.focus();
  await t.notify({ qa: 'loading' });
  assert.equal(t.document.activeElement?.textContent, 'Load prod');
});

test('a load request that fails says so and keeps the button', async () => {
  const t = await setup({ states: { dev: 'ready', prod: 'idle' }, activateError: apiError(0, 'network', 'server unreachable') });
  await t.notify();
  t.container.querySelector('.compare-status').querySelector('button').dispatch('click'); await flush();
  const banner = t.container.querySelector('.error-banner');
  assert.equal(banner.hidden, false);
  assert.equal(banner.textContent, 'server unreachable');
  assert.ok(t.container.querySelector('.compare-status').querySelector('button'));
});

test('a load request that fails after another stack was picked says nothing', async () => {
  let fail;
  const t = await setup({ states: { dev: 'ready', prod: 'idle', qa: 'ready' }, activateError: new Promise((resolve) => { fail = resolve; }) });
  await t.notify();
  t.container.querySelector('.compare-status').querySelector('button').dispatch('click');
  await t.pick('compare-b', 'qa');
  await t.answer(t.calls[0], comparison({ stackB: 'qa' }));
  fail(apiError(0, 'network', 'server unreachable')); await flush();
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
});

test('a stack list that cannot be read is not shown as unloaded stacks', async () => {
  const t = await setup({ states: { dev: 'idle', prod: 'idle' } });
  await t.notify({}, false);
  assert.equal(t.status(), 'Unable to read the state of the stacks. Try again');
  t.container.querySelector('.compare-status').querySelector('button').dispatch('click'); await flush();
  assert.equal(t.refreshes(), 2);
  await t.notify({ dev: 'ready', prod: 'ready' });
  assert.equal(t.calls.length, 1);
  await t.answer(t.calls[0], comparison());
  await t.notify({}, false);
  assert.equal(t.status(), 'Compared dev with prod.', 'states already read stay in use');
});

test('locked and failed stacks link to their Overview', async () => {
  const t = await setup({ states: { vault: 'locked', bad: 'failed' } });
  await t.notify();
  assert.equal(t.status(), 'vault needs a passphrase. Open Overview to unlock it.bad failed to load. Open Overview for details.');
  assert.deepEqual(t.container.querySelectorAll('a').map(a => a.attrs.href), ['#/s/vault/overview', '#/s/bad/overview']);
  assert.equal(t.calls.length, 0);
});

test('the open stack comes first, and picking the other stack swaps the two', async () => {
  const t = await setup({ states: { dev: 'ready', prod: 'ready', qa: 'ready' }, active: 'prod' });
  await t.notify();
  assert.equal(t.calls[0].path, '/api/stacks/compare?a=prod&b=dev');
  await t.answer(t.calls[0], comparison({ stackA: 'prod', stackB: 'dev' }));
  await t.pick('compare-b', 'prod');
  assert.equal(t.calls[1].path, '/api/stacks/compare?a=dev&b=prod');
  assert.equal(t.field('compare-a').value, 'dev');
  assert.equal(t.results().hidden, true, 'the previous pair is not shown under the new names');
  await t.pick('compare-b', 'qa');
  assert.equal(t.status(), 'Comparing dev with qa…', 'the status names the new pair while it loads');
  assert.equal(t.calls[1].options.signal.aborted, true);
  await t.answer(t.calls[1], comparison());
  assert.equal(t.results().hidden, true, 'a superseded answer is dropped');
  await t.answer(t.calls[2], comparison({ stackB: 'qa' }));
  assert.equal(t.status(), 'Compared dev with qa.');
});

test('a stack that stops being ready mid-request shows its state', async () => {
  const t = await setup();
  await t.notify();
  t.calls[0].reject(apiError(503, 'not_ready', 'stack "prod" is not ready (locked)')); await flush();
  assert.equal(t.refreshes(), 2, 'the states are read again');
  await t.notify({ prod: 'locked' });
  assert.equal(t.status(), 'prod needs a passphrase. Open Overview to unlock it.');
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
});

test('a failed comparison can be tried again', async () => {
  const t = await setup();
  await t.notify();
  t.calls[0].reject(apiError(500, 'internal_error', 'failed to compare stacks')); await flush();
  assert.equal(t.container.querySelector('.error-banner').textContent, 'failed to compare stacks');
  await t.notify();
  assert.equal(t.calls.length, 1, 'no retry loop');
  t.container.querySelector('.compare-status').querySelector('button').dispatch('click'); await flush();
  assert.equal(t.calls.length, 2);
  await t.answer(t.calls[1], comparison());
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
});

test('new data for the open stack compares again in place, and unmount releases everything', async () => {
  const t = await setup({ states: { dev: 'ready', prod: 'ready', qa: 'ready' } });
  await t.notify();
  await t.answer(t.calls[0], comparison());
  const wrap = t.container.querySelector('.table-wrap');
  t.stream.emit('snapshot', { ready: false });
  assert.equal(t.calls.length, 1);
  t.stream.emit('ready', {}); await flush();
  assert.equal(t.calls.length, 2);
  assert.equal(t.results().hidden, false, 'the current result stays while the new one loads');
  await t.answer(t.calls[1], comparison());
  assert.equal(t.container.querySelector('.table-wrap'), wrap, 'the scrolled table keeps its place');
  t.stream.emit('snapshot', { ready: true }); await flush();
  assert.equal(t.calls.length, 3, 'a reconnected stream can bring new data');
  await t.answer(t.calls[2], comparison());
  await t.pick('compare-a', 'qa');
  const before = t.calls.length;
  t.stream.emit('ready', {}); await flush();
  assert.equal(t.calls.length, before, 'the open stack is not one of the two');
  t.mounted.unmount();
  assert.equal(t.calls.at(-1).options.signal.aborted, true);
  assert.equal(t.stream.count(), 0);
  assert.equal(t.listeners.size, 0);
});
