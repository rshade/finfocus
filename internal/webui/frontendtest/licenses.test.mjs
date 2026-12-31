import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkView } from './view_linker.mjs';

class Node {
  constructor(tag, doc) { this.tagName = tag; this.doc = doc; this.children = []; this.listeners = new Map(); this.attrs = {}; this.dataset = {}; this.hidden = false; this.value = ''; }
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent = this; this.children.push(child); } }
  // A browser drops focus to the page when the focused element is removed.
  replaceChildren(...children) {
    if (this.doc.activeElement !== this && this.contains(this.doc.activeElement)) this.doc.activeElement = null;
    for (const child of this.children) if (typeof child !== 'string') child.parent = null;
    this.children = []; this.append(...children);
  }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = v; if (k === 'class') this.className = v; }
  getAttribute(k) { return this.attrs[k] ?? null; }
  focus() { this.doc.activeElement = this; }
  contains(node) { for (let at = node; at; at = at.parent) if (at === this) return true; return false; }
  addEventListener(k, fn) { this.listeners.set(k, fn); }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  querySelectorAll(selector) {
    const match = n => selector[0] === '#' ? n.id === selector.slice(1) : selector[0] === '.' ? n.className?.split(' ').includes(selector.slice(1)) : n.tagName === selector;
    return this.children.filter(c => typeof c !== 'string').flatMap(c => [...(match(c) ? [c] : []), ...c.querySelectorAll(selector)]);
  }
}
const flush = () => new Promise(resolve => setImmediate(resolve));

async function setup({ snapshot } = {}) {
  const document = new Node('document'); document.doc = document; document.activeElement = null;
  document.createElement = tag => new Node(tag, document);
  const context = vm.createContext({ document, AbortController, console, URL });
  const app = new vm.SyntheticModule(['el', 'api', 'base', 'withBase'], function () {
    this.setExport('el', (tag, attrs = {}, ...children) => {
      const node = document.createElement(tag);
      for (const [k, v] of Object.entries(attrs)) {
        if (v === undefined || v === null) continue;
        if (k === 'text') node.textContent = v; else if (k === 'class') node.className = v; else if (k === 'dataset') Object.assign(node.dataset, v);
        else if (k.startsWith('on')) node.addEventListener(k.slice(2), v); else node.setAttribute(k, v);
      }
      node.append(...children.flat().filter(child => child !== null && child !== undefined));
      return node;
    });
  }, { context });
  await app.link(() => {}); await app.evaluate();
  const mod = new vm.SourceTextModule(await readFile(new URL('../static/views/licenses.js', import.meta.url), 'utf8'), { context });
  await linkView(mod, app, context, 'licenses'); await mod.evaluate();
  const calls = [], visits = [], handlers = new Map();
  const api = { post(path, body, options) { return new Promise((resolve, reject) => calls.push({ path, body, options, resolve, reject })); } };
  const stream = {
    snapshot,
    on(name, fn) { if (!handlers.has(name)) handlers.set(name, new Set()); handlers.get(name).add(fn); return () => handlers.get(name).delete(fn); },
    emit(name, payload) { for (const fn of [...(handlers.get(name) ?? [])]) fn(payload); },
  };
  const container = document.createElement('div'); document.append(container);
  const mounted = mod.namespace.mount(container, { api, stream, navigate: (...args) => visits.push(args) });
  const answer = async (licenses) => { calls.at(-1).resolve(licenses ? { licenses } : {}); await flush(); };
  return { document, container, calls, visits, mounted, stream, handlers, answer, texts: selector => container.querySelectorAll(selector).map(node => node.textContent) };
}

const rows = [{ urn: 'urn:vm', displayName: 'vm', type: 'aws:ec2/instance:Instance' }];
const ready = { ready: true, rows };
const group = (extra = {}) => ({ publisher: 'Vendor', product: 'Database', edition: 'Pro',
  resources: [{ urn: 'urn:vm', display: 'license USD 35.00/month  could save up to USD 30.00/month', monthlySavings: 30 }], ...extra });
const note = t => t.container.querySelectorAll('.view-note').at(-1);

test('each license lists its availability, then resources by name with the server price text', async () => {
  const t = await setup({ snapshot: ready });
  assert.equal(t.calls[0].path, '/api/overview/query');
  await t.answer([
    group({ available: [{ source: 'inventory', metric: 'core', units: 0 }, { source: 'inventory', metric: 'user', units: 4 }] }),
    group({ publisher: '', product: '', edition: '', resources: [{ urn: 'urn:gone' }] }),
  ]);
  assert.deepEqual(t.texts('h3'), ['Vendor / Database / Pro', 'Unknown publisher / Unknown product']);
  assert.deepEqual(t.texts('caption'), ['Available units', 'Resources', 'Resources'], 'missing availability has no table');
  assert.deepEqual(t.texts('td'), ['inventory', 'core', '0', 'inventory', 'user', '4',
    'vm', 'aws:ec2/instance:Instance', 'license USD 35.00/month  could save up to USD 30.00/month',
    'urn:gone', '', 'Not reported']);
  assert.equal(note(t).hidden, false);
  assert.ok(t.texts('p').includes('2 included licenses'));
});

test('a resource opens in Overview by its URN', async () => {
  const t = await setup({ snapshot: ready });
  await t.answer([group()]);
  const button = t.container.querySelector('.resource-link');
  assert.equal(button.attrs.title, 'urn:vm');
  button.listeners.get('click')();
  assert.equal(JSON.stringify(t.visits), '[["overview",{"resource":"urn:vm"}]]');
});

