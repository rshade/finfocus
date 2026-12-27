import { el } from '../app.js';
import { identifierNodes } from '../text-breaks.js';

// Every amount, difference, ratio, share, and the order of the rows come from
// the server. This view only picks two stacks and renders the answer. It never
// changes the selected stack or opens a stream for the other one.

// createTable builds one captioned, scrolling table. Its nodes persist, so a
// refresh keeps the scroll position and keyboard focus. A table without rows is
// hidden.
function createTable(label, className = '') {
  const caption = el('caption');
  const head = el('tr');
  const body = el('tbody');
  const wrap = el('div', { class: 'table-wrap compare-wrap', role: 'region', tabindex: '0', 'aria-label': `Scrollable ${label}` },
    el('table', { class: `overview-table compare-table ${className}`.trim() }, caption, el('thead', {}, head), body));
  return {
    wrap,
    show(title, columns, rows) {
      caption.textContent = title;
      head.replaceChildren(...columns.map(({ text, num }) => el('th', { scope: 'col', class: num ? 'col-num' : '', text })));
      body.replaceChildren(...rows.map(([key, ...values]) => el('tr', {},
        el('th', { scope: 'row', class: 'compare-resource' }, ...identifierNodes(key)),
        ...values.map((text, index) => el('td', { class: columns[index + 1].num ? 'col-num' : '', text })))));
      wrap.hidden = rows.length === 0;
    },
  };
}

const total = (label, value) => el('p', {},
  el('span', { class: 'totals-label', text: `${label}: ` }), el('span', { class: 'totals-value', text: value }));

