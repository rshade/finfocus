import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkApp, linkView } from './view_linker.mjs';

// A small DOM boundary double keeps these tests dependency-free. Browser
// integration tests cover native dialog focus trapping and CSS rendering.
class Node {
  constructor(tag, document) {
    this.tagName = tag; this.document = document; this.children = [];
    this.attrs = {}; this.dataset = {}; this.listeners = new Map();
    this.hidden = false; this.disabled = false; this.value = ''; this.open = false;
    this.classList = { add: (name) => { this.className = `${this.className ?? ''} ${name}`; }, contains: (name) => this.className?.split(' ').includes(name) };
  }
  // A browser drops focus to the page when the focused control is disabled.
  get disabled() { return this.isDisabled ?? false; }
  set disabled(value) {
    this.isDisabled = Boolean(value);
    if (this.isDisabled && this.document?.activeElement === this) this.document.activeElement = null;
  }
  // It does the same when the focused element or an ancestor is hidden.
  get hidden() { return this.isHidden ?? false; }
  set hidden(value) {
    this.isHidden = Boolean(value);
    if (!this.isHidden) return;
    for (let node = this.document?.activeElement; node; node = node.parent) if (node === this) { this.document.activeElement = null; return; }
  }
  set textContent(value) { this.text = String(value); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map((child) => typeof child === 'string' ? child : child.textContent).join(''); }
  setAttribute(name, value) {
    this.attrs[name] = String(value);
    if (name === 'class') this.className = String(value);
    if (name === 'id') this.id = String(value);
  }
  removeAttribute(name) { delete this.attrs[name]; }
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent = this; this.children.push(child); } }
  replaceChildren(...children) { for (const child of this.children) if (typeof child !== 'string') child.parent = null; this.text = ''; this.children = []; this.append(...children); }
  replaceWith(node) { const index = this.parent.children.indexOf(this); this.parent.children[index] = node; node.parent = this.parent; this.parent = null; }
  addEventListener(name, fn) { if (!this.listeners.has(name)) this.listeners.set(name, new Set()); this.listeners.get(name).add(fn); }
  removeEventListener(name, fn) { this.listeners.get(name)?.delete(fn); }
  dispatch(name, options = {}) { for (const fn of this.listeners.get(name) ?? []) fn({ target: this, preventDefault() {}, ...options }); }
  get isConnected() { return this === this.document || Boolean(this.parent?.isConnected); }
  get isVisible() { for (let node = this; node; node = node.parent) { if (node.hidden) return false; } return true; }
  focus() {
    if (this.isConnected && this.isVisible && this.document.activeElement !== this) {
      this.document.activeElement = this;
      this.document.dispatch('focusin', { target: this });
    }
  }
  closest(tag) { return this.tagName === tag ? this : this.parent?.closest(tag); }
  showModal() { this.open = true; }
  close() { this.open = false; this.dispatch('close'); }
  querySelector(selector) { return this.querySelectorAll(selector)[0] ?? null; }
  querySelectorAll(selector) {
    const matches = (node) => selector.startsWith('.') ? node.className?.split(' ').includes(selector.slice(1))
      : selector.startsWith('#') ? node.id === selector.slice(1)
      : selector === 'dialog[open]' ? node.tagName === 'dialog' && node.open
      : selector.startsWith('tr[data-urn=') ? node.tagName === 'tr' && node.dataset.urn === selector.match(/"(.*)"/)[1]
      : node.tagName === selector;
    return this.children.filter((child) => typeof child !== 'string').flatMap((child) => [...(matches(child) ? [child] : []), ...child.querySelectorAll(selector)]);
  }
}
function deferred() { let resolve, reject; const promise = new Promise((yes, no) => { resolve = yes; reject = no; }); return { promise, resolve, reject }; }
const flush = () => new Promise((resolve) => setImmediate(resolve));
async function setup({ routeModules = {}, ctxExtra = {}, fetchImpl, basePrefix } = {}) {
  const document = new Node('document'); document.document = document;
  document.createElement = (tag) => {
    const node = new Node(tag, document);
    if (tag === 'a') {
      node.click = () => { downloads.push({ href: node.attrs.href, download: node.attrs.download }); };
      node.remove = () => { if (node.parent) node.parent.children = node.parent.children.filter((c) => c !== node); node.parent = null; };
    }
    return node;
  };
  const body = document.createElement('body');
  const view = document.createElement('div'); view.id = 'view';
  const status = document.createElement('span'); status.id = 'connection-status';
  const main = document.createElement('main'); main.id = 'main'; main.append(view);
  const announcer = document.createElement('div'); announcer.id = 'view-announcer';
  body.append(main, status, announcer);
  document.body = body;
  document.append(body);
  document.getElementById = (id) => document.querySelector(`#${id}`);
  if (basePrefix !== undefined) {
    const origQuerySelector = document.querySelector.bind(document);
    document.querySelector = (selector) => (selector === 'meta[name="finfocus-base"]' ? { content: basePrefix } : origQuerySelector(selector));
  }
  const window = new Node('window', document);
  const location = { hash: '#/overview' };
  const history = { replaceState(_state, _title, hash) { location.hash = hash; } };
  const downloads = [];
  const fetches = [];
  let blobSeq = 0;
  const revokedUrls = [];
  const fakeURL = {
    createObjectURL: () => `blob:test/${++blobSeq}`,
    revokeObjectURL: (url) => revokedUrls.push(url),
  };
  class EventSource {
    static CONNECTING = 0;
    static all = [];
    constructor() { this.listeners = new Map(); EventSource.all.push(this); }
    addEventListener(name, fn) { this.listeners.set(name, fn); }
    close() { this.closed = true; }
  }
  let timerId = 0; const timers = new Map();
  const defaultFetch = async (url, init) => {
    fetches.push({ url, init });
    return { ok: true, text: async () => '{"rows":[],"page":1,"totalPages":1}' };
  };
  const context = vm.createContext({ document, window, location, history, console, EventSource,
    MessageEvent: class {}, AbortController, Date, CSS: { escape: (value) => value },
    URL: fakeURL, URLSearchParams,
    setTimeout: (fn) => { const id = ++timerId; timers.set(id, fn); return id; }, clearTimeout: (id) => timers.delete(id),
    setInterval: (fn) => { const id = ++timerId; timers.set(id, fn); return id; }, clearInterval: (id) => timers.delete(id),
    fetch: fetchImpl ? (url, init) => { fetches.push({ url, init }); return fetchImpl(url, init); } : defaultFetch,
  });
  const app = new vm.SourceTextModule(await readFile(new URL('../static/app.js', import.meta.url), 'utf8'), {
    context,
    importModuleDynamically: async (name) => {
      const result = routeModules[name];
      if (result) return typeof result === 'function' ? await result(context) : await result;
      const mod = new vm.SyntheticModule(['mount'], function () { this.setExport('mount', () => {}); }, { context });
      await mod.link(() => {}); await mod.evaluate(); return mod;
    },
  });
  await linkApp(app, context); await app.evaluate(); await flush();
  const overview = new vm.SourceTextModule(await readFile(new URL('../static/views/overview.js', import.meta.url), 'utf8'), { context });
  await linkView(overview, app, context, 'overview'); await overview.evaluate();
  const stream = new app.namespace.OverviewStream();
  const calls = [];
  const api = {
    post(path, body, options) { const pending = deferred(); calls.push({ path, body, options, ...pending }); return pending.promise; },
    get(path, options) { const pending = deferred(); calls.push({ path, options, ...pending }); return pending.promise; },
    download: app.namespace.api.download,
  };
  const container = document.createElement('div'); body.append(container);
  const mounted = overview.namespace.mount(container, { stream, api, ...ctxExtra });
  return { document, container, stream, calls, mounted, timers, app, context, location, window, view, downloads, fetches, revokedUrls };
}
const row = (urn, extra = {}) => ({ urn, type: 'aws:ec2:Instance', resourceDisplay: urn,
  statusDisplay: 'active', actualDisplay: '$12.34', projectedDisplay: '$25.00',
  deltaDisplay: '+$12.66', driftDisplay: '2.0%', recsDisplay: '1', ...extra });
const page = (rows, extra = {}) => ({ rows, page: 1, totalPages: 1, ...extra });

test('a remounted overview recovers ready state from cached stream events', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [row('alpha')], ready: false });
  t.stream.emit('ready', { totals: {} });
  t.mounted.unmount();
  const restored = t.document.createElement('div'); t.document.append(restored);
  const instance = (await importOverview(t)).mount(restored, { stream: t.stream, api: { post: async () => page([row('alpha')]), get: async () => null } });
  await flush();
  assert.equal(restored.querySelector('.phase-checklist').hidden, true);
  instance.unmount();
});
async function importOverview(t) {
  const mod = new vm.SourceTextModule(await readFile(new URL('../static/views/overview.js', import.meta.url), 'utf8'), { context: t.context });
  await linkView(mod, t.app, t.context, 'overview'); await mod.evaluate(); return mod.namespace;
}

test('an older query cannot overwrite the page after sorting', async () => {
  const t = await setup();
  const first = t.calls.find((call) => call.path.endsWith('/query'));
  t.container.querySelector('.sort-button').dispatch('click');
  const second = t.calls.filter((call) => call.path.endsWith('/query')).at(-1);
  second.resolve(page([row('newest')])); await flush();
  first.resolve(page([row('stale')])); await flush();
  assert.equal(t.container.querySelector('.resource-link').textContent, 'newest');
  t.mounted.unmount();
});

test('late detail replies keep the most recently selected resource focused', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha'), row('beta')])); await flush();
  const buttons = t.container.querySelectorAll('.resource-link');
  buttons[0].focus(); buttons[0].dispatch('click');
  const alpha = t.calls.at(-1);
  buttons[1].focus(); buttons[1].dispatch('click');
  const beta = t.calls.at(-1);
  beta.resolve(row('beta', { displayName: 'Beta' })); await flush();
  alpha.resolve(row('alpha', { displayName: 'Alpha' })); await flush();
  assert.equal(t.container.querySelector('.detail-panel').querySelector('h3').textContent, 'Beta');
  t.container.querySelector('.detail-close').dispatch('click');
  assert.ok(t.document.activeElement === buttons[1], 'focus is on the second button');
  t.mounted.unmount();
});

test('cluster expansion carries the current filter sort and page', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('cluster', { childUrns: ['child'] })], { page: 3, totalPages: 4 })); await flush();
  t.container.querySelector('.cluster-toggle').dispatch('click');
  const call = t.calls.at(-1);
  assert.equal(call.path, '/api/overview/cluster/toggle');
  assert.equal(call.body.page, 3);
  assert.equal(call.body.sort, 'cost');
  assert.equal(call.body.filter, '');
  t.mounted.unmount();
});

test('canceling a passphrase prompt erases its value', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'secret-stack' });
  const input = t.container.querySelector('#passphrase-input'); input.value = 'not-for-storage';
  t.container.querySelector('.dialog-cancel').dispatch('click');
  assert.equal(input.value, '');
  t.mounted.unmount();
});

test('a late close event does not clear the retry prompt after it reopened', async () => {
  const t = await setup();
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  const dialog = t.container.querySelector('.passphrase-dialog');
  const input = t.container.querySelector('#passphrase-input');
  input.value = 'wrong';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  const unlock = t.calls.at(-1);
  unlock.resolve(null); await flush();
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  input.value = 'correct';
  assert.equal(dialog.open, true);
  dialog.dispatch('close');
  assert.equal(input.value, 'correct');
  t.mounted.unmount();
});

test('a spot row shows the server-formatted SPOT tag and other rows show none', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha', { spotDisplay: 'SPOT · risk 0.12 · -62% vs on-demand' }), row('beta')])); await flush();
  const badges = t.container.querySelectorAll('.spot-badge');
  assert.equal(badges.length, 1);
  assert.equal(badges[0].textContent, 'SPOT · risk 0.12 · -62% vs on-demand');
  assert.equal(t.container.querySelector('tr[data-urn="alpha"]').querySelectorAll('.spot-badge').length, 1);
  assert.equal(t.container.querySelector('tr[data-urn="beta"]').querySelectorAll('.spot-badge').length, 0);
  t.mounted.unmount();
});

test('the detail panel shows the SPOT tag for a spot row', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve(row('alpha', { displayName: 'Alpha', spotDisplay: 'SPOT · risk unknown · spot savings unavailable' })); await flush();
  const badge = t.container.querySelector('.detail-panel').querySelector('.spot-badge');
  assert.equal(badge.textContent, 'SPOT · risk unknown · spot savings unavailable');
  t.mounted.unmount();
});

test('a billed row shows the server basis tag and a list row shows none', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha', { basisTag: 'billed' }), row('beta')])); await flush();
  assert.equal(t.container.querySelector('tr[data-urn="alpha"]').querySelectorAll('.basis-tag').length, 1);
  assert.equal(t.container.querySelector('tr[data-urn="alpha"]').querySelector('.basis-tag').textContent, 'billed');
  assert.equal(t.container.querySelector('tr[data-urn="beta"]').querySelectorAll('.basis-tag').length, 0);
  t.mounted.unmount();
});

test('the detail panel shows the server basis label and note', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve(row('alpha', {
    displayName: 'Alpha',
    basisDisplay: 'billed · 2026-11-30 to 2026-12-13 (14 days)',
    basisNote: 'Billed under commitment ri-1; the rate may change when it ends.',
  })); await flush();
  const list = t.container.querySelector('.detail-panel').querySelector('.detail-list');
  const terms = list.querySelectorAll('dt').map((dt) => dt.textContent);
  assert.ok(terms.includes('Basis'), 'Basis term is listed');
  assert.ok(terms.includes('Basis note'), 'Basis note term is listed');
  assert.match(list.textContent, /billed · 2026-11-30 to 2026-12-13 \(14 days\)/);
  assert.match(list.textContent, /Billed under commitment ri-1/);
  t.mounted.unmount();
});

test('an update with no server delta shows the unstyled server placeholder, not its new price', async () => {
  const t = await setup();
  t.calls[0].resolve(page([
    row('upd-no-base', { statusDisplay: 'updating', projectedDisplay: '$99.00', deltaDisplay: '-' }),
    row('upd-priced', { statusDisplay: 'updating', projectedDisplay: '$99.00', deltaDisplay: '+$9.00' }),
    row('upd-cheaper', { statusDisplay: 'updating', projectedDisplay: '$81.00', deltaDisplay: '-$9.00' }),
  ], { totals: { totalDeltaDisplay: '+$9.00' } })); await flush();
  const cell = (urn) => t.container.querySelector(`tr[data-urn="${urn}"]`).querySelectorAll('td')[5];
  assert.equal(cell('upd-no-base').textContent, '-');
  assert.equal(cell('upd-no-base').className, 'col-num');
  assert.equal(cell('upd-priced').textContent, '+$9.00');
  assert.equal(cell('upd-priced').className, 'col-num delta-up');
  assert.equal(cell('upd-cheaper').className, 'col-num delta-down');
  assert.deepEqual(t.container.querySelectorAll('.totals-item').map((node) => node.textContent), ['Delta: +$9.00']);
  t.mounted.unmount();
});

