// FinFocus web SPA shell (T023): hash-based view router, SSE client with
// reconnect, and a JSON fetch wrapper. The client is a renderer and input
// collector only (FR-011b): no cost math, formatting, filtering, or sorting
// happens here — every number rendered comes from server-computed fields.
//
// View module contract: each view lives at ./views/<name>.js and exports
//   export function mount(container, ctx) -> { unmount? } | void
// where ctx = { api, stream, visibility, stacks, el, navigate }. Views subscribe
// to stream events in mount and must unsubscribe in unmount. A view that opens
// its own event stream releases it through ctx.visibility while the tab is
// hidden.
//
// Several stacks (FR-007): when the server lists two or more stacks the shell
// shows a tab bar, addresses become #/s/<stack>/<view>, and every request goes
// under the active stack's /s/<stack> prefix. One overview stream is open at a
// time, for the active stack. With fewer than two stacks nothing changes.

import { createDisclosure, createViewStrip } from './header-nav.js';

const ROUTES = {
  overview: () => import('./views/overview.js'),
  cost: () => import('./views/cost.js'),
  anomalies: () => import('./views/anomalies.js'),
  unpriced: () => import('./views/unpriced.js'),
  recommendations: () => import('./views/recommendations.js'),
  estimate: () => import('./views/estimate.js'),
  forecast: () => import('./views/forecast.js'),
  cluster: () => import('./views/cluster.js'),
  carbon: () => import('./views/carbon.js'),
  licenses: () => import('./views/licenses.js'),
  compare: () => import('./views/compare.js'),
  plugins: () => import('./views/plugins.js'),
  config: () => import('./views/config.js'),
  logs: () => import('./views/logs.js'),
};
const DEFAULT_ROUTE = 'overview';

// Views that need two or more stacks. On any other page their links stay
// hidden and their addresses open the default view.
const MULTI_STACK_ROUTES = new Set(['compare']);

const OVERVIEW_STREAM_EVENTS = [
  'snapshot',
  'phase',
  'row',
  'progress',
  'budget',
  'policy',
  'error',
  'expansion',
  'ready',
  'passphrase_required',
  'preview',
  'run_status',
];

// el builds a DOM node without innerHTML so payload text is never parsed as
// markup. attrs keys: class, text, dataset, aria*/role/etc. via setAttribute.
export function el(tag, attrs = {}, ...children) {
  const node = document.createElement(tag);
  for (const [key, value] of Object.entries(attrs)) {
    if (value === undefined || value === null) continue;
    if (key === 'text') {
      node.textContent = value;
    } else if (key === 'class') {
      node.className = value;
    } else if (key === 'dataset') {
      Object.assign(node.dataset, value);
    } else if (key.startsWith('on') && typeof value === 'function') {
      node.addEventListener(key.slice(2).toLowerCase(), value);
    } else {
      node.setAttribute(key, value);
    }
  }
  for (const child of children.flat()) {
    if (child === undefined || child === null) continue;
    node.append(child);
  }
  return node;
}

export class ApiError extends Error {
  constructor(message, { status, code, fields, data } = {}) {
    super(message);
    this.name = 'ApiError';
    this.status = status;
    this.code = code;
    this.fields = Array.isArray(fields) ? fields : [];
    this.data = data && typeof data === 'object' ? data : null;
  }
}

const BASE_PATTERN = /^\/s\/[A-Za-z0-9_.-]+$/;
const STACK_NAME_PATTERN = /^[A-Za-z0-9_.-]+$/;

// stackState is the multi-stack shell state. multi is true only for a page
// served at the root when the server lists two or more stacks. streaming is the
// stack the open overview stream belongs to, or null while none is running.
// held is true on a multi-stack page opened from a link on another site: no
// stack starts until the user picks a tab.
const stackState = { multi: false, active: '', entries: [], streaming: null, held: false };

// base is the path prefix requests go under: empty at the root, /s/<stack>
// under a stack. A page served under a stack declares it in a meta tag because
// the CSP forbids inline script. On the root page of a multi-stack dashboard it
// is the active stack. Anything that is not a stack path is ignored, so a
// prefix can never turn a request into a cross-origin one.
export function base() {
  const meta = globalThis.document?.querySelector?.('meta[name="finfocus-base"]');
  const value = meta?.content;
  if (typeof value === 'string' && BASE_PATTERN.test(value)) return value;
  return stackState.multi && STACK_NAME_PATTERN.test(stackState.active) ? `/s/${stackState.active}` : '';
}

// withBase is the only place a root-relative /api or /static path becomes a
// network URL. Every fetch, EventSource, and dynamic import goes through it.
export function withBase(path) {
  return base() + path;
}

function networkError(err) {
  if (err.name === 'AbortError') return err;
  return new ApiError('Network error: the finfocus server is unreachable.', { status: 0, code: 'network' });
}

function parseJSON(text) {
  if (!text) return null;
  try {
    return JSON.parse(text);
  } catch {
    return null;
  }
}

// root: true sends the request to the root server, outside any stack prefix.
// Only the stack list, comparison, and activation routes live there. send
// resolves with a successful response and throws an ApiError for any other.
async function send(path, { method = 'GET', body, signal, root = false } = {}) {
  const init = { method, credentials: 'same-origin', signal };
  if (body !== undefined) {
    init.headers = { 'Content-Type': 'application/json' };
    init.body = JSON.stringify(body);
  }
  let resp;
  try {
    resp = await fetch(root ? path : withBase(path), init);
  } catch (err) {
    throw networkError(err);
  }
  if (resp.ok) return resp;
  const data = parseJSON(await resp.text());
  const message =
    data && typeof data.error === 'string'
      ? data.error
      : `Request failed with status ${resp.status}.`;
  const code = data && typeof data.code === 'string' ? data.code : 'http_error';
  const fields = data && Array.isArray(data.fields) ? data.fields : [];
  throw new ApiError(message, { status: resp.status, code, fields, data });
}

