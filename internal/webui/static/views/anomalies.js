import { el } from '../app.js';

// Every amount, percentage, period, method, and scope shown here is display
// text from the server (internal/viewmodel). This view only fetches the list
// and renders it.
const ABSENT = '—';
const shown = text => text || ABSENT;
const AMOUNT_COLUMNS = [
  ['Period', '', item => shown(item.display?.period)],
  ['Baseline', 'col-num', item => item.display?.baseline], ['Observed', 'col-num', item => item.display?.observed],
  ['Deviation', 'col-num', item => item.display?.deviation], ['Drift %', 'col-num', item => item.display?.drift],
  ['Currency', '', item => shown(item.currency)],
];
const METHOD_COLUMN = ['Method', '', item => item.display?.method];
// The method column follows Type only when the server sets showMethod: a
// list without vendor anomalies keeps the columns it always had.
const stackColumns = showMethod => [
  ['Resource', 'col-resource', item => item.resource], ['Type', '', item => item.type],
  ...(showMethod ? [METHOD_COLUMN] : []), ...AMOUNT_COLUMNS,
];
const OUTSIDE_COLUMNS = [
  ['Scope', 'col-resource', item => shown(item.display?.scope)], ['Source', '', item => shown(item.source)],
  ...AMOUNT_COLUMNS,
];

const headerRow = columns => el('tr', {}, ...columns.map(([text, cls]) =>
  el('th', { scope: 'col', class: cls === 'col-num' ? cls : '', text })));
const bodyRow = columns => item => el('tr', {}, ...columns.map(([, cls, value]) => el('td', { class: cls, text: value(item) })));

export function mount(container, { api, stream }) {
  let alive = true, version = 0, queryAbort;
  const heading = el('h2', { tabindex: '-1', text: 'Anomalies' });
  const intro = el('p', { class: 'anomalies-intro', text: 'Resources whose month-to-date run-rate has diverged from the projected month, and the anomalies plugins report.' });
  const error = el('p', { class: 'error-banner', role: 'alert' }); error.hidden = true;
  const status = el('p', { role: 'status', text: 'Loading anomalies…' });
  const head = el('thead', {}, headerRow(stackColumns(false)));
  const body = el('tbody');
  const table = el('table', { class: 'overview-table anomalies-table' },
    el('caption', { text: 'Cost anomalies' }), head, body);
  const wrap = el('div', { class: 'table-wrap', tabindex: '0', 'aria-label': 'Scrollable anomalies' }, table); wrap.hidden = true;
  const outsideWrap = el('div', { class: 'table-wrap', tabindex: '0', 'aria-label': 'Scrollable vendor anomalies outside this stack' }); outsideWrap.hidden = true;
  container.append(heading, intro, error, status, wrap, outsideWrap);

  function renderOutside(items) {
    outsideWrap.hidden = items.length === 0;
    outsideWrap.replaceChildren(...(items.length === 0 ? [] : [el('table', { class: 'overview-table anomalies-table' },
      el('caption', { text: 'Vendor anomalies outside this stack' }),
      el('thead', {}, headerRow(OUTSIDE_COLUMNS)),
      el('tbody', {}, ...items.map(bodyRow(OUTSIDE_COLUMNS))))]));
  }

  function render(result) {
    error.hidden = true;
    const columns = stackColumns(result.showMethod === true);
    head.replaceChildren(headerRow(columns));
    body.replaceChildren(...result.anomalies.map(bodyRow(columns)));
    wrap.hidden = result.anomalies.length === 0;
    renderOutside(result.outsideStack ?? []);
    status.textContent = result.status
      ?? (result.anomalies.length ? result.summary : `No anomalies found (${result.summary}).`);
  }

  function showFailure(err) {
    body.replaceChildren(); wrap.hidden = true; renderOutside([]);
    if (err.status === 503) { error.hidden = true; status.textContent = 'Waiting for stack data…'; return; }
    error.textContent = err.message; error.hidden = false;
    status.textContent = 'Unable to load anomalies.';
  }

  async function query() {
    queryAbort?.abort(); queryAbort = new AbortController(); const current = ++version;
    table.setAttribute('aria-busy', 'true');
    try {
      const result = await api.get('/api/overview/anomalies', { signal: queryAbort.signal });
      if (alive && current === version) render(result);
    } catch (err) {
      if (alive && current === version && err.name !== 'AbortError') showFailure(err);
    } finally { if (alive && current === version) table.setAttribute('aria-busy', 'false'); }
  }

  const unsubs = [stream.on('ready', query), stream.on('snapshot', snapshot => { if (snapshot.ready) query(); })];
  query();
  return { unmount() { alive = false; version += 1; queryAbort?.abort(); for (const off of unsubs) off(); } };
}