test('server-formatted totals render verbatim without browser currency formatting', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha')], { totals: { totalActual: 12.345, totalActualDisplay: '$12.35', totalProjectedDisplay: '$25.00', totalDeltaDisplay: '+$12.65', totalSavingsDisplay: '$2.00', currency: 'USD' } }));
  await flush();
  assert.deepEqual(t.container.querySelectorAll('.totals-value').map((node) => node.textContent), ['$12.35', '$25.00', '+$12.65', '$2.00']);
  t.mounted.unmount();
});

test('totals notes render verbatim after the totals', async () => {
  const t = await setup();
  const notes = ['Actual MTD: 1 of 3 resources priced', 'Projected: 2 of 3 resources priced'];
  t.calls[0].resolve(page([row('alpha')], { totals: { totalActualDisplay: 'n/a', totalProjectedDisplay: '$25.00', notes, currency: 'USD' } }));
  await flush();
  assert.deepEqual(t.container.querySelectorAll('.totals-value').map((node) => node.textContent), ['n/a', '$25.00']);
  assert.deepEqual(t.container.querySelectorAll('.totals-note').map((node) => node.textContent), notes);
  t.mounted.unmount();
});

test('spot exposure renders the server-built display text', async () => {
  const t = await setup();
  const display = '30.00 USD (30.0% of 100.00 USD), weighted risk 0.18';
  t.calls[0].resolve(page([row('alpha')], { totals: { totalProjectedDisplay: '$100.00', spot: { display }, currency: 'USD' } }));
  await flush();
  assert.deepEqual(t.container.querySelectorAll('.totals-value').map((node) => node.textContent), ['$100.00', display]);
  t.mounted.unmount();
});

test('a slower previous hash route cannot replace the current view', async () => {
  const pending = deferred();
  const route = (label, delay) => async (context) => {
    if (delay) await delay;
    const mod = new vm.SyntheticModule(['mount'], function () {
      this.setExport('mount', (container) => { container.textContent = label; });
    }, { context });
    await mod.link(() => {}); await mod.evaluate(); return mod;
  };
  const t = await setup({ routeModules: {
    './views/overview.js': route('Overview', pending.promise),
    './views/cost.js': route('Actual cost'),
  } });
  t.location.hash = '#/cost'; t.window.dispatch('hashchange'); await flush();
  assert.equal(t.view.textContent, 'Actual cost');
  pending.resolve(); await flush();
  assert.equal(t.view.textContent, 'Actual cost');
  t.mounted.unmount();
});

test('a fast rejected passphrase does not close the newly requested retry prompt', async () => {
  const t = await setup();
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'wrong';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  const unlock = t.calls.at(-1);
  t.stream.emit('error', { message: 'Wrong passphrase', phase: 1 });
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  unlock.resolve(null); await flush();
  assert.equal(t.container.querySelector('.passphrase-dialog').open, true);
  assert.equal(t.container.querySelector('.dialog-error').hidden, false);
  t.mounted.unmount();
});

test('new SSE rows request a server page before ready', async () => {
  const t = await setup(); t.calls[0].resolve(page([])); await flush();
  t.stream.emit('row', row('progressive'));
  for (const callback of [...t.timers.values()]) callback();
  const query = t.calls.at(-1); query.resolve(page([row('progressive')])); await flush();
  assert.equal(t.container.querySelector('.resource-link').textContent, 'progressive');
  t.mounted.unmount();
});

test('a calculated actual note comes from the server display', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('web', { warnings: ['calc'] })])); await flush();
  const cells = t.container.querySelector('tbody').querySelectorAll('td');
  assert.equal(cells[8].textContent, 'calc');
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('web', { displayName: 'web', warnings: ['calc'] }),
    display: {
      billedCostDisplay: '$2.75',
      calculatedCostDisplay: '$0.52',
      billedThrough: '2026-12-14',
      calculatedNote: 'Billed through 2026-12-14; the rest is calculated, not a bill.',
    },
  });
  await flush();
  assert.equal(t.container.querySelector('.detail-warnings').querySelector('li').textContent, 'calc');
  assert.equal(t.container.textContent.includes('Billed through 2026-12-14; the rest is calculated, not a bill.'), true);
  assert.equal(t.container.textContent.includes('$2.75'), true);
  assert.equal(t.container.textContent.includes('$0.52'), true);
  t.mounted.unmount();
});

test('an estimate warning is shown in the table and the detail panel', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('web', { warnings: ['estimate'] })])); await flush();
  const cells = t.container.querySelector('tbody').querySelectorAll('td');
  assert.equal(cells[8].textContent, 'estimate');
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve(row('web', { displayName: 'web', warnings: ['estimate'] })); await flush();
  assert.equal(t.container.querySelector('.detail-warnings').querySelector('li').textContent, 'estimate');
  t.mounted.unmount();
});

test('all nine cells use server values and payload markup stays text', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('unsafe', { resourceDisplay: '<img src=x onerror=alert(1)>', warnings: ['<script>bad</script>'] })])); await flush();
  const cells = t.container.querySelector('tbody').querySelectorAll('td');
  assert.deepEqual(cells.map((node) => node.textContent), ['<img src=x onerror=alert(1)>', 'aws:ec2:Instance', 'active', '$12.34', '$25.00', '+$12.66', '2.0%', '1', '<script>bad</script>']);
  assert.equal(t.container.querySelectorAll('img').length, 0);
  t.mounted.unmount();
});

test('unmount clears preview and filter timers and stream subscriptions', async () => {
  const t = await setup(); t.stream.emit('preview', { status: 'running', elapsedMs: 2400 });
  t.container.querySelector('.filter-input').dispatch('input');
  t.mounted.unmount();
  assert.equal(t.timers.size, 0);
  const before = t.container.textContent;
  t.stream.emit('phase', { phase: 2, name: 'Should not render', status: 'active' });
  assert.equal(t.container.textContent, before);
});

test('light and dark palettes provide AA text and control contrast', async () => {
  const css = await readFile(new URL('../static/styles.css', import.meta.url), 'utf8');
  const palettes = [...css.matchAll(/:root\s*\{([^}]+)\}/g)].map((match) => Object.fromEntries([...match[1].matchAll(/--([\w-]+):\s*(#[\da-f]{6})/gi)].map((value) => [value[1], value[2]])));
  const luminance = (hex) => {
    const values = hex.slice(1).match(/../g).map((pair) => parseInt(pair, 16) / 255).map((v) => v <= 0.04045 ? v / 12.92 : ((v + 0.055) / 1.055) ** 2.4);
    return values[0] * 0.2126 + values[1] * 0.7152 + values[2] * 0.0722;
  };
  const contrast = (a, b) => (Math.max(luminance(a), luminance(b)) + 0.05) / (Math.min(luminance(a), luminance(b)) + 0.05);
  for (const [index, colors] of palettes.entries()) {
    for (const foreground of ['fg', 'fg-muted', 'link', 'error', 'warn', 'ok', 'delta-up', 'delta-down']) {
      for (const background of ['bg', 'bg-subtle', 'row-alt', 'row-hover']) {
        assert.ok(contrast(colors[foreground], colors[background]) >= 4.5, `theme ${index}: ${foreground}/${background}`);
      }
    }
    for (const background of ['bg', 'bg-subtle', 'bg-inset']) assert.ok(contrast(colors.border, colors[background]) >= 3, `theme ${index}: control border/${background}`);
    for (const background of ['bg', 'bg-subtle']) assert.ok(contrast(colors['focus-ring'], colors[background]) >= 3, `theme ${index}: focus-ring/${background}`);
    assert.ok(contrast(colors['accent-fg'], colors.accent) >= 4.5, `theme ${index}: accent text`);
    assert.ok(contrast(colors['accent-fg'], colors['accent-hover']) >= 4.5, `theme ${index}: accent hover text`);
    assert.ok(contrast(colors.spot, colors['spot-bg']) >= 4.5, `theme ${index}: spot badge`);
    assert.ok(contrast(colors.error, colors['error-bg']) >= 4.5, `theme ${index}: error banner`);
    assert.ok(contrast(colors.warn, colors['warn-bg']) >= 4.5, `theme ${index}: warn banner`);
  }
});

test('a previous asynchronous mount cannot write into a newer route', async () => {
  const pending = deferred();
  const route = (label, delay) => async (context) => {
    const mod = new vm.SyntheticModule(['mount'], function () {
      this.setExport('mount', async (container) => { if (delay) await delay; container.textContent = label; });
    }, { context });
    await mod.link(() => {}); await mod.evaluate(); return mod;
  };
  const t = await setup({ routeModules: {
    './views/overview.js': route('Slow Overview', pending.promise),
    './views/cost.js': route('Actual cost'),
  } });
  t.location.hash = '#/cost'; t.window.dispatch('hashchange'); await flush();
  pending.resolve(); await flush();
  assert.equal(t.view.textContent, 'Actual cost');
  t.mounted.unmount();
});

test('preview-only source warning survives ready, remount, and reconnect', async () => {
  const t = await setup();
  const warning = 'Stack state unavailable (backend_unreachable); 4 unchanged resources omitted.';
  t.stream.emit('run_status', { stateOnly: false, sourceWarning: warning });
  t.stream.emit('ready', { totals: {} });
  await flush();
  assert.equal(t.container.querySelector('.source-warning').textContent, warning);
  assert.equal(t.container.querySelector('.source-warning').hidden, false);
  assert.equal(t.container.querySelector('.preview-button').disabled, true);
  t.mounted.unmount();
  const restored = t.document.createElement('div'); t.document.append(restored);
  const remounted = (await importOverview(t)).mount(restored, {
    stream: t.stream, api: { post: async () => page([]), get: async () => null },
  });
  await flush();
  assert.equal(restored.querySelector('.source-warning').textContent, warning);
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, stateOnly: false, sourceWarning: warning });
  await flush();
  assert.equal(restored.querySelector('.source-warning').hidden, false);
  remounted.unmount();
});

test('expansion notes survive ready and reconnect', async () => {
  const t = await setup();
  const note = 'live cluster expansion skipped for eks: several usage sources can serve run-rate usage (a, b)';
  t.stream.emit('expansion', { rows: [], notes: [note] });
  t.stream.emit('ready', { totals: {} });
  await flush();
  const shown = t.container.querySelector('.expansion-notes');
  assert.equal(shown.hidden, false);
  assert.equal(shown.textContent, `† ${note}`);
  assert.equal(t.container.querySelector('.progress-line').hidden, true);
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, expansionNotes: [note] });
  await flush();
  assert.equal(t.container.querySelector('.expansion-notes').textContent, `† ${note}`);
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true });
  await flush();
  assert.equal(t.container.querySelector('.expansion-notes').hidden, true);
  t.mounted.unmount();
});

test('snapshot displays a pending passphrase prompt and progress on initial mount', async () => {
  const t = await setup(); t.mounted.unmount();
  t.stream.emit('snapshot', { phases: [{ phase: 1, name: 'Load stack', status: 'active' }], rows: [], ready: false,
    passphraseRequired: true, stack: 'encrypted', progress: { loaded: 2, total: 4 }, preview: { status: 'running', elapsedMs: 4000 } });
  const container = t.document.createElement('div'); t.document.append(container);
  const instance = (await importOverview(t)).mount(container, { stream: t.stream, api: { post: async () => page([]), get: async () => null } });
  await flush();
  assert.equal(container.querySelector('.passphrase-dialog').open, true);
  assert.equal(t.document.activeElement.id, 'passphrase-input');
  assert.equal(container.querySelector('.progress-line').textContent, 'Enriched 2 of 4 resources');
  assert.equal(container.querySelector('.preview-button').disabled, true);
  instance.unmount();
});

test('preview is offered only for a ready state-only run and clears after a preview', async () => {
  const t = await setup();
  const button = t.container.querySelector('.preview-button');
  const projected = t.container.querySelectorAll('th')[4];
  assert.equal(button.disabled, true);
  assert.equal(projected.textContent, 'Projected');
  t.stream.emit('snapshot', {
    phases: [], rows: [], ready: false, stateOnly: true, previewLoaded: false,
    detectFailed: true, footnote: '* projected at current state (730h/mo)',
  });
  await flush();
  assert.equal(button.disabled, true);
  t.stream.emit('ready', { totals: {} });
  await flush();
  assert.equal(button.disabled, false);
  assert.equal(projected.textContent, 'Projected*');
  assert.match(t.container.querySelector('.state-only-footnote').textContent, /730h\/mo/);
  assert.match(t.container.querySelector('.state-only-hint').textContent, /change detection failed/);
  t.stream.emit('run_status', { stateOnly: false, previewLoaded: true, detectFailed: false, footnote: '' });
  await flush();
  assert.equal(button.disabled, true);
  assert.equal(projected.textContent, 'Projected');
  assert.equal(t.container.querySelector('.state-only-footnote').hidden, true);
  assert.equal(t.container.querySelector('.state-only-hint').hidden, true);
  t.mounted.unmount();
});

test('a failed on-demand preview leaves Run preview available for a retry', async () => {
  const t = await setup();
  const button = t.container.querySelector('.preview-button');
  t.stream.emit('snapshot', {
    phases: [], rows: [], ready: true, stateOnly: true, previewLoaded: false, detectFailed: false, footnote: '',
  });
  await flush();
  assert.equal(button.disabled, false);
  t.stream.emit('preview', { status: 'running', elapsedMs: 0 });
  t.stream.emit('phase', { phase: 3, name: 'Running pulumi preview...', status: 'active' });
  t.stream.emit('phase', { phase: 3, name: 'Running pulumi preview...', status: 'error' });
  t.stream.emit('error', { message: 'Preview failed', phase: 3 });
  t.stream.emit('preview', { status: 'error', elapsedMs: 1200 });
  await flush();
  assert.equal(button.disabled, false);
  assert.doesNotMatch(button.attrs.title ?? '', /loading finishes/);
  t.mounted.unmount();
});

test('a failed on-demand preview shows no loading reason beside Run preview', async () => {
  const t = await setup();
  const button = t.container.querySelector('.preview-button');
  t.stream.emit('snapshot', {
    phases: [{ phase: 3, name: 'Preview skipped', status: 'done' }], rows: [], ready: true,
    stateOnly: true, previewLoaded: false, detectFailed: false, footnote: '',
  });
  await flush();
  assert.equal(button.disabled, false);
  t.stream.emit('preview', { status: 'running' });
  t.stream.emit('phase', { phase: 3, name: 'Running pulumi preview...', status: 'active' });
  t.stream.emit('phase', { phase: 3, name: 'Running pulumi preview...', status: 'error' });
  t.stream.emit('error', { phase: 3, message: 'Preview failed' });
  t.stream.emit('preview', { status: 'error' });
  await flush();
  assert.equal(button.disabled, false);
  assert.equal(button.textContent, 'Run preview');
  assert.equal(t.container.querySelector('.preview-reason').hidden, true);
  t.mounted.unmount();
});

