import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkView } from './view_linker.mjs';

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
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent = this; this.children.push(child); } }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = v; if (k === 'class') this.className = v; }
  addEventListener(k, fn) {
    if (!this.listeners.has(k)) this.listeners.set(k, []);
    this.listeners.get(k).push(fn);
  }
  removeEventListener(k, fn) {
    const list = this.listeners.get(k);
    if (list) this.listeners.set(k, list.filter(f => f !== fn));
  }
  dispatch(type, event = {}) {
    for (const fn of [...(this.listeners.get(type) ?? [])]) fn(event);
  }
  focus(options) {
    if (this.doc) { this.doc.activeElement = this; this.doc.lastFocusOptions = options; }
    this.dispatch('focus');
  }
  contains(target) {
    if (target === this) return true;
    return this.children.some(c => typeof c !== 'string' && c.contains(target));
  }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  querySelectorAll(selector) {
    const match = n => selector[0] === '#' ? n.id === selector.slice(1) : selector[0] === '.' ? n.className?.split(' ').includes(selector.slice(1)) : n.tagName === selector;
    return this.children.filter(c => typeof c !== 'string').flatMap(c => [...(match(c) ? [c] : []), ...c.querySelectorAll(selector)]);
  }
}
const flush = () => new Promise(resolve => setImmediate(resolve));
const viewURL = new URL('../static/views/anomalies.js', import.meta.url);

async function setup({ window, layout } = {}) {
  const document = new Node('document');
  document.doc = document;
  document.activeElement = null;
  document.createElement = tag => {
    const node = new Node(tag, document);
    if (layout) node.getBoundingClientRect = () => layout(node);
    return node;
  };
  const context = vm.createContext({ document, AbortController, console, ...(window ? { window } : {}) });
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
  const mod = new vm.SourceTextModule(await readFile(viewURL, 'utf8'), { context });
  await linkView(mod, app, context, 'anomalies'); await mod.evaluate();
  const calls = [];
  const api = { get(path, options) { return new Promise((resolve, reject) => calls.push({ path, options, resolve, reject })); } };
  const handlers = new Map();
  const stream = {
    on(name, fn) { if (!handlers.has(name)) handlers.set(name, new Set()); handlers.get(name).add(fn); return () => handlers.get(name).delete(fn); },
    emit(name, payload) { for (const fn of [...(handlers.get(name) ?? [])]) fn(payload); },
    count(name) { return handlers.get(name)?.size ?? 0; },
  };
  const container = document.createElement('div'); document.append(container);
  const mounted = mod.namespace.mount(container, { api, stream });
  return { container, calls, mounted, stream, document };
}

const anomaly = (overrides = {}) => ({
  resource: 'urn:pulumi:prod::app::aws:ec2/instance:Instance::web', type: 'aws:ec2/instance:Instance',
  period: { start: '2026-10-01T00:00:00Z', end: '2026-10-11T00:00:00Z' },
  baseline: 720, observed: 1080, deviation: 360, percentDrift: 50, severity: 'warning', method: 'drift', currency: 'USD',
  display: { baseline: '$720.00', observed: '$1,080.00', deviation: '+$360.00', drift: '+50.0%', period: 'Oct 1 – Oct 11, 2026' },
  ...overrides,
});
const page = (anomalies, considered = 10) => ({ considered, summary: `${anomalies.length} of ${considered} resources`, anomalies });
const cells = row => row.querySelectorAll('td').map(c => c.textContent);

test('anomalies view fetches on mount and shows a loading state', async () => {
  const t = await setup();
  assert.equal(t.calls.length, 1);
  assert.equal(t.calls[0].path, '/api/overview/anomalies');
  assert.match(t.container.textContent, /Loading anomalies/);
  assert.equal(t.container.querySelector('.table-wrap').hidden, true);
  assert.equal(t.container.querySelector('.anomalies-outside').hidden, true);
  t.mounted.unmount();
});