export function mount(container, { api, stream, stacks }) {
  let alive = true, known = false, compared = '', statusKey = '', queryAbort;
  const names = stacks.entries().map((entry) => entry.name);
  const picked = [stacks.active(), names.find((name) => name !== stacks.active())];

  const heading = el('h2', { tabindex: '-1', text: 'Compare stacks' });
  const selects = [['compare-a', 'Stack'], ['compare-b', 'Compared with']].map(([id, label], index) => {
    const select = el('select', { id }, ...names.map((name) => el('option', { value: name, text: name })));
    select.value = picked[index];
    select.addEventListener('change', () => pick(index, select.value));
    return { select, label: el('label', { class: 'filter-label', for: id }, label, select) };
  });
  const toolbar = el('div', { class: 'toolbar', role: 'group', 'aria-label': 'Stacks to compare' }, ...selects.map(({ label }) => label));
  const error = el('p', { class: 'error-banner', role: 'alert' }); error.hidden = true;
  const status = el('div', { class: 'compare-status', role: 'status' });
  const summary = el('div', { class: 'totals-bar', role: 'group', 'aria-label': 'Totals' });
  const paired = createTable('resources in both stacks', 'compare-paired');
  const onlyInA = createTable('resources only in the first stack');
  const onlyInB = createTable('resources only in the second stack');
  const unpriced = createTable('resources without a price');
  const results = el('div', { class: 'compare-results' },
    summary, paired.wrap, onlyInA.wrap, onlyInB.wrap, unpriced.wrap);
  results.hidden = true;
  container.append(heading, toolbar, error, status, results);

  // setStatus replaces the status only when its key changes, so a stack list
  // refresh that repeats a state is not announced again. Focus on a control
  // that goes away moves to the next one, or to the heading.
  function setStatus(key, ...lines) {
    if (statusKey === key) return;
    statusKey = key;
    const held = status.contains(document.activeElement);
    status.replaceChildren(...lines);
    if (held) (status.querySelector('button') ?? heading).focus();
  }

  function showError(message = '') {
    error.textContent = message;
    error.hidden = !message;
  }

  // pick chooses a stack. Choosing the one the other list holds swaps them.
  function pick(index, name) {
    if (picked[1 - index] === name) picked[1 - index] = picked[index];
    picked[index] = name;
    selects.forEach(({ select }, i) => { select.value = picked[i]; });
    showError();
    evaluate();
  }

  async function load(name) {
    showError();
    try {
      await stacks.activate(name);
    } catch (err) {
      if (alive && picked.includes(name)) showError(err.message);
    }
  }

  function button(text, onClick) {
    const node = el('button', { type: 'button', text });
    node.addEventListener('click', onClick);
    return node;
  }

  function waitingLine({ name, state, notice }) {
    if (notice) return el('p', {}, `${name} ${notice.text} `, el('a', { href: notice.href, text: notice.link }));
    if (state === 'loading') return el('p', { text: `${name} is loading…` });
    return el('p', {}, `${name} isn't loaded. `, button(`Load ${name}`, () => load(name)));
  }

  // evaluate compares the two stacks once both are ready, or says what each one
  // still needs. again compares a pair that was already compared.
  function evaluate({ again = false } = {}) {
    if (!known) return;
    const entries = stacks.entries();
    const waiting = picked.map((name) => entries.find((entry) => entry.name === name)).filter((entry) => entry.state !== 'ready');
    const pair = picked.join(',');
    if (waiting.length > 0) {
      queryAbort?.abort();
      compared = '';
      results.hidden = true;
      setStatus(`waiting ${waiting.map(({ name, state }) => `${name}:${state}`).join(',')}`, ...waiting.map(waitingLine));
    } else if (again || compared !== pair) {
      if (compared !== pair) results.hidden = true;
      compared = pair;
      query();
    }
  }

  function render(result) {
    const { stackA, stackB } = result;
    const priced = [{ text: 'Resource' }, { text: 'Monthly cost', num: true }];
    summary.replaceChildren(...(result.totalsWithheld ? [el('p', { text: result.note })] : [
      total(stackA, result.totalADisplay),
      total(stackB, result.totalBDisplay),
      total(`Gap (${stackB} − ${stackA})`, result.gapDisplay),
      total(`Ratio (${stackB} ÷ ${stackA})`, result.ratioDisplay),
      el('p', { class: 'totals-note', text: `Projected monthly list price in ${result.currency}.` }),
    ]));
    paired.show(`In both stacks, largest difference first (${result.paired.length})`,
      [{ text: 'Resource' }, ...[stackA, stackB, 'Difference', 'Share', 'Running share'].map((text) => ({ text, num: true }))],
      result.paired.map((row) => [row.key, row.costADisplay, row.costBDisplay, row.deltaDisplay, row.shareDisplay, row.cumulativeShareDisplay]));
    onlyInA.show(`Only in ${stackA} (${result.onlyInA.length})`, priced, result.onlyInA.map((row) => [row.key, row.costDisplay]));
    onlyInB.show(`Only in ${stackB} (${result.onlyInB.length})`, priced, result.onlyInB.map((row) => [row.key, row.costDisplay]));
    const sides = { a: stackA, b: stackB, both: 'Both stacks' };
    unpriced.show(`Without a price, not in the totals (${result.unpriced.length})`,
      [{ text: 'Resource' }, { text: 'No price in' }, { text: 'Reason' }],
      result.unpriced.map((row) => [row.key, sides[row.side], row.reason || 'No reason given']));
    results.hidden = false;
  }

  async function query() {
    queryAbort?.abort();
    const abort = new AbortController();
    queryAbort = abort;
    const [a, b] = picked;
    showError();
    setStatus(`comparing ${a},${b}`, el('p', { text: `Comparing ${a} with ${b}…` }));
    results.setAttribute('aria-busy', 'true');
    try {
      const result = await api.get(`/api/stacks/compare?a=${encodeURIComponent(a)}&b=${encodeURIComponent(b)}`, { root: true, signal: abort.signal });
      if (abort.signal.aborted) return;
      render(result);
      setStatus(`compared ${a},${b}`, el('p', { text: `Compared ${a} with ${b}.` }));
    } catch (err) {
      if (abort.signal.aborted) return;
      results.hidden = true;
      setStatus(`unavailable ${a},${b}`, el('p', {}, `Unable to compare ${a} with ${b}. `, button('Try again', () => evaluate({ again: true }))));
      // A stack can leave the ready state after the list was read. The fresh
      // list says what it needs now.
      if (err.status === 503) stacks.refresh();
      else showError(err.message);
    } finally {
      if (queryAbort === abort) results.setAttribute('aria-busy', 'false');
    }
  }

  // The stream carries the selected stack only, so its news matters when that
  // stack is one of the two.
  function onStackData() {
    if (picked.includes(stacks.active())) evaluate({ again: true });
  }

  // Until the list is read once its states are placeholders, not facts.
  function onStackList(ok) {
    known ||= ok;
    if (known) evaluate();
    else setStatus('unlisted', el('p', {}, 'Unable to read the state of the stacks. ', button('Try again', () => stacks.refresh())));
  }

  const unsubs = [
    stacks.onChange(onStackList),
    stream.on('ready', onStackData),
    stream.on('snapshot', (snapshot) => { if (snapshot.ready) onStackData(); }),
  ];
  setStatus('checking', el('p', { text: 'Checking the stacks…' }));
  stacks.refresh();
  return {
    unmount() {
      alive = false;
      queryAbort?.abort();
      for (const off of unsubs) off();
    },
  };
}