test('a disabled preview button says why for a session that already planned', async () => {
  const t = await setup();
  const button = t.container.querySelector('.preview-button');
  const reason = t.container.querySelector('.preview-reason');
  t.stream.emit('snapshot', { phases: [], rows: [row('aws_instance.web')], ready: true, stateOnly: false, previewLoaded: false, detectFailed: false, footnote: '' });
  await flush();
  assert.equal(button.disabled, true);
  assert.doesNotMatch(button.attrs['aria-label'], /pulumi/i);
  assert.equal(button.attrs['aria-describedby'], reason.id);
  assert.equal(reason.hidden, false);
  assert.match(reason.textContent, /already included/);
  assert.equal(button.attrs.title, reason.textContent);
  t.stream.emit('run_status', { stateOnly: true, previewLoaded: false, detectFailed: false, footnote: '' });
  await flush();
  assert.equal(button.disabled, false);
  assert.equal(reason.hidden, true);
  assert.equal(button.attrs.title, undefined);
  t.mounted.unmount();
});

test('a row with no projected price reads as unavailable, not zero or a dash', async () => {
  const t = await setup();
  const priced = row('aws_instance.web', { status: 'creating', projected: 7.59 });
  const free = row('aws_s3_bucket.free', { status: 'creating', projected: 0, projectedDisplay: '$0.00' });
  const unpriced = row('aws_s3_bucket.assets', { status: 'creating', projectedDisplay: '-' });
  const deleting = row('aws_old', { status: 'deleting', projectedDisplay: '-' });
  const failed = row('aws_bad', { status: 'creating', hasError: true, projectedDisplay: 'ERR' });
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true });
  await flush();
  t.calls.at(-1)?.resolve?.(page([priced, free, unpriced, deleting, failed]));
  await flush();
  const cells = (urn) => t.container.querySelector(`tr[data-urn="${urn}"]`).querySelectorAll('.col-num');
  const projectedOf = (urn) => cells(urn)[1];
  assert.equal(projectedOf('aws_instance.web').textContent, '$25.00');
  assert.equal(projectedOf('aws_s3_bucket.free').textContent, '$0.00');
  assert.equal(projectedOf('aws_s3_bucket.assets').classList.contains('price-unavailable'), true);
  assert.match(projectedOf('aws_s3_bucket.assets').textContent, /Price unavailable/);
  assert.equal(projectedOf('aws_old').classList.contains('price-unavailable'), false);
  assert.equal(projectedOf('aws_bad').classList.contains('price-unavailable'), false);
  t.mounted.unmount();
});

test('a failed actual lookup leaves an unpriced projected cell unavailable', async () => {
  const t = await setup();
  const billingDown = row('aws_iam_role.app', {
    status: 'active', hasError: true, actualDisplay: 'ERR', projectedDisplay: '-',
  });
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true });
  await flush();
  t.calls.at(-1)?.resolve?.(page([billingDown]));
  await flush();
  const cells = t.container.querySelector('tr[data-urn="aws_iam_role.app"]').querySelectorAll('.col-num');
  assert.equal(cells[0].textContent, 'ERR');
  assert.equal(cells[1].classList.contains('price-unavailable'), true);
  assert.match(cells[1].textContent, /n\/a/);
  assert.match(cells[1].textContent, /Price unavailable/);
  t.mounted.unmount();
});

test('a long address keeps its full value for selectors and offers break points', async () => {
  const t = await setup();
  const address = 'module.network.aws_instance.web["a-b"]';
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true });
  await flush();
  t.calls.at(-1)?.resolve?.(page([row(address)]));
  await flush();
  const tr = t.container.querySelector(`tr[data-urn="${address}"]`);
  const link = tr.querySelector('.resource-link');
  assert.equal(link.textContent, address);
  assert.equal(link.attrs.title, address);
  assert.ok(link.children.some((child) => child.tagName === 'wbr'));
  t.mounted.unmount();
});

test('a remount after preview keeps the preview gate closed', async () => {
  const t = await setup();
  t.stream.emit('snapshot', {
    phases: [], rows: [], ready: false, stateOnly: true, previewLoaded: false,
    detectFailed: true, footnote: '* projected at current state (730h/mo)',
  });
  t.stream.emit('ready', { totals: {} });
  t.stream.emit('run_status', { stateOnly: false, previewLoaded: true, detectFailed: false, footnote: '' });
  await flush();
  t.mounted.unmount();
  const restored = t.document.createElement('div');
  t.document.append(restored);
  const instance = (await importOverview(t)).mount(restored, {
    stream: t.stream,
    api: { post: async () => page([]), get: async () => null },
  });
  await flush();
  assert.equal(t.stream.snapshot.previewLoaded, true);
  assert.equal(t.stream.snapshot.stateOnly, false);
  assert.equal(t.stream.snapshot.detectFailed, false);
  assert.equal(t.stream.snapshot.footnote, '');
  assert.equal(restored.querySelector('.preview-button').disabled, true);
  assert.equal(restored.querySelectorAll('th')[4].textContent, 'Projected');
  assert.equal(restored.querySelector('.state-only-footnote').hidden, true);
  assert.equal(restored.querySelector('.state-only-hint').hidden, true);
  instance.unmount();
});

test('numeric totals never bypass server display formatting', async () => {
  const t = await setup();
  t.calls[0].resolve(page([], { totals: { totalActual: 12.345, totalProjected: 25, totalDelta: 12.655, totalSavings: 2, currency: 'USD' } })); await flush();
  assert.deepEqual(t.container.querySelectorAll('.totals-value').map((node) => node.textContent), []);
  t.mounted.unmount();
});

test('resource detail displays actual and projected breakdowns from the server', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({ row: row('alpha', { actualCost: { breakdown: { Compute: 10, Storage: 2.34 } }, projectedCost: { breakdown: { Compute: 20, Storage: 5 } } }), display: { actualBreakdown: [{name:'Compute',costDisplay:'$10.00'},{name:'Storage',costDisplay:'$2.34'}], projectedBreakdown:[{name:'Compute',costDisplay:'$20.00'},{name:'Storage',costDisplay:'$5.00'}] }, budgets: [] }); await flush();
  assert.deepEqual(t.container.querySelectorAll('.breakdown-list').map((node) => node.textContent), ['Compute$10.00Storage$2.34', 'Compute$20.00Storage$5.00']);
  t.mounted.unmount();
});

test('resource detail shows the cost impact of a referenced change on an active resource', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('api')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('api', { status: 'active' }),
    display: { impact: [
      { name: 'Current (est. monthly)', value: '$18.02' }, { name: 'After Change', value: '$36.04' }, { name: 'Delta', value: '+$18.02' },
    ] },
    budgets: [],
  });
  await flush();
  const panel = t.container.querySelector('.detail-panel');
  assert.ok(panel.querySelectorAll('h4').some((node) => node.textContent === 'Cost impact'));
  assert.ok(panel.querySelectorAll('.detail-list').some((node) => node.textContent
    === 'Current (est. monthly)$18.02After Change$36.04Delta+$18.02'));
  t.mounted.unmount();
});

test('resource detail places Declared at after Type and shows the server text', async () => {
  const termLabel = (dt) => dt.querySelector('.declared-at-label')?.textContent ?? dt.textContent;
  const located = await setup(); located.calls[0].resolve(page([row('alpha')])); await flush();
  located.container.querySelector('.resource-link').dispatch('click');
  located.calls.at(-1).resolve({ row: row('alpha', { location: { file: 'lib/net/<b>vpc.ts', line: 4 } }), display: { declaredAt: 'lib/net/<b>vpc.ts:4' }, budgets: [] }); await flush();
  const list = located.container.querySelector('.detail-panel').querySelector('.detail-list');
  const labels = [...list.querySelectorAll('dt')].map(termLabel);
  assert.deepEqual(labels.slice(0, 3), ['Address', 'Type', 'Declared at']);
  const path = list.querySelector('.declared-at');
  assert.equal(path.textContent, 'lib/net/<b>vpc.ts:4');
  assert.deepEqual(path.children.map((child) => (typeof child === 'string' ? child : child.tagName)),
    ['lib', '/', 'wbr', 'net', '/', 'wbr', '<b>vpc.ts:4']);
  assert.equal(path.querySelector('b'), null);
  const declaredTerm = [...list.querySelectorAll('dt')].find((dt) => dt.querySelector('.declared-at-label'));
  assert.equal(declaredTerm.attrs.title, 'Where this resource is declared in the program.');
  assert.match(declaredTerm.querySelector('.visually-hidden').textContent, /Where this resource is declared in the program/);
  assert.equal(path.querySelector('a'), null);
  assert.equal(path.querySelector('button'), null);
  assert.equal(path.querySelector('input'), null);
  assert.equal(path.attrs.tabindex, undefined);
  located.mounted.unmount();

  const missing = await setup(); missing.calls[0].resolve(page([row('beta')])); await flush();
  missing.container.querySelector('.resource-link').dispatch('click');
  missing.calls.at(-1).resolve({ row: row('beta'), display: { declaredAtNote: 'No recorded location.' }, budgets: [] }); await flush();
  const note = missing.container.querySelector('.declared-at-note');
  assert.equal(note.textContent, 'No recorded location.');
  assert.equal(note.querySelector('b'), null);
  missing.mounted.unmount();

  const bare = await setup(); bare.calls[0].resolve(page([row('gamma')])); await flush();
  bare.container.querySelector('.resource-link').dispatch('click');
  bare.calls.at(-1).resolve({ row: row('gamma'), display: {}, budgets: [] }); await flush();
  assert.doesNotMatch(bare.container.querySelector('.detail-panel').textContent, /Declared at/);
  bare.mounted.unmount();
});

test('budget health shows each server spend limit and utilization', async () => {
  const t = await setup(); t.stream.emit('budget', { display: {footerDisplay:'Budget: WARNING $75.68 / $100.12 (75.6%)',details:[{name:'Production',healthDisplay:'WARNING',currentSpendDisplay:'$75.68',limitDisplay:'$100.12',utilizationDisplay:'75.6%',forecastedDisplay:'$90.12',thresholds:[{text:'75% threshold triggered (ACTUAL)'}]}]}, budgets: [{ budgetID: 'b1', budgetName: 'Production', health: 'WARNING', utilization: 75, forecasted: 90, currency: 'USD', limit: 100, currentSpend: 75 }] });
  const footer = t.container.querySelector('.budget-footer').textContent;
  assert.match(footer, /\$75.68 \/ \$100.12/);
  assert.match(footer, /75.6%/);
  t.mounted.unmount();
});

const budgetEntry = (name, groupDisplay = '') => ({ groupDisplay, name, healthDisplay: 'OK', currentSpendDisplay: '$0.00', limitDisplay: '$100.00', utilizationDisplay: '0.0%', thresholds: [] });
const scopedBudget = (details) => ({ display: { footerDisplay: 'Budget: OK $0.00 / $500.00 (0.0%)', footerNote: "Spend and limit are the global budget's. Health is the worst of 5 budget scopes.", details }, budgets: [] });

test('budget health groups scopes under the server group names, in data order', async () => {
  const t = await setup();
  t.stream.emit('budget', scopedBudget([budgetEntry('Global Budget', 'Global'), budgetEntry('Provider: aws', 'Providers'), budgetEntry('Provider: azure', 'Providers'), budgetEntry('Tag: team:platform', 'Tags'), budgetEntry('Type: aws:ec2/instance:Instance', 'Types')]));
  const footer = t.container.querySelector('.budget-footer');
  assert.equal(footer.querySelector('.budget-note').textContent, "Spend and limit are the global budget's. Health is the worst of 5 budget scopes.");
  const headings = footer.querySelectorAll('h4');
  assert.deepEqual(headings.map((node) => node.textContent), ['Global', 'Providers', 'Tags', 'Types']);
  const lists = footer.querySelectorAll('ul');
  assert.deepEqual(lists.map((list) => list.querySelectorAll('li').length), [1, 2, 1, 1]);
  lists.forEach((list, index) => assert.equal(list.attrs['aria-labelledby'], headings[index].id, 'each list is named by its heading'));
  assert.equal(new Set(headings.map((node) => node.id)).size, 4);
  assert.deepEqual(footer.querySelectorAll('.budget-name').map((node) => node.textContent), ['Global Budget', 'Provider: aws', 'Provider: azure', 'Tag: team:platform', 'Type: aws:ec2/instance:Instance']);
  assert.equal(footer.querySelector('details'), null, 'five scopes stay expanded');
  t.mounted.unmount();
});

test('budget amounts are separate unbreakable pieces that read as one line', async () => {
  const t = await setup();
  t.stream.emit('budget', { display: { footerDisplay: 'Budget: OK', details: [{ ...budgetEntry('Global Budget'), currentSpendDisplay: '$1,234,567.89', limitDisplay: '$123,456,789.12', utilizationDisplay: '1.0%' }, { ...budgetEntry('No utilization'), utilizationDisplay: '' }] }, budgets: [] });
  const values = t.container.querySelector('.budget-footer').querySelectorAll('.budget-values');
  assert.deepEqual(values[0].querySelectorAll('.budget-amount').map((node) => node.textContent), ['$1,234,567.89', '$123,456,789.12', '(1.0%)']);
  assert.equal(values[0].textContent, '$1,234,567.89 / $123,456,789.12 (1.0%)');
  assert.deepEqual(values[1].querySelectorAll('.budget-amount').map((node) => node.textContent), ['$0.00', '$100.00']);
  assert.equal(values[1].textContent, '$0.00 / $100.00');
  t.mounted.unmount();
});

test('budget amounts wrap only between pieces: the row allows breaks, each amount refuses them', async () => {
  const css = await readFile(new URL('../static/styles.css', import.meta.url), 'utf8');
  const rule = (selector) => css.match(new RegExp(`(?:^|\\n)${selector.replace('.', '\\.')}\\s*\\{([^}]*)\\}`))?.[1] ?? null;
  assert.match(rule('.budget-amount'), /white-space:\s*nowrap/, 'an amount never breaks inside');
  assert.notEqual(rule('.budget-values'), null);
  assert.doesNotMatch(rule('.budget-values'), /white-space/, 'the line may break between amounts');
});

test('budget entries without a server group render as one list with no group headings', async () => {
  const t = await setup();
  t.stream.emit('budget', { display: { footerDisplay: 'Budget: OK', details: [budgetEntry('team'), budgetEntry('org')] }, budgets: [] });
  const footer = t.container.querySelector('.budget-footer');
  assert.equal(footer.querySelectorAll('ul').length, 1);
  assert.equal(footer.querySelectorAll('h4').length, 0);
  assert.equal(footer.querySelector('.budget-note'), null);
  assert.equal(footer.querySelector('ul').attrs['aria-labelledby'], undefined);
  t.mounted.unmount();
});

test('many budget scopes collapse behind a disclosure that keeps its state across updates', async () => {
  const t = await setup();
  const many = [budgetEntry('Global Budget', 'Global'), ...Array.from({ length: 9 }, (_, i) => budgetEntry(`Type: t${i}`, 'Types'))];
  t.stream.emit('budget', scopedBudget(many));
  let disclosure = t.container.querySelector('.budget-footer').querySelector('details');
  assert.ok(disclosure, 'ten scopes collapse');
  assert.equal(disclosure.open, false);
  assert.equal(disclosure.querySelector('summary').textContent, 'All budget scopes');
  assert.equal(disclosure.querySelectorAll('li').length, 10, 'nothing is dropped or reordered');
  assert.match(t.container.querySelector('.budget-footer').textContent, /Budget: OK \$0.00/, 'the footer line stays outside the disclosure');
  disclosure.open = true; disclosure.dispatch('toggle');
  t.stream.emit('budget', scopedBudget(many));
  disclosure = t.container.querySelector('.budget-footer').querySelector('details');
  assert.equal(disclosure.open, true, 'an opened list stays open when new budget data arrives');
  t.mounted.unmount();
});