test('anomalies table renders the server strings verbatim and does no arithmetic', async () => {
  const t = await setup();
  t.calls[0].resolve(page([
    anomaly(),
    anomaly({ resource: 'urn::db', type: 'aws:rds/instance:Instance', currency: 'EUR', display: { baseline: '€1.00', observed: 'obs-text', deviation: 'dev-text', drift: 'drift-text', period: '' } }),
  ], 7));
  await flush();
  const rows = t.container.querySelectorAll('tbody')[0].querySelectorAll('tr');
  assert.equal(rows.length, 2);
  assert.deepEqual(cells(rows[0]), ['urn:pulumi:prod::app::aws:ec2/instance:Instance::web', 'aws:ec2/instance:Instance', 'Oct 1 – Oct 11, 2026', '$720.00', '$1,080.00', '+$360.00', '+50.0%', 'USD']);
  assert.deepEqual(cells(rows[1]).slice(3, 7), ['€1.00', 'obs-text', 'dev-text', 'drift-text']);
  assert.equal(cells(rows[1])[2], '—', 'a missing period renders a dash');
  assert.match(t.container.textContent, /2 of 7 resources/);
  assert.equal(t.container.querySelector('.table-wrap').hidden, false);
  t.mounted.unmount();
});

test('anomalies numeric columns are marked for right alignment', async () => {
  const t = await setup();
  t.calls[0].resolve(page([anomaly()]));
  await flush();
  const row = t.container.querySelectorAll('tbody')[0].querySelectorAll('tr')[0];
  const numeric = row.querySelectorAll('.col-num');
  assert.deepEqual(numeric.map(c => c.textContent), ['$720.00', '$1,080.00', '+$360.00', '+50.0%']);
  const headerCells = t.container.querySelectorAll('th').filter(h => h.className === 'col-num');
  assert.deepEqual(headerCells.map(h => h.textContent), ['Baseline', 'Observed', 'Deviation', 'Drift %']);
  t.mounted.unmount();
});

test('anomalies empty result says nothing drifted and keeps the considered count', async () => {
  const t = await setup();
  t.calls[0].resolve(page([], 49));
  await flush();
  assert.match(t.container.textContent, /No anomalies found \(0 of 49 resources\)/);
  assert.equal(t.container.querySelector('.table-wrap').hidden, true);
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
  t.mounted.unmount();
});

test('anomalies not-ready answer waits quietly and the ready event loads the list', async () => {
  const t = await setup();
  t.calls[0].reject(Object.assign(new Error('overview data is loading'), { status: 503, code: 'not_ready' }));
  await flush();
  assert.match(t.container.textContent, /Waiting for stack data/);
  assert.equal(t.container.querySelector('.error-banner').hidden, true);
  assert.equal(t.container.querySelector('.table-wrap').hidden, true);
  t.stream.emit('ready', {});
  assert.equal(t.calls.length, 2);
  t.calls[1].resolve(page([anomaly()]));
  await flush();
  assert.match(t.container.textContent, /1 of 10 resources/);
  t.mounted.unmount();
});

test('anomalies failure shows an alert and does not keep the old table as current', async () => {
  const t = await setup();
  t.calls[0].resolve(page([anomaly()]));
  await flush();
  t.stream.emit('ready', {});
  t.calls[1].reject(Object.assign(new Error('overview anomalies unavailable'), { status: 500 }));
  await flush();
  const alert = t.container.querySelector('.error-banner');
  assert.equal(alert.hidden, false);
  assert.equal(alert.attrs.role, 'alert');
  assert.equal(alert.textContent, 'overview anomalies unavailable');
  assert.equal(t.container.querySelector('.table-wrap').hidden, true);
  assert.match(t.container.textContent, /Unable to load anomalies/);
  t.mounted.unmount();
});

test('anomalies failure also clears the outside-stack section and notes', async () => {
  for (const status of [500, 503]) {
    const t = await setup();
    t.calls[0].resolve({
      ...page([]),
      outsideStack: [outside()],
      notes: ['Vendor anomalies unavailable: a plugin\'s recommendations call failed.'],
      status: 'No anomalies found (0 of 10 resources). Vendor anomalies unavailable: a plugin\'s recommendations call failed.',
    });
    await flush();
    assert.equal(t.container.querySelector('.anomalies-outside').hidden, false);
    assert.equal(t.container.querySelectorAll('.table-wrap')[1].hidden, false);
    assert.equal(t.container.querySelector('.anomalies-notes').hidden, false);
    t.stream.emit('ready', {});
    t.calls[1].reject(Object.assign(new Error('overview anomalies unavailable'), { status }));
    await flush();
    const outsideSection = t.container.querySelector('.anomalies-outside');
    const outsideWrap = t.container.querySelectorAll('.table-wrap')[1];
    assert.equal(outsideSection.hidden, true, `a ${status} hides the outside section`);
    assert.equal(outsideWrap.hidden, true, `a ${status} hides the outside table`);
    assert.equal(outsideWrap.querySelectorAll('caption').length, 0, `a ${status} drops the outside rows`);
    assert.equal(t.container.querySelector('.anomalies-notes').hidden, true, `a ${status} hides stale notes`);
    t.mounted.unmount();
  }
});

