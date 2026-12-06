import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkApp } from './view_linker.mjs';

function deferred() {
  let resolve, reject;
  const promise = new Promise((yes, no) => {
    resolve = yes;
    reject = no;
  });
  return { promise, resolve, reject };
}

const flush = () => new Promise((resolve) => setImmediate(resolve));

async function setup() {
  const document = {
    createElement: () => ({
      id: '',
      children: [],
      append() {},
      replaceChildren() {},
      querySelector: () => null,
      addEventListener() {},
      setAttribute() {},
      focus() {},
    }),
    getElementById: () => null,
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
  };
  document.createElement = (tag) => ({
    tag,
    id: '',
    children: [],
    append() {},
    replaceChildren() {},
    querySelector: () => null,
    querySelectorAll: () => [],
    addEventListener() {},
    setAttribute() {},
    focus() {},
  });
  const view = document.createElement('div');
  view.id = 'view';
  const statusNode = { textContent: '', dataset: {} };
  const main = document.createElement('main');
  main.id = 'main';
  document.getElementById = (id) => (id === 'view' ? view : id === 'main' ? main : id === 'connection-status' ? statusNode : id === 'view-announcer' ? { textContent: '' } : null);
  class EventSource {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSED = 2;
    static all = [];
    constructor() {
      this.listeners = new Map();
      this.readyState = EventSource.CONNECTING;
      EventSource.all.push(this);
    }
    addEventListener(name, fn) { this.listeners.set(name, fn); }
    close() { this.closed = true; this.readyState = EventSource.CLOSED; }
  }
  class MessageEvent {}
  let timerId = 0;
  const timers = new Map();
  const delays = new Map();
  const fetches = [];
  const context = vm.createContext({
    document,
    window: { addEventListener() {} },
    location: { hash: '#/overview' },
    history: { replaceState() {} },
    console,
    EventSource,
    MessageEvent,
    AbortController,
    setTimeout: (fn, ms) => { const id = ++timerId; timers.set(id, fn); delays.set(id, ms); return id; },
    clearTimeout: (id) => timers.delete(id),
    fetch: (url, init) => {
      const pending = deferred();
      fetches.push({ url, init, ...pending });
      return pending.promise;
    },
  });
  const app = new vm.SourceTextModule(await readFile(new URL('../static/app.js', import.meta.url), 'utf8'), {
    context,
    importModuleDynamically: async () => {
      const mod = new vm.SyntheticModule(['mount'], function () { this.setExport('mount', () => {}); }, { context });
      await mod.link(() => {});
      await mod.evaluate();
      return mod;
    },
  });
  await linkApp(app, context);
  await app.evaluate();
  await flush();
  const status = { textContent: '', dataset: {} };
  return {
    EventSource, MessageEvent, timers, delays, fetches, status, context,
    OverviewStream: app.namespace.OverviewStream,
    releaseMs: app.namespace.HIDDEN_RELEASE_MS,
  };
}

function connectionError(source) {
  source.readyState = source.constructor.CLOSED;
  source.listeners.get('error')({});
}

test('a confirmed 401 stops overview stream retries', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  const before = t.EventSource.all.length;
  stream.start();
  const source = t.EventSource.all.at(-1);
  connectionError(source);
  assert.equal(t.fetches.length, 1);
  assert.equal(t.fetches[0].url, '/api/overview/budget');
  assert.equal(t.fetches[0].init.credentials, 'same-origin');
  assert.equal(t.fetches[0].init.headers, undefined);
  t.fetches[0].resolve({ status: 401, ok: false });
  await flush();
  assert.equal(t.timers.size, 0);
  assert.equal(source.closed, true);
  assert.match(t.status.textContent, /terminal/i);
  stream.start();
  assert.equal(t.EventSource.all.length, before + 1);
});