test('the budget scope disclosure keeps keyboard focus and its live open state across re-renders', async () => {
  const t = await setup();
  const scopes = (n) => [budgetEntry('Global Budget', 'Global'), ...Array.from({ length: n - 1 }, (_, i) => budgetEntry(`Type: t${i}`, 'Types'))];
  t.stream.emit('budget', scopedBudget(scopes(8)));
  assert.equal(t.container.querySelector('.budget-footer').querySelector('details'), null, 'eight scopes stay expanded');
  t.stream.emit('budget', scopedBudget(scopes(9)));
  const first = t.container.querySelector('.budget-footer').querySelector('details');
  assert.ok(first, 'nine scopes collapse');
  first.querySelector('summary').focus();
  first.open = true;
  t.stream.emit('budget', scopedBudget(scopes(9)));
  const next = t.container.querySelector('.budget-footer').querySelector('details');
  assert.notEqual(next, first);
  assert.equal(next.open, true, 'an open state whose toggle event has not fired yet survives');
  assert.ok(t.document.activeElement === next.querySelector('summary'), 'focus moves to the rebuilt summary');
  t.mounted.unmount();
});

test('progressive enrichment preserves keyboard focus on a resource button', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  const button = t.container.querySelector('.resource-link'); button.focus();
  t.stream.emit('row', row('alpha', { actualDisplay: '$14.00' }));
  assert.ok(t.document.activeElement === t.container.querySelector('.resource-link'), 'the replacement resource button retains focus');
  t.mounted.unmount();
});

test('cluster toggle cannot be undone by an older overview query', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('cluster', { childUrns: ['child'] })])); await flush();
  t.container.querySelector('.sort-button').dispatch('click');
  const oldQuery = t.calls.at(-1);
  t.container.querySelector('.cluster-toggle').dispatch('click');
  const toggle = t.calls.at(-1);
  toggle.resolve(page([row('cluster', { childUrns: ['child'] }), row('child')], { expanded: ['cluster'] })); await flush();
  oldQuery.resolve(page([row('cluster', { childUrns: ['child'] })])); await flush();
  assert.equal(t.container.querySelectorAll('.resource-link').length, 2);
  assert.equal(t.container.querySelector('.cluster-toggle').attrs['aria-expanded'], 'true');
  t.mounted.unmount();
});

test('an accepted passphrase request followed by a rejection shows the retry error inline', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'wrong';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  t.calls.at(-1).resolve(null); await flush();
  t.stream.emit('error', { message: 'Wrong passphrase', phase: 1 });
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  assert.equal(t.container.querySelector('.dialog-error').hidden, false);
  assert.match(t.container.querySelector('.dialog-error').textContent, /Wrong passphrase/);
  t.mounted.unmount();
});

test('accepted unlock does not reopen a stale passphrase prompt on remount during enrichment', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'correct';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  t.calls.at(-1).resolve(null); await flush();
  t.mounted.unmount();
  const container = t.document.createElement('div'); t.document.append(container);
  const mounted = (await importOverview(t)).mount(container, { stream: t.stream, api: { post: async () => page([]), get: async () => null } });
  await flush();
  assert.equal(container.querySelector('.passphrase-dialog').open, false);
  assert.equal(container.querySelector('.phase-checklist').hidden, false);
  mounted.unmount();
});

test('closing detail after an SSE row replacement focuses the current launcher', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  const oldButton = t.container.querySelector('.resource-link'); oldButton.focus(); oldButton.dispatch('click');
  t.calls.at(-1).resolve(row('alpha')); await flush();
  t.stream.emit('row', row('alpha', { actualDisplay: '$14.00' }));
  t.container.querySelector('.detail-close').dispatch('click');
  assert.ok(t.document.activeElement === t.container.querySelector('.resource-link'), 'focus resolves the live launcher after enrichment');
  t.mounted.unmount();
});

test('closing detail after its row disappears focuses the filter', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  const button = t.container.querySelector('.resource-link'); button.focus(); button.dispatch('click');
  t.calls.at(-1).resolve(row('alpha')); await flush();
  t.container.querySelector('.sort-button').dispatch('click');
  t.calls.at(-1).resolve(page([])); await flush();
  t.container.querySelector('.detail-close').dispatch('click');
  assert.ok(t.document.activeElement === t.container.querySelector('.filter-input'), 'focus falls back to a connected control');
  t.mounted.unmount();
});

for (const event of ['budget', 'snapshot']) {
  test(`a stale initial budget GET cannot overwrite newer ${event} budget state`, async () => {
    const t = await setup();
    const initial = t.calls.find((call) => call.path === '/api/overview/budget');
    const budget = { display:{details:[{name:'Current budget',healthDisplay:'OK',currentSpendDisplay:'$70.00',limitDisplay:'$100.00'}]}, budgets: [{ budgetName: 'Current budget', health: 'OK', currentSpend: 70, limit: 100, currency: 'USD', utilization: 70 }] };
    t.stream.emit(event, event === 'snapshot' ? { rows: [], phases: [], budget, ready: false } : budget);
    initial.resolve({ budgets: [] }); await flush();
    assert.match(t.container.querySelector('.budget-footer').textContent, /Current budget/);
    assert.match(t.container.querySelector('.budget-footer').textContent, /\$70.00 \/ \$100.00/);
    t.mounted.unmount();
  });
}

test('resource detail renders only server-prepared active recommendations with savings', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('alpha', { recommendations: [{ type: 'RIGHTSIZE', description: 'Active opportunity' }, { type: 'TERMINATE', description: 'Dismissed opportunity' }, { type: 'SCHEDULE', description: 'Snoozed opportunity' }] }),
    activeRecommendations: [{ recommendation: { type: 'RIGHTSIZE', description: 'Active opportunity' }, savingsDisplay: '$8.25/mo' }], budgets: [],
  }); await flush();
  const recommendations = t.container.querySelector('.detail-recs');
  assert.equal(recommendations.querySelectorAll('li').length, 1);
  assert.match(recommendations.textContent, /Active opportunity/);
  assert.match(recommendations.textContent, /\$8\.25\/mo/);
  assert.doesNotMatch(recommendations.textContent, /Dismissed|Snoozed/);
  t.mounted.unmount();
});

test('a spot recommendation in the resource detail shows the server-built badge', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('alpha'), budgets: [],
    activeRecommendations: [
      { recommendation: { type: 'MODIFY', description: 'Move to spot' }, savingsDisplay: '$62.00', spotDisplay: 'SPOT · risk 0.12' },
      { recommendation: { type: 'RIGHTSIZE', description: 'Downsize' }, savingsDisplay: '$5.00' },
    ],
  }); await flush();
  const items = t.container.querySelector('.detail-recs').querySelectorAll('li');
  assert.equal(items.length, 2);
  assert.equal(items[0].querySelector('.spot-badge').textContent, 'SPOT · risk 0.12');
  assert.equal(items[1].querySelectorAll('.spot-badge').length, 0);
  t.mounted.unmount();
});

test('a resource detail recommendation shows the action display string, never the raw enum', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('alpha'), budgets: [],
    activeRecommendations: [
      { recommendation: { type: 'RECOMMENDATION_ACTION_TYPE_MODIFY', description: 'Move to spot' }, actionDisplay: 'Modify', savingsDisplay: '$62.00', spotDisplay: 'SPOT · risk 0.12' },
      { recommendation: { type: 'RECOMMENDATION_ACTION_TYPE_RIGHTSIZE', description: 'Downsize' }, savingsDisplay: '$5.00' },
    ],
  }); await flush();
  const items = t.container.querySelector('.detail-recs').querySelectorAll('li');
  assert.equal(items[0].textContent, '[Modify] Move to spot — $62.00 SPOT · risk 0.12');
  assert.equal(items[1].textContent, 'Downsize — $5.00');
  t.mounted.unmount();
});

test('canceling a pending unlock does not retain an accepted requirement on remount', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'correct';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  const unlock = t.calls.at(-1);
  t.container.querySelector('.dialog-cancel').dispatch('click');
  unlock.resolve(null); await flush();
  t.mounted.unmount();
  const container = t.document.createElement('div'); t.document.append(container);
  const mounted = (await importOverview(t)).mount(container, { stream: t.stream, api: { post: async () => page([]), get: async () => null } });
  await flush();
  assert.equal(container.querySelector('.passphrase-dialog').open, false);
  mounted.unmount();
});

for (const close of ['Cancel', 'Escape']) {
  test(`authoritative acceptance after ${close} closes a remounted pending-unlock prompt`, async () => {
    const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
    t.container.querySelector('#passphrase-input').value = 'correct';
    t.container.querySelector('.passphrase-form').dispatch('submit');
    if (close === 'Cancel') t.container.querySelector('.dialog-cancel').dispatch('click');
    else t.container.querySelector('.passphrase-dialog').close(); // native Escape closes a dialog
    t.mounted.unmount();
    const container = t.document.createElement('div'); t.document.append(container);
    const mounted = (await importOverview(t)).mount(container, { stream: t.stream, api: { post: async () => page([]), get: async () => null } });
    assert.equal(container.querySelector('.passphrase-dialog').open, true);
    t.stream.emit('snapshot', { rows: [], phases: [], ready: false, passphraseRequired: false });
    assert.equal(container.querySelector('.passphrase-dialog').open, false);
    mounted.unmount();
  });
}

test('an authoritative accepted snapshot closes the retry prompt after a pending view unmount', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'correct';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  const unlock = t.calls.at(-1);
  t.mounted.unmount();
  unlock.reject(Object.assign(new Error('navigation aborted request'), { name: 'AbortError' })); await flush();
  const container = t.document.createElement('div'); t.document.append(container);
  const mounted = (await importOverview(t)).mount(container, { stream: t.stream, api: { post: async () => page([]), get: async () => null } });
  assert.equal(container.querySelector('.passphrase-dialog').open, true);
  t.stream.emit('snapshot', { rows: [], phases: [], ready: false, passphraseRequired: false });
  assert.equal(container.querySelector('.passphrase-dialog').open, false);
  mounted.unmount();
});

test('a late accepted request cannot erase a newer authoritative rejection requirement', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'encrypted' });
  t.container.querySelector('#passphrase-input').value = 'wrong';
  t.container.querySelector('.passphrase-form').dispatch('submit'); const unlock = t.calls.at(-1);
  t.container.querySelector('.dialog-cancel').dispatch('click');
  t.stream.emit('snapshot', { rows: [], phases: [], ready: false, passphraseRequired: false });
  t.stream.emit('error', { message: 'Wrong passphrase', phase: 1 });
  t.stream.emit('passphrase_required', { stack: 'encrypted' });
  unlock.resolve(null); await flush();
  assert.equal(t.container.querySelector('.passphrase-dialog').open, true);
  assert.equal(t.stream.snapshot.passphraseRequired, true);
  t.mounted.unmount();
});

for (const recovery of ['phase', 'ready']) {
  test(`${recovery} recovery removes cached and visible loading errors`, async () => {
    const t = await setup();
    t.stream.emit('phase', { phase: 1, name: 'Loading stack', status: 'error' });
    t.stream.emit('error', { phase: 1, message: 'Stack loading failed' });
    assert.equal(t.container.querySelector('.error-banner').hidden, false);
    t.stream.emit(recovery, recovery === 'phase' ? { phase: 1, name: 'Retry loading', status: 'active' } : { totals: {} });
    assert.equal(t.stream.snapshot.errors.length, 0);
    assert.equal(t.container.querySelector('.error-banner').hidden, true);
    t.mounted.unmount();
  });
}

test('authoritative snapshots recover inline failures and clear resolved failures', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [{ phase: 1, name: 'Loading stack', status: 'error' }], rows: [], ready: false,
    errors: [{ phase: 1, message: 'Stack loading failed' }] });
  assert.equal(t.container.querySelector('.error-banner').hidden, false);
  assert.match(t.container.querySelector('.error-banner').textContent, /Stack loading failed/);
  t.stream.emit('snapshot', { phases: [{ phase: 1, name: 'Loading stack', status: 'active' }], rows: [], ready: false, errors: [] });
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
  t.mounted.unmount();
});

for(const event of ['snapshot','ready']) test(`mixed currency ${event} keeps rows and suppresses money`,async()=>{
 const t=await setup();t.calls[0].resolve(page([row('alpha')]));await flush();t.stream.emit(event,{rows:[row('alpha')],phases:[],ready:false,totals:{mixedCurrencies:true,totalActualDisplay:'$999.00',unavailableReason:'Totals unavailable: resources use different currencies.'}});await flush();assert.match(t.container.textContent,/Totals unavailable/);assert.doesNotMatch(t.container.querySelector('.totals-bar').textContent,/999/);t.mounted.unmount();
});

