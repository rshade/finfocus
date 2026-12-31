import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';
import { linkApp } from './view_linker.mjs';

const staticDir = new URL('../static/', import.meta.url);
const flush = () => new Promise((resolve) => setImmediate(resolve));
const settle = async () => {
  for (let i = 0; i < 8; i += 1) await flush();
};

function deferred() {
  let resolve;
  const promise = new Promise((yes) => {
    resolve = yes;
  });
  return { promise, resolve };
}

class FakeNode {
  constructor(tag, doc) {
    this.tag = tag;
    this.doc = doc;
    this.id = '';
    this.className = '';
    this.textContent = '';
    this.hidden = false;
    this.attrs = new Map();
    this.dataset = {};
    this.children = [];
    this.listeners = new Map();
  }

  append(...kids) {
    this.children.push(...kids);
  }

  replaceChildren(...kids) {
    this.children = [];
    this.append(...kids);
  }

  setAttribute(key, value) {
    this.attrs.set(key, String(value));
    if (key === 'id') this.id = String(value);
  }

  getAttribute(key) {
    return this.attrs.get(key) ?? null;
  }

  removeAttribute(key) {
    this.attrs.delete(key);
  }

  addEventListener(name, fn) {
    this.listeners.set(name, fn);
  }

  focus() {
    this.doc.focusTo(this);
  }

  get href() {
    return this.getAttribute('href');
  }

  matches(selector) {
    if (selector === 'h2') return this.tag === 'h2';
    if (selector === '[role="tab"]') return this.attrs.get('role') === 'tab';
    if (selector === 'a[aria-current="page"]:not([hidden])') {
      return this.tag === 'a' && this.attrs.get('aria-current') === 'page' && !this.hidden;
    }
    return false;
  }

  contains(node) {
    return node === this || this.children.some((child) => typeof child === 'object' && child.contains(node));
  }

  querySelectorAll(selector) {
    const found = [];
    for (const child of this.children) {
      if (typeof child !== 'object') continue;
      if (child.matches(selector)) found.push(child);
      found.push(...child.querySelectorAll(selector));
    }
    return found;
  }

  querySelector(selector) {
    return this.querySelectorAll(selector)[0] ?? null;
  }

  get tabs() {
    return this.children.filter((child) => typeof child === 'object' && child.attrs.get('role') === 'tab');
  }
}

async function setup({ stacks = [], hash = '#/overview', prefix, stacksResponse, stackNames, stackName, openedFrom, visibility = 'visible' } = {}) {
  // The server lists the stacks in the shell page only for two or more, so the
  // page carries a meta tag exactly when it has them.
  if (stackNames === undefined && stacks.length > 0) stackNames = stacks.map((entry) => entry.name).join(',');
  const log = [];
  const docListeners = new Map();
  const doc = {
    activeElement: null,
    focusTo(node) {
      doc.activeElement = node;
      docListeners.get('focusin')?.();
    },
  };
  const node = (tag) => new FakeNode(tag, doc);
  const view = node('div');
  const main = node('main');
  const tablist = node('div');
  tablist.hidden = true;
  const announcer = node('div');
  const status = node('span');
  const notice = node('p');
  notice.hidden = true;
  const routeLink = (route) => {
    const link = node('a');
    link.textContent = route[0].toUpperCase() + route.slice(1);
    link.dataset.route = route;
    link.setAttribute('href', `#/${route}`);
    return link;
  };
  // The view strip and the two menus: all are header route links.
  const navLinks = ['overview', 'cost'].map(routeLink);
  const compareLink = routeLink('compare');
  compareLink.hidden = true;
  const settingsLinks = ['plugins', 'config'].map(routeLink);
  const settingsLabel = node('span');
  settingsLabel.textContent = 'Settings';
  const settingsPage = node('span');
  const settingsButton = node('button');
  settingsButton.setAttribute('aria-expanded', 'false');
  settingsButton.append(settingsLabel, settingsPage);
  const settingsPanel = node('div');
  settingsPanel.hidden = true;
  settingsPanel.append(...settingsLinks);
  const reportsLinks = ['carbon', 'licenses'].map(routeLink);
  const reportsLabel = node('span');
  reportsLabel.textContent = 'Reports';
  const reportsPage = node('span');
  const reportsButton = node('button');
  reportsButton.setAttribute('aria-expanded', 'false');
  reportsButton.append(reportsLabel, reportsPage);
  const reportsPanel = node('div');
  reportsPanel.hidden = true;
  reportsPanel.append(...reportsLinks);
  const reportsMenu = node('nav');
  reportsMenu.append(reportsButton, reportsPanel);
  const settingsMenu = node('nav');
  settingsMenu.append(settingsButton, settingsPanel);
  const byId = {
    view,
    main,
    'stack-tabs': tablist,
    'view-announcer': announcer,
    'connection-status': status,
    'stack-notice': notice,
    'reports-menu': reportsMenu,
    'reports-button': reportsButton,
    'reports-button-label': reportsLabel,
    'reports-button-page': reportsPage,
    'reports-links': reportsPanel,
    'settings-menu': settingsMenu,
    'settings-button': settingsButton,
    'settings-button-label': settingsLabel,
    'settings-button-page': settingsPage,
    'settings-links': settingsPanel,
  };
  const document = {
    createElement: node,
    getElementById: (id) => byId[id] ?? null,
    querySelector: (selector) => {
      if (selector === 'meta[name="finfocus-base"]' && prefix !== undefined) return { content: prefix };
      if (selector === 'meta[name="finfocus-stacks"]' && stackNames !== undefined) return { content: stackNames };
      if (selector === 'meta[name="finfocus-stack"]' && stackName !== undefined) return { content: stackName };
      if (selector === 'meta[name="finfocus-opened-from"]' && openedFrom !== undefined) return { content: openedFrom };
      return null;
    },
    querySelectorAll: (selector) => (selector === '.app-header a[data-route]' ? [...navLinks, compareLink, ...reportsLinks, ...settingsLinks] : []),
    addEventListener: (name, fn) => docListeners.set(name, fn),
    get activeElement() {
      return doc.activeElement;
    },
    get visibilityState() {
      return visibility;
    },
  };

  class MessageEvent {
    constructor(data) {
      this.data = data;
    }
  }
  class EventSource {
    static CONNECTING = 0;
    static OPEN = 1;
    static CLOSED = 2;
    static all = [];
    constructor(url) {
      this.url = url;
      this.listeners = new Map();
      this.readyState = 0;
      EventSource.all.push(this);
      log.push(`es:${url}`);
    }
    addEventListener(name, fn) {
      this.listeners.set(name, fn);
    }
    close() {
      if (this.readyState !== 2) log.push(`es-close:${this.url}`);
      this.readyState = 2;
    }
  }

  const state = { stacks, stacksResponse };
  const fetches = [];
  const timers = [];
  const respond = (body, status = 200) =>
    Promise.resolve({ ok: status < 400, status, text: async () => (body === null ? '' : JSON.stringify(body)) });
  const location = { hash };
  const windowListeners = new Map();
  const context = vm.createContext({
    document,
    window: { addEventListener: (name, fn) => windowListeners.set(name, fn) },
    location,
    history: {
      replaceState(_a, _b, url) {
        location.hash = url;
        log.push(`replace:${url}`);
      },
    },
    console,
    EventSource,
    MessageEvent,
    AbortController,
    setTimeout: (fn, delay) => timers.push({ fn, delay }),
    clearTimeout() {},
    fetch: (url, init = {}) => {
      const method = init.method ?? 'GET';
      fetches.push({ url, method });
      log.push(`fetch:${method} ${url}`);
      if (url === '/api/stacks' || url.endsWith('/api/stacks')) {
        if (state.stacksResponse) return state.stacksResponse(url);
        return respond({ stacks: state.stacks });
      }
      const activated = url.match(/\/api\/stacks\/([^/]+)\/activate$/);
      if (activated) return respond({ name: activated[1], state: 'loading' }, 202);
      return respond({});
    },
  });

  const mounts = [];
  const app = new vm.SourceTextModule(await readFile(new URL('app.js', staticDir), 'utf8'), {
    context,
    importModuleDynamically: async (specifier) => {
      const name = specifier.replace(/^.*\/(\w+)\.js$/, '$1');
      const mod = new vm.SyntheticModule(
        ['mount', 'probeLogs'],
        function () {
          this.setExport('mount', (container, viewCtx) => {
            container.append(new FakeNode('h2', doc));
            const record = { view: name, container, ctx: viewCtx, unmounted: false };
            mounts.push(record);
            log.push(`mount:${name}`);
            return {
              unmount() {
                record.unmounted = true;
                log.push(`unmount:${name}`);
              },
            };
          });
          this.setExport('probeLogs', async () => false);
        },
        { context },
      );
      await mod.link(() => {});
      await mod.evaluate();
      return mod;
    },
  });
  await linkApp(app, context);
  await app.evaluate();
  await settle();

  return {
    ns: app.namespace,
    EventSource,
    fetches,
    timers,
    log,
    mounts,
    nodes: { view, tablist, announcer, status, navLinks, compareLink, reportsLinks, reportsButton, reportsPanel, settingsLinks, settingsButton, settingsLabel, settingsPage, settingsPanel, notice },
    loc: location,
    doc,
    state,
    openSources: () => EventSource.all.filter((source) => source.readyState !== 2),
    lastSource: () => EventSource.all.at(-1),
    async hashchange(next) {
      if (next !== undefined) location.hash = next;
      windowListeners.get('hashchange')?.();
      await settle();
    },
    emit(source, name, data) {
      const listener = source.listeners.get(name);
      listener(name === 'error' ? new MessageEvent(JSON.stringify(data)) : { data: JSON.stringify(data) });
    },
    names: () => tablist.tabs.map((tab) => tab.dataset.stack),
    setVisibility(next) {
      visibility = next;
      docListeners.get('visibilitychange')?.();
    },
  };
}