async function request(path, opts) {
  const resp = await send(path, opts);
  return parseJSON(await resp.text());
}

// download returns a file response's bytes and the server's name for it. The
// body is read in full first, so an interrupted transfer is an error and never
// a partial file.
async function download(path, opts) {
  const resp = await send(path, opts);
  const [, filename = 'download'] = /filename="([^"]+)"/.exec(resp.headers.get('Content-Disposition') ?? '') ?? [];
  try {
    return { blob: await resp.blob(), filename };
  } catch (err) {
    throw networkError(err);
  }
}

export const api = {
  get: (path, opts) => request(path, { ...opts, method: 'GET' }),
  post: (path, body, opts) => request(path, { ...opts, method: 'POST', body: body ?? {} }),
  del: (path, body, opts) => request(path, { ...opts, method: 'DELETE', body: body ?? {} }),
  download: (path, opts) => download(path, { ...opts, method: 'GET' }),
};

// mergeRunStatus applies a snapshot or run_status payload to the three
// state-only flags. Fields that are not booleans are ignored; a loaded
// preview clears detectFailed.
export function mergeRunStatus(current, data) {
  const next = {
    stateOnly: current.stateOnly === true,
    previewLoaded: current.previewLoaded === true,
    detectFailed: current.detectFailed === true,
  };
  for (const key of Object.keys(next)) {
    if (typeof data?.[key] === 'boolean') next[key] = data[key];
  }
  if (data?.previewLoaded) next.detectFailed = false;
  return next;
}

const SESSION_CHECK_TIMEOUT_MS = 5000;

// HIDDEN_RELEASE_MS is how long a tab stays hidden before it closes its event
// streams. Browsers allow six HTTP/1.1 connections per host, and every open
// stream holds one, so background tabs give theirs back to the visible one.
export const HIDDEN_RELEASE_MS = 30000;

// pageVisibility is the page's one visibility source. Views read it from
// ctx.visibility and never touch document directly.
function pageVisibility(doc) {
  return {
    hidden: () => doc.visibilityState === 'hidden',
    onChange(fn) {
      doc.addEventListener('visibilitychange', fn);
      return () => doc.removeEventListener?.('visibilitychange', fn);
    },
    releaseMs: HIDDEN_RELEASE_MS,
  };
}

// pause releases the connection of a hidden tab; resume, which only a paused
// stream accepts, reconnects it. A never-started stream stays idle when shown,
// and an expired sign-in stays failed.
const STREAM_TRANSITIONS = {
  idle: { start: 'connecting', pause: 'paused', close: 'closed' },
  connecting: { start: 'connecting', open: 'open', error: 'authenticating', pause: 'paused', close: 'closed' },
  open: { start: 'connecting', error: 'authenticating', pause: 'paused', close: 'closed' },
  authenticating: {
    start: 'connecting',
    open: 'open',
    recovered: 'reconnecting',
    exhausted: 'backoff',
    unauthorized: 'failed',
    pause: 'paused',
    close: 'closed',
  },
  reconnecting: { start: 'connecting', open: 'open', error: 'authenticating', pause: 'paused', close: 'closed' },
  backoff: { start: 'connecting', retry: 'connecting', pause: 'paused', close: 'closed' },
  paused: { start: 'connecting', resume: 'connecting', close: 'closed' },
  failed: { close: 'closed' },
  closed: { reset: 'idle' },
};

// OverviewStream multiplexes named SSE events from /api/overview/stream.
// EventSource reconnects automatically while the stream stays open; when the
// browser reports the connection closed we recreate it with backoff so a
// server restart (or transient network failure) recovers without a reload.
// A closed connection first checks the session cookie with a same-origin
// fetch. A 401 stops the retry loop. The server sends a `snapshot` event
// first on every (re)connect, so views recover the current load state from
// the stream itself.
export class OverviewStream {
  constructor(url = '/api/overview/stream', statusNode = null) {
    this.url = url;
    this.statusNode = statusNode;
    this.handlers = new Map();
    this.retryDelayMs = 1000;
    this.maxRetryDelayMs = 15000;
    this.source = null;
    this.retryTimer = null;
    this.authAbort = null;
    this.authTimer = null;
    this.hidden = false;
    this.releaseMs = HIDDEN_RELEASE_MS;
    this.releaseTimer = null;
    this.state = 'idle';
    this.snapshot = null;
    this.passphraseGeneration = 0;
  }

  on(event, handler) {
    if (!this.handlers.has(event)) this.handlers.set(event, new Set());
    this.handlers.get(event).add(handler);
    return () => this.handlers.get(event)?.delete(handler);
  }

  emit(event, data) {
    this.remember(event, data);
    for (const handler of this.handlers.get(event) ?? []) {
      try {
        handler(data);
      } catch (err) {
        console.error(`overview stream handler for "${event}" failed`, err);
      }
    }
  }