const dependent = (name, depth, via, extra = {}) => ({
  urn: `urn:${name}`, type: 'aws:ec2/instance:Instance', displayName: name, status: 'active',
  depth, via: via === 'root' ? 'urn:root' : `urn:${via}`, monthlyCost: 10, priced: true, component: false,
  monthlyDisplay: '$10.00', statusLabel: '', ...extra,
});
const radius = (dependents, extra = {}) => ({
  urn: 'urn:root', available: true, count: dependents.length, monthlyTotal: 10 * dependents.length,
  currency: 'USD', mixedCurrency: false, leftOut: { deleting: 0, unpriced: 0, unresolved: 0 }, dependents,
  summaryDisplay: `${dependents.length} dependents, $${10 * dependents.length}.00/month`, noteDisplay: '', ...extra,
});
const walk = (node, found = []) => {
  for (const child of node.children) {
    if (typeof child === 'string') continue;
    found.push(child); walk(child, found);
  }
  return found;
};
async function openBlast(blastRadius, { name = 'Root' } = {}) {
  const t = await setup(); t.calls[0].resolve(page([row('urn:root')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({ row: row('urn:root', { displayName: name }), blastRadius }); await flush();
  return t;
}

test('blast radius tree draws connectors from sibling position', async () => {
  const t = await openBlast(radius([
    dependent('a', 1, 'root'), dependent('c', 2, 'a'), dependent('b', 1, 'root'),
  ]));
  const names = t.container.querySelectorAll('.blast-name');
  assert.deepEqual(names.map((n) => n.querySelector('.blast-guides').textContent), ['├ ', '│ └ ', '└ ']);
  assert.deepEqual(names.map((n) => n.querySelector('.blast-link').textContent), ['a', 'c', 'b']);
  t.mounted.unmount();
});

test('blast radius names are row headers with hidden level text', async () => {
  const t = await openBlast(radius([dependent('a', 1, 'root'), dependent('c', 2, 'a')]));
  const headers = walk(t.container).filter((n) => n.tagName === 'th' && n.attrs.scope === 'row');
  assert.equal(headers.length, 2);
  assert.deepEqual(headers.map((h) => h.querySelector('.visually-hidden').textContent), ['Level 1', 'Level 2']);
  assert.ok(walk(t.container).some((n) => n.tagName === 'th' && n.attrs.scope === 'col'));
  assert.ok(t.container.querySelector('caption'));
  t.mounted.unmount();
});

test('blast radius renders the server status label and cost text in their own cells', async () => {
  const t = await openBlast(radius([
    dependent('n', 1, 'root', { status: 'creating', statusLabel: 'new' }),
    dependent('d', 1, 'root', { status: 'deleting', monthlyCost: null, statusLabel: 'deleting', monthlyDisplay: '-' }),
    dependent('k', 1, 'root', { component: true, monthlyCost: null, statusLabel: 'component', monthlyDisplay: '-' }),
    dependent('p', 1, 'root', { priced: false, monthlyCost: 1234.5, monthlyDisplay: 'no price' }),
  ]));
  assert.deepEqual(t.container.querySelectorAll('.blast-status').map((n) => n.textContent),
    ['new', 'deleting', 'component', '']);
  assert.deepEqual(t.container.querySelectorAll('.blast-status').map((n) => n.className),
    ['blast-status blast-status-new', 'blast-status blast-status-deleting', 'blast-status blast-status-component', 'blast-status blast-status-active']);
  assert.deepEqual(t.container.querySelector('.blast-scroll').querySelectorAll('.col-num').map((n) => n.textContent).filter((x) => x !== 'Monthly'),
    ['$10.00', '-', '-', 'no price']);
  t.mounted.unmount();
});

test('a component dependent is plain text, not a link to a detail it does not have', async () => {
  const t = await openBlast(radius([
    dependent('k', 1, 'root', { component: true, statusLabel: 'component', monthlyDisplay: '-' }), dependent('a', 2, 'k'),
  ]));
  assert.equal(t.container.querySelector('.blast-component').textContent, 'k');
  assert.deepEqual(t.container.querySelectorAll('.blast-link').map((n) => n.textContent), ['a']);
  t.mounted.unmount();
});

test('blast radius copy is the server text and the contract messages', async () => {
  const note = '1 deleted and 2 unpriced dependents are not in the total; 3 unresolved references';
  const t = await openBlast(radius([dependent('a', 1, 'root')], {
    leftOut: { deleting: 1, unpriced: 2, unresolved: 3 }, monthlyTotal: 9999, summaryDisplay: '1 dependent', noteDisplay: note,
  }));
  const caption = t.container.querySelector('caption');
  assert.equal(caption.querySelector('.blast-summary').textContent, '1 dependent');
  assert.ok(caption.querySelector('.blast-note') === null, 'the note wraps outside the fixed-height caption');
  assert.equal(t.container.querySelector('.blast-note').textContent, note);
  assert.ok(t.container.querySelector('.blast-scroll').querySelector('.blast-note') === null, 'the note is outside the scroll region');
  assert.doesNotMatch(caption.textContent, /9999|9,999/);
  t.mounted.unmount();
  const empty = await openBlast(radius([]));
  assert.equal(empty.container.querySelector('.detail-note').textContent, 'Nothing depends on this resource');
  assert.ok(empty.container.querySelector('.blast-note') === null, 'element is absent');
  empty.mounted.unmount();
  const leaf = await openBlast(radius([], { leftOut: { deleting: 0, unpriced: 0, unresolved: 1 }, noteDisplay: '1 unresolved reference' }));
  assert.deepEqual(leaf.container.querySelectorAll('.detail-note').map((n) => n.textContent),
    ['Nothing depends on this resource', '1 unresolved reference']);
  leaf.mounted.unmount();
  const unavailable = await openBlast({ urn: 'urn:root', available: false });
  assert.equal(unavailable.container.querySelector('.detail-note').textContent, 'Dependency information is not available');
  unavailable.mounted.unmount();
});

test('blast radius lists sit in a bounded scroll container', async () => {
  const t = await openBlast(radius([dependent('a', 1, 'root')]));
  const scroll = t.container.querySelector('.blast-scroll');
  assert.ok(scroll.querySelector('table'));
  assert.equal(scroll.attrs.tabindex, '0');
  assert.equal(scroll.attrs.role, 'region');
  assert.ok(scroll.attrs.style === undefined, 'inline style is blocked by the dashboard CSP');
  assert.equal(scroll.attrs['aria-label'], 'Blast radius dependents');
  t.mounted.unmount();
});

test('selecting a dependent opens its detail and Back returns to the earlier resource', async () => {
  const t = await openBlast(radius([dependent('a', 1, 'root')]), { name: 'Root' });
  assert.ok(t.container.querySelector('.detail-back') === null, 'element is absent');
  t.container.querySelector('.blast-link').dispatch('click');
  const request = t.calls.at(-1);
  assert.equal(request.path, `/api/overview/resource?urn=${encodeURIComponent('urn:a')}`);
  request.resolve({ row: row('urn:a', { displayName: 'A' }), blastRadius: radius([]) }); await flush();
  assert.equal(t.container.querySelector('.detail-panel').querySelector('h3').textContent, 'A');
  const back = t.container.querySelector('.detail-back');
  assert.equal(back.textContent, 'Back to Root');
  back.dispatch('click');
  assert.equal(t.calls.at(-1).path, `/api/overview/resource?urn=${encodeURIComponent('urn:root')}`);
  t.calls.at(-1).resolve({ row: row('urn:root', { displayName: 'Root' }), blastRadius: radius([dependent('a', 1, 'root')]) }); await flush();
  assert.ok(t.container.querySelector('.detail-back') === null, 'element is absent');
  assert.equal(t.container.querySelector('.detail-panel').querySelector('h3').textContent, 'Root');
  t.mounted.unmount();
});

test('closing detail after following a dependent returns focus to the originating row', async () => {
  const t = await setup(); t.calls[0].resolve(page([row('urn:root')])); await flush();
  const launcher = t.container.querySelector('.resource-link');
  launcher.focus(); launcher.dispatch('click');
  t.calls.at(-1).resolve({ row: row('urn:root', { displayName: 'Root' }), blastRadius: radius([dependent('a', 1, 'root')]) }); await flush();
  t.container.querySelector('.blast-link').focus();
  t.container.querySelector('.blast-link').dispatch('click');
  t.calls.at(-1).resolve({ row: row('urn:a', { displayName: 'A' }), blastRadius: radius([]) }); await flush();
  t.container.querySelector('.detail-close').dispatch('click');
  assert.equal(t.container.querySelector('.detail-panel').hidden, true);
  assert.ok(t.container.querySelector('.detail-back') === null, 'element is absent');
  assert.ok(t.document.activeElement === launcher, 'focus returns to the originating row link');
  t.mounted.unmount();
});

test('a dependent that no longer exists keeps Back available', async () => {
  const t = await openBlast(radius([dependent('gone', 1, 'root')]), { name: 'Root' });
  t.container.querySelector('.blast-link').dispatch('click');
  t.calls.at(-1).reject(new Error('not found')); await flush();
  assert.equal(t.container.querySelector('.detail-back').textContent, 'Back to Root');
  t.mounted.unmount();
});

test('resource detail appends cost history after blast radius and budget', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha')])); await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve({
    row: row('alpha', { displayName: 'Alpha' }),
    blastRadius: radius([]),
    budgetDisplay: { details: [{ groupDisplay: 'Global', name: 'Global', healthDisplay: 'OK', currentSpendDisplay: '$1.00', limitDisplay: '$120.00' }, { groupDisplay: 'Providers', name: 'Provider: aws', healthDisplay: 'OK', currentSpendDisplay: '$1.00', limitDisplay: '$80.00' }] },
  });
  await flush();
  const historyCall = t.calls.at(-1);
  assert.match(historyCall.path, /^\/api\/history\/resource\?id=/);
  historyCall.resolve({
    status: 'ok',
    points: [{ amount: 8 }],
    display: { points: [{ date: '2026-09-01', amount: 'EIGHT' }] },
  });
  await flush();
  const panel = t.container.querySelector('.detail-panel');
  assert.deepEqual(panel.querySelectorAll('h4').map((node) => node.textContent).slice(-3), ['Blast radius', 'Budget status', 'Cost history']);
  assert.deepEqual(panel.querySelectorAll('h5').map((node) => node.textContent), ['Global', 'Providers'], 'group headings nest below Budget status');
  assert.match(panel.querySelector('.history-points').textContent, /EIGHT/);
  assert.doesNotMatch(panel.querySelector('.history-points').textContent, /\$8|8\.00/);
  t.container.querySelector('.detail-close').dispatch('click');
  assert.equal(t.container.querySelector('.detail-panel').hidden, true);
  assert.equal(t.container.querySelector('.history-points'), null);
  t.mounted.unmount();
});

test('a left-out note follows the scroll container so it can wrap', async () => {
  const t = await openBlast(radius([dependent('a', 1, 'root')], { noteDisplay: '1 deleted dependent is not in the total' }));
  const scroll = t.container.querySelector('.blast-scroll');
  const siblings = scroll.parent.children.filter((n) => typeof n !== 'string');
  assert.equal(siblings[siblings.indexOf(scroll) + 1].className, 'detail-note blast-note');
  assert.equal(scroll.className, 'table-wrap blast-scroll');
  t.mounted.unmount();
});

// ---- passphrase prompt (empty passphrase, dismissal) -------------------------

test('an empty passphrase can be submitted, since a Pulumi stack may use one', async () => {
  const t = await setup(); t.stream.emit('passphrase_required', { stack: 'dev' });
  const input = t.container.querySelector('#passphrase-input');
  assert.equal('required' in input.attrs, false, 'native validation would block an empty passphrase');
  input.value = '';
  t.container.querySelector('.passphrase-form').dispatch('submit');
  const unlock = t.calls.find((call) => call.path === '/api/passphrase');
  assert.ok(unlock, 'an empty passphrase must reach the server, which already accepts ""');
  assert.equal(unlock.body.passphrase, '');
  assert.equal(t.container.querySelector('#passphrase-error').hidden, true);
  t.mounted.unmount();
});

const hiddenInside = (node, root) => {
  for (let current = node; current && current !== root; current = current.parent) if (current.hidden) return true;
  return false;
};

for (const close of ['Cancel', 'Escape']) {
  test(`after ${close} dismisses a pending prompt, the overview offers a way to reopen it`, async () => {
    const t = await setup(); t.stream.emit('passphrase_required', { stack: 'dev' });
    const dialog = t.container.querySelector('.passphrase-dialog');
    if (close === 'Cancel') t.container.querySelector('.dialog-cancel').dispatch('click');
    else dialog.close(); // native Escape closes a modal dialog
    assert.equal(dialog.open, false);
    // The server still waits for a passphrase, so the load cannot continue.
    const reopen = t.container.querySelectorAll('button').find((button) => !button.closest('dialog')
      && !hiddenInside(button, t.container) && /unlock/i.test(button.textContent));
    assert.ok(reopen, 'a visible Unlock control outside the dialog must stay while the passphrase is required');
    reopen.dispatch('click');
    assert.equal(dialog.open, true);
    assert.equal(t.document.activeElement.id, 'passphrase-input');
    t.mounted.unmount();
  });
}

// A resumed stream sends a fresh snapshot that still requires the passphrase.
const lockedSnapshot = { rows: [], phases: [], ready: false, passphraseRequired: true, stack: 'dev' };

test('a repeated locked snapshot keeps the open prompt and its typed passphrase', async () => {
  const t = await setup();
  t.stream.emit('snapshot', lockedSnapshot);
  const dialog = t.container.querySelector('.passphrase-dialog');
  const input = t.container.querySelector('#passphrase-input');
  assert.equal(dialog.open, true);
  input.value = 'half-typed';
  t.stream.emit('snapshot', lockedSnapshot);
  assert.equal(dialog.open, true);
  assert.equal(input.value, 'half-typed');
  t.mounted.unmount();
});

test('a cancelled prompt stays closed after a repeated locked snapshot and Unlock stays offered', async () => {
  const t = await setup();
  t.stream.emit('snapshot', lockedSnapshot);
  const dialog = t.container.querySelector('.passphrase-dialog');
  t.container.querySelector('.dialog-cancel').dispatch('click');
  assert.equal(dialog.open, false);
  t.stream.emit('snapshot', lockedSnapshot);
  assert.equal(dialog.open, false);
  const reopen = t.container.querySelectorAll('button').find((button) => !button.closest('dialog')
    && !hiddenInside(button, t.container) && /unlock/i.test(button.textContent));
  assert.ok(reopen, 'Unlock stack must stay offered while the passphrase is required');
  t.mounted.unmount();
});

test('a passphrase_required rejection still reopens a cancelled prompt', async () => {
  const t = await setup();
  t.stream.emit('snapshot', lockedSnapshot);
  const dialog = t.container.querySelector('.passphrase-dialog');
  t.container.querySelector('.dialog-cancel').dispatch('click');
  t.stream.emit('snapshot', lockedSnapshot);
  assert.equal(dialog.open, false);
  t.stream.emit('passphrase_required', { stack: 'dev' });
  assert.equal(dialog.open, true);
  t.mounted.unmount();
});

// ---- Pulumi Cloud cost push controls (US3 / T036) -------------------------

test('push control stays hidden when pushEnabled is false', async () => {
  const t = await setup();
  t.stream.emit('snapshot', {
    phases: [],
    rows: [row('alpha')],
    ready: true,
    pushEnabled: false,
    pushAvailable: false,
  });
  await flush();
  const pushBtn = t.container.querySelector('.push-button');
  assert.ok(pushBtn);
  assert.equal(pushBtn.hidden, true);
  t.mounted.unmount();
});

