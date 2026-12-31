import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkView } from './view_linker.mjs';

// Compare DOM doubles only with assert.ok(a === b): a failed equal or
// deepEqual prints the whole linked document and can exhaust memory.
class Node {
  constructor(tag, doc) {
    this.tagName = tag;
    this.doc = doc;
    this.children = [];
    this.listeners = new Map();
    this.attrs = {};
    this.dataset = {};
    this.style = {};
    this.hidden = false;
    this.value = '';
  }
  append(...children) {
    for (const child of children) {
      if (child === undefined || child === null) continue;
      if (typeof child !== 'string') child.parent = this;
      this.children.push(child);
    }
  }
  replaceChildren(...children) {
    for (const child of this.children) if (typeof child !== 'string') child.parent = null;
    this.children = [];
    this.append(...children);
  }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map((c) => (typeof c === 'string' ? c : c.textContent)).join(''); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = v; if (k === 'class') this.className = v; }
  removeAttribute(k) { delete this.attrs[k]; }
  addEventListener(k, fn) { this.listeners.set(k, [...(this.listeners.get(k) ?? []), fn]); }
  removeEventListener(k, fn) { this.listeners.set(k, (this.listeners.get(k) ?? []).filter((f) => f !== fn)); }
  dispatch(k, event = { target: this, preventDefault() {}, stopPropagation() {} }) {
    for (const fn of [...(this.listeners.get(k) ?? [])]) fn(event);
  }
  focus() { this.doc.activeElement = this; this.dispatch('focus'); }
  showModal() { this.open = true; }
  close() {
    this.open = false;
    this.doc.activeElement = null;
    this.dispatch('close');
  }
  contains(target) {
    return target === this || this.children.some((c) => typeof c !== 'string' && c.contains(target));
  }
  get isConnected() { return this === this.doc || Boolean(this.parent?.isConnected); }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  querySelectorAll(selector) {
    const match = (n) => (selector[0] === '#' ? n.id === selector.slice(1)
      : selector[0] === '.' ? n.className?.split(' ').includes(selector.slice(1)) : n.tagName === selector);
    return this.children.filter((c) => typeof c !== 'string')
      .flatMap((c) => [...(match(c) ? [c] : []), ...c.querySelectorAll(selector)]);
  }
}

const flush = () => new Promise((resolve) => setImmediate(resolve));

async function environment() {
  const document = new Node('document');
  document.doc = document;
  document.activeElement = null;
  document.createElement = (tag) => new Node(tag, document);
  document.createElementNS = (_ns, tag) => new Node(tag, document);
  const context = vm.createContext({ document, AbortController, console });
  const app = new vm.SyntheticModule(['el'], function () {
    this.setExport('el', (tag, attrs = {}, ...children) => {
      const node = document.createElement(tag);
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null) continue;
        if (k === 'text') node.textContent = v;
        else if (k === 'class') node.className = v;
        else if (k === 'dataset') Object.assign(node.dataset, v);
        else node.setAttribute(k, v);
      }
      node.append(...children.flat());
      return node;
    });
  }, { context });
  await app.link(() => {});
  await app.evaluate();
  const calls = [];
  // Stands in for app.js's api, which puts every path through withBase.
  const request = (path, options) => new Promise((resolve, reject) => calls.push({ path: `/s/dev${path}`, options, resolve, reject }));
  const api = { get: request, post: (path, _body, options) => request(path, options) };
  const stream = { handlers: new Map(), on(name, fn) { this.handlers.set(name, fn); return () => this.handlers.delete(name); } };
  return { document, context, app, api, calls, stream };
}

async function mountView(name) {
  const env = await environment();
  const mod = new vm.SourceTextModule(await readFile(new URL(`../static/views/${name}.js`, import.meta.url), 'utf8'), { context: env.context });
  await linkView(mod, env.app, env.context, name);
  await mod.evaluate();
  const container = env.document.createElement('div');
  env.document.append(container);
  const mounted = mod.namespace.mount(container, { api: env.api, stream: env.stream });
  const blameCalls = () => env.calls.filter((call) => call.path.includes('/api/cost/blame'));
  return { ...env, container, mounted, blameCalls };
}

const URN = 'urn:pulumi:prod::demo::aws:rds/instance:Instance::analytics-db';