test('anomalies refresh on ready and on a ready snapshot only', async () => {
  const t = await setup();
  t.calls[0].resolve(page([]));
  await flush();
  t.stream.emit('snapshot', { ready: false });
  assert.equal(t.calls.length, 1);
  t.stream.emit('snapshot', { ready: true });
  assert.equal(t.calls.length, 2);
  t.stream.emit('ready', {});
  assert.equal(t.calls.length, 3);
  t.mounted.unmount();
});

test('anomalies ignore a response from a superseded request', async () => {
  const t = await setup();
  t.stream.emit('ready', {});
  assert.equal(t.calls.length, 2);
  assert.equal(t.calls[0].options.signal.aborted, true, 'the older request is aborted');
  t.calls[1].resolve(page([anomaly({ resource: 'urn::new' })]));
  await flush();
  t.calls[0].resolve(page([anomaly({ resource: 'urn::stale' })]));
  await flush();
  const text = t.container.textContent;
  assert.match(text, /urn::new/);
  assert.doesNotMatch(text, /urn::stale/);
  t.mounted.unmount();
});

test('anomalies unmount unsubscribes and drops a late response', async () => {
  const t = await setup();
  assert.equal(t.stream.count('ready'), 1);
  assert.equal(t.stream.count('snapshot'), 1);
  t.mounted.unmount();
  assert.equal(t.stream.count('ready'), 0);
  assert.equal(t.stream.count('snapshot'), 0);
  t.calls[0].resolve(page([anomaly()]));
  await flush();
  assert.doesNotMatch(t.container.textContent, /urn:pulumi/);
});

test('anomalies page keeps the accessible table structure', async () => {
  const t = await setup();
  t.calls[0].resolve(page([anomaly()]));
  await flush();
  assert.equal(t.container.querySelector('caption').textContent, 'Cost anomalies');
  const headers = t.container.querySelectorAll('th');
  assert.deepEqual(headers.map(h => h.textContent), ['Resource', 'Type', 'Period', 'Baseline', 'Observed', 'Deviation', 'Drift %', 'Currency']);
  assert.ok(headers.every(h => h.attrs.scope === 'col'));
  assert.equal(t.container.querySelector('.table-wrap').attrs.tabindex, '0');
  const statusGroup = t.container.querySelector('.anomalies-status-group');
  assert.equal(statusGroup.attrs.role, 'status');
  assert.equal(statusGroup.attrs['aria-live'], 'polite');
  t.mounted.unmount();
});