test('the page waits for the stack, then says when nothing includes a license', async () => {
  const t = await setup();
  assert.equal(t.calls.length, 0);
  assert.ok(t.texts('p').includes('Waiting for stack data…'));
  t.stream.emit('ready', {});
  await t.answer();
  assert.ok(t.texts('p').includes('No resource price in this stack includes a license.'));
  assert.equal(note(t).hidden, true);
});

test('a refresh keeps an unchanged page, and keeps focus on the resource when it changes', async () => {
  const t = await setup({ snapshot: ready });
  await t.answer([group()]);
  const before = t.container.querySelector('.resource-link');
  before.focus();
  t.stream.emit('ready', {});
  await t.answer([group()]);
  assert.ok(t.container.querySelector('.resource-link') === before, 'nothing is rebuilt');
  t.stream.emit('preview', { rows: [] });
  await t.answer([group({ edition: 'Basic' })]);
  assert.ok(t.container.querySelector('.resource-link') !== before, 'the page is rebuilt');
  assert.ok(t.document.activeElement === t.container.querySelector('.resource-link'), 'focus stays on the resource');
  assert.equal(note(t).hidden, false);
  t.stream.emit('ready', {});
  await t.answer();
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus goes to the heading when the resource leaves');
});

test('a refresh keeps focus on the same table', async () => {
  const t = await setup({ snapshot: ready });
  const units = (count) => group({ available: [{ source: 'inventory', metric: 'core', units: count }] });
  await t.answer([units(4)]);
  for (const [index, count] of [[0, 3], [1, 2]]) {
    const before = t.container.querySelectorAll('.table-wrap')[index];
    before.focus();
    t.stream.emit('ready', {});
    await t.answer([units(count)]);
    const after = t.container.querySelectorAll('.table-wrap')[index];
    assert.ok(after !== before, 'the page is rebuilt');
    assert.ok(t.document.activeElement === after, `focus stays on table ${index}`);
  }
  t.container.querySelector('.table-wrap').focus();
  t.stream.emit('ready', {});
  await t.answer([group()]);
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus goes to the heading when the table leaves');
});

test('a refresh keeps focus on the same copy of a resource listed twice', async () => {
  const t = await setup({ snapshot: ready });
  const copies = (...displays) => group({ resources: displays.map((display) => ({ urn: 'urn:vm', display })) });
  await t.answer([copies('one', 'two')]);
  t.container.querySelectorAll('.resource-link')[1].focus();
  t.stream.emit('ready', {});
  await t.answer([copies('one', 'three')]);
  assert.ok(t.document.activeElement === t.container.querySelectorAll('.resource-link')[1], 'focus stays on the second copy');
  t.stream.emit('ready', {});
  await t.answer([copies('three')]);
  assert.ok(t.document.activeElement === t.container.querySelector('.resource-link'), 'focus goes to the copy that is left');
});

test('a failed refresh moves focus to the heading only from the list it clears', async () => {
  const t = await setup({ snapshot: ready });
  const fail = async () => { t.stream.emit('ready', {}); t.calls.at(-1).reject(new Error('query failed')); await flush(); };
  await t.answer([group()]);
  t.container.querySelector('.resource-link').focus();
  await fail();
  assert.ok(t.document.activeElement === t.container.querySelector('h2'), 'focus goes to the heading');
  const outside = t.document.createElement('button'); t.document.append(outside); outside.focus();
  await fail();
  assert.ok(t.document.activeElement === outside, 'focus elsewhere is left alone');
});

test('a failed query is shown, a later answer clears it, and unmount stops both', async () => {
  const t = await setup({ snapshot: ready });
  await t.answer([group()]);
  t.stream.emit('ready', {});
  t.calls.at(-1).reject(new Error('query failed')); await flush();
  const error = t.container.querySelector('.error-banner');
  assert.equal(error.hidden, false);
  assert.equal(error.textContent, 'query failed');
  assert.deepEqual(t.texts('h3'), []);
  t.stream.emit('ready', {});
  await t.answer([group()]);
  assert.equal(error.hidden, true);
  assert.deepEqual(t.texts('h3'), ['Vendor / Database / Pro'], 'the same answer is drawn again after an error');
  t.stream.emit('ready', {});
  t.mounted.unmount();
  await t.answer();
  assert.deepEqual(t.texts('h3'), ['Vendor / Database / Pro'], 'a late answer changes nothing');
  assert.ok([...t.handlers.values()].every(set => set.size === 0));
});

test('an older answer or failure never replaces a newer one', async () => {
  const t = await setup({ snapshot: ready });
  t.stream.emit('ready', {});
  t.stream.emit('preview', { rows: [] });
  const [first, second] = t.calls;
  await t.answer([group()]);
  first.resolve({}); second.reject(new Error('stale failure')); await flush();
  assert.deepEqual(t.texts('h3'), ['Vendor / Database / Pro']);
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
});

test('a snapshot refreshes the page only once the stack is ready', async () => {
  const t = await setup({ snapshot: ready });
  await t.answer([group()]);
  const sent = t.calls.length;
  t.stream.emit('snapshot', { ready: false });
  assert.equal(t.calls.length, sent, 'an unready snapshot sends no query');
  t.stream.emit('snapshot', { ready: true });
  assert.equal(t.calls.length, sent + 1, 'a ready snapshot sends exactly one query');
  await t.answer([group({ publisher: 'Other', product: 'Server', edition: 'Standard' })]);
  assert.deepEqual(t.texts('h3'), ['Other / Server / Standard'], 'the new groups replace the old');
});
