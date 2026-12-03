import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';

async function loadHeaderNav() {
  const context = vm.createContext({});
  const mod = new vm.SourceTextModule(
    await readFile(new URL('../static/header-nav.js', import.meta.url), 'utf8'),
    { context },
  );
  await mod.link(() => {
    throw new Error('header-nav.js must not import anything');
  });
  await mod.evaluate();
  return mod.namespace;
}

class Node {
  constructor(doc, tag, text = '') {
    this.doc = doc;
    this.tag = tag;
    this.textContent = text;
    this.hidden = false;
    this.attrs = new Map();
    this.dataset = {};
    this.children = [];
    this.parent = null;
    this.listeners = new Map();
  }

  append(...kids) {
    for (const kid of kids) {
      kid.parent = this;
      this.children.push(kid);
    }
    return this;
  }

  setAttribute(key, value) {
    this.attrs.set(key, String(value));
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
    this.doc.activeElement = this;
  }

  contains(node) {
    for (let at = node; at; at = at.parent) if (at === this) return true;
    return false;
  }

  closest(selector) {
    for (let at = this; at; at = at.parent) if (at.tag === selector) return at;
    return null;
  }

  querySelector(selector) {
    if (selector !== 'a[aria-current="page"]:not([hidden])') throw new Error(`unexpected selector ${selector}`);
    return this.children.find((kid) => kid.tag === 'a' && kid.getAttribute('aria-current') === 'page' && !kid.hidden) ?? null;
  }

  // dispatch delivers an event to this node and its ancestors, like bubbling.
  dispatch(name, props = {}) {
    const event = {
      target: this,
      defaultPrevented: false,
      stopped: false,
      preventDefault() {
        this.defaultPrevented = true;
      },
      stopPropagation() {
        this.stopped = true;
      },
      ...props,
    };
    for (let at = this; at && !event.stopped; at = at.parent) at.listeners.get(name)?.(event);
    if (!event.stopped) this.doc.listeners.get(name)?.(event);
    return event;
  }
}

async function setup() {
  const { createDisclosure } = await loadHeaderNav();
  const doc = { activeElement: null, listeners: new Map() };
  doc.addEventListener = (name, fn) => doc.listeners.set(name, fn);
  const node = (tag, text) => new Node(doc, tag, text);
  const page = node('body');
  const outside = node('a', 'Overview');
  const label = node('span', 'Settings');
  const pageName = node('span');
  const button = node('button').append(label, pageName);
  button.setAttribute('aria-expanded', 'false');
  const links = Object.fromEntries(['Plugins', 'Config', 'Logs'].map((name) => [name, node('a', name)]));
  links.Logs.hidden = true;
  const panel = node('div').append(...Object.values(links));
  panel.hidden = true;
  const container = node('nav').append(button, panel);
  page.append(outside, container);
  const menu = createDisclosure({ container, button, label, page: pageName, panel, doc });
  return { doc, menu, button, label, pageName, panel, links, outside };
}

test('the button opens and closes the panel and reports it in aria-expanded', async () => {
  const t = await setup();
  t.button.dispatch('click');
  assert.equal(t.button.getAttribute('aria-expanded'), 'true');
  assert.equal(t.panel.hidden, false);
  assert.equal(t.menu.isOpen(), true);
  t.button.dispatch('click');
  assert.equal(t.button.getAttribute('aria-expanded'), 'false');
  assert.equal(t.panel.hidden, true);
});

test('opening the panel focuses the button so Escape reaches it', async () => {
  // Safari does not focus a clicked button: focus would stay on the page.
  const t = await setup();
  t.outside.focus();
  t.button.dispatch('click');
  assert.equal(t.doc.activeElement, t.button);
  t.doc.activeElement.dispatch('keydown', { key: 'Escape' });
  assert.equal(t.panel.hidden, true);
});

test('Escape closes the panel and returns focus to the button', async () => {
  const t = await setup();
  t.button.dispatch('click');
  t.links.Config.focus();
  const event = t.links.Config.dispatch('keydown', { key: 'Escape' });
  assert.equal(t.panel.hidden, true);
  assert.equal(t.doc.activeElement, t.button);
  assert.equal(event.defaultPrevented, true);
});

test('Escape with the panel closed is left to the page', async () => {
  const t = await setup();
  let pageSaw = 0;
  t.doc.addEventListener('keydown', () => {
    pageSaw += 1;
  });
  const event = t.button.dispatch('keydown', { key: 'Escape' });
  assert.equal(event.defaultPrevented, false);
  assert.equal(pageSaw, 1);
});

test('an Escape that closes the panel does not reach the page', async () => {
  // Overview closes its resource detail on any document Escape.
  const t = await setup();
  let pageSaw = 0;
  t.doc.addEventListener('keydown', () => {
    pageSaw += 1;
  });
  t.button.dispatch('click');
  t.links.Plugins.focus();
  t.links.Plugins.dispatch('keydown', { key: 'Escape' });
  assert.equal(t.panel.hidden, true);
  assert.equal(pageSaw, 0);
});