test('anomalies view builds nodes from text only and formats nothing itself', async () => {
  const source = await readFile(viewURL, 'utf8');
  assert.doesNotMatch(source, /innerHTML|insertAdjacentHTML|outerHTML/);
  assert.doesNotMatch(source, /toFixed|toLocale|Intl\.|Math\.|parseFloat|Number\(/);
});

const vendorAnomaly = (overrides = {}) => anomaly({
  resource: 'urn::db', type: 'aws:rds/instance:Instance', method: 'vendor', source: 'flexera',
  vendor: { ongoing: true },
  display: { baseline: '$40.00', observed: '$120.00', deviation: '+$80.00', drift: 'n/a', period: 'Dec 1, 2026 – ongoing', method: 'vendor (flexera)' },
  ...overrides,
});
const outside = (overrides = {}) => anomaly({
  resource: '', type: '', method: 'vendor', source: 'flexera', scope: 'outside-stack',
  display: { baseline: '$900.00', observed: '$1,500.00', deviation: '+$600.00', drift: '+66.7%', period: 'Dec 5 – Dec 7, 2026', scope: 'account=1 service=EC2' },
  ...overrides,
});

test('anomalies method column distinguishes vendor rows from drift and robust-median rows using server display text', async () => {
  const t = await setup();
  t.calls[0].resolve({
    ...page([
      anomaly({ display: { ...anomaly().display, method: 'drift' } }),
      anomaly({ resource: 'urn::cache', method: 'robust-median', display: { ...anomaly().display, method: 'robust-median' } }),
      vendorAnomaly(),
      vendorAnomaly({ resource: 'urn::custom', source: 'ignored-raw', display: { ...vendorAnomaly().display, method: 'vendor via server-label' } }),
    ]),
    showMethod: true,
  });
  await flush();
  const main = t.container.querySelectorAll('table')[0];
  assert.deepEqual(main.querySelectorAll('th').map(h => h.textContent),
    ['Resource', 'Type', 'Method', 'Period', 'Baseline', 'Observed', 'Deviation', 'Drift %', 'Currency']);
  const rows = main.querySelectorAll('tbody')[0].querySelectorAll('tr');
  assert.equal(rows[0].className, undefined);
  assert.equal(rows[1].className, undefined);
  assert.equal(rows[2].className, 'anomaly-row-vendor');
  assert.equal(rows[3].className, 'anomaly-row-vendor');
  assert.deepEqual(cells(rows[2]), ['urn::db', 'aws:rds/instance:Instance', 'vendor (flexera)', 'Dec 1, 2026 – ongoing', '$40.00', '$120.00', '+$80.00', 'n/a', 'USD']);
  assert.equal(cells(rows[0])[2], 'drift');
  assert.equal(cells(rows[1])[2], 'robust-median');
  assert.equal(cells(rows[3])[2], 'vendor via server-label');

  assert.equal(rows[2].querySelector('.anomaly-method-badge')?.textContent, 'vendor');
  assert.equal(rows[2].querySelector('.anomaly-method-source')?.textContent, ' (flexera)');
  assert.equal(rows[0].querySelector('.anomaly-method-badge'), undefined);
  assert.equal(rows[1].querySelector('.anomaly-method-badge'), undefined);

  t.stream.emit('ready', {});
  t.calls[1].resolve(page([anomaly()]));
  await flush();
  assert.deepEqual(t.container.querySelectorAll('table')[0].querySelectorAll('th').map(h => h.textContent),
    ['Resource', 'Type', 'Period', 'Baseline', 'Observed', 'Deviation', 'Drift %', 'Currency'], 'the column goes away again');
  t.mounted.unmount();
});

test('anomalies +vendor mark exposes an accessible keyboard, hover, and pinned click tooltip', async () => {
  const t = await setup();
  const also = [{ method: 'vendor', source: 'flexera' }];
  t.calls[0].resolve({
    ...page([
      anomaly({ method: 'robust-median', alsoFlagged: also, display: { ...anomaly().display, method: 'robust-median +vendor' } }),
      anomaly({ resource: 'urn::drift', method: 'drift', alsoFlagged: also, display: { ...anomaly().display, method: 'drift +vendor' } }),
      vendorAnomaly({ resource: 'urn::v2', source: 'aws-ce', alsoFlagged: also, display: { ...vendorAnomaly().display, method: 'vendor (aws-ce) +vendor' } }),
      vendorAnomaly({ resource: 'urn::tricky', source: 'acme +vendor', display: { ...vendorAnomaly().display, method: 'vendor (acme +vendor)' } }),
    ]),
    showMethod: true,
  });
  await flush();
  const rows = t.container.querySelectorAll('tbody')[0].querySelectorAll('tr');
  const buttons = rows.slice(0, 3).map(r => r.querySelector('.anomaly-also-vendor'));
  assert.ok(buttons.every(Boolean), 'all +vendor rows render a button');
  assert.equal(rows[0].querySelector('.anomaly-method-label')?.textContent, 'robust-median');
  assert.equal(rows[1].querySelector('.anomaly-method-label')?.textContent, 'drift');
  assert.equal(rows[2].querySelector('.anomaly-method-badge')?.textContent, 'vendor');
  assert.equal(rows[2].querySelector('.anomaly-method-source')?.textContent, ' (aws-ce)');
  assert.equal(rows[3].querySelector('.anomaly-also-vendor'), undefined, 'a source ending in +vendor without alsoFlagged stays source text');
  assert.equal(rows[3].querySelector('.anomaly-method-source')?.textContent, ' (acme +vendor)');

  const btn0 = buttons[0];
  const tip0 = rows[0].querySelector('.anomaly-tooltip');
  const wrap0 = rows[0].querySelector('.anomaly-also-wrap');
  assert.equal(btn0.attrs.type, 'button');
  assert.equal(btn0.textContent, '+vendor');
  assert.equal(btn0.attrs['aria-describedby'], tip0.id);
  assert.equal(tip0.attrs.role, 'tooltip');
  assert.equal(tip0.textContent, 'A vendor anomaly also flagged this resource.');
  assert.equal(tip0.dataset.open, undefined);

  // Hover -> wait 20ms -> click pins tooltip open; mouseleave keeps it open; second click closes it.
  wrap0.dispatch('mouseenter');
  assert.equal(tip0.dataset.open, 'true');
  await new Promise(resolve => setTimeout(resolve, 25));
  btn0.focus();
  btn0.dispatch('click');
  assert.equal(tip0.dataset.open, 'true', 'clicking after hovering keeps tooltip open');
  t.document.activeElement = null;
  wrap0.dispatch('mouseleave');
  assert.equal(tip0.dataset.open, 'true', 'pinned tooltip stays open after mouseleave');
  btn0.dispatch('click');
  assert.equal(tip0.dataset.open, undefined, 'second click closes pinned tooltip');

  // Clicking outside closes a pinned tooltip.
  btn0.dispatch('click');
  assert.equal(tip0.dataset.open, 'true');
  t.document.dispatch('pointerdown', { target: t.container.querySelector('h2') });
  assert.equal(tip0.dataset.open, undefined, 'outside pointerdown closes pinned tooltip');

  // Keyboard focus opens, Escape on document closes, mouseleave respects focus.
  btn0.focus();
  assert.equal(tip0.dataset.open, 'true');

  let prevented = false;
  let stopped = false;
  t.document.dispatch('keydown', { key: 'Escape', preventDefault() { prevented = true; }, stopPropagation() { stopped = true; } });
  assert.equal(tip0.dataset.open, undefined);
  assert.equal(prevented, true);
  assert.equal(stopped, true);

  btn0.dispatch('click');
  assert.equal(tip0.dataset.open, 'true');
  wrap0.dispatch('mouseleave');
  assert.equal(tip0.dataset.open, 'true', 'mouseleave keeps tooltip open while button is focused');

  t.document.activeElement = null;
  btn0.dispatch('blur');
  assert.equal(tip0.dataset.open, undefined);

  // Hover without focus opens tooltip and Escape on document dismisses it.
  wrap0.dispatch('mouseenter');
  assert.equal(tip0.dataset.open, 'true');
  t.document.dispatch('keydown', { key: 'Escape' });
  assert.equal(tip0.dataset.open, undefined);

  wrap0.dispatch('mouseenter');
  assert.equal(tip0.dataset.open, 'true');
  wrap0.dispatch('mouseleave');
  assert.equal(tip0.dataset.open, undefined);

  // Opening a second tooltip closes the first.
  const btn1 = buttons[1];
  const tip1 = rows[1].querySelector('.anomaly-tooltip');
  btn0.dispatch('click');
  assert.equal(tip0.dataset.open, 'true');
  btn1.focus();
  assert.equal(tip0.dataset.open, undefined);
  assert.equal(tip1.dataset.open, 'true');

  // Scroll keeps a focused visible button's tooltip open and closes a hovered one.
  const wrap = t.container.querySelector('.anomalies-wrap');
  wrap.getBoundingClientRect = () => ({ left: 0, right: 390, top: 0, bottom: 400 });
  btn1.getBoundingClientRect = () => ({ left: 50, right: 110, top: 100, bottom: 120 });
  wrap.dispatch('scroll');
  assert.equal(tip1.dataset.open, 'true', 'scroll keeps focused button tooltip open');

  t.document.activeElement = null;
  wrap.dispatch('scroll');
  assert.equal(tip1.dataset.open, undefined, 'scroll closes unfocused tooltip');

  // Refresh restores focus to the new +vendor button for the same resource,
  // and keeps a tooltip open only when it was open before the refresh.
  const refreshed = () => ({
    ...page([
      anomaly({ method: 'robust-median', alsoFlagged: also, display: { ...anomaly().display, method: 'robust-median +vendor' } }),
      anomaly({ resource: 'urn::drift', method: 'drift', alsoFlagged: also, display: { ...anomaly().display, method: 'drift +vendor' } }),
    ]),
    showMethod: true,
  });
  const driftButton = () => t.container.querySelector('.anomalies-wrap').querySelectorAll('.anomaly-also-vendor')
    .find(b => b.dataset.alsoResource === 'urn::drift');
  btn1.focus();
  t.stream.emit('ready', {});
  t.calls[1].resolve(refreshed());
  await flush();
  const btn1After = driftButton();
  assert.ok(btn1After && btn1After !== btn1, 'refresh renders a new +vendor button');
  assert.ok(t.document.activeElement === btn1After, 'refresh moves focus to the new button for the same resource');
  assert.equal(t.document.lastFocusOptions?.preventScroll, true, 'restoring focus does not scroll the page');
  const tip1After = btn1After.parent.querySelector('.anomaly-tooltip');
  assert.equal(tip1After.dataset.open, 'true', 'a tooltip open before the refresh stays open');

  t.document.dispatch('keydown', { key: 'Escape' });
  assert.equal(tip1After.dataset.open, undefined);
  t.stream.emit('ready', {});
  t.calls[2].resolve(refreshed());
  await flush();
  const btn1Again = driftButton();
  assert.ok(t.document.activeElement === btn1Again, 'second refresh restores focus');
  assert.equal(btn1Again.parent?.querySelector('.anomaly-tooltip')?.dataset.open, undefined, 'a dismissed tooltip stays closed after a refresh');

  t.mounted.unmount();
  assert.equal(t.document.listeners.get('keydown')?.length ?? 0, 0, 'unmount removes document keydown listener');
  assert.equal(t.document.listeners.get('pointerdown')?.length ?? 0, 0, 'unmount removes document pointerdown listener');
});

test('anomalies +vendor tooltip follows its button through scroll and refresh, keeping a pin', async () => {
  // Layout model: the status notes push the table down by 20px each, and
  // scrolling moves the button up. The tooltip opens 6px below the button.
  let scrollY = 0;
  const notesShown = () => {
    const list = t.container.querySelector('.anomalies-notes');
    return list && !list.hidden ? list.children.length : 0;
  };
  const rect = (top, height, width = 60) => ({ left: 100, right: 100 + width, top, bottom: top + height, width, height });
  const layout = node => {
    const cls = node.className?.split(' ') ?? [];
    if (cls.includes('anomaly-also-vendor')) return rect(200 + 20 * notesShown() - scrollY, 16);
    if (cls.includes('anomaly-tooltip')) return rect(0, 30, 120);
    if (cls.includes('anomalies-wrap')) return { left: 0, right: 1000, top: 100, bottom: 700, width: 1000, height: 600 };
    return rect(0, 0, 0);
  };
  const window = {
    innerWidth: 1000,
    innerHeight: 800,
    listeners: new Map(),
    addEventListener(k, fn) { this.listeners.set(k, [...(this.listeners.get(k) ?? []), fn]); },
    removeEventListener(k, fn) { this.listeners.set(k, (this.listeners.get(k) ?? []).filter(f => f !== fn)); },
    dispatch(k) { for (const fn of [...(this.listeners.get(k) ?? [])]) fn({}); },
  };
  const t = await setup({ window, layout });
  const also = [{ method: 'vendor', source: 'flexera' }];
  const result = notes => ({
    ...page([anomaly({ method: 'robust-median', alsoFlagged: also, display: { ...anomaly().display, method: 'robust-median +vendor' } })]),
    showMethod: true,
    notes,
  });
  const button = () => t.container.querySelector('.anomalies-wrap').querySelector('.anomaly-also-vendor');
  const tipOf = btn => btn.parent.querySelector('.anomaly-tooltip');
  const wrap = t.container.querySelector('.anomalies-wrap');

  t.calls[0].resolve(result([]));
  await flush();
  button().focus();
  assert.equal(tipOf(button()).style.top, '222px');

  scrollY = 30;
  window.dispatch('scroll');
  assert.equal(tipOf(button()).style.top, '192px', 'page scroll moves the tooltip with its button');
  window.innerWidth = 200;
  window.dispatch('resize');
  assert.equal(tipOf(button()).style.left, '72px', 'resize keeps the tooltip inside the viewport');
  window.innerWidth = 1000;
  scrollY = 0;
  window.dispatch('resize');

  scrollY = 50;
  wrap.dispatch('scroll');
  assert.equal(tipOf(button()).style.top, '172px', 'scrolling moves the tooltip with its focused button');
  scrollY = 400;
  wrap.dispatch('scroll');
  assert.equal(tipOf(button()).dataset.open, undefined, 'scrolling the button out of the table closes the tooltip');
  scrollY = 0;
  button().focus();

  t.stream.emit('ready', {});
  t.calls[1].resolve(result(['First note.', 'Second note.']));
  await flush();
  assert.equal(tipOf(button()).dataset.open, 'true');
  assert.equal(tipOf(button()).style.top, '262px', 'a restored tooltip is placed after the notes change the layout');

  button().dispatch('click');
  assert.equal(tipOf(button()).dataset.open, 'true', 'the click pins the open tooltip');
  t.stream.emit('ready', {});
  t.calls[2].resolve(result(['First note.', 'Second note.']));
  await flush();
  assert.equal(tipOf(button()).dataset.open, 'true');
  button().dispatch('click');
  assert.equal(tipOf(button()).dataset.open, undefined, 'one click dismisses a tooltip pinned before the refresh');

  // Safari does not focus a clicked button: the pin alone must survive a refresh.
  t.document.activeElement = null;
  button().dispatch('click');
  assert.equal(tipOf(button()).dataset.open, 'true');
  t.stream.emit('ready', {});
  t.calls[3].resolve(result(['First note.', 'Second note.']));
  await flush();
  assert.ok(t.document.activeElement === null, 'restoring a pin does not move focus');
  assert.equal(tipOf(button()).dataset.open, 'true', 'a pinned tooltip without focus stays open after a refresh');
  button().dispatch('click');
  assert.equal(tipOf(button()).dataset.open, undefined, 'one click dismisses it');

  // A refresh that pushes a pinned button below the table closes its tooltip.
  button().dispatch('click');
  assert.equal(tipOf(button()).dataset.open, 'true');
  t.stream.emit('ready', {});
  t.calls[4].resolve(result(Array.from({ length: 30 }, (_, i) => `Note ${i}.`)));
  await flush();
  assert.equal(tipOf(button()).dataset.open, undefined, 'a restored tooltip whose button left the table closes');

  t.mounted.unmount();
  assert.equal((window.listeners.get('scroll') ?? []).length, 0, 'unmount removes the window scroll listener');
  assert.equal((window.listeners.get('resize') ?? []).length, 0, 'unmount removes the window resize listener');
});

test('anomalies ongoing period highlights based on vendor.ongoing without altering text', async () => {
  const t = await setup();
  t.calls[0].resolve({
    ...page([
      vendorAnomaly(),
      anomaly({ resource: 'urn::closed', display: { ...anomaly().display, period: 'Dec 1 – Dec 5, 2026', method: 'drift' } }),
      vendorAnomaly({ resource: 'urn::empty-period', display: { ...vendorAnomaly().display, period: '' } }),
      vendorAnomaly({ resource: 'urn::custom-ongoing', display: { ...vendorAnomaly().display, period: 'since Dec 1 (open)' } }),
    ]),
    showMethod: true,
  });
  await flush();
  const rows = t.container.querySelectorAll('tbody')[0].querySelectorAll('tr');
  const ongoingCell = rows[0].querySelector('.anomaly-period-ongoing');
  assert.ok(ongoingCell);
  assert.equal(ongoingCell.textContent, 'Dec 1, 2026 – ongoing');
  assert.equal(ongoingCell.querySelector('.anomaly-ongoing-badge')?.textContent, 'ongoing');
  assert.equal(rows[1].querySelector('.anomaly-ongoing-badge'), undefined);
  assert.equal(rows[2].querySelector('.anomaly-ongoing-badge'), undefined, 'empty period dash is never marked ongoing');
  assert.equal(rows[2].querySelector('.col-period')?.textContent, '—');
  assert.equal(rows[3].querySelector('.anomaly-ongoing-badge')?.textContent, 'since Dec 1 (open)');
  t.mounted.unmount();
});

test('anomalies outside the stack get their own separate section and captioned table', async () => {
  const t = await setup();
  const longScope = 'account=123456789012 region=us-east-1 service=AmazonEC2 usage_type=BoxUsage:m5.4xlarge env=production cost_center=platform-core';
  t.calls[0].resolve({
    ...page([]),
    outsideStack: [
      outside({ display: { ...outside().display, scope: longScope } }),
      outside({ resource: 'i-elsewhere', display: { ...outside().display, scope: 'i-elsewhere' } }),
    ],
  });
  await flush();
  const outsideSection = t.container.querySelector('.anomalies-outside');
  assert.equal(outsideSection.hidden, false);
  assert.equal(outsideSection.tagName, 'section');
  assert.equal(outsideSection.attrs['aria-labelledby'], 'anomalies-outside-heading');
  const outsideHeading = outsideSection.querySelector('h3');
  assert.equal(outsideHeading.id, 'anomalies-outside-heading');
  assert.equal(outsideHeading.textContent, 'Vendor anomalies outside this stack');
  assert.ok(outsideSection.querySelector('.anomalies-section-note'));

  const tables = t.container.querySelectorAll('table');
  assert.equal(tables.length, 2);
  const second = tables[1];
  assert.equal(second.querySelector('caption').textContent, 'Vendor anomalies outside this stack');
  assert.deepEqual(second.querySelectorAll('th').map(h => h.textContent),
    ['Scope', 'Source', 'Period', 'Baseline', 'Observed', 'Deviation', 'Drift %', 'Currency']);
  assert.ok(second.querySelectorAll('th').every(h => h.attrs.scope === 'col'));
  const rows = second.querySelectorAll('tbody')[0].querySelectorAll('tr');
  assert.deepEqual(cells(rows[0]), [longScope, 'flexera', 'Dec 5 – Dec 7, 2026', '$900.00', '$1,500.00', '+$600.00', '+66.7%', 'USD']);
  const scopeSpan = rows[0].querySelector('.anomaly-scope');
  assert.equal(scopeSpan.attrs.title, longScope);
  assert.equal(scopeSpan.textContent, longScope);
  assert.equal(cells(rows[1])[0], 'i-elsewhere');
  const wraps = t.container.querySelectorAll('.table-wrap');
  assert.equal(wraps[0].hidden, true, 'the empty stack table stays hidden');
  assert.equal(wraps[1].hidden, false);
  assert.equal(wraps[1].attrs.tabindex, '0');
  assert.equal(wraps[1].attrs['aria-label'], 'Scrollable vendor anomalies outside this stack');
  assert.match(t.container.textContent, /No anomalies found \(0 of 10 resources\)/);
  t.mounted.unmount();
});

test('anomalies outside section is hidden when there is none', async () => {
  const t = await setup();
  t.calls[0].resolve(page([anomaly()]));
  await flush();
  assert.equal(t.container.querySelector('.anomalies-outside').hidden, true);
  assert.equal(t.container.querySelectorAll('.table-wrap')[1].hidden, true);
  t.mounted.unmount();
});

test('anomalies status notes render politely as a list preserving server lead status without alerting', async () => {
  const t = await setup();
  const notes = [
    'Vendor anomalies unavailable: a plugin\'s recommendations call failed.',
    'Skipped 1 vendor anomaly without anomaly detail.',
  ];
  const line = `1 of 10 resources. ${notes.join(' ')}`;
  t.calls[0].resolve({ ...page([anomaly()]), status: line, notes });
  await flush();
  const statusGroup = t.container.querySelector('.anomalies-status-group');
  assert.equal(statusGroup.attrs.role, 'status');
  assert.equal(statusGroup.attrs['aria-live'], 'polite');
  assert.equal(statusGroup.querySelector('.anomalies-status').textContent, '1 of 10 resources.');
  const noteItems = statusGroup.querySelectorAll('.anomalies-note');
  assert.deepEqual(noteItems.map(n => n.textContent), notes);
  assert.equal(statusGroup.querySelector('.anomalies-notes').hidden, false);
  assert.equal(t.container.querySelector('.error-banner').hidden, true);

  // When a later refresh has no notes, the notes list clears and hides.
  t.stream.emit('ready', {});
  t.calls[1].resolve(page([anomaly()]));
  await flush();
  assert.equal(statusGroup.querySelector('.anomalies-notes').hidden, true);
  assert.equal(statusGroup.querySelectorAll('.anomalies-note').length, 0);
  t.mounted.unmount();
});