const report = (overrides = {}) => ({
  availability: { dailySource: 'stored', notes: [] },
  inflections: [{
    date: '2026-12-26',
    causes: [{
      urn: URN,
      classification: 'direct',
      provenance: 'billed',
      dailyDelta: 29.3,
      primaryUpdate: { display: 'RAW-UPDATE' },
      location: { file: 'ignored.ts', line: 1 },
      display: {
        dailyDelta: 'DAILY', monthlyDelta: 'MONTHLY', classification: 'Direct', share: 'SHARE',
        update: 'Pulumi Update #48 (2026-12-25 21:14Z)', change: 'sku: a → b', location: 'infra/database.ts:47', provenance: 'billed',
      },
    }, {
      urn: 'urn:nat',
      classification: 'indirect',
      provenance: 'estimated',
      indirectDrivers: [
        { location: { display: 'infra/workers.ts:112 (shared by 4 resources)' } },
        { location: { display: 'infra/workers.ts:112 (shared by 4 resources)' } },
      ],
      display: {
        dailyDelta: 'D2', monthlyDelta: 'M2', classification: 'Indirect candidate', share: 'S2', provenance: 'estimated',
        drivers: ['4 created aws:ecs/service:Service resources linked via a → b'],
      },
    }, {
      urn: 'urn:logs',
      classification: 'unattributed',
      provenance: '',
      candidateUpdates: [{ display: 'CANDIDATE-46' }],
      display: { dailyDelta: 'D3', monthlyDelta: 'M3', classification: 'Unattributed', provenance: 'unknown', unattributedReason: 'REASON-TEXT' },
    }],
  }],
  display: { window: 'W', summary: 'SUMMARY', status: 'SERVER-STATUS' },
  ...overrides,
});

async function blame(options = {}) {
  const env = await environment();
  const source = await readFile(new URL('../static/blame.js', import.meta.url), 'utf8');
  const textBreaks = new vm.SourceTextModule(await readFile(new URL('../static/text-breaks.js', import.meta.url), 'utf8'), { context: env.context });
  await textBreaks.link(() => env.app);
  const mod = new vm.SourceTextModule(source, { context: env.context });
  await mod.link((specifier) => (specifier.endsWith('text-breaks.js') ? textBreaks : env.app));
  await mod.evaluate();
  const container = env.document.createElement('div');
  env.document.append(container);
  mod.namespace.appendResourceBlame(container, { get: env.api.get, id: URN, current: () => true, ...options });
  return { ...env, container, source };
}

test('blame requests the resource through api.get with only the given extras', async () => {
  const plain = await blame();
  assert.equal(plain.calls[0].path, `/s/dev/api/cost/blame?urn=${encodeURIComponent(URN)}&direction=all`);
  const extras = await blame({ from: '2026-10-01', to: '2026-10-11', minDelta: 0 });
  assert.equal(extras.calls[0].path, `/s/dev/api/cost/blame?urn=${encodeURIComponent(URN)}&direction=all&from=2026-10-01&to=2026-10-11&minDelta=0`);
  assert.match(plain.container.textContent, /Cost blame/);
  assert.ok(plain.container.querySelectorAll('p').some((p) => p.attrs.role === 'status'));
});

test('blame shows the server display strings in a captioned table', async () => {
  const t = await blame();
  t.calls[0].resolve(report());
  await flush();
  assert.equal(t.container.querySelector('h4').textContent, 'Cost blame');
  assert.ok(t.container.querySelector('table').className.split(' ').includes('detail-table'));
  assert.ok(t.container.querySelector('caption').textContent);
  assert.ok(t.container.querySelectorAll('th').every((th) => th.attrs.scope === 'col'));
  const rows = t.container.querySelector('tbody').querySelectorAll('tr');
  assert.equal(rows.length, 3);
  for (const text of ['2026-12-26', 'DAILY', 'MONTHLY', 'Direct (SHARE)', 'Pulumi Update #48 (2026-12-25 21:14Z)', 'sku: a → b', 'infra/database.ts:47']) {
    assert.ok(rows[0].textContent.includes(text), text);
  }
  assert.ok(rows[1].textContent.includes('4 created aws:ecs/service:Service resources linked via a → b'));
  assert.ok(rows[1].textContent.includes('estimated'));
  assert.equal(rows[1].textContent.split('infra/workers.ts:112 (shared by 4 resources)').length, 2, 'a shared location prints once');
  assert.ok(rows[2].textContent.includes('REASON-TEXT'));
  assert.ok(rows[2].textContent.includes('CANDIDATE-46'));
  assert.ok(t.container.textContent.includes('SERVER-STATUS'));
  assert.ok(!/29\.3|RAW-UPDATE|ignored\.ts/.test(t.container.textContent));
  assert.equal(t.container.querySelectorAll('.blame-table .col-num wbr').length, 0, 'an amount never breaks');
  assert.ok(t.container.querySelectorAll('wbr').length > 0, 'long names get wrap points');
});