const entries = (...names) => names.map((name) => ({ name, state: 'idle' }));
const markerOf = (tab) => tab.children.find((child) => typeof child === 'object' && child.className === 'stack-tab-state');
const markOf = (tab) => [markerOf(tab).textContent, markerOf(tab).dataset.kind, tab.getAttribute('aria-label')];

// ---- one stack behaves exactly as today (US6, FR-013) ----------------------

test('with no stack entries no tab bar or stack address appears', async () => {
  const t = await setup({ stacks: [] });
  assert.equal(t.nodes.tablist.hidden, true);
  assert.equal(t.nodes.tablist.tabs.length, 0);
  assert.equal(t.ns.base(), '');
  assert.equal(t.loc.hash, '#/overview');
  assert.equal(t.EventSource.all.length, 1);
  assert.equal(t.EventSource.all[0].url, '/api/overview/stream');
  assert.equal(t.fetches.filter((f) => f.method === 'POST').length, 0);
  assert.equal(t.nodes.view.getAttribute('role'), null);
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), null);
});

test('one stack entry is the single-stack page', async () => {
  const t = await setup({ stacks: entries('dev'), hash: '#/cost' });
  assert.equal(t.nodes.tablist.hidden, true);
  assert.equal(t.ns.base(), '');
  assert.equal(t.loc.hash, '#/cost');
  assert.equal(t.EventSource.all[0].url, '/api/overview/stream');
  assert.equal(t.fetches.filter((f) => f.method === 'POST').length, 0);
  assert.deepEqual(
    [...t.nodes.navLinks, ...t.nodes.settingsLinks].map((link) => link.href),
    ['#/overview', '#/cost', '#/plugins', '#/config'],
  );
});

test('a page served under a stack prefix never shows tabs', async () => {
  const t = await setup({ stacks: entries('a', 'b'), prefix: '/s/dev' });
  assert.equal(t.nodes.tablist.hidden, true);
  assert.equal(t.ns.base(), '/s/dev');
  assert.equal(t.EventSource.all[0].url, '/s/dev/api/overview/stream');
  assert.equal(
    t.fetches.some((f) => f.url.endsWith('/api/stacks')),
    false,
  );
});

test('a malformed stack list in the page leaves the single-stack page', async () => {
  for (const stackNames of ['', 'a', 'a,a', 'a,,b/c', 'bad name,../x', 'a,b c']) {
    const t = await setup({ stackNames });
    assert.equal(t.nodes.tablist.hidden, true, stackNames);
    assert.equal(t.ns.base(), '', stackNames);
    assert.equal(t.EventSource.all[0].url, '/api/overview/stream', stackNames);
  }
});

// ---- one named stack shows a lone tab (#2088, amended FR-013) -------------

const loneTab = (t) => t.nodes.tablist.tabs[0];