test('push control sits beside Run preview, disables when unavailable, and confirms before writing', async () => {
  const t = await setup();
  const toolbarButtons = t.container.querySelector('.toolbar').querySelectorAll('button').map((b) => b.className);
  assert.deepEqual(toolbarButtons, ['sort-button', 'preview-button', 'push-button', 'asset-export-button']);

  t.stream.emit('snapshot', {
    phases: [],
    rows: [row('alpha')],
    ready: false,
    pushEnabled: true,
    pushAvailable: false,
    pushUnavailableReason: 'Loading stack costs...',
  });
  await flush();
  const pushBtn = t.container.querySelector('.push-button');
  assert.equal(pushBtn.hidden, false);
  assert.equal(pushBtn.disabled, true);
  assert.equal(t.container.querySelector('.push-reason').textContent, 'Loading stack costs...');

  t.stream.emit('snapshot', {
    phases: [],
    rows: [row('alpha')],
    ready: true,
    pushEnabled: true,
    pushAvailable: true,
  });
  await flush();
  assert.equal(pushBtn.disabled, false);
  assert.equal(t.container.querySelector('.push-reason').hidden, true);

  // Clicking opens confirmation dialog populated by POST /api/overview/push/preview.
  pushBtn.dispatch('click');
  const previewReq = t.calls.find((call) => call.path === '/api/overview/push/preview');
  assert.ok(previewReq);
  previewReq.resolve({
    stack: 'myorg/myproj/dev',
    stackUpdateVersion: 42,
    currency: 'USD',
    annotationBytes: 512,
    projectedCoverage: { priced: 1, unpriced: 0 },
    actualCoverage: { priced: 1, unpriced: 0 },
    outcomes: [
      { target: 'finfocus:projected', kind: 'tag', status: 'skipped', value: '25.00 USD' },
      { target: 'finfocus:mtd', kind: 'tag', status: 'skipped', value: '12.34 USD as of 2026-12-01' },
      { target: 'finfocus:unpriced', kind: 'tag', status: 'skipped', value: '0' },
      { target: 'finfocus-cost', kind: 'annotation', status: 'skipped', sizeBytes: 512 },
    ],
    display: {
      stack: 'myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)',
      coverage: 'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
      outcomes: [
        { target: 'finfocus:projected', status: 'skipped', detail: '25.00 USD' },
        { target: 'finfocus:mtd', status: 'skipped', detail: '12.34 USD as of 2026-12-01' },
        { target: 'finfocus:unpriced', status: 'skipped', detail: '0' },
        { target: 'finfocus-cost', status: 'skipped', detail: '512 bytes' },
      ],
    },
  });
  await flush();

  const dialog = t.container.querySelector('.push-dialog');
  assert.equal(dialog.open, true);
  assert.deepEqual(dialog.querySelectorAll('dt').map((dt) => dt.textContent), ['Stack', 'Coverage']);
  assert.equal(
    dialog.querySelector('.push-dialog-stack').textContent,
    'myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)',
  );
  assert.equal(
    dialog.querySelector('.push-dialog-coverage').textContent,
    'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
  );
  const items = dialog.querySelector('.push-items');
  assert.deepEqual(headerTexts(items), ['Item', 'Value']);
  assert.deepEqual(bodyRows(items), [
    ['finfocus:projected', '25.00 USD'],
    ['finfocus:mtd', '12.34 USD as of 2026-12-01'],
    ['finfocus:unpriced', '0'],
    ['finfocus-cost', '512 bytes'],
  ]);
  assert.doesNotMatch(dialog.textContent, /skipped/, 'the confirmation never shows the dry-run status');
  assert.ok(!dialog.querySelector('.push-dialog-basis'), 'a homogeneous total shows no basis row');

  assert.equal(dialog.querySelector('#push-dialog-description').textContent,
    'Review what will be published. Nothing is written until you confirm.');

  // Confirming executes POST /api/overview/push and reports outcomes on status line.
  let statusAtClose = null;
  dialog.addEventListener('close', () => {
    statusAtClose = t.container.querySelector('.push-status-message').textContent;
  });
  t.container.querySelector('.push-confirm').dispatch('click');
  const execReq = t.calls.find((call) => call.path === '/api/overview/push');
  assert.ok(execReq);
  execReq.resolve({
    stack: 'myorg/myproj/dev',
    stackUpdateVersion: 42,
    outcomes: [
      { target: 'finfocus:projected', kind: 'tag', status: 'written', value: '25.00 USD' },
      { target: 'finfocus:mtd', kind: 'tag', status: 'written', value: '12.34 USD as of 2026-12-01' },
      { target: 'finfocus:unpriced', kind: 'tag', status: 'written', value: '0' },
      { target: 'finfocus-cost', kind: 'annotation', status: 'written', sizeBytes: 512 },
    ],
    display: {
      stack: 'myorg/myproj/dev (update version 42, profile default, currency USD, live)',
      coverage: 'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
      outcomes: [
        { target: 'finfocus:projected', status: 'written', detail: '25.00 USD' },
        { target: 'finfocus:mtd', status: 'written', detail: '12.34 USD as of 2026-12-01' },
        { target: 'finfocus:unpriced', status: 'written', detail: '0' },
        { target: 'finfocus-cost', status: 'written', detail: '512 bytes' },
      ],
    },
  });
  await flush();
  assert.equal(dialog.open, false);
  assert.notEqual(statusAtClose, 'Push complete.', 'the result is written only after the modal stops making the status inert');
  const status = t.container.querySelector('.push-status');
  assert.equal(status.querySelector('.push-status-message').textContent, 'Push complete.');
  const results = status.querySelector('.push-items');
  assert.deepEqual(headerTexts(results), ['Item', 'Result', 'Detail']);
  assert.deepEqual(bodyRows(results), [
    ['finfocus:projected', 'written', '25.00 USD'],
    ['finfocus:mtd', 'written', '12.34 USD as of 2026-12-01'],
    ['finfocus:unpriced', 'written', '0'],
    ['finfocus-cost', 'written', '512 bytes'],
  ]);
  const firstItem = results.querySelector('tbody').querySelector('th');
  assert.deepEqual(firstItem.children.map((c) => typeof c === 'string' ? c : c.tagName), ['finfocus:', 'wbr', 'projected'],
    'item names wrap at their separators on narrow screens');
  const dismiss = t.container.querySelector('.push-status-dismiss');
  assert.equal(dismiss.hidden, false);
  assert.ok(t.document.activeElement === pushBtn, 'focus returns to the push button after the dialog closes');
  dismiss.dispatch('click');
  assert.ok(status.querySelector('.push-items') === null, 'dismissing removes the results table');
  assert.equal(status.querySelector('.push-status-message').hidden, true);
  t.mounted.unmount();
});

function headerTexts(table) {
  return table.querySelector('thead').querySelectorAll('th').map((th) => th.textContent);
}

function bodyRows(table) {
  return table.querySelector('tbody').querySelectorAll('tr')
    .map((tr) => tr.children.map((cell) => cell.textContent));
}

const PUSH_PREVIEW = {
  stack: 'myorg/myproj/dev',
  outcomes: [{ target: 'finfocus:projected', kind: 'tag', status: 'skipped', value: '25.00 USD' }],
  display: {
    stack: 'myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)',
    coverage: 'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
    outcomes: [{ target: 'finfocus:projected', status: 'skipped', detail: '25.00 USD' }],
  },
};

async function openPushDialog() {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [row('alpha')], ready: true, pushEnabled: true, pushAvailable: true });
  await flush();
  const pushBtn = t.container.querySelector('.push-button');
  pushBtn.focus();
  pushBtn.dispatch('click');
  t.calls.find((call) => call.path === '/api/overview/push/preview').resolve(PUSH_PREVIEW);
  await flush();
  return { t, pushBtn, dialog: t.container.querySelector('.push-dialog') };
}


test('push confirmation shows the server basis sentence for a mixed total and its basis tag', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [row('alpha')], ready: true, pushEnabled: true, pushAvailable: true });
  await flush();
  t.container.querySelector('.push-button').dispatch('click');
  const previewReq = t.calls.find((call) => call.path === '/api/overview/push/preview');
  assert.ok(previewReq);
  previewReq.resolve({
    outcomes: [
      { target: 'finfocus:projected', kind: 'tag', status: 'skipped', value: '25.00 USD' },
      { target: 'finfocus:basis', kind: 'tag', status: 'skipped', value: 'mixed' },
    ],
    display: {
      stack: 'o/p/s (update version 1, profile default, basis billed (effective mixed), currency USD, dry-run)',
      coverage: 'projected 3/3 priced (0 unpriced), mtd 3/3 priced, annotation 512 bytes',
      basisNote: 'Total mixes bases: 1 billed, 2 list price.',
      outcomes: [
        { target: 'finfocus:projected', status: 'skipped', detail: '25.00 USD' },
        { target: 'finfocus:basis', status: 'skipped', detail: 'mixed' },
      ],
    },
  });
  await flush();
  const dialog = t.container.querySelector('.push-dialog');
  assert.deepEqual(dialog.querySelectorAll('dt').map((dt) => dt.textContent), ['Stack', 'Coverage', 'Basis']);
  assert.equal(dialog.querySelector('.push-dialog-basis').textContent, 'Total mixes bases: 1 billed, 2 list price.');
  assert.match(dialog.querySelector('.push-dialog-stack').textContent, /basis billed \(effective mixed\)/);
  assert.deepEqual(bodyRows(dialog.querySelector('.push-items')), [
    ['finfocus:projected', '25.00 USD'],
    ['finfocus:basis', 'mixed'],
  ]);
});
test('Escape cannot close the push dialog while a write is in flight', async () => {
  const keydownListeners = () => t.document.listeners.get('keydown')?.size ?? 0;
  const { t, pushBtn, dialog } = await openPushDialog();
  const escapePrevented = () => {
    let prevented = false;
    t.document.dispatch('keydown', { key: 'Escape', preventDefault() { prevented = true; } });
    return prevented;
  };
  let prevented = false;
  dialog.dispatch('cancel', { preventDefault() { prevented = true; } });
  assert.equal(prevented, false, 'Escape closes the dialog before confirming');
  assert.equal(escapePrevented(), false, 'the Escape key is left alone before confirming');

  t.container.querySelector('.push-confirm').dispatch('click');
  dialog.dispatch('cancel', { preventDefault() { prevented = true; } });
  assert.equal(prevented, true, 'Escape is refused while the push runs');
  // Chrome closes a dialog on a repeated Escape without a cancel event.
  assert.equal(escapePrevented(), true, 'the Escape key is cancelled while the push runs');
  assert.equal(t.container.querySelector('.push-status-dismiss').hidden, true, 'a running push cannot be dismissed');

  t.calls.find((call) => call.path === '/api/overview/push').resolve({ display: { outcomes: [] } });
  await flush();
  assert.ok(t.document.activeElement === pushBtn, 'focus returns to the push button');
  assert.equal(escapePrevented(), false, 'the Escape key is released after the push');
  t.mounted.unmount();
  assert.equal(keydownListeners(), 0, 'unmount removes every document keydown listener');
});

test('Escape in the push dialog leaves the resource detail open', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [row('alpha')], ready: true, pushEnabled: true, pushAvailable: true });
  await flush();
  t.calls.filter((call) => call.path.endsWith('/query')).at(-1).resolve(page([row('alpha')]));
  await flush();
  t.container.querySelector('.resource-link').dispatch('click');
  t.calls.at(-1).resolve(row('alpha', { displayName: 'Alpha' }));
  await flush();
  const detail = t.container.querySelector('.detail-panel');
  assert.equal(detail.hidden, false);

  t.container.querySelector('.push-button').dispatch('click');
  t.calls.find((call) => call.path === '/api/overview/push/preview').resolve(PUSH_PREVIEW);
  await flush();
  t.document.dispatch('keydown', { key: 'Escape' });
  assert.equal(detail.hidden, false, 'Escape belongs to the dialog, not the detail behind it');

  t.container.querySelector('.push-confirm').dispatch('click');
  t.document.dispatch('keydown', { key: 'Escape' });
  assert.equal(detail.hidden, false, 'Escape during the write leaves the detail open');
  t.mounted.unmount();
});

test('cancelling the push dialog returns focus to the push button', async () => {
  const { t, pushBtn, dialog } = await openPushDialog();
  assert.ok(t.document.activeElement === t.container.querySelector('.push-confirm'), 'the dialog opens on Confirm');
  t.container.querySelector('.push-cancel').dispatch('click');
  assert.equal(dialog.open, false);
  assert.equal(t.calls.some((call) => call.path === '/api/overview/push'), false, 'cancel writes nothing');
  assert.ok(t.document.activeElement === pushBtn, 'focus returns to the push button');
  t.mounted.unmount();
});

test('a failed push preview reports the error, restores focus, and can be dismissed', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [row('alpha')], ready: true, pushEnabled: true, pushAvailable: true });
  await flush();
  const status = t.container.querySelector('.push-status');
  assert.equal(status.hidden, false, 'the live region stays mounted while empty');
  assert.equal(status.querySelector('.push-status-message').hidden, true);

  const pushBtn = t.container.querySelector('.push-button');
  pushBtn.focus();
  pushBtn.dispatch('click');
  t.calls.find((call) => call.path === '/api/overview/push/preview').reject(new Error('stack is not in Pulumi Cloud'));
  await flush();
  assert.equal(t.container.querySelector('.push-dialog').open, false);
  assert.equal(status.querySelector('.push-status-message').textContent, 'stack is not in Pulumi Cloud');
  assert.equal(status.classList.contains('push-status-error'), true);
  assert.ok(status.querySelector('.push-items') === null, 'no outcome table without outcomes');
  assert.ok(t.document.activeElement === pushBtn, 'focus returns to the push button');

  const dismiss = t.container.querySelector('.push-status-dismiss');
  assert.equal(dismiss.hidden, false);
  dismiss.focus();
  dismiss.dispatch('click');
  assert.equal(status.querySelector('.push-status-message').hidden, true);
  assert.equal(status.querySelector('.push-status-message').textContent, '');
  assert.equal(dismiss.hidden, true);
  assert.ok(t.document.activeElement === pushBtn, 'dismissing moves focus to the push button');
  t.mounted.unmount();
});

test('partial push failure renders every item outcome on the status line', async () => {
  const t = await setup();
  t.stream.emit('snapshot', {
    phases: [],
    rows: [row('alpha')],
    ready: true,
    pushEnabled: true,
    pushAvailable: true,
  });
  await flush();
  t.container.querySelector('.push-button').dispatch('click');
  t.calls.find((call) => call.path === '/api/overview/push/preview').resolve({
    stack: 'myorg/myproj/dev',
    stackUpdateVersion: 42,
    currency: 'USD',
    annotationBytes: 512,
    projectedCoverage: { priced: 1, unpriced: 0 },
    actualCoverage: { priced: 1, unpriced: 0 },
    outcomes: [{ target: 'finfocus:projected', kind: 'tag', status: 'skipped', value: '25.00 USD' }],
    display: {
      stack: 'myorg/myproj/dev (update version 42, profile default, currency USD, dry-run)',
      coverage: 'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
      outcomes: [{ target: 'finfocus:projected', status: 'skipped', detail: '25.00 USD' }],
    },
  });
  await flush();
  t.container.querySelector('.push-confirm').dispatch('click');
  const err = new Error('one or more Pulumi Cloud writes failed');
  err.data = {
    code: 'push_failed',
    outcomes: [
      { target: 'finfocus:projected', kind: 'tag', status: 'written', value: '25.00 USD' },
      { target: 'finfocus:mtd', kind: 'tag', status: 'failed', reason: 'timeout' },
    ],
    display: {
      stack: 'myorg/myproj/dev (update version 42, profile default, currency USD, live)',
      coverage: 'projected 1/1 priced (0 unpriced), mtd 1/1 priced, annotation 512 bytes',
      outcomes: [
        { target: 'finfocus:projected', status: 'written', detail: '25.00 USD' },
        { target: 'finfocus:mtd', status: 'failed', detail: 'timeout' },
      ],
    },
  };
  t.calls.find((call) => call.path === '/api/overview/push').reject(err);
  await flush();
  const status = t.container.querySelector('.push-status');
  assert.equal(status.classList.contains('push-status-error'), true);
  assert.equal(status.querySelector('.push-status-message').textContent, 'one or more Pulumi Cloud writes failed');
  assert.deepEqual(bodyRows(status.querySelector('.push-items')), [
    ['finfocus:projected', 'written', '25.00 USD'],
    ['finfocus:mtd', 'failed', 'timeout'],
  ]);
  const dialog = t.container.querySelector('.push-dialog');
  assert.equal(dialog.open, true, 'the dialog stays open so the user can retry or cancel');
  assert.equal(dialog.querySelector('.dialog-error').textContent, 'one or more Pulumi Cloud writes failed');
  assert.deepEqual(headerTexts(dialog.querySelector('.push-items')), ['Item', 'Result', 'Detail'], 'the dialog shows each write result');
  assert.deepEqual(bodyRows(dialog.querySelector('.push-items')), [
    ['finfocus:projected', 'written', '25.00 USD'],
    ['finfocus:mtd', 'failed', 'timeout'],
  ]);
  assert.ok(t.document.activeElement === t.container.querySelector('.push-confirm'), 'focus returns to Confirm after a failure');
  assert.match(dialog.querySelector('.push-dialog-stack').textContent, /live\)$/, 'the stack line belongs to the attempt the table shows');
  assert.match(dialog.querySelector('#push-dialog-description').textContent, /may already be in Pulumi Cloud/,
    'after a partial write the dialog no longer says nothing was written');

  // A retry refused before any write reports no outcomes: the dialog returns
  // to the preview instead of keeping the earlier attempt's results.
  t.container.querySelector('.push-confirm').dispatch('click');
  const refusal = new Error('the stack changed since the preview');
  refusal.data = { code: 'stack_changed' };
  t.calls.filter((call) => call.path === '/api/overview/push').at(-1).reject(refusal);
  await flush();
  assert.equal(dialog.querySelector('.dialog-error').textContent, 'the stack changed since the preview');
  assert.match(dialog.querySelector('.push-dialog-stack').textContent, /dry-run\)$/);
  assert.match(dialog.querySelector('#push-dialog-description').textContent, /Nothing is written until you confirm/);
  assert.deepEqual(headerTexts(dialog.querySelector('.push-items')), ['Item', 'Value']);
  assert.deepEqual(bodyRows(dialog.querySelector('.push-items')), [['finfocus:projected', '25.00 USD']]);
  assert.ok(status.querySelector('.push-items') === null, 'the status reports the latest attempt only');
  t.mounted.unmount();
});