test('blame renders hostile text as text and formats nothing itself', async () => {
  const t = await blame();
  const hostile = '<img src=x onerror=alert(1)>';
  const body = report();
  body.inflections[0].causes[0].display.change = hostile;
  body.availability.notes = [hostile];
  t.calls[0].resolve(body);
  await flush();
  assert.ok(t.container.textContent.includes(hostile));
  assert.equal(t.container.querySelectorAll('img').length, 0);
  assert.doesNotMatch(t.source, /innerHTML|insertAdjacentHTML|outerHTML/);
  assert.doesNotMatch(t.source, /toFixed|toLocale|Intl\.|Math\.|parseFloat|Number\(/);
});

test('blame with no inflections shows the server status and the notes without a table', async () => {
  const t = await blame();
  t.calls[0].resolve(report({
    inflections: [],
    availability: { notes: ['Day 2026-12-29 has not settled.', 'History is unavailable.'] },
    display: { status: 'No spend inflections detected.' },
  }));
  await flush();
  assert.equal(t.container.querySelectorAll('table').length, 0);
  assert.ok(t.container.textContent.includes('No spend inflections detected.'));
  assert.deepEqual(t.container.querySelectorAll('li').map((li) => li.textContent), ['Day 2026-12-29 has not settled.', 'History is unavailable.']);
});

test('blame shows the server error for a 502 or 503 and ignores an abort', async () => {
  for (const status of [502, 503]) {
    const t = await blame();
    t.calls[0].reject(Object.assign(new Error(`server says ${status}`), { status }));
    await flush();
    const alert = t.container.querySelector('.error-banner');
    assert.equal(alert.hidden, false);
    assert.equal(alert.attrs.role, 'alert');
    assert.equal(alert.textContent, `server says ${status}`);
  }
  const t = await blame();
  t.calls[0].reject(Object.assign(new Error('aborted'), { name: 'AbortError' }));
  await flush();
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
});

test('blame ignores a response that is no longer current', async () => {
  const t = await blame({ current: () => false });
  t.calls[0].resolve(report());
  await flush();
  assert.equal(t.container.querySelectorAll('table').length, 0);
});

const costPage = () => ({
  rows: [{ id: URN, type: 'aws:rds/instance:Instance', costDisplay: '$1', canDetail: true }],
  totalDisplay: '$1', page: 1, totalPages: 1,
});

async function openCostDetail(groupBy) {
  const t = await mountView('cost');
  if (groupBy) {
    t.container.querySelector('#cost-group').value = groupBy;
    t.container.querySelector('#cost-group').dispatch('change');
  }
  t.calls.filter((call) => call.path.includes('/api/cost/actual/query')).at(-1).resolve(costPage());
  await flush();
  t.container.querySelector('.detail-button').dispatch('click');
  t.calls.at(-1).resolve({ result: { resourceId: URN } });
  await flush();
  return t;
}

test('cost detail asks for blame only for ungrouped and resource-grouped rows', async () => {
  for (const groupBy of ['', 'resource']) {
    const t = await openCostDetail(groupBy);
    assert.equal(t.blameCalls().length, 1, groupBy);
    assert.equal(t.blameCalls()[0].path, `/s/dev/api/cost/blame?urn=${encodeURIComponent(URN)}&direction=all`);
  }
  for (const groupBy of ['type', 'provider']) {
    const t = await openCostDetail(groupBy);
    assert.equal(t.blameCalls().length, 0, groupBy);
  }
});

test('cost detail drops a blame response that arrives after close or reopen', async () => {
  const t = await openCostDetail('');
  const dialog = t.container.querySelector('dialog');
  dialog.close();
  assert.equal(t.blameCalls()[0].options.signal.aborted, true);
  t.container.querySelector('.detail-button').dispatch('click');
  t.blameCalls()[0].resolve(report());
  await flush();
  assert.ok(!dialog.textContent.includes('SERVER-STATUS'));
  t.mounted.unmount();
});

const anomaly = (overrides = {}) => ({
  resource: URN, type: 'aws:rds/instance:Instance',
  period: { start: '2026-10-01T00:00:00Z', end: '2026-10-11T00:00:00Z' },
  currency: 'USD', display: { baseline: '$1', observed: '$2', deviation: '+$1', drift: '+100%', period: 'P' },
  ...overrides,
});

async function anomalies(items, extra = {}) {
  const t = await mountView('anomalies');
  t.calls[0].resolve({ considered: items.length, summary: 's', anomalies: items, ...extra });
  await flush();
  return { ...t, dialog: t.container.querySelector('dialog') };
}

const rowButton = (t) => t.container.querySelector('.anomalies-wrap').querySelector('.detail-button');
const closeButton = (t) => t.dialog.querySelectorAll('button').find((b) => b.textContent === 'Close details');
const query = (call) => call.path.slice(call.path.indexOf('?') + 1);
const base = `urn=${encodeURIComponent(URN)}&direction=all`;

test('an anomaly row opens a labelled modal with the period dates and minDelta=0', async () => {
  const t = await anomalies([anomaly()]);
  const button = rowButton(t);
  assert.equal(button.attrs.type, 'button');
  assert.equal(button.dataset.id, URN);
  assert.equal(button.textContent, URN);
  assert.equal(t.dialog.className, 'detail-panel passphrase-dialog');
  assert.equal(t.dialog.attrs['aria-labelledby'], 'anomalies-detail-title');
  assert.equal(t.dialog.querySelector('h3').textContent, 'Anomaly blame details');
  button.dispatch('click');
  assert.equal(t.dialog.open, true);
  assert.match(t.dialog.textContent, /Loading blame details…/);
  assert.equal(query(t.blameCalls()[0]), `${base}&from=2026-10-01&to=2026-10-11&minDelta=0`);
  t.blameCalls()[0].resolve(report());
  await flush();
  assert.ok(t.dialog.textContent.includes('SERVER-STATUS'));
  t.mounted.unmount();
});

test('anomaly dates are UTC, capped at today, and left out for a zero period', async () => {
  const today = new Date().toISOString().slice(0, 10);
  const zero = { start: '0001-01-01T00:00:00Z', end: '0001-01-01T00:00:00Z' };
  const cases = [
    [{ start: '2026-10-01T23:00:00-05:00', end: '2999-01-01T00:00:00Z' }, `&from=2026-10-02&to=${today}`],
    [zero, ''],
    [{ start: '2026-10-01T00:00:00Z' }, ''],
    [undefined, ''],
  ];
  for (const [period, dates] of cases) {
    const t = await anomalies([anomaly({ period })]);
    rowButton(t).dispatch('click');
    assert.equal(query(t.blameCalls()[0]), `${base}${dates}&minDelta=0`);
    t.mounted.unmount();
  }
});

test('outside-stack anomalies have no detail button', async () => {
  const t = await anomalies([], { outsideStack: [anomaly({ resource: 'i-elsewhere', display: { scope: 'scope' } })] });
  assert.equal(t.container.querySelectorAll('.detail-button').length, 0);
  t.mounted.unmount();
});

test('closing the anomaly dialog aborts and returns focus, also after a re-render', async () => {
  const t = await anomalies([anomaly()]);
  const button = rowButton(t);
  button.dispatch('click');
  closeButton(t).dispatch('click');
  assert.equal(t.dialog.open, false);
  assert.ok(t.document.activeElement === button, 'Close details returns to the launcher');
  assert.equal(t.blameCalls()[0].options.signal.aborted, true);

  button.dispatch('click');
  t.stream.handlers.get('ready')();
  t.calls.at(-1).resolve({ considered: 1, summary: 's', anomalies: [anomaly()] });
  await flush();
  // Escape closes a modal natively, which fires only close.
  t.dialog.close();
  const rerendered = rowButton(t);
  assert.ok(rerendered !== button);
  assert.ok(t.document.activeElement === rerendered, 'focus returns to the new button');

  rerendered.dispatch('click');
  t.stream.handlers.get('ready')();
  t.calls.at(-1).resolve({ considered: 1, summary: 's', anomalies: [] });
  await flush();
  t.dialog.close();
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'a gone row falls back to the heading');
  t.mounted.unmount();
});