test('one named stack shows a lone selected tab and keeps #/<view> addresses', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/cost' });
  assert.equal(t.nodes.tablist.hidden, false);
  assert.equal(t.nodes.tablist.getAttribute('role'), 'tablist');
  assert.equal(t.nodes.tablist.tabs.length, 1);
  const tab = loneTab(t);
  assert.equal(tab.children[0].textContent, 'dev');
  assert.equal(tab.getAttribute('aria-selected'), 'true');
  assert.equal(tab.getAttribute('tabindex'), '0');
  assert.equal(tab.getAttribute('aria-controls'), 'view');
  assert.equal(tab.getAttribute('href'), '#/cost');
  assert.equal(t.nodes.view.getAttribute('role'), 'tabpanel');
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), tab.id);

  assert.equal(t.ns.base(), '');
  assert.equal(t.loc.hash, '#/cost');
  assert.deepEqual(
    [...t.nodes.navLinks, ...t.nodes.settingsLinks].map((link) => link.href),
    ['#/overview', '#/cost', '#/plugins', '#/config'],
  );
  assert.equal(t.EventSource.all.length, 1);
  assert.equal(t.EventSource.all[0].url, '/api/overview/stream');
  assert.deepEqual(t.fetches, [], 'no stack list, activation, or other request');
});

test('the lone tab follows the view in its address', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/overview' });
  await t.hashchange('#/estimate');
  assert.equal(loneTab(t).getAttribute('href'), '#/estimate');
  assert.equal(t.loc.hash, '#/estimate');
});

test('the lone tab marks its state in text and accessible name, like a stack tab', async () => {
  const t = await setup({ stackName: 'dev' });
  const tab = loneTab(t);
  const source = t.lastSource();
  const state = () => markOf(tab);
  assert.deepEqual(state(), ['', undefined, null], 'no marker before the stream says anything');

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: false, failed: false });
  assert.deepEqual(state(), ['loading', 'progress', 'dev, loading']);

  t.emit(source, 'passphrase_required', { stack: 'dev' });
  assert.deepEqual(state(), ['locked', 'warn', 'dev, locked']);

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: false, failed: false });
  assert.deepEqual(state(), ['loading', 'progress', 'dev, loading'], 'an accepted passphrase goes back to loading');

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: false, failed: true });
  assert.deepEqual(state(), ['failed', 'warn', 'dev, failed']);

  t.emit(source, 'snapshot', { passphraseRequired: true, ready: false, failed: true });
  assert.deepEqual(state(), ['locked', 'warn', 'dev, locked'], 'a pending prompt is tested first');

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: true, failed: true });
  assert.deepEqual(state(), ['', undefined, null], 'a failed preview leaves a loaded stack ready');

  t.emit(source, 'ready', {});
  assert.deepEqual(state(), ['', undefined, null]);
});

// countLabelWrites records every aria-label write on a tab, so a test can tell
// a repeated state from a real change.
function countLabelWrites(tab) {
  const writes = [];
  const set = tab.setAttribute.bind(tab);
  const remove = tab.removeAttribute.bind(tab);
  tab.setAttribute = (key, value) => {
    if (key === 'aria-label') writes.push(value);
    set(key, value);
  };
  tab.removeAttribute = (key) => {
    if (key === 'aria-label') writes.push(null);
    remove(key);
  };
  return writes;
}

test('the lone tab rewrites its accessible name only when its state changes', async () => {
  const t = await setup({ stackName: 'dev' });
  const tab = loneTab(t);
  const source = t.lastSource();
  const writes = countLabelWrites(tab);

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: false, failed: false });
  t.emit(source, 'snapshot', { passphraseRequired: false, ready: false, failed: false });
  await t.hashchange('#/cost');
  assert.deepEqual(writes, ['dev, loading'], 'loading again is not a change');

  t.emit(source, 'snapshot', { passphraseRequired: false, ready: true, failed: false });
  t.emit(source, 'ready', {});
  t.emit(source, 'snapshot', { passphraseRequired: false, ready: true, failed: false });
  assert.deepEqual(writes, ['dev, loading', null], 'loading to ready is one change');
});

test('a failed single stack seen from another view points to Overview', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/cost' });
  t.emit(t.lastSource(), 'snapshot', { passphraseRequired: false, ready: false, failed: true });
  await settle();
  assert.equal(noticeText(t), 'dev failed to load. Open Overview for details.');
  assert.equal(noticeLink(t), '#/overview');
});

test('keys on the lone tab do not move the address or make requests', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/cost' });
  const handler = t.nodes.tablist.listeners.get('keydown');
  for (const key of ['ArrowLeft', 'ArrowRight', 'Home', 'End']) {
    handler?.({ key, target: loneTab(t), preventDefault() {} });
    await t.hashchange();
    assert.equal(t.loc.hash, '#/cost', key);
    assert.equal(loneTab(t).getAttribute('aria-selected'), 'true', key);
  }
  assert.deepEqual(t.fetches, []);
});

test('a malformed stack name in the page shows no tab', async () => {
  for (const stackName of ['', 'bad name', '<b>', 'a,b', '../x/', 'dev\n']) {
    const t = await setup({ stackName });
    assert.equal(t.nodes.tablist.hidden, true, JSON.stringify(stackName));
  }
});

test('an org-qualified stack name is shown as written', async () => {
  const t = await setup({ stackName: 'acme/web/dev' });
  assert.equal(loneTab(t).children[0].textContent, 'acme/web/dev');
  assert.equal(t.ns.base(), '', 'a display name never becomes a request prefix');
});

test('a stack list wins over a single name', async () => {
  const t = await setup({ stacks: entries('a', 'b'), stackName: 'dev' });
  assert.deepEqual(t.names(), ['a', 'b']);
});

test('booting reads the page and makes no request before the stream starts', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const firstSource = t.log.findIndex((line) => line.startsWith('es:'));
  assert.ok(firstSource > 0);
  const before = t.log.slice(0, firstSource).filter((line) => line.startsWith('fetch:'));
  assert.deepEqual(before, ['fetch:POST /api/stacks/a/activate'], 'only the activation precedes the stream');
});

test('a stack list that never answers does not hold the boot', async () => {
  const t = await setup({ stacks: entries('a', 'b'), stacksResponse: () => new Promise(() => {}) });
  assert.equal(t.nodes.tablist.hidden, false);
  assert.equal(t.lastSource().url, '/s/a/api/overview/stream');
  assert.equal(t.mounts.at(-1).view, 'overview');
});

// ---- several stacks in one dashboard (US1) --------------------------------

test('three entries render a tablist in order with the first selected', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c') });
  assert.equal(t.nodes.tablist.hidden, false);
  assert.deepEqual(t.names(), ['a', 'b', 'c']);
  assert.equal(t.loc.hash, '#/s/a/overview');
  assert.equal(t.ns.base(), '/s/a');
});

test('an address with a stack selects that stack and its view', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c'), hash: '#/s/b/cost' });
  assert.equal(t.ns.base(), '/s/b');
  assert.equal(t.mounts.at(-1).view, 'cost');
  assert.equal(t.lastSource().url, '/s/b/api/overview/stream');
  assert.equal(t.nodes.tablist.tabs[1].getAttribute('aria-selected'), 'true');
});