  // Cache transport state so mounting a view after the stream has advanced
  // recovers the same snapshot as a newly connected browser tab.
  remember(event, data) {
    if (!data || typeof data !== 'object') return;
    if (event === 'snapshot') {
      if (typeof data.passphraseRequired === 'boolean') this.passphraseGeneration += 1;
      this.snapshot = { ...data, rows: [...(data.rows ?? [])], phases: [...(data.phases ?? [])] };
      return;
    }
    const snapshot = this.snapshot ??= { rows: [], phases: [], ready: false };
    if (event === 'row') {
      const index = snapshot.rows.findIndex((row) => row.urn === data.urn);
      if (index >= 0) snapshot.rows[index] = data;
      else snapshot.rows.push(data);
    } else if (event === 'phase') {
      const index = snapshot.phases.findIndex((phase) => phase.phase === data.phase);
      if (index >= 0) snapshot.phases[index] = data;
      else snapshot.phases.push(data);
      if (data.status === 'active' || data.status === 'done') {
        snapshot.errors = (snapshot.errors ?? []).filter((error) => error.phase !== data.phase);
      }
    } else if (event === 'expansion') {
      snapshot.rows = [...(data.rows ?? [])];
    } else if (event === 'ready') {
      this.passphraseGeneration += 1;
      snapshot.ready = true;
      snapshot.totals = data.totals;
      snapshot.passphraseRequired = false;
      snapshot.errors = [];
    } else if (event === 'passphrase_required') {
      this.passphraseGeneration += 1;
      snapshot.passphraseRequired = true;
      snapshot.stack = data.stack;
    } else if (event === 'preview' || event === 'progress' || event === 'budget' || event === 'policy') {
      snapshot[event] = data;
      // A finished preview replaces the server's rows, plan-only ones included.
      if (event === 'preview' && Array.isArray(data.rows)) snapshot.rows = [...data.rows];
    } else if (event === 'run_status') {
      // A later preview clears state-only. Remounts read this snapshot, not the live view.
      Object.assign(snapshot, mergeRunStatus(snapshot, data));
      if (typeof data.footnote === 'string') snapshot.footnote = data.footnote;
      if (typeof data.sourceWarning === 'string') snapshot.sourceWarning = data.sourceWarning;
      if (data.parserSource) snapshot.parserSource = data.parserSource;
      if (data.previewLoaded) snapshot.footnote = '';
    } else if (event === 'error') {
      snapshot.errors = [...(snapshot.errors ?? []).filter((error) => error.phase !== data.phase), data];
    }
  }

  acceptPassphrase(generation) {
    // Modal close and view unmount do not change the server requirement.
    // Only accept the requirement this request answered, never a newer retry.
    if (generation !== this.passphraseGeneration || !this.snapshot) return;
    this.snapshot.passphraseRequired = false;
    this.passphraseGeneration += 1;
  }

  setStatus(text, state) {
    if (!this.statusNode) return;
    this.statusNode.textContent = text;
    this.statusNode.dataset.state = state;
  }

  // A stream started in a hidden tab waits, paused, until the tab is shown.
  start() {
    this.dispatch(this.hidden ? 'pause' : 'start');
  }

  close() {
    this.dispatch('close');
  }

  // hide releases the connection once the tab has stayed hidden for
  // releaseMs; show cancels a pending release or reconnects a released one.
  // The server sends a full snapshot on every connection, so nothing is lost.
  hide() {
    this.hidden = true;
    this.clearRelease();
    if (this.state === 'idle') return;
    this.releaseTimer = setTimeout(() => {
      this.releaseTimer = null;
      this.dispatch('pause');
    }, this.releaseMs);
  }

  show() {
    this.hidden = false;
    this.clearRelease();
    this.dispatch('resume');
  }

  clearRelease() {
    clearTimeout(this.releaseTimer);
    this.releaseTimer = null;
  }

  // reset ends the connection and forgets everything the stream learned, so
  // the same object can serve another stack. Handlers stay: a view removes its
  // own on unmount. Visibility is the tab's, so it survives a reset.
  reset() {
    this.close();
    this.dispatch('reset');
    this.snapshot = null;
    this.passphraseGeneration += 1;
    this.retryDelayMs = 1000;
  }

  // dispatch is the only place the connection state changes. A source that
  // errors is never restarted until the session check says it may be.
  dispatch(event) {
    const next = STREAM_TRANSITIONS[this.state]?.[event];
    if (!next) return;
    this.state = next;
    this[`enter_${next}`]();
  }

  enter_idle() {}

  enter_connecting() {
    clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.abortSessionCheck();
    if (this.source) this.source.close();
    const source = new EventSource(withBase(this.url));
    this.source = source;

    source.addEventListener('open', () => {
      if (source === this.source) this.dispatch('open');
    });
    for (const event of OVERVIEW_STREAM_EVENTS) {
      if (event === 'error') continue; // handled below, disambiguated
      source.addEventListener(event, (msg) => {
        let data = null;
        try {
          data = JSON.parse(msg.data);
        } catch (err) {
          console.error(`malformed SSE "${event}" payload`, err);
          return;
        }
        this.emit(event, data);
      });
    }
    // The contract's named `error` SSE event collides with EventSource's own
    // connection-error event type. Server-sent events arrive as MessageEvent
    // with string data; connection failures arrive as plain Event.
    source.addEventListener('error', (msg) => {
      if (msg instanceof MessageEvent && typeof msg.data === 'string') {
        let data = null;
        try {
          data = JSON.parse(msg.data);
        } catch (err) {
          console.error('malformed SSE "error" payload', err);
          return;
        }
        this.emit('error', data);
        return;
      }
      if (source === this.source) this.dispatch('error');
    });
  }