test('resource detail lists why a resource is not priced as text', async () => {
  const declined = await setup(); declined.calls[0].resolve(page([row('alpha')])); await flush();
  declined.container.querySelector('.resource-link').dispatch('click');
  declined.calls.at(-1).resolve({ row: row('alpha'), display: { unpriced: ['Declined by aws-public: <b>no</b>'] }, budgets: [] }); await flush();
  const panel = declined.container.querySelector('.detail-panel');
  assert.match(panel.textContent, /Not priced/);
  assert.match(panel.textContent, /Declined by aws-public: <b>no<\/b>/);
  assert.equal(panel.querySelector('b'), null);
  declined.mounted.unmount();
});

test('the unpriced link shows the server text inside the totals bar above the table and only when something is unpriced', async () => {
  const view = await setup();
  view.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  const totalsBar = view.container.querySelector('.totals-bar');
  const link = totalsBar.querySelector('.unpriced-link');
  assert.ok(link !== null, 'unpriced link renders inside the totals bar');
  assert.equal(link.hidden, false);
  assert.equal(link.textContent, '40 of 52 resources priced, see unpriced');
  assert.equal(link.querySelector('a').attrs.href, '#/unpriced');

  const section = view.container.querySelector('.overview-view');
  const tableWrap = view.container.querySelector('.table-wrap');
  assert.ok(section.children.indexOf(totalsBar) < section.children.indexOf(tableWrap), 'totals bar precedes the table');

  view.calls[0] && view.stream.emit('ready', { totals: {} });
  await flush();
  assert.equal(link.hidden, true);
  assert.equal(link.textContent, '');
  view.mounted.unmount();
});

test('updating totals preserves the unpriced link element and keyboard focus on it', async () => {
  const view = await setup();
  view.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  const anchor = view.container.querySelector('.totals-bar').querySelector('.unpriced-link').querySelector('a');
  anchor.focus();
  assert.ok(view.document.activeElement === anchor, 'focus is on the unpriced link');

  view.stream.emit('ready', { totals: { unpricedLink: '41 of 52 resources priced, see unpriced' } });
  await flush();
  const after = view.container.querySelector('.totals-bar').querySelector('.unpriced-link').querySelector('a');
  assert.equal(after, anchor, 'updating totals keeps the same anchor node');
  assert.equal(anchor.textContent, '41 of 52 resources priced, see unpriced');
  assert.ok(view.document.activeElement === anchor, 'focus stays on the unpriced link across re-renders');
  view.mounted.unmount();
});

test('hiding the focused unpriced link moves focus to the heading and leaves other focus alone', async () => {
  const text = '1 of 2 resources priced, see unpriced';
  // The totals bar stays for its amounts in the first case and hides with the link in the second.
  for (const rest of [{ totalProjectedDisplay: '$1.00' }, {}]) {
    const view = await setup();
    const heading = view.container.querySelector('h2');
    const link = view.container.querySelector('.unpriced-link');
    const anchor = link.querySelector('a');
    view.stream.emit('ready', { totals: { ...rest, unpricedLink: text } });
    anchor.focus();
    assert.ok(view.document.activeElement === anchor, 'focus starts on the unpriced link');

    view.stream.emit('ready', { totals: rest });
    assert.equal(link.hidden, true);
    assert.equal(view.container.querySelector('.totals-bar').hidden, !rest.totalProjectedDisplay);
    assert.ok(view.document.activeElement === heading, 'focus goes to the heading when the link leaves');

    view.stream.emit('ready', { totals: { ...rest, unpricedLink: text } });
    assert.equal(link.hidden, false);
    assert.ok(view.document.activeElement === heading, 'focus does not jump back when the link returns');

    const filter = view.container.querySelector('.filter-input');
    filter.focus();
    view.stream.emit('ready', { totals: rest });
    assert.equal(link.hidden, true);
    assert.ok(view.document.activeElement === filter, 'focus elsewhere is left alone');
    view.mounted.unmount();
  }
});

test('returning from unpriced focuses the unpriced link when ready or once totals arrive, without stealing moved focus', async () => {
  const plain = await setup();
  plain.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  assert.equal(plain.mounted.focusTarget(), null, 'focusTarget is null unless returning from unpriced');
  plain.mounted.unmount();

  const immediate = await setup({ ctxExtra: { returnTo: 'unpriced' } });
  immediate.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  const immediateAnchor = immediate.container.querySelector('.unpriced-link').querySelector('a');
  assert.equal(immediate.mounted.focusTarget(), immediateAnchor);
  immediate.mounted.unmount();

  const deferredView = await setup({ ctxExtra: { returnTo: 'unpriced' } });
  assert.equal(deferredView.mounted.focusTarget(), null);
  deferredView.container.querySelector('h2').focus();
  deferredView.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  assert.ok(deferredView.document.activeElement === deferredView.container.querySelector('.unpriced-link').querySelector('a'),
    'focus reaches the unpriced link once it renders');
  deferredView.mounted.unmount();

  const movedFocus = await setup({ ctxExtra: { returnTo: 'unpriced' } });
  assert.equal(movedFocus.mounted.focusTarget(), null);
  movedFocus.container.querySelector('h2').focus();
  const filter = movedFocus.container.querySelector('.filter-input');
  filter.focus();
  movedFocus.calls[0].resolve(page([row('alpha')], { totals: { unpricedLink: '40 of 52 resources priced, see unpriced' } })); await flush();
  assert.ok(movedFocus.document.activeElement === filter, 'focus stays where the user moved it');
  movedFocus.mounted.unmount();

  const noneUnpriced = await setup({ ctxExtra: { returnTo: 'unpriced' } });
  const heading = noneUnpriced.container.querySelector('h2');
  assert.equal(noneUnpriced.mounted.focusTarget(), null);
  heading.focus();
  noneUnpriced.stream.emit('ready', { totals: {} });
  await flush();
  noneUnpriced.calls.at(-1).resolve(page([row('alpha')], { totals: { unpricedLink: '1 of 2 resources priced, see unpriced' } })); await flush();
  assert.ok(noneUnpriced.document.activeElement === heading, 'a ready view with no unpriced link clears deferred focus');
  noneUnpriced.mounted.unmount();
});

test('the optional Support column displays the server phase and transition', async () => {
  const t = await setup();
  const text = 'standard → extended 2027-01-01 (+30.00 EUR/month)';
  t.calls[0].resolve(page([row('alpha', { supportDisplay: text }), row('beta')]));
  await flush();
  assert.equal(t.container.querySelector('thead').querySelectorAll('th').at(-1).textContent, 'Support');
  const rows = t.container.querySelector('tbody').querySelectorAll('tr');
  assert.equal(rows[0].children.at(-1).textContent, text);
  assert.equal(rows[1].children.at(-1).textContent, '-');
  t.mounted.unmount();
});

test('resource detail shows the lifetime cost only when the row has one', async () => {
  const t = await setup();
  const text = '1200.00 (24m std + 12m ext) over 36 months';
  t.calls[0].resolve(page([row('urn:a'), row('urn:b')])); await flush();
  const lifetime = async (index, resource) => {
    t.container.querySelectorAll('.resource-link')[index].dispatch('click');
    t.calls.at(-1).resolve({ row: resource }); await flush();
    const terms = t.container.querySelector('.detail-panel').querySelector('.detail-list').children;
    const at = terms.findIndex((node) => node.tagName === 'dt' && node.textContent === 'Lifetime cost');
    return at < 0 ? null : terms[at + 1].textContent;
  };
  assert.equal(await lifetime(0, row('urn:a', { lifetimeDisplay: text })), text);
  assert.equal(await lifetime(1, row('urn:b')), null);
  t.mounted.unmount();
});

test('mixed-currency totals keep currency-specific lifecycle notes visible', async () => {
  const t = await setup();
  const notes = ['1 resource enters extended within 90 days: +30.00 EUR/month', '1 resource enters extended within 90 days: +10.00 USD/month'];
  t.calls[0].resolve(page([], { totals: { mixedCurrencies: true, unavailableReason: 'Totals unavailable', notes } }));
  await flush();
  assert.deepEqual(t.container.querySelectorAll('.totals-note').map(node => node.textContent), notes);
  t.mounted.unmount();
});

test('a streamed row that first carries support text adds the Support column at once', async () => {
  const t = await setup();
  t.calls[0].resolve(page([row('alpha'), row('beta')]));
  await flush();
  assert.equal(t.container.querySelector('thead').querySelectorAll('th').length, 9);
  const text = 'standard → extended 2027-01-01 (+30.00 EUR/month)';
  t.stream.emit('row', row('beta', { supportDisplay: text }));
  assert.equal(t.container.querySelector('thead').querySelectorAll('th').at(-1).textContent, 'Support');
  const rows = t.container.querySelector('tbody').querySelectorAll('tr');
  assert.deepEqual(rows.map((tr) => tr.children.length), [10, 10], 'every row gets a cell under the new header');
  assert.equal(rows[1].children.at(-1).textContent, text);
  t.mounted.unmount();
});

test('resource detail lists the support transition after pricing and omits it when absent', async () => {
  const t = await setup();
  const text = 'standard → extended 2027-01-01 (+30.00 EUR/month)';
  t.calls[0].resolve(page([row('urn:a', { supportDisplay: text }), row('urn:b')]));
  await flush();
  const detailTerms = () => t.container.querySelector('.detail-panel').querySelector('.detail-list').children;
  t.container.querySelectorAll('.resource-link')[0].dispatch('click');
  t.calls.at(-1).resolve({ row: row('urn:a', { supportDisplay: text }) }); await flush();
  const terms = detailTerms();
  const index = terms.findIndex((node) => node.tagName === 'dt' && node.textContent === 'Support');
  assert.ok(index > terms.findIndex((node) => node.tagName === 'dt' && node.textContent === 'Projected'));
  assert.equal(terms[index + 1].textContent, text);

  t.container.querySelectorAll('.resource-link')[1].dispatch('click');
  t.calls.at(-1).resolve({ row: row('urn:b') }); await flush();
  assert.ok(!detailTerms().some((node) => node.tagName === 'dt' && node.textContent === 'Support'));
  t.mounted.unmount();
});

test('parser overview keeps the source, action and estimate visible with an unknown change', async () => {
  const t = await setup();
  const source = { format: 'cfn', input: 'demo.yaml', plugin: 'example-parser', warnings: 1 };
  const banner = t.container.querySelector('.parser-source');
  assert.equal(banner.hidden, true);
  t.stream.emit('run_status', { parserSource: source });
  assert.equal(banner.hidden, false);
  assert.equal(banner.querySelector('.parser-format').textContent, 'CloudFormation');
  assert.equal(banner.querySelector('code').textContent, 'demo.yaml');
  assert.match(banner.textContent, /example-parser/);
  assert.match(banner.textContent, /1 parser warning\./);
  assert.equal(t.stream.snapshot.parserSource.input, 'demo.yaml');
  t.calls[0].resolve(page([row('WebServer', { statusDisplay: 'replacing', deltaDisplay: 'Unknown' })],
    { totals: { totalProjectedDisplay: '$25.00', totalDeltaDisplay: 'Unknown', baselineUnavailable: true } }));
  await flush();
  const resource = t.container.querySelector('tr[data-urn="WebServer"]');
  assert.match(resource.textContent, /WebServer/);
  assert.match(resource.textContent, /replacing/);
  assert.match(resource.textContent, /\$25\.00/);
  assert.match(resource.textContent, /Unknown/);
  assert.match(t.container.querySelector('.totals-note').textContent, /total change is unknown/);
  t.stream.emit('snapshot', { phases: [], rows: [], parserSource: source });
  assert.equal(banner.hidden, false);
  t.stream.emit('snapshot', { phases: [], rows: [] });
  assert.equal(banner.hidden, true);
  t.mounted.unmount();
});

const fileResponse = (name, blob = { size: 10 }) => ({
  ok: true,
  headers: { get: (header) => (header === 'Content-Disposition' ? `attachment; filename="${name}"` : null) },
  blob: async () => blob,
});
const errorResponse = (status, body) => ({ ok: false, status, text: async () => body });

async function readyExport(options) {
  const t = await setup(options);
  t.stream.emit('ready', { totals: {} });
  await flush();
  const find = (selector) => t.container.querySelector(selector);
  return { ...t, format: find('.asset-export-format'), retired: find('.asset-export-retired'),
    button: find('.asset-export-button'), status: find('.asset-export-status'), message: find('.asset-export-message') };
}