test('a stale anomaly blame response is ignored and unmount aborts', async () => {
  const t = await anomalies([anomaly()]);
  rowButton(t).dispatch('click');
  t.dialog.close();
  rowButton(t).dispatch('click');
  t.blameCalls()[0].resolve(report());
  await flush();
  assert.ok(!t.dialog.textContent.includes('SERVER-STATUS'));
  t.mounted.unmount();
  assert.equal(t.blameCalls()[1].options.signal.aborted, true);
  assert.equal(t.dialog.open, false);
});

test('Escape closes an anomaly tooltip and leaves the dialog key alone', async () => {
  const t = await anomalies([anomaly({ alsoFlagged: [{ method: 'vendor' }], display: { method: 'drift +vendor' } })], { showMethod: true });
  const tip = t.container.querySelector('.anomaly-tooltip');
  const press = () => {
    let prevented = false;
    t.document.dispatch('keydown', { key: 'Escape', preventDefault() { prevented = true; }, stopPropagation() {} });
    return prevented;
  };
  t.container.querySelector('.anomaly-also-vendor').dispatch('click');
  assert.equal(press(), true);
  assert.equal(tip.dataset.open, undefined);

  t.container.querySelector('.anomaly-also-wrap').dispatch('mouseenter');
  rowButton(t).dispatch('click');
  assert.equal(tip.dataset.open, undefined, 'opening the dialog closes the tooltip');
  assert.equal(press(), false, 'the dialog handles its own Escape');
  t.mounted.unmount();
});