  enter_open() {
    this.retryDelayMs = 1000;
    this.abortSessionCheck();
    this.setStatus('Live', 'live');
  }

  // The check uses the existing session cookie and no bearer token. A 401
  // means the printed link is stale; anything else, including a timeout, may
  // retry. The timeout settles the check itself because a hung fetch may
  // never reject.
  enter_authenticating() {
    this.setStatus('Reconnecting…', 'reconnecting');
    const controller = new AbortController();
    this.authAbort = controller;
    const settle = (outcome) => {
      if (this.authAbort !== controller) return;
      this.abortSessionCheck();
      if (outcome === 'unauthorized') {
        this.dispatch('unauthorized');
      } else {
        this.dispatch(this.source?.readyState === EventSource.CLOSED ? 'exhausted' : 'recovered');
      }
    };
    this.authTimer = setTimeout(() => settle('failed'), SESSION_CHECK_TIMEOUT_MS);
    fetch(withBase('/api/overview/budget'), { credentials: 'same-origin', signal: controller.signal })
      .then((resp) => settle(resp.status === 401 ? 'unauthorized' : 'ok'))
      .catch(() => settle('failed'));
  }

  enter_reconnecting() {}

  enter_backoff() {
    this.setStatus('Disconnected — retrying…', 'down');
    this.retryTimer = setTimeout(() => {
      this.retryDelayMs = Math.min(this.retryDelayMs * 2, this.maxRetryDelayMs);
      this.dispatch('retry');
    }, this.retryDelayMs);
  }

  // A paused stream holds no connection and runs no session check or backoff.
  // Its status is empty and neutral: data-state "idle" has no style.
  enter_paused() {
    this.shutdown();
    this.source = null;
    this.setStatus('', 'idle');
  }

  enter_failed() {
    this.shutdown();
    this.source = null;
    this.setStatus('Sign-in expired. Open the fresh link printed in the terminal.', 'down');
  }

  enter_closed() {
    this.shutdown();
    this.setStatus('', 'down');
  }

  shutdown() {
    this.clearRelease();
    clearTimeout(this.retryTimer);
    this.retryTimer = null;
    this.abortSessionCheck();
    if (this.source) this.source.close();
  }

  abortSessionCheck() {
    clearTimeout(this.authTimer);
    this.authTimer = null;
    const abort = this.authAbort;
    this.authAbort = null;
    abort?.abort();
  }
}

// viewFor is the view a name in the address opens on this page.
function viewFor(name) {
  const known = Object.hasOwn(ROUTES, name) && (stackState.multi || !MULTI_STACK_ROUTES.has(name));
  return known ? name : DEFAULT_ROUTE;
}

