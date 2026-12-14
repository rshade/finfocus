import { el } from '../app.js';

// Reasons and the summary are display text from the server. This view only
// fetches the list and renders it.
export function mount(container, { api, stream }) {
  let alive = true, version = 0, queryAbort;
  const hash = globalThis.location?.hash ?? '';
  const overview = hash.startsWith('#/s/') ? hash.replace(/[^/]*$/, 'overview') : '#/overview';
  const heading = el('h2', { tabindex: '-1', text: 'Unpriced resources' });
  const back = el('p', { class: 'unpriced-back' }, el('a', { href: overview, text: 'Back to Overview' }));
  const error = el('p', { class: 'error-banner', role: 'alert' }); error.hidden = true;
  const status = el('p', { role: 'status', text: 'Loading unpriced resources…' });
  const body = el('tbody');
  const table = el('table', { class: 'overview-table unpriced-table' },
    el('caption', { text: 'Resources without a projected price' }),
    el('thead', {}, el('tr', {}, ...['Resource', 'Type', 'Reason'].map((text) => el('th', { scope: 'col', text })))), body);
  const wrap = el('div', { class: 'table-wrap', tabindex: '0', 'aria-label': 'Scrollable unpriced resources' }, table); wrap.hidden = true;
  container.append(heading, back, error, status, wrap);

  function row(item) {
    return el('tr', {},
      el('td', { class: 'col-resource', title: item.urn, dataset: { label: 'Resource' }, text: item.name }),
      el('td', { dataset: { label: 'Type' }, text: item.type }),
      el('td', { dataset: { label: 'Reason' } }, ...item.reasons.map((reason) => el('div', { text: reason }))));
  }

  async function query() {
    queryAbort?.abort(); queryAbort = new AbortController(); const current = ++version;
    try {
      const result = await api.get('/api/overview/unpriced', { signal: queryAbort.signal });
      if (!alive || current !== version) return;
      error.hidden = true;
      body.replaceChildren(...result.resources.map(row));
      wrap.hidden = result.resources.length === 0;
      status.textContent = result.summary;
    } catch (err) {
      if (!alive || current !== version || err.name === 'AbortError') return;
      body.replaceChildren(); wrap.hidden = true;
      if (err.status === 503) { error.hidden = true; status.textContent = 'Waiting for stack data…'; return; }
      error.textContent = err.message; error.hidden = false;
      status.textContent = 'Unable to load unpriced resources.';
    }
  }

  const unsubs = [stream.on('ready', query), stream.on('snapshot', (snapshot) => { if (snapshot.ready) query(); })];
  query();
  return { unmount() { alive = false; version += 1; queryAbort?.abort(); for (const off of unsubs) off(); } };
}
