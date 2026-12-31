import { el } from './app.js';
import { identifierNodes } from './text-breaks.js';

// The "Cost blame" section of the Cost and Anomalies detail dialogs. Every
// amount, share, classification, and change shown here is display text from
// the server (viewmodel.PopulateBlameDisplay).

const LOADING = 'Loading cost blame…';
const LOAD_FAILED = 'Cost blame could not be loaded.';
const UNAVAILABLE = 'Cost blame is unavailable.';
const NO_INFLECTIONS = 'No spend inflections detected.';
const COLUMNS = ['Date', 'Change', 'Classification', 'Update', 'What changed', 'Declared at', 'Candidate updates'];

// lines puts each value on its own line, wrapping long names.
function lines(values) {
  return values.filter(Boolean).map((value) => el('div', {}, ...identifierNodes(value)));
}

// amounts keeps each value whole: a <wbr> breaks a line even under nowrap.
function amounts(values) {
  return values.filter(Boolean).map((text) => el('div', { text }));
}

function causeRow(date, cause) {
  const display = cause.display ?? {};
  const locations = new Set([display.location, ...(cause.indirectDrivers ?? []).map((driver) => driver.location?.display)]);
  const classification = display.share ? `${display.classification} (${display.share})` : display.classification;
  return el('tr', {},
    el('td', { class: 'col-date', text: date ?? '' }),
    el('td', { class: 'col-num' }, ...amounts([display.dailyDelta, display.monthlyDelta])),
    el('td', {}, ...lines([classification, cause.provenance === 'estimated' ? `[${display.provenance}]` : ''])),
    el('td', { text: display.update ?? '' }),
    el('td', {}, ...lines([display.change, ...(display.drivers ?? []), display.unattributedReason])),
    el('td', {}, ...lines([...locations])),
    el('td', {}, ...(cause.candidateUpdates ?? []).map((update) => el('div', { text: update.display ?? '' }))));
}

function blameTable(inflections) {
  return el('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-label': 'Scrollable cost blame' },
    el('table', { class: 'detail-table blame-table' },
      el('caption', { text: 'Spend changes and their causes' }),
      el('thead', {}, el('tr', {}, ...COLUMNS.map((text) => el('th', { scope: 'col', text })))),
      el('tbody', {}, ...inflections.flatMap((inflection) =>
        (inflection.causes ?? []).map((cause) => causeRow(inflection.date, cause))))));
}

function blamePath(id, { from, to, minDelta }) {
  let path = `/api/cost/blame?urn=${encodeURIComponent(id)}&direction=all`;
  for (const [key, value] of Object.entries({ from, to, minDelta })) {
    if (value !== undefined) path += `&${key}=${encodeURIComponent(value)}`;
  }
  return path;
}

// appendResourceBlame adds the section and loads it. current says whether a
// late response still belongs to the open dialog.
export function appendResourceBlame(container, { get, id, signal, current, loading = LOADING, ...extras }) {
  const alert = el('p', { class: 'error-banner', role: 'alert' });
  alert.hidden = true;
  const status = el('p', { role: 'status', text: loading });
  const section = el('section', { 'aria-labelledby': 'cost-blame-title' },
    el('h4', { id: 'cost-blame-title', text: 'Cost blame' }), alert, status);
  container.append(section);
  get(blamePath(id, extras), { signal }).then((body) => {
    if (!current()) return;
    const inflections = body?.inflections ?? [];
    status.textContent = body?.display?.status ?? (inflections.length ? '' : NO_INFLECTIONS);
    if (inflections.length) section.append(blameTable(inflections));
    const notes = body?.availability?.notes ?? [];
    if (notes.length) section.append(el('ul', { 'aria-label': 'Cost blame notes' }, ...notes.map((text) => el('li', { text }))));
  }).catch((err) => {
    if (err?.name === 'AbortError' || !current()) return;
    alert.hidden = false;
    alert.textContent = err?.message || UNAVAILABLE;
    status.textContent = LOAD_FAILED;
  });
  return section;
}