test('a transient overview stream failure keeps bounded backoff and can recover', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  connectionError(source);
  t.fetches[0].resolve({ status: 200, ok: true });
  await flush();
  assert.equal(t.timers.size, 1);
  assert.doesNotMatch(t.status.textContent, /terminal/i);
  const before = t.EventSource.all.length;
  for (const callback of [...t.timers.values()]) callback();
  assert.equal(t.EventSource.all.length, before + 1);
  const next = t.EventSource.all.at(-1);
  next.listeners.get('open')();
  assert.equal(t.status.dataset.state, 'live');
  assert.equal(source.closed, true);
  assert.ok(!next.closed);
});

test('disposing the overview stream cancels a pending authentication check', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  connectionError(source);
  assert.equal(t.fetches[0].init.signal.aborted, false);
  const before = t.EventSource.all.length;
  stream.close();
  assert.equal(t.fetches[0].init.signal.aborted, true);
  const abort = new DOMException('aborted', 'AbortError');
  t.fetches[0].reject(abort);
  await flush();
  assert.equal(t.timers.size, 0);
  assert.equal(t.EventSource.all.length, before);
  assert.equal(source.closed, true);
});

test('a source that reopens while the session check is pending is not restarted', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  source.readyState = t.EventSource.CONNECTING;
  source.listeners.get('error')({});
  assert.equal(t.fetches.length, 1);
  source.readyState = 1;
  source.listeners.get('open')();
  const before = t.EventSource.all.length;
  t.fetches[0].resolve({ status: 200, ok: true });
  await flush();
  assert.equal(t.timers.size, 0);
  assert.equal(t.status.dataset.state, 'live');
  assert.equal(source.closed, undefined);
  assert.equal(t.EventSource.all.length, before);
});

test('a stale 401 after the source reopened does not close the live stream', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  source.readyState = t.EventSource.CONNECTING;
  source.listeners.get('error')({});
  source.readyState = 1;
  source.listeners.get('open')();
  t.fetches[0].resolve({ status: 401, ok: false });
  await flush();
  assert.equal(source.closed, undefined);
  assert.equal(t.status.dataset.state, 'live');
  assert.doesNotMatch(t.status.textContent, /terminal/i);
});

test('a hung session check times out and falls back to bounded backoff', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  connectionError(source);
  assert.equal(t.fetches.length, 1);
  assert.equal(t.timers.size, 1);
  const [timeout] = [...t.timers.values()];
  timeout();
  await flush();
  assert.equal(t.fetches[0].init.signal.aborted, true);
  assert.equal(t.status.dataset.state, 'down');
  assert.doesNotMatch(t.status.textContent, /terminal/i);
  assert.equal(t.timers.size, 1);
  const before = t.EventSource.all.length;
  for (const callback of [...t.timers.values()]) callback();
  assert.equal(t.EventSource.all.length, before + 1);
});

test('a second connection error while the session check is pending does not start another check', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  connectionError(source);
  connectionError(source);
  assert.equal(t.fetches.length, 1);
});

// ---- hidden tabs release their stream (#2293) -------------------------------

function openStream(t) {
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  stream.start();
  const source = t.EventSource.all.at(-1);
  source.listeners.get('open')();
  return { stream, source };
}

function fireRelease(t) {
  const release = [...t.timers].filter(([id]) => t.delays.get(id) === t.releaseMs);
  assert.equal(release.length, 1);
  t.timers.delete(release[0][0]);
  release[0][1]();
}

test('a hidden tab is released after the delay with a neutral status and reconnects when shown', async () => {
  const t = await setup();
  const { stream, source } = openStream(t);
  stream.hide();
  assert.equal(t.releaseMs, 30000);
  assert.equal(t.timers.size, 1);
  assert.ok(!source.closed);
  fireRelease(t);
  assert.equal(source.closed, true);
  assert.equal(stream.state, 'paused');
  assert.equal(stream.source, null);
  assert.equal(t.status.textContent, '');
  assert.equal(t.status.dataset.state, 'idle');
  assert.equal(t.timers.size, 0);
  const before = t.EventSource.all.length;
  stream.show();
  assert.equal(t.EventSource.all.length, before + 1);
  assert.equal(stream.state, 'connecting');
});