test('asset export stays disabled with a reason until ready and keeps its empty live region mounted', async () => {
  const t = await setup();
  const controls = ['.asset-export-format', '.asset-export-retired', '.asset-export-button'].map((c) => t.container.querySelector(c));
  const reason = t.container.querySelector('.asset-export-reason');
  const status = t.container.querySelector('.asset-export-status');
  assert.equal(status.attrs.role, 'status');
  assert.equal(Boolean(status.hidden), false);
  assert.deepEqual(controls.map((c) => c.disabled), [true, true, true]);
  assert.equal(controls[2].attrs['aria-describedby'], reason.attrs.id ?? reason.id);
  assert.equal(reason.hidden, false);
  assert.equal(reason.textContent, 'Available once loading finishes.');
  assert.equal(Boolean(controls[1].checked), false);
  assert.deepEqual(controls[0].querySelectorAll('option').map((o) => [o.attrs.value, o.textContent]),
    [['csv', 'CSV'], ['json', 'JSON'], ['cyclonedx', 'CycloneDX']]);
  const labels = t.container.querySelector('.asset-export').querySelectorAll('label').map((l) => l.textContent);
  assert.match(labels[0], /^Asset register format/);
  assert.equal(labels[1], 'Include destroyed resources');
  assert.equal(controls[2].textContent, 'Export assets');

  t.stream.emit('ready', { totals: {} });
  assert.deepEqual(controls.map((c) => c.disabled), [false, false, false]);
  assert.equal(reason.hidden, true);
  assert.equal(reason.textContent, '', 'an enabled button keeps no loading description');

  t.stream.emit('snapshot', { phases: [], rows: [], ready: false });
  assert.deepEqual(controls.map((c) => c.disabled), [true, true, true]);
  t.mounted.unmount();
});

for (const [format, filename] of [['csv', 'assets.csv'], ['json', 'assets.json'], ['cyclonedx', 'bom.json']]) {
  test(`asset export saves ${format} under the server's file name and keeps focus`, async () => {
    const pending = deferred();
    const t = await readyExport({ fetchImpl: () => pending.promise });
    t.format.value = format;
    t.button.focus();
    t.button.dispatch('click');
    assert.equal(t.button.disabled, true);
    assert.equal(t.button.textContent, 'Exporting…');
    assert.equal(t.message.textContent, 'Building the asset register…');
    assert.equal(t.fetches.at(-1).url, `/api/assets/export?format=${format}&includeRetired=false`);
    assert.equal(t.downloads.length, 0);

    pending.resolve(fileResponse(filename));
    await flush();
    assert.deepEqual(t.downloads.map((d) => d.download), [filename]);
    assert.equal(t.message.textContent, `Download started: ${filename}`);
    assert.equal(t.button.textContent, 'Export assets');
    assert.equal(t.button.disabled, false);
    assert.ok(t.document.activeElement === t.button, 'focus returns to the export button');
    assert.equal(t.revokedUrls.length, 0);
    t.mounted.unmount();
    for (const run of t.timers.values()) run();
    assert.deepEqual(t.revokedUrls, [t.downloads[0].href]);
  });
}

test('asset export asks the selected stack for destroyed resources', async () => {
  const t = await readyExport({ basePrefix: '/s/staging', fetchImpl: async () => fileResponse('assets.csv') });
  t.retired.checked = true;
  t.button.dispatch('click');
  await flush();
  assert.equal(t.fetches.at(-1).url, '/s/staging/api/assets/export?format=csv&includeRetired=true');
  assert.equal(t.downloads.length, 1);
  t.mounted.unmount();
});

const unreachable = 'Network error: the finfocus server is unreachable.';
for (const [name, fetchImpl, want] of [
  ['400', async () => errorResponse(400, '{"code":"invalid_asset_query","error":"needs stack state"}'), 'needs stack state'],
  ['502', async () => errorResponse(502, '{"code":"assets_unavailable","error":"asset register unavailable"}'), 'asset register unavailable'],
  ['503', async () => errorResponse(503, '{"code":"not_ready","error":"stack resources are loading"}'), 'stack resources are loading'],
  ['non-JSON error', async () => errorResponse(500, '<html>'), 'Request failed with status 500.'],
  ['unreachable server', async () => { throw new TypeError('Failed to fetch'); }, unreachable],
  ['interrupted transfer', async () => ({ ...fileResponse('assets.csv'), blob: async () => { throw new TypeError('network error'); } }), unreachable],
]) {
  test(`asset export reports a ${name} failure, saves nothing, and keeps focus`, async () => {
    const t = await readyExport({ fetchImpl });
    t.button.focus();
    t.button.dispatch('click');
    await flush();
    assert.equal(t.downloads.length, 0);
    assert.match(t.status.className, /asset-export-status-error/);
    assert.equal(t.message.textContent, want);
    assert.equal(t.button.disabled, false);
    assert.ok(t.document.activeElement === t.button, 'focus returns to the export button');
    t.mounted.unmount();
  });
}

test('asset export leaves focus where the user moved it', async () => {
  const pending = deferred();
  const t = await readyExport({ fetchImpl: () => pending.promise });
  const filter = t.container.querySelector('.filter-input');
  t.button.focus();
  t.button.dispatch('click');
  filter.focus();
  pending.resolve(fileResponse('assets.csv'));
  await flush();
  assert.equal(t.downloads.length, 1);
  assert.ok(t.document.activeElement === filter, 'focus stays in the filter box');
  t.mounted.unmount();
});

test('asset export moves focus to the heading when the stack is loading again', async () => {
  const pending = deferred();
  const t = await readyExport({ fetchImpl: () => pending.promise });
  t.button.focus();
  t.button.dispatch('click');
  t.stream.emit('snapshot', { phases: [], rows: [], ready: false });
  pending.resolve(fileResponse('assets.csv'));
  await flush();
  assert.equal(t.button.disabled, true);
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus moves to the heading');
  t.mounted.unmount();
});

test('asset export stops with the view and saves nothing afterwards', async () => {
  const pending = deferred();
  const t = await readyExport({ fetchImpl: () => pending.promise });
  t.button.dispatch('click');
  const { signal } = t.fetches.at(-1).init;
  assert.equal(signal.aborted, false);
  t.mounted.unmount();
  assert.equal(signal.aborted, true);
  pending.resolve(fileResponse('assets.csv'));
  await flush();
  assert.equal(t.downloads.length, 0);
});

const answer = async (t, resp) => { t.calls.filter((call) => call.path.endsWith('/query')).at(-1).resolve(resp); await flush(); };

test('the totals bar links to the licenses page only while the stack has licenses', async () => {
  const t = await setup();
  const link = t.container.querySelector('.licenses-link');
  assert.equal(link.hidden, true);
  await answer(t, page([row('alpha')], { licenses: [{}, {}] }));
  assert.equal(link.hidden, false);
  assert.equal(t.container.querySelector('.totals-bar').hidden, false, 'the bar shows for the link alone');
  const anchor = link.querySelector('a');
  assert.equal(anchor.textContent, '2 included licenses');
  assert.equal(anchor.attrs.href, '#/licenses');
  anchor.focus();
  t.stream.emit('ready', { totals: {} });
  await answer(t, page([row('alpha')], { licenses: [{}] }));
  assert.equal(anchor.textContent, '1 included license');
  assert.ok(t.document.activeElement === anchor, 'focus stays on the link');
  t.stream.emit('ready', { totals: {} });
  await answer(t, page([row('alpha')]));
  assert.equal(link.hidden, true);
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus goes to the heading when the link leaves');
  const filter = t.container.querySelector('input'); filter.focus();
  t.stream.emit('ready', { totals: {} });
  await answer(t, page([row('alpha')]));
  assert.ok(t.document.activeElement === filter, 'focus elsewhere is left alone');
  t.mounted.unmount();
});

test('a resource handed over by another view opens its detail, and closing it goes to the heading', async () => {
  const t = await setup({ ctxExtra: { resource: 'urn::vm' } });
  const detail = t.calls.find((call) => call.path.startsWith('/api/overview/resource?'));
  assert.equal(detail.path, `/api/overview/resource?urn=${encodeURIComponent('urn::vm')}`);
  const panel = t.container.querySelector('.detail-panel');
  detail.resolve(row('urn::vm', { displayName: 'vm' })); await flush();
  assert.equal(panel.hidden, false);
  assert.ok(t.document.activeElement === panel.querySelector('h3'), 'focus goes to the detail');
  t.container.querySelector('.detail-close').dispatch('click');
  assert.equal(panel.hidden, true);
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus goes to the heading');
  t.mounted.unmount();
});


const policyResults = (extra = {}) => ({ state: 'ready', headline: '1 mandatory fail, 1 pass', mandatoryFailure: true, missing: [],
  rules: [{ source: 'tags', ruleId: 'owner', pass: 1, fail: 1, notApplicable: 0, unknown: 0, unpriced: 0, mandatoryFailure: true,
    failedResources: ['urn:a'], display: { monthly: '30.00 / 40.00 USD', percent: '75.00%', mandatoryFailure: 'from the server' } }], ...extra });

test('policy results follow the costs and add the column, summary, and rule table', async () => {
  const t = await setup();
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, policy: { state: '' }, totals: { totalProjectedDisplay: '$40.00' } });
  t.calls.filter((call) => call.path.endsWith('/query')).at(-1).resolve(page([row('urn:a'), row('urn:b')])); await flush();
  const headers = () => t.container.querySelector('thead').querySelectorAll('th').map((th) => th.textContent);
  const section = t.container.querySelector('.policy-results');
  const status = t.container.querySelector('.policy-status');
  const summary = () => t.container.querySelectorAll('.totals-item').map((node) => node.textContent);
  assert.ok(!headers().includes('Policy'), 'no column without a source');
  assert.equal(section.hidden, true);
  assert.deepEqual(summary(), ['Projected: $40.00']);

  t.stream.emit('policy', { state: 'checking', headline: 'checking...', rules: [], missing: [] });
  assert.deepEqual(summary(), ['Projected: $40.00', 'Policy: checking...']);
  assert.equal(section.hidden, true);

  t.stream.emit('policy', policyResults({ missing: ['"tags": no answer (1 unknown)'] }));
  const query = t.calls.at(-1);
  assert.equal(query.path, '/api/overview/query');
  query.resolve(page([row('urn:a', { policyDisplay: 'mandatory fail' }), row('urn:b')])); await flush();
  assert.equal(headers().at(9), 'Policy');
  const rows = t.container.querySelector('tbody').querySelectorAll('tr');
  assert.equal(rows[0].children.at(-1).textContent, 'mandatory fail');
  assert.equal(rows[1].children.at(-1).textContent, '-');
  assert.deepEqual(summary(), ['Projected: $40.00', 'Policy: 1 mandatory fail, 1 pass']);
  assert.equal(section.hidden, false);
  assert.match(section.textContent, /30\.00 \/ 40\.00 USD75\.00%from the server/);
  assert.match(status.textContent, /tags": no answer \(1 unknown\)/);
  assert.equal(status.attrs.role, 'status');

  t.stream.emit('policy', { state: '', headline: '', rules: null, missing: null });
  assert.equal(section.hidden, true);
  assert.equal(status.textContent, '');
  assert.deepEqual(summary(), ['Projected: $40.00']);
  t.mounted.unmount();
});

test('a reconnect keeps an opened failure list, and a listed resource opens its detail', async () => {
  const t = await setup();
  t.stream.emit('policy', policyResults());
  const list = t.container.querySelector('.policy-results').querySelector('details');
  list.open = true;
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, policy: policyResults() });
  assert.ok(t.container.querySelector('.policy-results').querySelector('details') === list, 'the same results are not rebuilt');

  list.querySelector('button').dispatch('click');
  const detail = t.calls.at(-1);
  assert.equal(detail.path, '/api/overview/resource?urn=urn%3Aa');
  const reason = '<img src=x onerror=alert(1)>';
  detail.resolve({ row: row('urn:a'), display: { policy: [
    { source: 'tags', rule: 'owner', result: 'mandatory fail', reason }, { source: 'tags', rule: 'region', result: 'pass', reason: '' },
  ] } }); await flush();
  const outcomes = t.container.querySelector('.policy-outcomes');
  assert.deepEqual(outcomes.children.map((li) => li.textContent), [`mandatory fail tags / owner: ${reason}`, 'pass tags / region']);
  assert.equal(outcomes.querySelector('img'), null);
  t.mounted.unmount();
});

test('an open detail follows the policy results without moving focus', async () => {
  const t = await setup({ ctxExtra: { resource: 'urn:a' } });
  const last = () => t.calls.filter((call) => call.path.startsWith('/api/overview/resource?')).at(-1);
  const answer = async (call, result) => {
    call.resolve({ row: row('urn:a'), display: { policy: result === undefined ? undefined : result.map((text) => ({ source: 's', rule: 'r', result: text, reason: '' })) } });
    await flush();
  };
  const section = () => t.container.querySelector('.detail-policy').textContent;
  t.stream.emit('policy', policyResults());
  await answer(last(), ['pass']);
  assert.equal(section(), '', 'an answer that began before these results is not shown');
  await answer(last(), ['mandatory fail']);
  assert.equal(section(), 'Policymandatory fail s / r');
  const close = t.container.querySelector('.detail-close');
  close.focus();

  t.stream.emit('policy', { state: 'checking', headline: 'checking...', rules: [], missing: [] });
  assert.equal(section(), 'PolicyThe policy check is still running.');
  t.stream.emit('policy', policyResults({ headline: '2 pass' }));
  const superseded = last();
  t.stream.emit('policy', policyResults({ headline: '1 pass' }));
  await answer(last(), ['pass']);
  await answer(superseded, ['mandatory fail']);
  assert.equal(section(), 'Policypass s / r', 'an answer from older results is dropped');
  assert.ok(t.document.activeElement === close, 'focus stays');

  t.stream.emit('policy', policyResults({ headline: 'no rule applies' }));
  await answer(last(), []);
  assert.equal(section(), 'PolicyNo policy rule applies to this resource.');
  t.stream.emit('policy', { state: '', headline: '', rules: null, missing: null });
  assert.equal(section(), '', 'a removed source leaves nothing');
  t.mounted.unmount();
});

test('a removed policy source leaves no status when the page query fails', async () => {
  const t = await setup();
  const last = () => t.calls.filter((call) => call.path.endsWith('/query')).at(-1);
  t.stream.emit('policy', policyResults());
  last().resolve(page([row('urn:a', { policyDisplay: 'mandatory fail' })])); await flush();
  const table = t.container.querySelector('.overview-table');
  assert.match(table.textContent, /mandatory fail/);
  t.stream.emit('policy', { state: '', headline: '', rules: null, missing: null });
  assert.doesNotMatch(table.textContent, /mandatory fail/);
  last().reject(new Error('offline')); await flush();
  assert.doesNotMatch(table.textContent, /mandatory fail/);
  t.mounted.unmount();
});

test('a reconnect with equal totals still refreshes an open detail', async () => {
  const t = await setup({ ctxExtra: { resource: 'urn:a' } });
  const last = () => t.calls.filter((call) => call.path.startsWith('/api/overview/resource?')).at(-1);
  const answer = async (reason) => {
    last().resolve({ row: row('urn:a'), display: { policy: [{ source: 's', rule: 'r', result: 'mandatory fail', reason }] } }); await flush();
  };
  t.stream.emit('policy', policyResults());
  await answer('early'); await answer('missing Owner');
  const section = () => t.container.querySelector('.detail-policy').textContent;
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, policy: policyResults() });
  assert.equal(section(), 'Policymandatory fail s / r: missing Owner', 'the section stays until the answer');
  const slow = last();
  t.stream.emit('snapshot', { phases: [], rows: [], ready: true, policy: policyResults() });
  await answer('missing Team');
  slow.reject(new Error('offline')); await flush();
  assert.equal(section(), 'Policymandatory fail s / r: missing Team', 'only the newest request counts');
  t.mounted.unmount();
});