test('a hash without a stack or with an unknown stack goes to the first stack, same view', async () => {
  for (const hash of ['#/cost', '#/s/zzz/cost', '#/s/', '#/s']) {
    const t = await setup({ stacks: entries('a', 'b'), hash });
    const want = hash.endsWith('cost') ? '#/s/a/cost' : '#/s/a/overview';
    assert.equal(t.loc.hash, want, hash);
    assert.equal(t.ns.base(), '/s/a', hash);
  }
});

test('requests go under the active stack and the stack list calls bypass it', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/b/overview' });
  await t.ns.api.get('/api/cost');
  assert.equal(t.fetches.at(-1).url, '/s/b/api/cost');
  const root = t.fetches.filter((f) => !f.url.startsWith('/s/'));
  assert.ok(root.some((f) => f.url === '/api/stacks' && f.method === 'GET'));
  assert.ok(root.some((f) => f.url === '/api/stacks/b/activate' && f.method === 'POST'));
  assert.equal(
    t.fetches.some((f) => f.url === '/s/b/api/stacks'),
    false,
  );
});

test('the selected tab names the active stack and labels the view', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const selected = () => t.nodes.tablist.tabs.filter((tab) => tab.getAttribute('aria-selected') === 'true');
  assert.deepEqual(selected().map((tab) => tab.children[0].textContent), ['a']);
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), selected()[0].id);
  await t.hashchange('#/s/b/overview');
  assert.deepEqual(selected().map((tab) => tab.children[0].textContent), ['b']);
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), selected()[0].id);
});

test('every tab link is a fragment, with no absolute URL', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  for (const tab of t.nodes.tablist.tabs) {
    assert.match(tab.href, /^#\/s\/[\w.-]+\/\w+$/);
  }
  for (const link of t.nodes.navLinks) {
    assert.match(link.href, /^#\/s\/a\/\w+$/);
  }
});

const settingsName = (t) => t.nodes.settingsLabel.textContent + t.nodes.settingsPage.textContent;

test('the unpriced page keeps Overview current', async () => {
  const t = await setup({ hash: '#/unpriced' });
  assert.equal(t.nodes.navLinks[0].dataset.route, 'overview');
  assert.equal(t.nodes.navLinks[0].getAttribute('aria-current'), 'page');
});

test('a settings page is current in the panel and named on the Settings button', async () => {
  const t = await setup({ hash: '#/config' });
  const [plugins, config] = t.nodes.settingsLinks;
  assert.equal(config.getAttribute('aria-current'), 'page');
  assert.equal(plugins.getAttribute('aria-current'), null);
  assert.equal(settingsName(t), 'Settings: Config');
  assert.equal(t.nodes.settingsButton.getAttribute('aria-label'), 'Settings: Config');
  assert.equal('active' in t.nodes.settingsButton.dataset, true);

  await t.hashchange('#/cost');
  assert.equal(config.getAttribute('aria-current'), null);
  assert.equal(t.nodes.navLinks[1].getAttribute('aria-current'), 'page');
  assert.equal(settingsName(t), 'Settings');
  assert.equal(t.nodes.settingsButton.getAttribute('aria-label'), null);
  assert.equal('active' in t.nodes.settingsButton.dataset, false);
});

test('a route change closes an open Settings panel', async () => {
  const t = await setup({ hash: '#/cost' });
  t.nodes.settingsButton.listeners.get('click')();
  assert.equal(t.nodes.settingsPanel.hidden, false);
  await t.hashchange('#/plugins');
  assert.equal(t.nodes.settingsPanel.hidden, true);
  assert.equal(t.nodes.settingsButton.getAttribute('aria-expanded'), 'false');
  assert.equal(settingsName(t), 'Settings: Plugins');
});

test('a report page is named on the Reports button and leaves Settings plain', async () => {
  const t = await setup({ hash: '#/licenses' });
  assert.equal(t.nodes.reportsLinks[1].getAttribute('aria-current'), 'page');
  assert.equal(t.nodes.reportsButton.getAttribute('aria-label'), 'Reports: Licenses');
  assert.equal(settingsName(t), 'Settings');
  t.nodes.reportsButton.listeners.get('click')();
  assert.equal(t.nodes.reportsPanel.hidden, false);
  await t.hashchange('#/config');
  assert.equal(t.nodes.reportsPanel.hidden, true);
  assert.equal(t.nodes.reportsButton.getAttribute('aria-label'), null);
  assert.equal(settingsName(t), 'Settings: Config');
});

test('a finished preview replaces the remembered rows, as it does on the server', async () => {
  const t = await setup({ hash: '#/licenses' });
  const { stream } = t.mounts.at(-1).ctx;
  t.emit(t.lastSource(), 'snapshot', { ready: true, rows: [{ urn: 'urn::vm' }] });
  t.emit(t.lastSource(), 'preview', { status: 'running' });
  assert.equal(stream.snapshot.rows.length, 1, 'a running preview keeps the rows');
  t.emit(t.lastSource(), 'preview', { status: 'done', rows: [{ urn: 'urn::vm' }, { urn: 'urn::added', displayName: 'added' }] });
  assert.equal(stream.snapshot.rows.at(-1).displayName, 'added');
  t.emit(t.lastSource(), 'preview', { status: 'failed' });
  assert.equal(stream.snapshot.rows.length, 2, 'a failed preview keeps the rows');
});

test('navigate hands a resource to the next Overview only', async () => {
  const t = await setup({ hash: '#/licenses' });
  t.mounts.at(-1).ctx.navigate('overview', { resource: 'urn::vm' });
  await t.hashchange();
  assert.equal(t.loc.hash, '#/overview');
  assert.equal(t.mounts.at(-1).ctx.resource, 'urn::vm');
  await t.hashchange('#/cost');
  await t.hashchange('#/overview');
  assert.ok(!t.mounts.at(-1).ctx.resource, 'a later visit opens no detail');
  t.mounts.at(-1).ctx.navigate('cost', { resource: 'urn::vm' });
  await t.hashchange();
  await t.hashchange('#/overview');
  assert.ok(!t.mounts.at(-1).ctx.resource, 'another view does not pass it on');
});

test('the Settings links follow the active stack like the view links', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/b/cost' });
  assert.deepEqual(t.nodes.settingsLinks.map((link) => link.href), ['#/s/b/plugins', '#/s/b/config']);
  await t.hashchange('#/s/a/overview');
  assert.deepEqual(t.nodes.settingsLinks.map((link) => link.href), ['#/s/a/plugins', '#/s/a/config']);
});

test('navigate keeps the active stack in the address', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/b/overview' });
  t.mounts.at(-1).ctx.navigate('cost');
  assert.equal(t.loc.hash, '#/s/b/cost');
});