test('a tab shown again within the delay keeps its stream and clears the release timer', async () => {
  const t = await setup();
  const { stream, source } = openStream(t);
  const before = t.EventSource.all.length;
  stream.hide();
  stream.show();
  assert.equal(t.timers.size, 0);
  assert.equal(t.EventSource.all.length, before);
  assert.ok(!source.closed);
  assert.equal(stream.state, 'open');
  assert.equal(t.status.dataset.state, 'live');
});

for (const outcome of [401, 200]) {
  test(`a release during the session check aborts it and a late ${outcome} changes nothing`, async () => {
    const t = await setup();
    const { stream, source } = openStream(t);
    connectionError(source);
    assert.equal(stream.state, 'authenticating');
    stream.hide();
    fireRelease(t);
    assert.equal(t.fetches[0].init.signal.aborted, true);
    assert.equal(stream.state, 'paused');
    assert.equal(t.timers.size, 0);
    const before = t.EventSource.all.length;
    t.fetches[0].resolve({ status: outcome, ok: outcome === 200 });
    await flush();
    assert.equal(stream.state, 'paused');
    assert.equal(t.timers.size, 0);
    assert.equal(t.EventSource.all.length, before);
    assert.equal(t.status.dataset.state, 'idle');
    assert.doesNotMatch(t.status.textContent, /terminal/i);
  });
}

test('a release during backoff leaves no retry timer', async () => {
  const t = await setup();
  const { stream, source } = openStream(t);
  connectionError(source);
  t.fetches[0].resolve({ status: 200, ok: true });
  await flush();
  assert.equal(stream.state, 'backoff');
  assert.equal(t.timers.size, 1);
  stream.hide();
  fireRelease(t);
  assert.equal(stream.state, 'paused');
  assert.equal(t.timers.size, 0);
  assert.equal(t.fetches.length, 1);
});

test('a tab opened in the background connects only when first shown', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  const before = t.EventSource.all.length;
  stream.hide();
  stream.start();
  assert.equal(t.EventSource.all.length, before);
  assert.equal(stream.state, 'paused');
  assert.equal(t.timers.size, 0);
  stream.show();
  assert.equal(t.EventSource.all.length, before + 1);
});

test('an expired sign-in stays visible through hide and show', async () => {
  const t = await setup();
  const { stream, source } = openStream(t);
  connectionError(source);
  t.fetches[0].resolve({ status: 401, ok: false });
  await flush();
  assert.equal(stream.state, 'failed');
  const before = t.EventSource.all.length;
  stream.hide();
  for (const [id, callback] of [...t.timers]) {
    t.timers.delete(id);
    callback();
  }
  stream.show();
  assert.equal(stream.state, 'failed');
  assert.equal(stream.source, null);
  assert.equal(t.EventSource.all.length, before);
  assert.match(t.status.textContent, /terminal/i);
});

test('showing a stream that never started does not start it', async () => {
  const t = await setup();
  const stream = new t.OverviewStream('/api/overview/stream', t.status);
  const before = t.EventSource.all.length;
  stream.hide();
  for (const [id, callback] of [...t.timers]) {
    t.timers.delete(id);
    callback();
  }
  stream.show();
  assert.equal(stream.state, 'idle');
  assert.equal(t.EventSource.all.length, before);
});

test('a reset while hidden keeps the tab hidden, so the next start opens no source', async () => {
  const t = await setup();
  const { stream } = openStream(t);
  stream.hide();
  stream.reset();
  assert.equal(t.timers.size, 0);
  const before = t.EventSource.all.length;
  stream.start();
  assert.equal(stream.state, 'paused');
  assert.equal(t.EventSource.all.length, before);
  stream.show();
  assert.equal(t.EventSource.all.length, before + 1);
});