// resolveRoute reads the address. Without tabs it is #/<view>. With tabs it is
// #/s/<stack>/<view>; an address with no stack or an unknown one goes to the
// first stack, and an unknown view goes to the default view.
function resolveRoute() {
  const parts = location.hash.replace(/^#\/?/, '').split('/');
  if (!stackState.multi) {
    return { stack: '', view: viewFor(parts[0]) };
  }
  let stackName = '';
  let viewName = parts[0];
  if (parts[0] === 's') {
    stackName = parts[1] ?? '';
    viewName = parts[2] ?? '';
  }
  const known = stackState.entries.some((entry) => entry.name === stackName);
  return {
    stack: known ? stackName : stackState.entries[0].name,
    view: viewFor(viewName),
  };
}

// Every route link in the header: the view strip and the two menus.
const HEADER_ROUTE_LINKS = '.app-header a[data-route]';

// A view reached only from another view keeps that view's link current.
const PARENT_ROUTES = { unpriced: 'overview' };

// updateNav is the one rule for the current link, in the view strip and the
// header menus alike. A route change closes the menus, puts a page behind one
// on that menu's button, and scrolls the strip to a current view link.
function updateNav(active) {
  let current = null;
  for (const link of document.querySelectorAll(HEADER_ROUTE_LINKS)) {
    if (link.dataset.route === active) {
      link.setAttribute('aria-current', 'page');
      current = link;
    } else {
      link.removeAttribute('aria-current');
    }
  }
  for (const menu of [reportsMenu, settingsMenu]) {
    menu?.close();
    menu?.showCurrent();
  }
  viewStrip?.show(current?.closest?.('.app-nav') ? current : null);
}

// createHeaderMenu wires the header disclosure whose element ids start with
// name, or returns null when the page has none.
function createHeaderMenu(name) {
  const container = document.getElementById(`${name}-menu`);
  const button = document.getElementById(`${name}-button`);
  const label = document.getElementById(`${name}-button-label`);
  const page = document.getElementById(`${name}-button-page`);
  const panel = document.getElementById(`${name}-links`);
  if (!container || !button || !label || !page || !panel) return null;
  return createDisclosure({ container, button, label, page, panel, doc: document });
}

const viewContainer = document.getElementById('view');
const statusNode = document.getElementById('connection-status');
const announcer = document.getElementById('view-announcer');
const stream = new OverviewStream('/api/overview/stream', statusNode);
const visibility = pageVisibility(document);
const reportsMenu = createHeaderMenu('reports');
const settingsMenu = createHeaderMenu('settings');
const viewNav = document.querySelector('.app-nav');
const viewStrip = viewNav ? createViewStrip(viewNav) : null;

const stackListeners = new Set();

// The stack list for a view that covers more than the active stack. The shell
// keeps the states current; onChange runs with true after each answer of the
// stack list endpoint and with false after a failure. The states are unknown
// until the first answer, so a view calls refresh when it mounts. activate starts a stack without selecting it.
const stacks = {
  active: () => stackState.active,
  entries: () => stackState.entries.map((entry) => ({ ...entry, notice: stackEntryNotice(entry) })),
  refresh: () => refreshStackList(),
  async activate(name) {
    applyStackStates([await postActivate(name)]);
    await refreshStackList();
  },
  onChange(fn) {
    stackListeners.add(fn);
    return () => stackListeners.delete(fn);
  },
};

let pendingResource = null;

const ctx = {
  api,
  stream,
  visibility,
  stacks,
  el,
  // resource, for Overview, is a URN whose detail opens with the view. It is
  // handed over in memory, so the address and history never carry it.
  navigate(name, { resource = null } = {}) {
    pendingResource = resource;
    location.hash = stackState.multi ? `#/s/${stackState.active}/${name}` : `#/${name}`;
  },
};

const stackTabs = document.getElementById('stack-tabs');
const stackNotice = document.getElementById('stack-notice');
// A warn marker carries the ⚠ prefix; a progress marker does not. Idle and
// ready have no marker: once loading clears, the stack is done.
const STACK_STATE_MARKERS = {
  loading: { text: 'loading', kind: 'progress' },
  locked: { text: 'locked', kind: 'warn' },
  failed: { text: 'failed', kind: 'warn' },
};
// Only the Overview view prompts for a passphrase and shows a load failure, so
// another view of a locked or failed stack points there instead of waiting.
const STACK_NOTICES = {
  locked: { text: 'needs a passphrase.', link: 'Open Overview to unlock it.' },
  failed: { text: 'failed to load.', link: 'Open Overview for details.' },
};
// Overview shows the prompt and the failure itself, and Compare reports the
// state of the two stacks it compares, which may not include the active one.
const VIEWS_WITHOUT_NOTICE = new Set(['overview', 'compare']);
const TAB_KEYS = new Set(['ArrowLeft', 'ArrowRight', 'Home', 'End']);
const tabNodes = new Map();
let currentView = DEFAULT_ROUTE;
let stackListVersion = 0;
// Only the selected stack's stream triggers a stack list refresh, so a stack
// still loading in the background is polled until its loading marker can clear.
export const STACK_POLL_MS = 2000;
let stackPollTimer = null;

// readStackList takes the stack names from the shell page. The server writes
// them into a meta tag, like the base prefix, only on the root page of a
// dashboard with two or more stacks, so the shell decides about tabs at boot
// without waiting on a request. Anything short of two valid names leaves the
// single-stack page, and a page served under /s/<name>/ never shows tabs.
// Every stack starts idle; the stack list endpoint supplies the live states.
function readStackList() {
  if (base()) return;
  const meta = document.querySelector('meta[name="finfocus-stacks"]');
  const names = typeof meta?.content === 'string' ? meta.content.split(',') : [];
  const list = [...new Set(names.filter((name) => STACK_NAME_PATTERN.test(name)))];
  if (list.length < 2) return;
  stackState.entries = list.map((name) => ({ name, state: 'idle' }));
  stackState.multi = true;
  stackState.active = list[0];
  stackState.held = openedFromOtherSite;
}

const tabId = (name) => `stack-tab-${name}`;

// The server marks a root page that a link on another site opened. Such a page
// ignores the route the link names and opens Overview, which only reads data
// the server already loaded; with several stacks it also starts none until the
// user picks a tab. A page under /s/<name>/ is never opened that way.
const openedFromOtherSite =
  !base() && document.querySelector('meta[name="finfocus-opened-from"]')?.content === 'other-site';
let otherSiteNote = openedFromOtherSite;
const stackHref = (name) => `#/s/${name}/${currentView}`;

// showTablist shows the tab bar and makes the view the tab panel. The selected
// tab is the one place the header names the active stack.
function showTablist() {
  stackTabs.setAttribute('role', 'tablist');
  stackTabs.setAttribute('aria-label', 'Stacks');
  stackTabs.hidden = false;
  viewContainer.setAttribute('role', 'tabpanel');
}

// stackTab builds one tab: a link holding the stack name and its state marker.
function stackTab(name, attrs) {
  const marker = el('span', { class: 'stack-tab-state' });
  const link = el('a', { ...attrs, class: 'stack-tab', role: 'tab', 'aria-controls': 'view' },
    el('span', { class: 'stack-tab-name', text: name }), marker);
  return { link, marker };
}

// buildStackChrome creates the tab bar once. The nodes persist so a refresh
// updates them in place and never drops keyboard focus.
function buildStackChrome() {
  showTablist();
  const links = stackState.entries.map((entry) => {
    const nodes = stackTab(entry.name, {
      id: tabId(entry.name),
      href: stackHref(entry.name),
      dataset: { stack: entry.name },
    });
    tabNodes.set(entry.name, nodes);
    return nodes.link;
  });
  stackTabs.replaceChildren(...links);
  stackTabs.addEventListener('keydown', onTabKey);
  stackTabs.addEventListener('click', onTabClick);
  for (const event of ['error', 'passphrase_required', 'snapshot', 'ready']) {
    stream.on(event, refreshStackList);
  }
  for (const link of document.querySelectorAll(HEADER_ROUTE_LINKS)) {
    if (MULTI_STACK_ROUTES.has(link.dataset.route)) link.hidden = false;
  }
}

// markTab shows a tab's state in text and in its accessible name, never by
// color alone. It writes only what changed, so a stack list refresh that
// repeats a state does not make a screen reader announce the tab again.
function markTab({ link, marker }, name, state) {
  const { text = '', kind = '' } = STACK_STATE_MARKERS[state] ?? {};
  if (marker.textContent !== text) marker.textContent = text;
  if ((marker.dataset.kind ?? '') !== kind) {
    if (kind) marker.dataset.kind = kind;
    else delete marker.dataset.kind;
  }
  const label = text ? `${name}, ${text}` : null;
  if (link.getAttribute('aria-label') === label) return;
  if (label) link.setAttribute('aria-label', label);
  else link.removeAttribute('aria-label');
}

// updateStackChrome reflects the active stack and each stack's state. State
// comes from the server.
function updateStackChrome() {
  if (!stackState.multi) return;
  viewContainer.setAttribute('aria-labelledby', tabId(stackState.active));
  for (const entry of stackState.entries) {
    const nodes = tabNodes.get(entry.name);
    const selected = entry.name === stackState.active;
    nodes.link.setAttribute('aria-selected', String(selected));
    nodes.link.setAttribute('tabindex', selected ? '0' : '-1');
    nodes.link.setAttribute('href', stackHref(entry.name));
    markTab(nodes, entry.name, entry.state);
  }
  for (const link of document.querySelectorAll(HEADER_ROUTE_LINKS)) {
    link.setAttribute('href', `#/s/${stackState.active}/${link.dataset.route}`);
  }
  updateStackNotice();
}

// A single-stack page has no stack list to read states from, so it follows
// its own session from the stream. name comes from the shell when the server
// named the Pulumi stack, which also shows the stack as a lone tab; otherwise
// (a plan file, a state file, Terraform) only the notice uses it. The state
// stays unknown, with no marker, until the stream's first event, so reloading
// a stack that is already ready never shows or announces loading.
const singleStack = { name: '', state: '', tab: null };
const SINGLE_TAB_ID = 'stack-tab-single';
// A display name: Pulumi stack names, optionally org/project-qualified. It is
// never used in an address or a request.
const DISPLAY_STACK_NAME_PATTERN = /^[A-Za-z0-9_.-]+(\/[A-Za-z0-9_.-]+){0,2}$/;

// readSingleStack takes the one stack's display name from the shell page. A
// multi-stack page or a page under /s/<name>/ never has one.
function readSingleStack() {
  if (stackState.multi || base()) return;
  const name = document.querySelector('meta[name="finfocus-stack"]')?.content;
  if (typeof name === 'string' && DISPLAY_STACK_NAME_PATTERN.test(name)) singleStack.name = name;
}

// buildSingleStackTab shows the one stack as a selected tab. It changes no
// address: the tab and the nav keep #/<view>, and nothing is activated.
function buildSingleStackTab() {
  showTablist();
  viewContainer.setAttribute('aria-labelledby', SINGLE_TAB_ID);
  singleStack.tab = stackTab(singleStack.name, {
    id: SINGLE_TAB_ID,
    'aria-selected': 'true',
    tabindex: '0',
    href: `#/${currentView}`,
  });
  stackTabs.replaceChildren(singleStack.tab.link);
}

// snapshotStackState repeats stackState in internal/webui/stacks.go, which a
// stack list reports: a pending prompt first, then ready (a failed preview
// leaves a loaded stack ready), then a final failure. Keep the two in step.
function snapshotStackState(data) {
  if (data?.passphraseRequired === true) return 'locked';
  if (data?.ready === true) return 'ready';
  if (data?.failed === true) return 'failed';
  return 'loading';
}

// watchSingleStack follows the session's state from the overview stream. A
// page without a named tab still learns the stack name here, for the notice.
function watchSingleStack() {
  const follow = (state, data) => {
    singleStack.state = state;
    if (!singleStack.tab && typeof data?.stack === 'string' && data.stack) singleStack.name = data.stack;
    updateSingleStack();
  };
  stream.on('passphrase_required', (data) => follow('locked', data));
  stream.on('snapshot', (data) => follow(snapshotStackState(data), data));
  stream.on('ready', (data) => follow('ready', data));
}

// updateSingleStack points the lone tab at the current view, marks its state,
// and refreshes the notice.
function updateSingleStack() {
  if (singleStack.tab) {
    singleStack.tab.link.setAttribute('href', `#/${currentView}`);
    markTab(singleStack.tab, singleStack.name, singleStack.state);
  }
  updateStackNotice();
}

// stackEntryNotice is what to say about a listed stack that needs its Overview,
// or null.
function stackEntryNotice({ name, state }) {
  const notice = STACK_NOTICES[state];
  return notice ? { key: `${name}:${state}`, name, href: `#/s/${name}/overview`, ...notice } : null;
}

// activeStackNotice is what the notice should say on the current view, or
// undefined.
function activeStackNotice() {
  if (VIEWS_WITHOUT_NOTICE.has(currentView)) return undefined;
  if (stackState.multi) {
    const entry = stackState.entries.find((item) => item.name === stackState.active);
    return entry && stackEntryNotice(entry);
  }
  const notice = STACK_NOTICES[singleStack.state];
  if (!notice) return undefined;
  const name = singleStack.name || 'The stack';
  return { key: `${name}:${singleStack.state}`, name, href: '#/overview', ...notice };
}

// updateStackNotice rewrites the notice only when what it says changes, so a
// screen reader does not announce it again on every stack list refresh.
function updateStackNotice() {
  if (!stackNotice) return;
  const notice = activeStackNotice();
  const key = notice ? notice.key : '';
  if (stackNotice.dataset.key === key) return;
  stackNotice.dataset.key = key;
  if (!notice) {
    stackNotice.hidden = true;
    stackNotice.replaceChildren();
    return;
  }
  stackNotice.replaceChildren(
    `${notice.name} ${notice.text} `,
    el('a', { href: notice.href, text: notice.link }),
  );
  stackNotice.hidden = false;
}

// applyStackStates copies the server's states onto the listed stacks.
function applyStackStates(fresh) {
  for (const entry of stackState.entries) {
    const next = fresh.find((item) => item?.name === entry.name);
    if (next && typeof next.state === 'string') entry.state = next.state;
  }
}

const postActivate = (name) => api.post(`/api/stacks/${encodeURIComponent(name)}/activate`, {}, { root: true });

// refreshStackList reads the stack states again. The error event arrives before
// passphrase_required, so refreshes can overlap; only the newest answer counts.
async function refreshStackList() {
  const version = ++stackListVersion;
  let ok = false;
  try {
    const data = await api.get('/api/stacks', { root: true });
    if (version !== stackListVersion) return;
    applyStackStates(Array.isArray(data?.stacks) ? data.stacks : []);
    updateStackChrome();
    ok = true;
  } catch (err) {
    console.error('stack list refresh failed', err);
  }
  if (version !== stackListVersion) return;
  pollLoadingStacks({ includeActive: !ok });
  for (const listener of stackListeners) listener(ok);
}

// pollLoadingStacks schedules one more refresh while a stack other than the
// selected one is loading, including after a failed refresh, so one dropped
// request cannot leave a finished stack marked loading. A failed refresh also
// retries for the selected stack, whose last stream event may have asked for
// it. At most one poll is pending at a time.
function pollLoadingStacks({ includeActive }) {
  if (stackPollTimer !== null) return;
  const loading = stackState.entries.some(
    (entry) => entry.state === 'loading' && (includeActive || entry.name !== stackState.active),
  );
  if (!loading) return;
  stackPollTimer = setTimeout(() => {
    stackPollTimer = null;
    refreshStackList();
  }, STACK_POLL_MS);
}

function onTabKey(event) {
  if (!TAB_KEYS.has(event.key) || event.altKey || event.ctrlKey || event.metaKey) return;
  const names = stackState.entries.map((entry) => entry.name);
  const tab = event.target?.closest?.('[role="tab"]') ?? event.target;
  const from = Math.max(names.indexOf(tab?.dataset?.stack), 0);
  const last = names.length - 1;
  let next = from;
  if (event.key === 'Home') next = 0;
  else if (event.key === 'End') next = last;
  else if (event.key === 'ArrowRight') next = from === last ? 0 : from + 1;
  else next = from === 0 ? last : from - 1;
  event.preventDefault();
  tabNodes.get(names[next]).link.focus();
  const hash = `#/s/${names[next]}/${currentView}`;
  if (!pickStack(hash)) location.hash = hash;
}

// onTabClick ends the wait for a pick when a tab is clicked. A tab link to the
// address already shown changes nothing, so the shell routes that pick itself.
function onTabClick(event) {
  if (event.button !== 0 || event.ctrlKey || event.metaKey || event.shiftKey || event.altKey) return;
  const tab = event.target?.closest?.('[role="tab"]') ?? event.target;
  if (tab?.getAttribute?.('role') !== 'tab') return;
  if (pickStack(tab.getAttribute('href'))) event.preventDefault();
}

// pickStack ends the wait for a tab pick on a page opened from another site.
// It reports true when it routed the pick itself, because the pick names the
// address already shown and no hashchange will follow.
function pickStack(hash) {
  if (!stackState.held) return false;
  stackState.held = false;
  if (location.hash !== hash) return false;
  renderRoute();
  return true;
}

// showStackPick is the view of a page opened from another site before a pick:
// the tabs with none selected and a line asking for one. Nothing is activated
// and no stream opens.
function showStackPick(focusGainsAtStart) {
  viewContainer.removeAttribute('aria-labelledby');
  stackState.entries.forEach((entry, index) => {
    const { link } = tabNodes.get(entry.name);
    link.setAttribute('aria-selected', 'false');
    link.setAttribute('tabindex', index === 0 ? '0' : '-1');
    link.setAttribute('href', stackHref(entry.name));
  });
  viewContainer.replaceChildren(
    el('section', { class: 'view-unavailable' },
      el('h2', { tabindex: '-1', text: 'Choose a stack' }),
      el('p', {
        text: 'This dashboard was opened from a link on another site, so no stack has started. Pick a stack above to load it.',
      }),
    ),
  );
  focusHeading(focusGainsAtStart);
}

// switchStack moves the shell to another stack: stop the old stream and drop
// what it learned, ask the server to start the stack, then start the new
// stream. It reports false when a newer navigation replaced it, in which case
// no stream is left running for this stack.
async function switchStack(name, version) {
  stream.reset();
  stackState.streaming = null;
  stackState.active = name;
  updateStackChrome();
  try {
    await postActivate(name);
  } catch (err) {
    console.error('activating stack "%s" failed', name, err);
  }
  if (version !== routeVersion) return false;
  stackState.streaming = name;
  stream.start();
  refreshStackList();
  return true;
}

let activeView = null;
let currentRoute = null;
let routeVersion = 0;
let focusGains = 0;
document.addEventListener('focusin', () => {
  focusGains += 1;
});

// A tab focuses itself before it changes the address, so that focus gain
// predates the route; checking the tablist keeps focus on the tab, as the
// WAI-ARIA tabs pattern expects, instead of pulling it into the view.
function stackTabHasFocus() {
  const active = document.activeElement;
  return Boolean(active) && [...tabNodes.values()].some(({ link }) => link === active);
}

function focusHeading(focusGainsAtStart) {
  if (focusGains !== focusGainsAtStart || stackTabHasFocus()) return;
  const heading = viewContainer.querySelector('h2');
  if (heading && !viewContainer.querySelector('dialog[open]')) {
    heading.setAttribute('tabindex', '-1');
    heading.focus();
  }
}

function focusRoute(focusGainsAtStart, mounted) {
  if (focusGains !== focusGainsAtStart || stackTabHasFocus()) return;
  if (viewContainer.querySelector('dialog[open]')) return;
  const target = mounted?.focusTarget?.() ?? null;
  if (target) {
    target.scrollIntoView?.({ block: 'center' });
    target.focus();
    return;
  }
  focusHeading(focusGainsAtStart);
}

// showViewError announces through the persistent #view-announcer region, which
// outlives the view swap, so the section itself carries no live-region role.
function showViewError(title, message, focusGainsAtStart) {
  announcer.textContent = `${title}. ${message}`;
  viewContainer.replaceChildren(
    el('section', { class: 'view-unavailable' },
      el('h2', { tabindex: '-1', text: title }),
      el('p', { text: message }),
    ),
  );
  focusHeading(focusGainsAtStart);
}

async function renderRoute() {
  const version = ++routeVersion;
  const focusGainsAtStart = focusGains;
  const route = resolveRoute();
  const name = route.view;
  const resource = name === 'overview' ? pendingResource : null;
  pendingResource = null;
  if (stackState.held) {
    // The address stays as the link wrote it until a tab is picked.
  } else if (stackState.multi) {
    const canonical = `#/s/${route.stack}/${name}`;
    if (location.hash !== canonical) history.replaceState(null, '', canonical);
  } else if (!location.hash) {
    history.replaceState(null, '', `#/${DEFAULT_ROUTE}`);
  }
  currentView = name;
  updateNav(PARENT_ROUTES[name] ?? name);
  if (!stackState.multi) updateSingleStack();
  announcer.textContent = '';

  const fromRoute = currentRoute;
  currentRoute = stackState.held ? null : { stack: route.stack, view: name };

  if (activeView && typeof activeView.unmount === 'function') {
    try {
      activeView.unmount();
    } catch (err) {
      console.error('view unmount failed', err);
    }
  }
  activeView = null;
  if (stackState.held) {
    showStackPick(focusGainsAtStart);
    return;
  }
  viewContainer.replaceChildren(
    el('p', { class: 'view-loading', role: 'status' }, 'Loading view…'),
  );

  if (stackState.multi) {
    if (route.stack === stackState.streaming) updateStackChrome();
    else if (!(await switchStack(route.stack, version))) return;
  }

  let mod;
  try {
    mod = await ROUTES[name]();
  } catch (err) {
    if (version !== routeVersion) return;
    console.error('failed to load view', name, err);
    showViewError(
      'View unavailable',
      `The "${name}" view could not be loaded. It may not be built yet.`,
      focusGainsAtStart,
    );
    return;
  }

  if (version !== routeVersion) return;

  // Each mount owns its container, including while an asynchronous mount is
  // pending. A late mount can only mutate its now-detached previous route.
  const routeContainer = el('div', { class: 'route-view' });
  if (otherSiteNote) {
    otherSiteNote = false;
    viewContainer.replaceChildren(
      el('p', { class: 'view-note', text: 'This dashboard was opened from a link on another site, so it opened on Overview.' }),
      routeContainer,
    );
  } else {
    viewContainer.replaceChildren(routeContainer);
  }
  try {
    const returnTo =
      fromRoute?.view === 'unpriced' && fromRoute.stack === route.stack && name === 'overview'
        ? 'unpriced'
        : null;
    const routeCtx = returnTo || resource ? { ...ctx, returnTo, resource } : ctx;
    const mounted = (await mod.mount(routeContainer, routeCtx)) ?? null;
    if (version !== routeVersion) {
      mounted?.unmount?.();
      return;
    }
    activeView = mounted;
  } catch (err) {
    if (version !== routeVersion) return;
    console.error('view failed to mount', name, err);
    showViewError('View failed to load', err instanceof Error ? err.message : String(err), focusGainsAtStart);
    return;
  }

  focusRoute(focusGainsAtStart, activeView);
}

readStackList();
readSingleStack();
if (stackState.multi) buildStackChrome();
else {
  if (singleStack.name) buildSingleStackTab();
  watchSingleStack();
}
window.addEventListener('hashchange', renderRoute);
document.querySelector('.skip-link')?.addEventListener('click', (event) => {
  event.preventDefault();
  document.getElementById('main')?.focus();
});
if (visibility.hidden()) stream.hide();
visibility.onChange(() => (visibility.hidden() ? stream.hide() : stream.show()));
if (!stackState.multi) stream.start();
if (openedFromOtherSite) history.replaceState(null, '', `#/${DEFAULT_ROUTE}`);
renderRoute();
ROUTES.logs()
  .then((mod) => mod.probeLogs(api, document.querySelector('#settings-links a[data-route="logs"]')))
  .then((shown) => {
    if (shown) settingsMenu?.showCurrent();
  })
  .catch((err) => console.error('logs probe failed', err));