// ---- stacks load only when opened (US2) -----------------------------------

test('switching stacks stops the old stream, activates, starts the new one, then mounts', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const before = t.log.length;
  await t.hashchange('#/s/b/overview');
  const relevant = t.log
    .slice(before)
    .filter((line) => /^(unmount|es-close|es:|mount)/.test(line) || line === 'fetch:POST /api/stacks/b/activate');
  assert.deepEqual(relevant, [
    'unmount:overview',
    'es-close:/s/a/api/overview/stream',
    'fetch:POST /api/stacks/b/activate',
    'es:/s/b/api/overview/stream',
    'mount:overview',
  ]);
});

test('exactly one overview stream is open after switching back and forth', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c') });
  assert.equal(t.openSources().length, 1);
  for (const hash of ['#/s/b/overview', '#/s/c/cost', '#/s/a/overview', '#/s/b/overview']) {
    await t.hashchange(hash);
    assert.equal(t.openSources().length, 1, hash);
  }
  assert.equal(t.openSources()[0].url, '/s/b/api/overview/stream');
});

test('a view change inside one stack keeps the stream and activates nothing', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const sources = t.EventSource.all.length;
  const posts = t.fetches.filter((f) => f.method === 'POST').length;
  await t.hashchange('#/s/a/cost');
  assert.equal(t.EventSource.all.length, sources);
  assert.equal(t.fetches.filter((f) => f.method === 'POST').length, posts);
  assert.equal(t.mounts.at(-1).view, 'cost');
});

test('the previous stack snapshot is discarded before the next view mounts', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  t.emit(t.lastSource(), 'snapshot', { rows: [{ urn: 'urn::a' }], phases: [], ready: true });
  await t.hashchange('#/s/b/overview');
  assert.equal(t.mounts.at(-1).ctx.stream.snapshot, null);
});

test('a switch that is superseded does not leave the stream stopped', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  await t.hashchange('#/s/b/overview');
  t.loc.hash = '#/s/a/overview';
  const pending = t.hashchange();
  await pending;
  assert.equal(t.openSources().length, 1);
  assert.equal(t.openSources()[0].url, '/s/a/api/overview/stream');
});

test('a single-stack page opened in a background tab opens its stream only when shown', async () => {
  const t = await setup({ visibility: 'hidden' });
  assert.equal(t.EventSource.all.length, 0);
  t.setVisibility('visible');
  assert.equal(t.openSources().length, 1);
  assert.equal(t.openSources()[0].url, '/api/overview/stream');
});

test('switching stacks in a hidden tab activates the stack but opens no stream until shown', async () => {
  const t = await setup({ stacks: entries('a', 'b'), visibility: 'hidden' });
  await t.hashchange('#/s/b/overview');
  assert.ok(t.fetches.some((f) => f.method === 'POST' && f.url === '/api/stacks/b/activate'));
  assert.equal(t.EventSource.all.length, 0);
  assert.equal(t.mounts.at(-1).view, 'overview');
  t.setVisibility('visible');
  assert.equal(t.openSources().length, 1);
  assert.equal(t.openSources()[0].url, '/s/b/api/overview/stream');
});

// ---- a broken stack keeps its tab (US3) -----------------------------------

test('after a stream error the tab states refresh and the failed tab is marked', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const lists = t.fetches.filter((f) => f.url === '/api/stacks').length;
  t.state.stacks = [{ name: 'a', state: 'failed' }, { name: 'b', state: 'idle' }];
  t.emit(t.lastSource(), 'error', { message: 'Overview loading failed', phase: 1 });
  await settle();

  assert.equal(t.fetches.filter((f) => f.url === '/api/stacks').length, lists + 1);
  const [a, b] = t.nodes.tablist.tabs;
  assert.equal(markerOf(a).textContent, 'failed');
  assert.equal(a.getAttribute('aria-label'), 'a, failed');
  assert.equal(markerOf(b).textContent, '');
  assert.equal(b.getAttribute('aria-label'), null);
  assert.deepEqual(t.names(), ['a', 'b'], 'a failed stack keeps its tab');
});

test('stack tabs mark each state like the lone tab, and a repeated state rewrites nothing', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c', 'd', 'e') });
  const tabs = t.nodes.tablist.tabs;
  const marks = () => tabs.map(markOf);
  t.state.stacks = [
    { name: 'a', state: 'loading' },
    { name: 'b', state: 'idle' },
    { name: 'c', state: 'ready' },
    { name: 'd', state: 'locked' },
    { name: 'e', state: 'failed' },
  ];
  t.emit(t.lastSource(), 'snapshot', {});
  await settle();
  assert.deepEqual(marks(), [
    ['loading', 'progress', 'a, loading'],
    ['', undefined, null],
    ['', undefined, null],
    ['locked', 'warn', 'd, locked'],
    ['failed', 'warn', 'e, failed'],
  ]);

  const writes = tabs.map(countLabelWrites);
  t.emit(t.lastSource(), 'snapshot', {});
  await settle();
  assert.deepEqual(writes, [[], [], [], [], []], 'a refresh with the same states rewrites no accessible name');

  t.state.stacks = t.state.stacks.map((entry) => (entry.name === 'a' ? { name: 'a', state: 'ready' } : entry));
  t.emit(t.lastSource(), 'ready', {});
  await settle();
  assert.deepEqual(marks()[0], ['', undefined, null], 'a loaded stack drops its marker');
  assert.deepEqual(writes, [[null], [], [], [], []], 'only the stack that changed is rewritten');
});

test('a stack loading in the background is polled until its loading marker clears', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const polls = () => t.timers.filter((timer) => timer.delay === t.ns.STACK_POLL_MS);
  const lists = () => t.fetches.filter((f) => f.url === '/api/stacks').length;
  t.state.stacks = [{ name: 'a', state: 'ready' }, { name: 'b', state: 'idle' }];
  t.emit(t.lastSource(), 'ready', {});
  await settle();
  assert.equal(polls().length, 0, 'nothing loading in the background, nothing polled');

  t.state.stacks = [{ name: 'a', state: 'loading' }, { name: 'b', state: 'loading' }];
  await t.hashchange('#/s/b/overview');
  t.emit(t.lastSource(), 'snapshot', {});
  await settle();
  assert.equal(polls().length, 1, 'one poll is pending however many refreshes ran');
  const [a] = t.nodes.tablist.tabs;
  assert.equal(a.getAttribute('aria-label'), 'a, loading');

  t.state.stacksResponse = () => Promise.reject(new Error('dropped'));
  polls()[0].fn();
  await settle();
  assert.equal(polls().length, 2, 'a failed refresh keeps polling');
  assert.equal(a.getAttribute('aria-label'), 'a, loading');

  t.state.stacksResponse = undefined;
  t.state.stacks = [{ name: 'a', state: 'ready' }, { name: 'b', state: 'loading' }];
  const before = lists();
  polls()[1].fn();
  await settle();
  assert.equal(lists(), before + 1);
  assert.equal(a.getAttribute('aria-label'), null, 'a stack that finished in the background drops its marker');
  assert.equal(polls().length, 2, 'only the selected stack is loading, and its stream refreshes the list');
});

