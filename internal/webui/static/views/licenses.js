// Licenses view: the stack's included licenses from the Overview query. The
// server groups the resources and builds the price text. An omitted
// availability is unknown and is left out; zero is a value.

import { el } from '../app.js';
import { identifierNodes } from '../text-breaks.js';

const SAVINGS_NOTE = 'License savings assume that you bring your own license, and the Overview totals leave them out. '
  + 'Check eligibility with your license provider.';

function licenseName({ publisher, product, edition }) {
  return [publisher || 'Unknown publisher', product || 'Unknown product', edition].filter(Boolean).join(' / ');
}

function dataTable({ caption, label, columns, rows, className = '', wrapClass = '' }) {
  return el('div', { class: `table-wrap ${wrapClass}`.trim(), tabindex: '0', role: 'region', 'aria-label': label },
    el('table', { class: `overview-table ${className}`.trim() },
      el('caption', { text: caption }),
      el('thead', {}, el('tr', {}, columns.map(({ text, numeric }) => el('th', { scope: 'col', class: numeric ? 'col-num' : undefined, text })))),
      el('tbody', {}, rows)));
}

export function mount(container, { api, stream, navigate }) {
  let alive = true;
  let version = 0;
  let queryAbort;
  let shown = '';

  const heading = el('h2', { tabindex: '-1', text: 'Licenses' });
  const intro = el('p', { class: 'view-note', text: 'Licenses that your resource prices already include, for the whole stack.' });
  const error = el('p', { class: 'error-banner', role: 'alert' });
  error.hidden = true;
  const status = el('p', { role: 'status', text: 'Waiting for stack data…' });
  const list = el('div');
  const note = el('p', { class: 'view-note', text: SAVINGS_NOTE });
  note.hidden = true;
  container.append(heading, intro, error, status, note, list);

  function availabilityTable(name, available) {
    return dataTable({
      caption: 'Available units',
      label: `Available units for ${name}`,
      className: 'license-availability',
      wrapClass: 'license-availability-wrap',
      columns: [{ text: 'Source' }, { text: 'Metric' }, { text: 'Units', numeric: true }],
      rows: available.map(({ source, metric, units }) => el('tr', {},
        el('td', { text: source }), el('td', { text: metric }), el('td', { class: 'col-num', text: String(units) }))),
    });
  }

  function resourceTable(name, resources, rowsByUrn) {
    return dataTable({
      caption: 'Resources',
      label: `Resources that include ${name}`,
      className: 'stacked-table',
      columns: [{ text: 'Resource' }, { text: 'Type' }, { text: 'License price' }],
      rows: resources.map(({ urn, display }) => {
        const row = rowsByUrn.get(urn);
        return el('tr', {},
          el('td', { class: 'col-resource', dataset: { label: 'Resource' } },
            el('button', { type: 'button', class: 'resource-link', title: urn, dataset: { urn }, onclick: () => navigate('overview', { resource: urn }) },
              identifierNodes(row?.displayName || urn))),
          el('td', { dataset: { label: 'Type' } }, identifierNodes(row?.type ?? '')),
          el('td', { class: 'license-price', dataset: { label: 'License price' }, text: display || 'Not reported' }));
      }),
    });
  }

  function groupSection(group, rowsByUrn, index) {
    const name = licenseName(group);
    const available = group.available ?? [];
    const id = `license-${index}`;
    return el('section', { class: 'license-group', 'aria-labelledby': id },
      el('h3', { id, text: name }),
      available.length > 0 ? availabilityTable(name, available) : null,
      resourceTable(name, group.resources, rowsByUrn));
  }

  // A resource can be listed twice while its replaced copy awaits deletion, so
  // a control is known by its URN or table label and its place among the same.
  function matching({ selector, key }) {
    return [...list.querySelectorAll(selector)].filter((node) => (node.dataset.urn ?? node.getAttribute('aria-label')) === key);
  }

  function heldFocus() {
    const node = document.activeElement;
    if (!list.contains(node)) return null;
    const held = node.dataset.urn === undefined
      ? { selector: '.table-wrap', key: node.getAttribute('aria-label') }
      : { selector: '.resource-link', key: node.dataset.urn };
    return { ...held, index: matching(held).indexOf(node) };
  }

  function restoreFocus(held) {
    if (!held) return;
    const nodes = matching(held);
    (nodes[held.index] ?? nodes.at(-1) ?? heading).focus();
  }

  // render keeps the page as it is when a refresh changes nothing, and puts
  // focus back on the same resource or table when it does.
  function render(groups) {
    const rowsByUrn = new Map((stream.snapshot?.rows ?? []).map((row) => [row.urn, row]));
    const next = JSON.stringify(groups.map((group) => [group, group.resources.map(({ urn }) => {
      const row = rowsByUrn.get(urn);
      return [row?.displayName, row?.type];
    })]));
    if (next === shown) return;
    shown = next;
    const held = heldFocus();
    list.replaceChildren(...groups.map((group, index) => groupSection(group, rowsByUrn, index)));
    note.hidden = !groups.some(({ resources }) => resources.some(({ monthlySavings }) => monthlySavings !== undefined));
    status.textContent = groups.length === 0
      ? 'No resource price in this stack includes a license.'
      : `${groups.length} included ${groups.length === 1 ? 'license' : 'licenses'}`;
    restoreFocus(held);
  }

  async function query() {
    queryAbort?.abort();
    queryAbort = new AbortController();
    version += 1;
    const current = version;
    try {
      const result = await api.post('/api/overview/query', {}, { signal: queryAbort.signal });
      if (!alive || current !== version) return;
      error.hidden = true;
      render(result.licenses ?? []);
    } catch (err) {
      if (!alive || current !== version || err.name === 'AbortError') return;
      if (list.contains(document.activeElement)) heading.focus();
      list.replaceChildren();
      shown = '';
      note.hidden = true;
      error.textContent = err.message;
      error.hidden = false;
      status.textContent = 'Unable to load licenses.';
    }
  }

  const unsubs = [
    stream.on('ready', query),
    stream.on('snapshot', (snapshot) => { if (snapshot.ready) query(); }),
    stream.on('preview', (preview) => { if (Array.isArray(preview?.rows)) query(); }),
  ];
  if (stream.snapshot?.ready) query();
  return {
    unmount() {
      alive = false;
      queryAbort?.abort();
      for (const off of unsubs) off();
    },
  };
}