test('tabbing out closes the panel, tabbing within it does not', async () => {
  const t = await setup();
  t.button.dispatch('click');
  t.button.dispatch('focusout', { relatedTarget: t.links.Plugins });
  assert.equal(t.panel.hidden, false, 'button to first link stays open');
  t.links.Plugins.dispatch('focusout', { relatedTarget: t.button });
  assert.equal(t.panel.hidden, false, 'Shift+Tab back to the button stays open');
  t.outside.focus();
  t.links.Config.dispatch('focusout', { relatedTarget: t.outside });
  assert.equal(t.panel.hidden, true);
  assert.equal(t.doc.activeElement, t.outside, 'tabbing out leaves focus where it went');
});

test('a focus loss with no new target does not close the panel', async () => {
  // Safari does not focus a clicked link, so the button blurs to nothing
  // before the link's click lands; closing then would swallow the click.
  const t = await setup();
  t.button.dispatch('click');
  t.button.dispatch('focusout', { relatedTarget: null });
  assert.equal(t.panel.hidden, false);
});

test('a click outside closes the panel, a click inside does not', async () => {
  const t = await setup();
  t.button.dispatch('click');
  t.panel.dispatch('click');
  assert.equal(t.panel.hidden, false);
  t.outside.dispatch('click');
  assert.equal(t.panel.hidden, true);
});

test('choosing a link closes the panel without moving focus to the button', async () => {
  const t = await setup();
  t.button.dispatch('click');
  t.links.Config.focus();
  t.links.Config.dispatch('click');
  assert.equal(t.panel.hidden, true);
  assert.equal(t.doc.activeElement, t.links.Config);
});

test('choosing the current page returns focus to the button', async () => {
  // No route change follows, so nothing else would move focus off the
  // link the closing panel hides.
  const t = await setup();
  t.links.Config.setAttribute('aria-current', 'page');
  t.button.dispatch('click');
  t.links.Config.focus();
  t.links.Config.dispatch('click');
  assert.equal(t.panel.hidden, true);
  assert.equal(t.doc.activeElement, t.button);
});

// buttonName is what the button shows on a wide screen and what it is called.
const buttonName = (t) => ({
  text: t.label.textContent + t.pageName.textContent,
  ariaLabel: t.button.getAttribute('aria-label'),
});

test('showCurrent names a current settings page on the button', async () => {
  const t = await setup();
  t.links.Config.setAttribute('aria-current', 'page');
  t.menu.showCurrent();
  // Phones hide the page suffix, so aria-label carries the full name.
  assert.deepEqual(buttonName(t), { text: 'Settings: Config', ariaLabel: 'Settings: Config' });
  assert.equal(t.label.textContent, 'Settings', 'the name a phone shows stays plain');
  assert.equal('active' in t.button.dataset, true);

  t.links.Config.removeAttribute('aria-current');
  t.menu.showCurrent();
  assert.deepEqual(buttonName(t), { text: 'Settings', ariaLabel: null });
  assert.equal('active' in t.button.dataset, false);
});

test('a hidden current link leaves the button plain', async () => {
  // #/logs with web logs off: the route works, but the panel has no entry.
  const t = await setup();
  t.links.Logs.setAttribute('aria-current', 'page');
  t.menu.showCurrent();
  assert.deepEqual(buttonName(t), { text: 'Settings', ariaLabel: null });
  t.links.Logs.hidden = false;
  t.menu.showCurrent();
  assert.deepEqual(buttonName(t), { text: 'Settings: Logs', ariaLabel: 'Settings: Logs' });
});

function box(left, right) {
  return { getBoundingClientRect: () => ({ left, right }) };
}

test('revealInStrip scrolls only as far as the link needs', async () => {
  const { revealInStrip } = await loadHeaderNav();
  const strip = { scrollLeft: 100, ...box(0, 300) };
  revealInStrip(strip, box(320, 400));
  assert.equal(strip.scrollLeft, 200, 'a link past the right edge');
  revealInStrip(strip, box(-50, 20));
  assert.equal(strip.scrollLeft, 150, 'a link past the left edge');
  revealInStrip(strip, box(10, 90));
  assert.equal(strip.scrollLeft, 150, 'a visible link changes nothing');
  revealInStrip({ scrollLeft: 7 }, {});
});

test('the view strip reveals in the next frame and again when it resizes', async () => {
  const { createViewStrip } = await loadHeaderNav();
  const frames = [];
  let resized = null;
  class Observer {
    constructor(fn) {
      resized = fn;
    }

    observe() {}
  }
  const strip = { scrollLeft: 0, ...box(0, 300) };
  let link = box(320, 400);
  const view = createViewStrip(strip, { Observer, nextFrame: (fn) => frames.push(fn) });
  view.show({ getBoundingClientRect: () => link.getBoundingClientRect() });
  assert.equal(strip.scrollLeft, 0, 'nothing is measured before the frame');
  frames.shift()();
  assert.equal(strip.scrollLeft, 100);

  link = box(300, 380);
  resized();
  assert.equal(strip.scrollLeft, 180, 'a narrower strip reveals the link again');

  view.show(null);
  link = box(500, 600);
  frames.shift()();
  resized();
  assert.equal(strip.scrollLeft, 180, 'a settings page leaves the strip alone');
});