const noticeText = (t) => t.nodes.notice.children.map((child) => (typeof child === 'string' ? child : child.textContent)).join('');
const noticeLink = (t) => t.nodes.notice.children.find((child) => typeof child === 'object')?.getAttribute('href');

test('a locked stack seen from another view points to its Overview', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/a/cost' });
  assert.equal(t.nodes.notice.hidden, true, 'no notice while the stack is fine');
  t.state.stacks = [{ name: 'a', state: 'locked' }, { name: 'b', state: 'idle' }];
  t.emit(t.lastSource(), 'passphrase_required', { stack: 'a' });
  await settle();

  assert.equal(t.nodes.notice.hidden, false);
  assert.equal(noticeText(t), 'a needs a passphrase. Open Overview to unlock it.');
  assert.equal(noticeLink(t), '#/s/a/overview');

  await t.hashchange('#/s/a/overview');
  assert.equal(t.nodes.notice.hidden, true, 'Overview shows the prompt itself');
});

test('a single locked stack seen from another view points to Overview', async () => {
  const t = await setup({ stacks: [], hash: '#/cost' });
  assert.equal(t.nodes.notice.hidden, true, 'no notice while the stack is fine');
  t.emit(t.lastSource(), 'passphrase_required', { stack: 'dev' });
  await settle();

  // Only Overview renders the prompt, and the load waits for it.
  assert.equal(t.nodes.notice.hidden, false, 'a locked single stack must say so on every view');
  assert.match(noticeText(t), /needs a passphrase/);
  assert.equal(noticeLink(t), '#/overview');

  await t.hashchange('#/overview');
  assert.equal(t.nodes.notice.hidden, true, 'Overview shows the prompt itself');
});

test('a failed stack seen from another view points to its Overview, and the notice is not rewritten on refresh', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/a/estimate' });
  t.state.stacks = [{ name: 'a', state: 'failed' }, { name: 'b', state: 'idle' }];
  t.emit(t.lastSource(), 'error', { message: 'Overview loading failed', phase: 1 });
  await settle();
  assert.equal(noticeText(t), 'a failed to load. Open Overview for details.');
  const children = t.nodes.notice.children;

  t.emit(t.lastSource(), 'snapshot', {});
  await settle();
  assert.ok(t.nodes.notice.children === children, 'an unchanged notice is left alone');

  t.state.stacks = [{ name: 'a', state: 'failed' }, { name: 'b', state: 'ready' }];
  await t.hashchange('#/s/b/estimate');
  assert.equal(t.nodes.notice.hidden, true, 'the notice belongs to the active stack');
});

test('a rejected passphrase ends locked, not failed, whichever way the refreshes land', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const first = deferred();
  const second = deferred();
  const queue = [first, second];
  t.state.stacksResponse = () => queue.shift().promise;

  t.emit(t.lastSource(), 'error', { message: 'Unable to decrypt stack. Try the passphrase again.', phase: 1 });
  t.emit(t.lastSource(), 'passphrase_required', { stack: 'a' });
  await settle();
  second.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ stacks: [{ name: 'a', state: 'locked' }, { name: 'b', state: 'idle' }] }) });
  await settle();
  first.resolve({ ok: true, status: 200, text: async () => JSON.stringify({ stacks: [{ name: 'a', state: 'failed' }, { name: 'b', state: 'idle' }] }) });
  await settle();

  assert.equal(markerOf(t.nodes.tablist.tabs[0]).textContent, 'locked');
  assert.equal(t.nodes.tablist.tabs[0].getAttribute('aria-label'), 'a, locked');
});

test('the tab states also refresh on snapshot and ready', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  for (const event of ['snapshot', 'ready']) {
    const before = t.fetches.filter((f) => f.url === '/api/stacks').length;
    t.emit(t.lastSource(), event, event === 'ready' ? { totals: {} } : { rows: [], phases: [] });
    await settle();
    assert.equal(t.fetches.filter((f) => f.url === '/api/stacks').length, before + 1, event);
  }
});

// ---- per-stack passphrase (US4) --------------------------------------------

test('switching back to a locked stack reopens its prompt state and answers go to that stack', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  await t.hashchange('#/s/b/overview');
  await t.hashchange('#/s/a/overview');
  const stream = t.mounts.at(-1).ctx.stream;
  t.emit(t.lastSource(), 'snapshot', { rows: [], phases: [], passphraseRequired: true, stack: 'a' });
  assert.equal(stream.snapshot.passphraseRequired, true);
  assert.equal(stream.snapshot.stack, 'a');

  await t.mounts.at(-1).ctx.api.post('/api/passphrase', { passphrase: 'x' });
  assert.equal(t.fetches.at(-1).url, '/s/a/api/passphrase');
});

// ---- keyboard and ARIA (US5) ------------------------------------------------

test('the tablist exposes tablist, tab, selected state, roving tabindex, and a panel', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c'), hash: '#/s/b/overview' });
  assert.equal(t.nodes.tablist.getAttribute('role'), 'tablist');
  assert.ok(t.nodes.tablist.getAttribute('aria-label'));
  const tabs = t.nodes.tablist.tabs;
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('aria-selected')), ['false', 'true', 'false']);
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('tabindex')), ['-1', '0', '-1']);
  for (const tab of tabs) assert.equal(tab.getAttribute('aria-controls'), 'view');
  assert.equal(t.nodes.view.getAttribute('role'), 'tabpanel');
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), tabs[1].id);
});

const keydown = (t, tab, key, modifiers = {}) => {
  let prevented = false;
  t.nodes.tablist.listeners.get('keydown')({ key, target: tab, ...modifiers, preventDefault() { prevented = true; } });
  return prevented;
};

