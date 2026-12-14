import test from 'node:test';
import assert from 'node:assert/strict';
import { readFile } from 'node:fs/promises';
import vm from 'node:vm';

class Node {
  constructor(tag, doc) { this.tagName = tag; this.doc = doc; this.children = []; this.listeners = new Map(); this.attrs = {}; this.dataset = {}; this.hidden = false; this.value = ''; }
  append(...children) { for (const child of children) { if (typeof child !== 'string') child.parent = this; this.children.push(child); } }
  replaceChildren(...children) { this.children = []; this.append(...children); }
  set textContent(text) { this.text = String(text); this.children = []; }
  get textContent() { return (this.text ?? '') + this.children.map(c => typeof c === 'string' ? c : c.textContent).join(''); }
  setAttribute(k, v) { this.attrs[k] = String(v); if (k === 'id') this.id = v; if (k === 'class') this.className = v; }
  addEventListener(k, fn) { this.listeners.set(k, fn); }
  querySelector(selector) { return this.querySelectorAll(selector)[0]; }
  querySelectorAll(selector) {
    const match = n => selector[0] === '#' ? n.id === selector.slice(1) : selector[0] === '.' ? n.className?.split(' ').includes(selector.slice(1)) : n.tagName === selector;
    return this.children.filter(c => typeof c !== 'string').flatMap(c => [...(match(c) ? [c] : []), ...c.querySelectorAll(selector)]);
  }
}
const flush = () => new Promise(resolve => setImmediate(resolve));
const viewURL = new URL('../static/views/unpriced.js', import.meta.url);

async function setup() {
  const document = new Node('document'); document.doc = document; document.createElement = tag => new Node(tag, document);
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
  const mod = new vm.SourceTextModule(await readFile(viewURL, 'utf8'), { context });
  await mod.link(() => app); await mod.evaluate();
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
  return { container, calls, mounted, stream };
}

const page = {
  summary: '1 resource has no projected price.',
  resources: [{ urn: 'urn:a', name: '<b>web</b>', type: 'aws:a:A', reasons: ['Declined by aws-public: no a'] }],
};

test('lists the server reasons as text and waits while the stack loads', async () => {
  const { container, calls, stream, mounted } = await setup();
  assert.equal(calls[0].path, '/api/overview/unpriced');
  calls[0].reject(Object.assign(new Error('overview data is loading'), { status: 503 })); await flush();
  assert.match(container.textContent, /Waiting for stack data/);

  stream.emit('ready', {});
  calls.at(-1).resolve(page); await flush();
  assert.deepEqual(container.querySelectorAll('td').map((c) => c.textContent),
    ['<b>web</b>', 'aws:a:A', 'Declined by aws-public: no a']);
  assert.equal(container.querySelector('b'), undefined);
  assert.equal(container.querySelector('a').attrs.href, '#/overview');

  mounted.unmount();
  assert.equal(stream.count('ready'), 0);
});
