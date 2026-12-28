import { el } from '../app.js';
import { spotBadge } from '../spot.js';
import { identifierNodes, propertyNameNodes } from '../text-breaks.js';

// Cost values, deltas and pricing labels are computed and formatted by Go.
export function mount(container, { api, stream }) {
  let alive = true, generation = 0, requestAbort, resourceAbort, resourceGeneration = 0, calculationPending = false;
  let sourceVersions = new Map(), lastDisplay;
  const heading = el('h2', { tabindex: '-1', text: 'What-If Cost Analysis' });
  const resource = el('select', { id: 'estimate-resource' });
  const mode = el('select', { id: 'estimate-mode' });
  const showAll = el('input', { id: 'estimate-show-all', type: 'checkbox' });
  const showAdvanced = el('input', { id: 'estimate-show-advanced', type: 'checkbox' });
  const error = el('p', { id: 'estimate-calculation-error', class: 'error-banner', role: 'alert' }); error.hidden = true;
  const resourceError = el('p', { id: 'estimate-resource-error', class: 'error-banner', role: 'alert' }); resourceError.hidden = true;
  const status = el('p', { role: 'status', text: 'Loading estimate resources…' });
  const comparison = el('div', { class: 'totals-bar', 'aria-label': 'Estimate comparison' });
  const breakdowns = el('div', { class: 'estimate-breakdowns' });
  breakdowns.hidden = true;
  const pricing = el('div', { class: 'estimate-pricing', 'aria-label': 'Pricing details' });
  const body = el('tbody');
  const details = el('dl', { class: 'estimate-details' });
  const metadata = el('section', { class: 'estimate-metadata', 'aria-labelledby': 'estimate-metadata-title' },
    el('h3', { id: 'estimate-metadata-title', text: 'Resource metadata (read-only)' }), details); metadata.hidden = true;
  const table = el('table', { class: 'overview-table estimate-table', role: 'table' },
    el('caption', { text: 'Edit a current property value, then press Enter or leave the field to recalculate.' }),
    el('thead', {}, el('tr', {}, ...['Property', 'Original', 'Current', 'Cost delta'].map(text => el('th', { scope: 'col', text })))), body);
  container.append(heading, el('div', { class: 'toolbar estimate-toolbar' },
    el('label', { class: 'filter-label', for: 'estimate-resource' }, 'Resource', resource),
    el('label', { class: 'filter-label', for: 'estimate-mode' }, 'Pricing mode', mode),
    el('label', { class: 'filter-label estimate-show-all', for: 'estimate-show-all' }, showAll, 'Show all resources'),
    el('label', { class: 'filter-label estimate-show-all', for: 'estimate-show-advanced' }, showAdvanced, 'Show all properties')), resourceError, error, status, comparison, breakdowns, pricing,
    el('div', { class: 'table-wrap' }, table), metadata);

  function begin(message) {
    requestAbort?.abort(); requestAbort = new AbortController();
    generation += 1; error.hidden = true; status.textContent = message;
    table.setAttribute('aria-busy', 'true');
    return { current: generation, signal: requestAbort.signal };
  }
  function failed(err, current) {
    if (!alive || current !== generation || err.name === 'AbortError') return;
    if (err.status === 503) { status.textContent = 'Waiting for stack data…'; return; }
    error.textContent = err.message; error.hidden = false; status.textContent = 'Unable to calculate estimate.';
    comparison.replaceChildren();
    renderBreakdowns();
    if (err.data?.display || err.data?.pricingModes) renderFailure(err.data);
  }
  function finish(current) { if (alive && current === generation) table.setAttribute('aria-busy', 'false'); }
  function overrides() {
    const values = Object.create(null);
    for (const input of body.querySelectorAll('.estimate-input')) {
      if (input.value !== input.dataset.original) values[input.dataset.key] = input.value;
    }
    return values;
  }
  function renderModes(result) {
    if (!result.pricingModes) return;
    const selected = mode.value;
    mode.replaceChildren(el('option', { value: '', text: 'Automatic provider' }));
    for (const item of result.pricingModes) mode.append(el('option', { value: item.id, text: `${item.label} (${item.rate})` }));
    mode.value = result.pricingMode ?? selected;
    pricing.replaceChildren();
    for (const item of result.pricingModes) {
      pricing.append(el('p', { text: `${item.label}: ${item.rate}` }));
      if (item.detailsDisplay) pricing.append(el('pre', { text: item.detailsDisplay }));
    }
  }
  function renderBreakdowns(display) {
    const children = [];
    for (const [key, title] of [
      ['baselineBreakdown', 'Baseline cost breakdown'],
      ['modifiedBreakdown', 'Modified cost breakdown'],
    ]) {
      const values = display?.[key];
      if (values?.length) {
        children.push(
          el('section', { class: 'estimate-breakdown' },
            el('h3', { text: title }),
            el('dl', { class: 'detail-list breakdown-list' },
              values.flatMap(item => [el('dt', { text: item.name }), el('dd', { text: item.costDisplay })]))),
        );
      }
    }
    breakdowns.replaceChildren(...children);
    breakdowns.hidden = children.length === 0;
  }
  function renderDetails(items) {
    details.replaceChildren();
    for (const item of items ?? []) details.append(el('dt', {}, ...propertyNameNodes(item.key)), el('dd', {}, ...identifierNodes(item.value)));
    metadata.hidden = !(items ?? []).length;
  }
  function renderRows(properties, focusKey, keepSent = false) {
    // A result can land while the person types in another field, so that field keeps its unsent text and focus.
    const typing = new Map(), pinned = new Set(), sent = new Map();
    let active;
    for (const input of body.querySelectorAll('.estimate-input')) {
      if (input.value !== input.dataset.submitted) typing.set(input.dataset.key, input.value);
      // An edit that differs from the original is an override even before the server confirms it, so its row stays.
      if (input.value !== input.dataset.original) {
        pinned.add(input.dataset.key);
        // A re-render of the same response has no newer server value, so a sent edit keeps its text.
        if (keepSent && input.value === input.dataset.submitted) sent.set(input.dataset.key, input.value);
      }
      if (input === document.activeElement) active = { key: input.dataset.key, start: input.selectionStart, end: input.selectionEnd };
    }
    const focus = active?.key ?? focusKey;
    body.replaceChildren();
    const editable = (properties ?? []).filter(row => showAdvanced.checked || row.defaultVisible || pinned.has(row.key));
    for (const row of editable) {
      const input = el('input', { class: 'estimate-input filter-input', type: 'text', 'aria-label': `Current ${row.key}`,
        dataset: { key: row.key } });
      // A text input drops newlines, so an unedited multi-line value must compare equal to the original.
      input.value = row.originalValue;
      input.dataset.original = input.value;
      input.value = row.currentValue;
      input.dataset.submitted = input.value;
      if (sent.has(row.key)) { input.value = sent.get(row.key); input.dataset.submitted = input.value; }
      if (typing.has(row.key)) input.value = typing.get(row.key);
      input.addEventListener('keydown', event => { if (event.key === 'Enter') { event.preventDefault(); recalculate(row.key); } });
      input.addEventListener('blur', () => { if (input.isConnected && input.value !== input.dataset.submitted) recalculate(); });
      body.append(el('tr', { role: 'row' }, el('th', { scope: 'row', role: 'rowheader' }, ...propertyNameNodes(row.key)),
        el('td', { role: 'cell', 'data-label': 'Original', text: row.originalValue }),
        el('td', { role: 'cell', 'data-label': 'Current' }, input),
        el('td', { role: 'cell', 'data-label': 'Cost delta', text: row.delta })));
      if (focus === row.key) {
        input.focus();
        if (active?.key === row.key && active.start != null) input.setSelectionRange(active.start, active.end);
      }
    }
    if (!editable.length) body.append(el('tr', {}, el('td', { colspan: '4', text: 'No editable properties.' })));
  }
  function render(result, focusKey) {
    const display = result.display;
    lastDisplay = display;
    renderDetails(display.details);
    comparison.replaceChildren(el('p', { text: `Baseline: ${display.baseline}` }, spotBadge(display.baselineSpot)),
      el('p', { text: `Modified: ${display.modified}` }, spotBadge(display.modifiedSpot)), el('p', { text: `Change: ${display.change}` }));
    if (display.supportTransition) comparison.append(el('p', { text: display.supportTransition }));
    renderBreakdowns(display);
    renderModes(result);
    renderRows(display.properties, focusKey);
    status.textContent = display.note ? `Estimate calculated. ${display.note}` : 'Estimate calculated.';
  }
  function renderFailure(result) {
    comparison.replaceChildren();
    lastDisplay = result.display;
    renderDetails(result.display?.details);
    renderModes(result);
    renderRows(result.display?.properties);
  }
  async function recalculate(focusKey) {
    if (!resource.value) return;
    const changes = overrides();
    for (const input of body.querySelectorAll('.estimate-input')) input.dataset.submitted = input.value;
    const { current, signal } = begin('Calculating estimate…');
    calculationPending = true;
    try {
      const result = Object.keys(changes).length
        ? await api.post('/api/estimate/recalculate', { urn: resource.value, overrides: changes, pricingMode: mode.value }, { signal })
        : await api.get(`/api/estimate/baseline?urn=${encodeURIComponent(resource.value)}&pricingMode=${encodeURIComponent(mode.value)}`, { signal });
      if (!alive || current !== generation) return;
      // An unavailable baseline is a 200 that still carries rows and modes. It is not a successful comparison.
      if (result.status === 'unavailable') failed(Object.assign(new Error(result.error), { data: result }), current);
      else render(result, focusKey);
    } catch (err) { failed(err, current); }
    finally { if (current === generation) calculationPending = false; finish(current); }
  }
  function selectResource() {
    mode.replaceChildren(el('option', { value: '', text: 'Automatic provider' })); mode.value = '';
    body.replaceChildren(); comparison.replaceChildren(); renderBreakdowns(); pricing.replaceChildren(); renderDetails([]); lastDisplay = undefined;
    recalculate();
  }
  async function loadResources() {
    resourceAbort?.abort(); resourceAbort = new AbortController();
    const current = ++resourceGeneration, signal = resourceAbort.signal;
    const keepingEditor = Boolean(resource.value);
    if (!keepingEditor) {
      status.textContent = 'Loading estimate resources…';
      table.setAttribute('aria-busy', 'true');
    }
    try {
      const result = await api.get(`/api/estimate/resources${showAll.checked ? '?showAll=true' : ''}`, { signal });
      if (!alive || current !== resourceGeneration) return;
      resourceError.hidden = true;
      const selected = resource.value;
      const previousVersion = sourceVersions.get(selected);
      sourceVersions = new Map((result.resources ?? []).map(item => [item.id, JSON.stringify(item.properties)]));
      resource.replaceChildren();
      for (const item of result.resources ?? []) {
        const name = item.id.split('::').at(-1);
        resource.append(el('option', { value: item.id, title: item.id, text: `${name} (${item.type})` }));
      }
      const retained = result.resources?.some(item => item.id === selected);
      const preferred = result.resources?.some(item => item.id === result.preferredURN) ? result.preferredURN : result.resources?.[0]?.id ?? '';
      resource.value = retained ? selected : preferred;
      if (resource.value && retained && previousVersion === sourceVersions.get(selected)) return;
      if (resource.value) selectResource();
      else {
        requestAbort?.abort(); generation += 1; calculationPending = false;
        error.hidden = true;
        mode.replaceChildren(el('option', { value: '', text: 'Automatic provider' })); mode.value = '';
        body.replaceChildren(); comparison.replaceChildren(); renderBreakdowns(); pricing.replaceChildren(); renderDetails([]); lastDisplay = undefined;
        status.textContent = result.hiddenCount > 0
          ? 'Only known non-billable resources are available. Enable Show all resources to inspect them.'
          : 'No resources available for estimation. Check the stack and launch filters.';
      }
    } catch (err) {
      if (!alive || current !== resourceGeneration || err.name === 'AbortError') return;
      resourceError.textContent = err.status === 503 ? 'Estimate resources are still loading.' : `Unable to load estimate resources: ${err.message}`;
      resourceError.hidden = false;
      if (!resource.value) status.textContent = err.status === 503 ? 'Waiting for stack data…' : 'Unable to load estimate resources.';
    } finally {
      if (alive && current === resourceGeneration && !calculationPending) table.setAttribute('aria-busy', 'false');
    }
  }
  showAll.addEventListener('change', () => loadResources());
  showAdvanced.addEventListener('change', () => renderRows(lastDisplay?.properties, undefined, true));
  resource.addEventListener('change', selectResource);
  mode.addEventListener('change', () => recalculate());
  const unsubs = [stream.on('ready', () => loadResources()), stream.on('snapshot', snapshot => { if (snapshot.ready) loadResources(); })];
  loadResources();
  return { unmount() { alive = false; generation += 1; requestAbort?.abort(); resourceAbort?.abort(); for (const off of unsubs) off(); } };
}