test('arrow keys wrap, Home and End jump, and each moves focus and selection', async () => {
  const t = await setup({ stacks: entries('a', 'b', 'c') });
  const tabs = t.nodes.tablist.tabs;
  const selected = () => tabs.findIndex((tab) => tab.getAttribute('aria-selected') === 'true');

  assert.equal(keydown(t, tabs[0], 'ArrowLeft'), true);
  await t.hashchange();
  assert.equal(selected(), 2, 'Left from the first tab wraps to the last');
  assert.ok(t.doc.activeElement === tabs[2], 'focus stays on the newly selected tab');

  keydown(t, tabs[2], 'ArrowRight');
  await t.hashchange();
  assert.equal(selected(), 0, 'Right from the last tab wraps to the first');
  assert.ok(t.doc.activeElement === tabs[0], 'focus stays on the newly selected tab');

  keydown(t, tabs[0], 'End');
  await t.hashchange();
  assert.equal(selected(), 2);

  keydown(t, tabs[2], 'Home');
  await t.hashchange();
  assert.equal(selected(), 0);

  keydown(t, tabs[0], 'ArrowRight');
  await t.hashchange();
  assert.equal(selected(), 1);
  assert.equal(t.loc.hash, '#/s/b/overview');
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('tabindex')), ['-1', '0', '-1']);
});

test('clicking a tab keeps focus on it after the stack view mounts', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  const tabs = t.nodes.tablist.tabs;
  tabs[1].focus();
  await t.hashchange('#/s/b/overview');
  assert.equal(t.mounts.at(-1).view, 'overview');
  assert.ok(t.doc.activeElement === tabs[1], 'focus stays on the clicked tab');
});

test('a stack switch that does not start in the tablist still focuses the view heading', async () => {
  const t = await setup({ stacks: entries('a', 'b') });
  assert.equal(t.doc.activeElement?.tag, 'h2', 'the first view takes focus at boot');
  await t.hashchange('#/s/b/overview');
  assert.equal(t.doc.activeElement?.tag, 'h2');
  assert.ok(t.doc.activeElement !== t.mounts[0].container.children[0], 'focus moved to the new view');
});

test('keys other than the tab keys are left alone and keep the view', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/a/cost' });
  const tabs = t.nodes.tablist.tabs;
  assert.equal(keydown(t, tabs[0], 'Enter'), false);
  assert.equal(keydown(t, tabs[0], 'a'), false);
  assert.equal(t.loc.hash, '#/s/a/cost');
  keydown(t, tabs[0], 'ArrowRight');
  assert.equal(t.loc.hash, '#/s/b/cost', 'a tab switch keeps the current view');
});

test('a tab key with Alt, Ctrl, or Meta is left to the browser', async () => {
  const t = await setup({ stacks: entries('a', 'b'), hash: '#/s/a/cost' });
  const tabs = t.nodes.tablist.tabs;
  for (const modifiers of [{ altKey: true }, { ctrlKey: true }, { metaKey: true }]) {
    for (const key of ['ArrowLeft', 'ArrowRight', 'Home', 'End']) {
      assert.equal(keydown(t, tabs[0], key, modifiers), false, `${key} with ${Object.keys(modifiers)[0]}`);
    }
  }
  assert.equal(t.loc.hash, '#/s/a/cost');
});

test('reloading a ready single stack never marks or announces loading', async () => {
  const t = await setup({ stackName: 'dev' });
  const tab = loneTab(t);
  const writes = countLabelWrites(tab);
  t.emit(t.lastSource(), 'snapshot', { passphraseRequired: false, ready: true, failed: false });
  assert.deepEqual(markOf(tab), ['', undefined, null]);
  assert.deepEqual(writes, [], 'the accessible name never changed');
});

// ---- a page opened from another site waits for a tab pick (#2292) ----------

const click = (t, tab, modifiers = {}) => {
  let prevented = false;
  t.nodes.tablist.listeners.get('click')({ target: tab, button: 0, ...modifiers, preventDefault() { prevented = true; } });
  return prevented;
};
const activations = (t) => t.fetches.filter((f) => f.method === 'POST' && /\/activate$/.test(f.url)).map((f) => f.url);
const viewText = (t) => JSON.stringify(t.nodes.view.children, (key, value) => (key === 'doc' ? undefined : value));

test('a page opened from another site starts no stack, even one named in the address', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/prod/overview', openedFrom: 'other-site' });
  assert.deepEqual(activations(t), []);
  assert.equal(t.EventSource.all.length, 0, 'no stack stream opens');
  assert.equal(t.mounts.length, 0, 'no view mounts');
  assert.equal(t.loc.hash, '#/overview', 'the route the link named is dropped');
  assert.equal(t.nodes.tablist.hidden, false);
  assert.deepEqual(t.names(), ['dev', 'prod']);
  const tabs = t.nodes.tablist.tabs;
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('aria-selected')), ['false', 'false']);
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('tabindex')), ['0', '-1']);
  assert.deepEqual(tabs.map((tab) => tab.getAttribute('href')), ['#/s/dev/overview', '#/s/prod/overview']);
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), null);
  assert.match(viewText(t), /Pick a stack/);
});

test('moving between views before a pick still starts no stack', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/prod/overview', openedFrom: 'other-site' });
  await t.hashchange('#/cost');
  await t.hashchange('#/s/dev/cost');
  assert.deepEqual(activations(t), []);
  assert.equal(t.EventSource.all.length, 0);
  assert.deepEqual(t.nodes.tablist.tabs.map((tab) => tab.getAttribute('href')), ['#/s/dev/cost', '#/s/prod/cost']);
});

test('picking the tab the address already names starts that stack', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/prod/overview', openedFrom: 'other-site' });
  await t.hashchange('#/s/prod/overview');
  assert.deepEqual(activations(t), []);
  const tabs = t.nodes.tablist.tabs;
  assert.equal(click(t, tabs[1]), true, 'the same address would fire no hashchange, so the shell routes itself');
  await settle();
  assert.deepEqual(activations(t), ['/api/stacks/prod/activate']);
  assert.equal(t.lastSource().url, '/s/prod/api/overview/stream');
  assert.equal(t.mounts.at(-1).view, 'overview');
  assert.equal(tabs[1].getAttribute('aria-selected'), 'true');
  assert.equal(t.nodes.view.getAttribute('aria-labelledby'), tabs[1].id);
});

test('picking another tab starts that stack through the address', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/prod/overview', openedFrom: 'other-site' });
  const tabs = t.nodes.tablist.tabs;
  assert.equal(click(t, tabs[0]), false, 'the link changes the address itself');
  await t.hashchange('#/s/dev/overview');
  assert.deepEqual(activations(t), ['/api/stacks/dev/activate']);
  assert.equal(t.lastSource().url, '/s/dev/api/overview/stream');
  await t.hashchange('#/s/prod/overview');
  assert.deepEqual(activations(t), ['/api/stacks/dev/activate', '/api/stacks/prod/activate'], 'after a pick, tabs switch as usual');
});

test('a tab key counts as a pick', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/dev/overview', openedFrom: 'other-site' });
  const tabs = t.nodes.tablist.tabs;
  keydown(t, tabs[0], 'ArrowRight');
  await t.hashchange();
  assert.deepEqual(activations(t), ['/api/stacks/prod/activate']);
  assert.equal(tabs[1].getAttribute('aria-selected'), 'true');
});

test('a click outside the tabs is not a pick', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), openedFrom: 'other-site' });
  click(t, t.nodes.tablist);
  await settle();
  assert.deepEqual(activations(t), []);
});

test('a single-stack page opened from another site opens Overview, not the linked view', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/recommendations', openedFrom: 'other-site' });
  assert.equal(t.loc.hash, '#/overview');
  assert.deepEqual(t.mounts.map((m) => m.view), ['overview']);
  assert.equal(t.EventSource.all[0].url, '/api/overview/stream');
  assert.match(viewText(t), /another site/);
  await t.hashchange('#/recommendations');
  assert.equal(t.mounts.at(-1).view, 'recommendations', 'in-app navigation works as usual');
  assert.doesNotMatch(viewText(t), /another site/, 'the note shows once');
});

test('a page without the marker keeps the view its address names', async () => {
  const t = await setup({ stackName: 'dev', hash: '#/recommendations' });
  assert.equal(t.mounts.at(-1).view, 'recommendations');
});

test('a modified tab click is not a pick', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), openedFrom: 'other-site' });
  const tabs = t.nodes.tablist.tabs;
  for (const modifiers of [{ ctrlKey: true }, { metaKey: true }, { shiftKey: true }, { altKey: true }, { button: 1 }]) {
    assert.equal(click(t, tabs[1], modifiers), false, JSON.stringify(modifiers));
  }
  await t.hashchange('#/s/prod/overview');
  assert.deepEqual(activations(t), [], 'the page still waits for a pick');
});

// ---- the Compare view needs two stacks (#2647) -----------------------------

test('the Compare link shows only on a page with two or more stacks', async () => {
  const several = await setup({ stacks: entries('dev', 'prod') });
  assert.equal(several.nodes.compareLink.hidden, false);
  assert.equal(several.nodes.compareLink.href, '#/s/dev/compare');
  const one = await setup({ stackName: 'dev', hash: '#/compare' });
  assert.equal(one.nodes.compareLink.hidden, true);
  assert.deepEqual(one.mounts.map((m) => m.view), ['overview'], 'its address opens the default view');
  const prefixed = await setup({ prefix: '/s/dev', hash: '#/compare' });
  assert.equal(prefixed.nodes.compareLink.hidden, true);
  assert.deepEqual(prefixed.mounts.map((m) => m.view), ['overview']);
});

test('loading a stack for Compare keeps the selected stack and its one stream', async () => {
  const t = await setup({ stacks: [{ name: 'dev', state: 'ready' }, { name: 'prod', state: 'idle' }], hash: '#/s/dev/compare' });
  const { stacks } = t.mounts.at(-1).ctx;
  assert.equal(stacks.active(), 'dev');
  assert.deepEqual(Array.from(stacks.entries(), (e) => [e.name, e.state, e.notice]), [['dev', 'ready', null], ['prod', 'idle', null]]);
  let changes = 0;
  const off = stacks.onChange(() => { changes += 1; });
  t.state.stacks = [{ name: 'dev', state: 'ready' }, { name: 'prod', state: 'loading' }];
  await stacks.activate('prod');
  await settle();
  assert.equal(t.fetches.filter((f) => f.method === 'POST').at(-1).url, '/api/stacks/prod/activate');
  assert.equal(changes, 1);
  assert.equal(stacks.active(), 'dev');
  assert.equal(t.loc.hash, '#/s/dev/compare');
  assert.equal(t.openSources().length, 1);
  assert.equal(t.EventSource.all.length, 1);

  t.state.stacks = [{ name: 'dev', state: 'ready' }, { name: 'prod', state: 'locked' }];
  t.timers.filter((timer) => timer.delay === t.ns.STACK_POLL_MS).at(-1).fn();
  await settle();
  assert.equal(changes, 2, 'the background poll reaches the view');
  assert.equal(stacks.entries()[1].notice.href, '#/s/prod/overview');
  off();
  await stacks.refresh();
  assert.equal(changes, 2);
});

test('a stack list that fails still reaches the view', async () => {
  const t = await setup({ stacks: entries('dev', 'prod'), hash: '#/s/dev/compare' });
  const answers = [];
  t.mounts.at(-1).ctx.stacks.onChange((ok) => answers.push(ok));
  await t.mounts.at(-1).ctx.stacks.refresh();
  t.state.stacksResponse = () => Promise.reject(new Error('down'));
  await t.mounts.at(-1).ctx.stacks.refresh();
  assert.deepEqual(answers, [true, false]);
});

test('Compare reports its own two stacks, so the active stack notice stays away', async () => {
  const t = await setup({ stacks: [{ name: 'dev', state: 'locked' }, { name: 'prod', state: 'ready' }], hash: '#/s/dev/cost' });
  assert.equal(t.nodes.notice.hidden, false);
  await t.hashchange('#/s/dev/compare');
  assert.equal(t.nodes.notice.hidden, true);
});

test('a stack loaded for Compare is polled even when the first list read fails', async () => {
  const t = await setup({ stacks: [{ name: 'dev', state: 'ready' }, { name: 'prod', state: 'idle' }], hash: '#/s/dev/compare' });
  const { stacks } = t.mounts.at(-1).ctx;
  t.state.stacksResponse = () => Promise.reject(new Error('down'));
  const polls = () => t.timers.filter((timer) => timer.delay === t.ns.STACK_POLL_MS).length;
  const before = polls();
  await stacks.activate('prod');
  assert.equal(stacks.entries()[1].state, 'loading');
  assert.equal(polls(), before + 1);
});

test('a list read that fails when the active stack becomes ready is retried', async () => {
  const t = await setup({ stacks: [{ name: 'dev', state: 'loading' }, { name: 'prod', state: 'ready' }], hash: '#/s/dev/compare' });
  const { stacks } = t.mounts.at(-1).ctx;
  t.state.stacksResponse = () => Promise.reject(new Error('down'));
  t.emit(t.lastSource(), 'ready', {});
  await settle();
  assert.equal(stacks.entries()[0].state, 'loading');
  const polls = t.timers.filter((timer) => timer.delay === t.ns.STACK_POLL_MS);
  assert.equal(polls.length, 1);
  t.state.stacksResponse = undefined;
  t.state.stacks = [{ name: 'dev', state: 'ready' }, { name: 'prod', state: 'ready' }];
  polls[0].fn();
  await settle();
  assert.equal(stacks.entries()[0].state, 'ready');
  assert.equal(t.timers.filter((timer) => timer.delay === t.ns.STACK_POLL_MS).length, 1, 'a good answer ends the retry');
});
