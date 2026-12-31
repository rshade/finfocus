// Overview view (T024): the 9-column resource dashboard fed by the SSE
// overview stream and the /api/overview/* endpoints.
//
// FR-011b hard rule: this module performs NO arithmetic on cost/number
// fields. Table cells render only the server-computed display strings
// (resourceDisplay, statusDisplay, actualDisplay, projectedDisplay,
// deltaDisplay, driftDisplay, recsDisplay); totals render the raw
// server-serialized values with the server-provided currency label and no
// rounding or reformatting. Filtering, sorting, cluster flattening, and
// pagination are all computed server-side via /api/overview/query; the
// client only sends the user's interaction state (filter text, sort field,
// page, expanded set).

import { el, mergeRunStatus } from '../app.js';
import { assetExport } from '../asset-export.js';
import { declaredAtRow } from '../declared-at.js';
import { appendResourceHistory } from '../history.js';
import { basisTag, spotBadge } from '../spot.js';

// Sort cycle matches viewmodel.SortField order (cost, name, type, delta) and
// the wire names used by the contract examples ({"sort":"cost"}).
const SORT_CYCLE = ['cost', 'name', 'type', 'delta'];
const SORT_LABELS = { cost: 'Cost', name: 'Name', type: 'Type', delta: 'Delta' };
const PHASE_COUNT = 7;
const FILTER_DEBOUNCE_MS = 300;
// Past this many budget scopes the panel lists them behind a disclosure; the
// footer line and its note stay visible.
const BUDGET_COLLAPSE_AFTER = 8;

const COLUMNS = [
  'Resource',
  'Type',
  'Status',
  'Actual MTD',
  'Projected',
  'Delta',
  'Drift%',
  'Recs',
  'Warn',
];

// Columns added after COLUMNS only while a row on the page has a value. Support is last
// because its text is long and would push the others out of view.
const OPTIONAL_COLUMNS = [
  { title: 'Policy', key: 'policyDisplay', class: 'col-policy' },
  { title: 'Support', key: 'supportDisplay', class: 'col-support' },
];

const PRICE_UNAVAILABLE = 'n/a';
// NO_VALUE is the server's display string for a cell with no value.
const NO_VALUE = '-';

function priceUnavailable(row) {
  if (pick(row, 'status') === 'deleting') return false;
  return pick(row, 'projected') === undefined && (pick(row, 'projectedDisplay') ?? NO_VALUE) === NO_VALUE;
}

const ADDRESS_BREAKS = /(?<=[._/\[\]-])/;
// Push targets and results (finfocus:projected, already_absent) wrap only at
// their separators; numbers such as 180.91 never split.
const PUSH_BREAKS = /(?<=[:_-])/;

const URN_BREAKS = /(?<=[:/._-])/;

function addressNodes(text, breaks = ADDRESS_BREAKS) {
  const nodes = [];
  for (const part of text.split(breaks)) {
    if (nodes.length > 0) nodes.push(document.createElement('wbr'));
    nodes.push(part);
  }
  return nodes;
}

// pick reads the first present key, tolerating Go's default capitalized
// serialization for types that carry no JSON tags (e.g. BudgetResult).
function pick(obj, ...keys) {
  if (!obj || typeof obj !== 'object') return undefined;
  for (const key of keys) {
    if (obj[key] !== undefined && obj[key] !== null) return obj[key];
  }
  return undefined;
}

// Push outcome tables. The server builds every string (writers.ResultDisplay);
// the page only places them. The preview lists what a confirm would write, so
// it never shows the dry-run status column.
const PUSH_PREVIEW_VIEW = {
  caption: 'Stack tags and annotation',
  columns: [['Item', 'target'], ['Value', 'detail']],
  description: 'Review what will be published. Nothing is written until you confirm.',
};
const PUSH_RESULT_VIEW = {
  caption: 'Pulumi Cloud results',
  columns: [['Item', 'target'], ['Result', 'status'], ['Detail', 'detail']],
  description: "The last attempt's results. Some items may already be in Pulumi Cloud; Confirm push tries again.",
};

let budgetGroupSeq = 0;

// budgetLists renders budget entries as one list per server group
// (groupDisplay), keeping the server's order. Entries with no group share one
// unlabelled list. headingTag nests the group headings under the caller's own.
function budgetLists(budgets, headingTag) {
  const nodes = [];
  let list = null;
  let group = '';
  for (const budget of budgets) {
    const name = budget.groupDisplay ?? '';
    if (!list || name !== group) {
      group = name;
      list = el('ul', { class: 'budget-list' });
      if (name) {
        budgetGroupSeq += 1;
        const id = `budget-group-${budgetGroupSeq}`;
        nodes.push(el(headingTag, { class: 'budget-group-heading', id, text: name }));
        list.setAttribute('aria-labelledby', id);
      }
      nodes.push(list);
    }
    list.append(budgetItem(budget));
  }
  return nodes;
}

// budgetValues keeps each amount whole while the line may wrap between them.
function budgetValues(budget) {
  const amount = (text) => el('span', { class: 'budget-amount', text });
  const values = el('span', { class: 'budget-values' }, amount(budget.currentSpendDisplay), ' / ', amount(budget.limitDisplay));
  if (budget.utilizationDisplay) values.append(' ', amount(`(${budget.utilizationDisplay})`));
  return values;
}

function budgetItem(budget) {
  const item = el('li', { class: 'budget-item' },
    el('div', { class: 'budget-row' },
      el('span', { class: 'budget-name', text: budget.name }),
      el('span', { class: 'budget-health-badge', text: budget.healthDisplay }),
      budgetValues(budget)));
  if (budget.forecastedDisplay) item.append(el('p', { class: 'budget-forecast', text: `Forecasted: ${budget.forecastedDisplay}` }));
  for (const threshold of budget.thresholds ?? []) item.append(el('p', { class: 'budget-threshold', text: `ALERT: ${threshold.text}` }));
  return item;
}

function pushDisplay(result) {
  const display = pick(result, 'display');
  return display && typeof display === 'object' ? display : {};
}

function pushOutcomes(result) {
  const outcomes = pick(pushDisplay(result), 'outcomes');
  return Array.isArray(outcomes) ? outcomes : [];
}

// outcomeTable returns no nodes when there is nothing to list, so an idle
// Overview holds no empty table.
function outcomeTable({ caption, columns }, result) {
  const outcomes = pushOutcomes(result);
  if (outcomes.length === 0) return [];
  return [el(
    'table',
    { class: 'push-items' },
    el('caption', { text: caption }),
    el('thead', {}, el('tr', {}, ...columns.map(([label]) => el('th', { scope: 'col', text: label })))),
    el('tbody', {}, ...outcomes.map((outcome) => el('tr', {},
      ...columns.map(([, key], i) => el(i === 0 ? 'th' : 'td', {
        scope: i === 0 ? 'row' : undefined,
      }, ...addressNodes(String(pick(outcome, key) ?? ''), PUSH_BREAKS)))))),
  )];
}

// policyClass marks a failure with color. The text alone also says it.
function policyClass(text) {
  if (text === 'mandatory fail') return 'policy-fail';
  return text === 'advisory fail' ? 'policy-advisory' : undefined;
}

// policyTable is the rule table. The names and reasons come from plugins, so
// they are only ever text. onOpen opens a failed resource's detail.
function policyTable(rules, onOpen) {
  const columns = ['Rule', 'Pass', 'Fail', 'N/A', 'Unknown', 'Unpriced', 'Failing / applicable per month', 'Fail %', 'Mandatory failure', 'Failed resources'];
  return el('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-label': 'Scrollable policy rule table' },
    el('table', { class: 'detail-table policy-table' },
      el('caption', { class: 'visually-hidden', text: 'Policy rules' }),
      el('thead', {}, el('tr', {}, columns.map((text) => el('th', { scope: 'col', text })))),
      el('tbody', {}, rules.map((rule) => {
        const failed = rule.failedResources ?? [];
        return el('tr', {},
          el('th', { scope: 'row', class: 'policy-rule' },
            el('span', { text: rule.ruleId }), el('span', { class: 'policy-source', text: rule.source })),
          ['pass', 'fail', 'notApplicable', 'unknown', 'unpriced'].map((key) =>
            el('td', { class: 'col-num', text: String(rule[key] ?? 0) })),
          el('td', { class: 'col-num', text: rule.display?.monthly ?? '' }),
          el('td', { class: 'col-num', text: rule.display?.percent ?? '' }),
          el('td', { class: rule.mandatoryFailure ? 'policy-fail' : undefined, text: rule.display?.mandatoryFailure ?? '' }),
          el('td', { class: 'policy-failed' }, failed.length === 0 ? NO_VALUE : el('details', {},
            el('summary', { 'aria-label': `Resources that fail ${rule.ruleId}: ${failed.length}`, text: `Show ${failed.length}` }),
            el('ul', {}, failed.map((urn) => el('li', {},
              el('button', { type: 'button', class: 'blast-link', onclick: () => onOpen(urn) }, addressNodes(urn, URN_BREAKS))))))));
      }))));
}

export function mount(container, ctx) {
  const { api, stream } = ctx;
  const unsubs = [];
  const aborter = new AbortController();
  let filterTimer = null;
  let previewTimer = null;
  let previewBase = { at: 0 };
  let lastFocus = null;
  let detailLauncher = null;
  const detailTrail = [];
  let currentDetail = null;
  let queryVersion = 0;
  let detailVersion = 0;
  let historyAbort;
  let queryTimer = null;
  let budgetVersion = 0;
  let budgetScopesOpen = false;
  let policyText = '';
  // Counts policy results, so an answer that began under older ones is dropped.
  let policyVersion = 0;
  let detailPolicyVersion = 0;
  const detailPolicy = el('div', { class: 'detail-policy' });
  let optionalColumns = [];
  let pendingUnpricedFocus = false;
  let unpricedHref = '';
  let unpricedText = '';

  const state = {
    phases: new Map(), // phase number -> { name, status }
    rowsByUrn: new Map(), // enrichment cache fed by row/snapshot/expansion events
    pageRows: [], // current flattened page from the server
    totals: null,
    licenseCount: 0,
    budget: null,
    policy: null,
    filter: '',
    sort: SORT_CYCLE[0],
    page: 1,
    totalPages: 1,
    expanded: [],
    loading: true,
    ready: false,
    errorPhase: null,
    progress: null,
    previewStatus: null,
    previewElapsedMs: null,
    runStatus: { stateOnly: false, previewLoaded: false, detectFailed: false },
    footnote: '',
    sourceWarning: '',
    expansionNotes: [],
    passphraseRequired: false,
    passphraseStack: '',
    pushEnabled: false,
    pushAvailable: false,
    pushUnavailableReason: '',
    pushRunning: false,
    pushPreviewPending: false,
  };

  // --- Static DOM skeleton -------------------------------------------------

  const heading = el('h2', { tabindex: '-1', text: 'Cost Overview' });

  const parserSource = el('div', { class: 'parser-source', role: 'status' });
  parserSource.hidden = true;

  function renderParserSource(source) {
    parserSource.hidden = !source;
    parserSource.replaceChildren();
    if (!source) return;
    const names = { cfn: 'CloudFormation', helm: 'Helm', kustomize: 'Kustomize', bicep: 'Bicep' };
    parserSource.append(
      el('span', { class: 'parser-format', text: names[source.format] ?? source.format }),
      el('code', { text: source.input }),
    );
    if (source.plugin) parserSource.append(el('span', { class: 'parser-plugin', text: `Parser: ${source.plugin}` }));
    if (source.warnings) {
      const count = source.warnings;
      parserSource.append(el('span', { class: 'parser-warning',
        text: `${count} parser warning${count === 1 ? '' : 's'}. Check the terminal for details before relying on this estimate.` }));
    }
  }

  const errorBanner = el('div', { class: 'error-banner', role: 'alert' });
  errorBanner.hidden = true;

  // A dismissed prompt leaves the load waiting on the server, so the view
  // keeps a way back to it for as long as the passphrase is required.
  const unlockButton = el('button', { type: 'button', class: 'passphrase-reopen-button', text: 'Unlock stack' });
  const unlockPrompt = el('p', { class: 'passphrase-reopen' },
    'Loading is waiting for the stack passphrase. ', unlockButton);
  unlockPrompt.hidden = true;

  const checklist = el('ol', { class: 'phase-checklist', 'aria-label': 'Loading checklist' });
  const phaseItems = new Map();
  for (let phase = 1; phase <= PHASE_COUNT; phase += 1) {
    const icon = el('span', { class: 'phase-icon', 'aria-hidden': 'true', text: '○' });
    const name = el('span', { class: 'phase-name', text: `Phase ${phase}` });
    const item = el('li', { class: 'phase', dataset: { status: 'pending' } }, icon, name);
    phaseItems.set(phase, { item, icon, name });
    checklist.append(item);
  }

  const progressLine = el('p', { class: 'progress-line', role: 'status' });
  progressLine.hidden = true;

  const filterInput = el('input', {
    id: 'overview-filter',
    class: 'filter-input',
    type: 'search',
    autocomplete: 'off',
    placeholder: 'Filter by resource or type',
  });
  const filterLabel = el('label', { class: 'filter-label', for: 'overview-filter' }, 'Filter');
  filterLabel.append(filterInput);

  const sortButton = el('button', {
    type: 'button',
    class: 'sort-button',
    'aria-label': 'Cycle sort field. Currently sorting by Cost',
    text: `Sort: ${SORT_LABELS[state.sort]}`,
  });

  const previewButton = el('button', {
    type: 'button',
    class: 'preview-button',
    text: 'Run preview',
    'aria-describedby': 'preview-reason',
  });
  const previewReason = el('span', { id: 'preview-reason', class: 'preview-reason' });

  const pushButton = el('button', {
    type: 'button',
    class: 'push-button',
    text: 'Push to Pulumi Cloud',
    'aria-describedby': 'push-reason',
  });
  pushButton.hidden = true;
  const pushReason = el('span', { id: 'push-reason', class: 'push-reason' });
  pushReason.hidden = true;

  const registerExport = assetExport({ api, signal: aborter.signal, fallbackFocus: heading });

  const toolbar = el(
    'div',
    { class: 'toolbar', role: 'group', 'aria-label': 'Overview controls' },
    filterLabel,
    sortButton,
    previewButton,
    previewReason,
    pushButton,
    pushReason,
    registerExport.controls,
  );
  // The status region stays mounted while empty: a live region that appears
  // together with its text is not reliably announced.
  const pushStatusMessage = el('p', { class: 'push-status-message' });
  pushStatusMessage.hidden = true;
  const pushStatus = el('div', { class: 'push-status', role: 'status' }, pushStatusMessage);
  const pushStatusDismiss = el('button', {
    type: 'button',
    class: 'push-status-dismiss',
    text: 'Dismiss',
    'aria-label': 'Dismiss push results',
  });
  pushStatusDismiss.hidden = true;
  const pushStatusPanel = el('div', { class: 'push-status-panel' }, pushStatus, pushStatusDismiss);
  const stateNote = el('p', { class: 'state-only-footnote' });
  stateNote.hidden = true;
  const detectHint = el('p', { class: 'state-only-hint' });
  detectHint.hidden = true;
  const sourceWarning = el('p', { class: 'source-warning', role: 'status' });
  sourceWarning.hidden = true;
  const expansionNote = el('p', { class: 'expansion-notes', role: 'status' });
  expansionNote.hidden = true;

  const tbody = el('tbody');
  const headerRow = el('tr');
  for (const col of COLUMNS) headerRow.append(el('th', { scope: 'col', text: col }));
  const table = el(
    'table',
    { class: 'overview-table', 'aria-label': 'Resource cost overview' },
    el('thead', {}, headerRow),
    tbody,
  );
  const tableWrap = el('div', { class: 'table-wrap', tabindex: '0', role: 'region', 'aria-label': 'Scrollable resource cost table' }, table);

  const totalsContent = el('div', { class: 'totals-content' });
  const unpricedAnchor = el('a', { class: 'unpriced-anchor' });
  const unpricedLink = el('p', { class: 'unpriced-link' }, unpricedAnchor);
  unpricedLink.hidden = true;
  const licensesAnchor = el('a');
  const licensesLink = el('p', { class: 'licenses-link' }, licensesAnchor);
  licensesLink.hidden = true;
  const totalsBar = el('div', { class: 'totals-bar' }, totalsContent, unpricedLink, licensesLink);
  totalsBar.hidden = true;

  // The status line stays mounted while it is empty, so a screen reader
  // announces the results when they arrive after the costs.
  const policyStatus = el('div', { class: 'policy-status', role: 'status' });
  const policySection = el('section', { class: 'policy-results', 'aria-label': 'Policy results' });
  policySection.hidden = true;

  const prevButton = el('button', { type: 'button', class: 'pager-button', text: 'Previous' });
  const nextButton = el('button', { type: 'button', class: 'pager-button', text: 'Next' });
  const pageLabel = el('span', { class: 'page-label', text: 'Page 1 of 1' });
  const pager = el(
    'div',
    { class: 'pager', role: 'group', 'aria-label': 'Pagination' },
    prevButton,
    pageLabel,
    nextButton,
  );

  const budgetFooter = el('section', { class: 'budget-footer', 'aria-label': 'Budget health' });
  budgetFooter.hidden = true;

  const detailPanel = el('section', { class: 'detail-panel', 'aria-label': 'Resource detail' });
  detailPanel.hidden = true;

  const passphraseDialog = buildPassphraseDialog();
  const pushDialog = buildPushDialog();

  container.append(
    el('section', { class: 'overview-view', 'aria-labelledby': 'overview-heading' },
      heading,
      parserSource,
      errorBanner,
      unlockPrompt,
      checklist,
      progressLine,
      toolbar,
      registerExport.status,
      pushStatusPanel,
      stateNote,
      detectHint,
      sourceWarning,
      expansionNote,
      totalsBar,
      policyStatus,
      tableWrap,
      pager,
      policySection,
      budgetFooter,
      detailPanel,
      passphraseDialog.dialog,
      pushDialog.dialog,
    ),
  );
  heading.id = 'overview-heading';

  // --- Renderers -----------------------------------------------------------

  const PHASE_ICONS = { pending: '○', active: '◌', done: '●', error: '✕' };

  function renderPhases() {
    for (const [phase, refs] of phaseItems) {
      const info = state.phases.get(phase);
      const status = info?.status ?? 'pending';
      refs.item.dataset.status = status;
      refs.icon.textContent = PHASE_ICONS[status] ?? PHASE_ICONS.pending;
      refs.name.textContent = info?.name ?? `Phase ${phase}`;
      refs.item.setAttribute('aria-label', `${refs.name.textContent} — ${status}`);
    }
    checklist.hidden = state.ready;
  }

  function renderProgress() {
    if (state.progress && !state.ready) {
      progressLine.hidden = false;
      progressLine.textContent = `Enriched ${state.progress.loaded} of ${state.progress.total} resources`;
    } else {
      progressLine.hidden = true;
    }
  }

  // siblingRoute is another view of the stack this page shows.
  function siblingRoute(view) {
    const hash = globalThis.location?.hash ?? '';
    return hash.startsWith('#/s/') ? hash.replace(/[^/]*$/, view) : `#/${view}`;
  }

  function renderLicensesLink() {
    const count = state.licenseCount;
    if (count === 0 && document.activeElement === licensesAnchor) heading.focus();
    licensesLink.hidden = count === 0;
    const label = `${count} included ${count === 1 ? 'license' : 'licenses'}`;
    if (count > 0 && licensesAnchor.textContent !== label) {
      licensesAnchor.setAttribute('href', siblingRoute('licenses'));
      licensesAnchor.textContent = label;
    }
  }

  // Runs before anything hides the totals bar: the browser drops focus from a hidden link.
  function setUnpricedLinkVisibility() {
    const hide = !pick(state.totals, 'unpricedLink');
    if (hide && document.activeElement === unpricedAnchor) heading.focus();
    unpricedLink.hidden = hide;
  }

  function renderUnpricedLink() {
    const text = pick(state.totals, 'unpricedLink');
    if (!text) {
      if (unpricedText !== '') {
        unpricedText = '';
        unpricedAnchor.textContent = '';
      }
      if (unpricedHref !== '') {
        unpricedHref = '';
        unpricedAnchor.removeAttribute('href');
      }
      if (state.ready) pendingUnpricedFocus = false;
      return;
    }
    const href = siblingRoute('unpriced');
    const label = String(text);
    if (unpricedHref !== href) {
      unpricedHref = href;
      unpricedAnchor.setAttribute('href', href);
    }
    if (unpricedText !== label) {
      unpricedText = label;
      unpricedAnchor.textContent = label;
    }
    if (pendingUnpricedFocus) {
      pendingUnpricedFocus = false;
      const active = document.activeElement;
      const untouched = active === heading || active === document.body || active === null;
      if (untouched && !passphraseDialog.isOpen && !pushDialog.isOpen && unpricedAnchor.isConnected) {
        unpricedAnchor.scrollIntoView?.({ block: 'center' });
        unpricedAnchor.focus();
      }
    }
  }

  function renderTotals() {
    renderLicensesLink();
    setUnpricedLinkVisibility();
    if (!state.totals) {
      totalsContent.replaceChildren();
      totalsContent.hidden = true;
      totalsBar.hidden = licensesLink.hidden;
      renderUnpricedLink();
      return;
    }
    const t = state.totals;
    const noteNodes = (Array.isArray(t.notes) ? t.notes : []).map(note => el('span', { class: 'totals-note', text: String(note) }));
    if (t.baselineUnavailable) {
      noteNodes.push(el('span', { class: 'totals-note',
        text: 'The parser did not supply previous properties for one or more changes. Projected prices are shown, but the total change is unknown.' }));
    }
    if (t.mixedCurrencies) {
      totalsContent.replaceChildren(el('p', { role: 'status', text: t.unavailableReason }), ...noteNodes);
      totalsContent.hidden = false;
    } else {
      const display = (key) => pick(t, `${key}Display`);
      // Values are server-computed and serialized; rendered verbatim, no
      // rounding or reformatting (FR-011b).
      const parts = [
        ['Total actual MTD', display('totalActual')],
        ['Projected', display('totalProjected')],
        ['Policy', state.policy?.headline || undefined],
        ['Delta', display('totalDelta')],
        ['Potential savings', display('totalSavings')],
        ['Spot exposure', pick(pick(t, 'spot'), 'display')],
      ];
      const items = parts
        .filter(([, value]) => value !== undefined)
        .map(([label, value]) =>
          el('span', { class: 'totals-item' },
            el('span', { class: 'totals-label', text: `${label}: ` }),
            el('span', { class: label === 'Policy' && state.policy.mandatoryFailure ? 'totals-value policy-fail' : 'totals-value', text: String(value) })),
        );
      totalsContent.replaceChildren(...items, ...noteNodes);
      totalsContent.hidden = items.length === 0 && noteNodes.length === 0;
    }
    // Reveal totalsBar before renderUnpricedLink() may focus unpricedAnchor.
    totalsBar.hidden = totalsContent.hidden && unpricedLink.hidden && licensesLink.hidden;
    renderUnpricedLink();
  }

  function warnText(row) {
    const warnings = pick(row, 'warnings');
    if (Array.isArray(warnings) && warnings.length > 0) return warnings.join(', ');
    if (pick(row, 'hasError')) return 'error';
    return '—';
  }

  function deltaClass(row) {
    const display = pick(row, 'deltaDisplay') ?? '';
    if (display === NO_VALUE) return '';
    if (display.startsWith('-')) return 'delta-down';
    if (display.startsWith('+')) return 'delta-up';
    return '';
  }

  function projectedCell(row) {
    if (!priceUnavailable(row)) {
      return el('td', { class: 'col-num' }, pick(row, 'projectedDisplay') ?? '', spotBadge(pick(row, 'spotDisplay')), basisTag(pick(row, 'basisTag')));
    }
    return el('td', { class: 'col-num price-unavailable', title: 'No price is available for this resource' },
      el('span', { 'aria-hidden': 'true', text: PRICE_UNAVAILABLE }),
      el('span', { class: 'visually-hidden', text: 'Price unavailable' }));
  }

  function renderRow(row) {
    const urn = pick(row, 'urn') ?? '';
    const childUrns = pick(row, 'childUrns');
    const isCluster = Array.isArray(childUrns) && childUrns.length > 0;
    const isExpanded = state.expanded.includes(urn);

    const resourceCell = el('td', { class: 'col-resource' });
    if (isCluster) {
      resourceCell.append(
        el('button', {
          type: 'button',
          class: 'cluster-toggle',
          'aria-expanded': String(isExpanded),
          'aria-label': `${isExpanded ? 'Collapse' : 'Expand'} cluster ${pick(row, 'displayName') ?? urn}`,
          text: isExpanded ? '▾' : '▸',
          onclick: () => toggleCluster(urn),
        }),
      );
    }
    resourceCell.append(
      el('button', {
        type: 'button',
        class: 'resource-link',
        title: pick(row, 'resourceDisplay') ?? urn,
        onclick: () => openDetail(urn),
      }, ...addressNodes(pick(row, 'resourceDisplay') ?? urn)),
    );

    const statusDisplay = pick(row, 'statusDisplay') ?? '';
    const tr = el(
      'tr',
      { dataset: { urn } },
      resourceCell,
      el('td', { class: 'col-type', text: pick(row, 'type') ?? '' }),
      el('td', {
        class: `col-status${pick(row, 'hasError') ? ' status-error' : ''}`,
        text: statusDisplay,
      }),
      el('td', { class: 'col-num', text: pick(row, 'actualDisplay') ?? '' }),
      projectedCell(row),
      el('td', { class: `col-num ${deltaClass(row)}`.trim(), text: pick(row, 'deltaDisplay') ?? '' }),
      el('td', {
        class: `col-num${pick(row, 'driftWarning') ? ' drift-warning' : ''}`.trim(),
        text: pick(row, 'driftDisplay') ?? '',
      }),
      el('td', { class: 'col-num', text: pick(row, 'recsDisplay') ?? '' }),
      el('td', { class: 'col-warn', text: warnText(row) }),
    );
    for (const column of optionalColumns) {
      const text = pick(row, column.key) ?? NO_VALUE;
      const failed = column.key === 'policyDisplay' && policyClass(text);
      tr.append(el('td', { class: failed ? `${column.class} ${failed}` : column.class, text }));
    }
    if (pick(row, 'hasError')) tr.classList.add('row-error');
    return tr;
  }

  // Returns true when an optional header was added or removed, so every row
  // must be rendered again to keep its cells under the right headers.
  function syncOptionalColumns() {
    const wanted = OPTIONAL_COLUMNS.filter((column) => state.pageRows.some((row) => row[column.key]));
    if (wanted.length === optionalColumns.length && wanted.every((column, i) => column === optionalColumns[i])) return false;
    optionalColumns = wanted;
    headerRow.replaceChildren(
      ...Array.from(headerRow.children).slice(0, COLUMNS.length),
      ...wanted.map((column) => el('th', { scope: 'col', text: column.title })),
    );
    return true;
  }

  function renderTable() {
    const focus = captureRowFocus();
    syncOptionalColumns();
    table.setAttribute('aria-busy', String(state.loading && state.pageRows.length === 0));
    if (state.pageRows.length === 0) {
      const message = state.loading
        ? 'Loading resources…'
        : state.filter
          ? 'No resources match the filter.'
          : 'No resources.';
      tbody.replaceChildren(
        el('tr', { class: 'empty-row' },
          el('td', { colspan: String(COLUMNS.length), text: message })),
      );
      return;
    }
    tbody.replaceChildren(...state.pageRows.map(renderRow));
    restoreRowFocus(focus);
  }

  function captureRowFocus() {
    const active = document.activeElement;
    const row = active?.closest?.('tr');
    if (!row?.dataset.urn) return null;
    return { urn: row.dataset.urn, selector: active.classList.contains('cluster-toggle') ? '.cluster-toggle' : '.resource-link' };
  }

  function restoreRowFocus(focus) {
    if (!focus) return;
    const row = tbody.querySelector(`tr[data-urn="${CSS.escape(focus.urn)}"]`);
    (row?.querySelector(focus.selector) ?? filterInput).focus();
  }

  function renderPager() {
    pageLabel.textContent = `Page ${state.page} of ${state.totalPages}`;
    prevButton.disabled = state.page <= 1;
    nextButton.disabled = state.page >= state.totalPages;
    pager.hidden = state.totalPages <= 1 && state.pageRows.length === 0;
  }

  function renderBudget() {
    const result = state.budget;
    if (!result) {
      budgetFooter.hidden = true;
      return;
    }
    const display = result?.display;
    const details = display?.details ?? [];
    // The rebuild replaces the disclosure, so carry over its live open state
    // (its toggle event may not have fired yet) and keyboard focus on it.
    const previous = budgetFooter.querySelector('.budget-scopes');
    if (previous) budgetScopesOpen = previous.open;
    const summaryHadFocus = Boolean(previous) && document.activeElement === previous.querySelector('summary');
    const children = [el('h3', { class: 'budget-heading', text: 'Budget health' })];
    if (display?.footerDisplay) children.push(el('p', { class: 'budget-overall', text: display.footerDisplay }));
    if (display?.footerNote) children.push(el('p', { class: 'budget-note', text: display.footerNote }));
    if (details.length > BUDGET_COLLAPSE_AFTER) {
      const disclosure = el('details', { class: 'budget-scopes' },
        el('summary', { text: 'All budget scopes' }), ...budgetLists(details, 'h4'));
      disclosure.open = budgetScopesOpen;
      children.push(disclosure);
    } else if (details.length) {
      children.push(...budgetLists(details, 'h4'));
    }
    if (children.length === 1) children.push(el('p', { class: 'budget-empty', text: 'No budget data.' }));
    budgetFooter.replaceChildren(...children);
    budgetFooter.hidden = false;
    if (summaryHadFocus) budgetFooter.querySelector('.budget-scopes')?.querySelector('summary')?.focus();
  }

  // Sessions without a policy source have no policy state and show nothing.
  function renderPolicy(policy) {
    const text = JSON.stringify(policy?.state ? policy : null);
    // Every reconnect repeats the results. Rebuilding them would close the
    // lists the reader opened and announce them again.
    if (text === policyText) {
      // Equal totals can still hide a changed reason on one resource.
      refreshDetailPolicy({ keep: true });
      return false;
    }
    policyText = text;
    policyVersion += 1;
    state.policy = policy?.state ? policy : null;
    const missing = state.policy?.missing ?? [];
    policyStatus.replaceChildren(
      ...(state.policy ? [el('p', { class: 'visually-hidden', text: `Policy: ${state.policy.headline}` })] : []),
      ...missing.map((line) => el('p', { text: `Policy results missing from ${line}` })),
    );
    const rules = state.policy?.rules ?? [];
    policySection.hidden = rules.length === 0;
    policySection.replaceChildren(...(rules.length === 0 ? [] : [
      el('h3', { class: 'budget-heading', text: 'Policy results' }),
      policyTable(rules, (urn) => openDetail(urn)),
    ]));
    renderTotals();
    // The page query can fail, so old statuses go now and not with its answer.
    if (state.pageRows.some((row) => row.policyDisplay)) {
      state.pageRows = state.pageRows.map((row) => ({ ...row, policyDisplay: undefined }));
      renderTable();
    }
    refreshDetailPolicy();
    return true;
  }

  function policySections(outcomes) {
    if (!outcomes) {
      if (state.policy?.state !== 'checking') return [];
      return [el('h4', { text: 'Policy' }), el('p', { class: 'detail-note', text: 'The policy check is still running.' })];
    }
    if (outcomes.length === 0) {
      return [el('h4', { text: 'Policy' }), el('p', { class: 'detail-note', text: 'No policy rule applies to this resource.' })];
    }
    return [el('h4', { text: 'Policy' }), el('ul', { class: 'policy-outcomes' }, outcomes.map((outcome) => el('li', {},
      el('span', { class: policyClass(outcome.result), text: outcome.result }),
      ` ${[outcome.source, outcome.rule].filter(Boolean).join(' / ')}`,
      outcome.reason ? `: ${outcome.reason}` : '')))];
  }

  // An open detail follows the current results in place: focus and the rest of
  // the panel stay as they are.
  function refreshDetailPolicy({ keep = false } = {}) {
    if (detailPanel.hidden || !currentDetail || !detailPolicy.isConnected) return;
    const request = ++detailPolicyVersion;
    if (!keep) detailPolicy.replaceChildren(...policySections());
    if (state.policy?.state !== 'ready') return;
    const detail = detailVersion;
    const current = () => !aborter.signal.aborted && detail === detailVersion && request === detailPolicyVersion;
    api.get(`/api/overview/resource?urn=${encodeURIComponent(currentDetail.urn)}`, { signal: aborter.signal })
      .then((resp) => { if (current()) detailPolicy.replaceChildren(...policySections(resp.display?.policy)); })
      .catch((err) => {
        if (current()) detailPolicy.replaceChildren(el('p', { class: 'detail-note', text: `Unable to load the policy results. ${err.message}` }));
      });
  }

  function onPolicy(data) {
    // The rows carry their own status, so a new result needs the page again.
    if (renderPolicy(data)) runQuery();
  }

  function previewAllowed() {
    return state.runStatus.stateOnly && !state.runStatus.previewLoaded && state.ready && !state.loading && state.previewStatus !== 'running';
  }
  function renderRunStatus() {
    sourceWarning.hidden = !state.sourceWarning;
    sourceWarning.textContent = state.sourceWarning;
    const marked = state.runStatus.stateOnly && !state.runStatus.previewLoaded;
    const projected = headerRow.children[4];
    if (projected) projected.textContent = marked ? 'Projected*' : 'Projected';
    const showNote = marked && state.ready && !state.loading;
    stateNote.hidden = !showNote || !state.footnote;
    stateNote.textContent = showNote ? state.footnote : '';
    const showHint = showNote && state.runStatus.detectFailed;
    detectHint.hidden = !showHint;
    detectHint.textContent = showHint ? '(change detection failed)' : '';
    renderPreviewButton();
  }
  function applyRunStatus(data) {
    if (!data || typeof data !== 'object') return;
    if (data.parserSource) renderParserSource(data.parserSource);
    state.runStatus = mergeRunStatus(state.runStatus, data);
    state.footnote = typeof data.footnote === 'string' ? data.footnote : state.footnote;
    state.sourceWarning = typeof data.sourceWarning === 'string' ? data.sourceWarning : state.sourceWarning;
    if (data.previewLoaded) state.footnote = '';
    renderRunStatus();
  }
  function previewReasonText() {
    if (state.previewStatus === 'running') return '';
    if (previewAllowed()) return '';
    const { stateOnly, previewLoaded } = state.runStatus;
    if (previewLoaded) return 'Preview results are already loaded.';
    if (!stateOnly) return 'Planned changes are already included, so no preview is needed.';
    return 'Available once loading finishes.';
  }
  function renderPreviewButton() {
    const reason = previewReasonText();
    const running = state.previewStatus === 'running';
    previewButton.disabled = running || !previewAllowed();
    previewButton.textContent = running ? `Preview running… ${previewElapsedText()}` : 'Run preview';
    previewButton.setAttribute('aria-label', running ? 'Preview in progress' : 'Run an on-demand preview');
    if (reason) previewButton.setAttribute('title', reason);
    else previewButton.removeAttribute('title');
    previewReason.textContent = reason;
    previewReason.hidden = reason === '';
  }

  function previewElapsedText() {
    const extra = previewBase.at > 0 ? Date.now() - previewBase.at : 0;
    const ms = (state.previewElapsedMs ?? 0) + extra;
    return `${Math.round(ms / 1000)}s elapsed`;
  }

  function renderUnlockPrompt() {
    unlockPrompt.hidden = !state.passphraseRequired || passphraseDialog.isOpen;
  }

  function renderPushButton() {
    pushButton.hidden = !state.pushEnabled;
    if (!state.pushEnabled) {
      pushReason.hidden = true;
      pushReason.textContent = '';
      return;
    }
    const busy = state.pushRunning || state.pushPreviewPending;
    const available = state.pushAvailable && state.ready && !state.loading;
    pushButton.disabled = busy || !available;
    pushButton.textContent = state.pushRunning
      ? 'Pushing…'
      : state.pushPreviewPending
        ? 'Preparing push…'
        : 'Push to Pulumi Cloud';

    const reason = !state.ready || state.loading
      ? (state.pushUnavailableReason || 'Available once loading finishes.')
      : (!state.pushAvailable ? state.pushUnavailableReason : '');
    pushReason.textContent = reason;
    pushReason.hidden = reason === '';
    if (reason) pushButton.setAttribute('title', reason);
    else pushButton.removeAttribute('title');
  }

  function applyPushSnapshot(data) {
    if (!data || typeof data !== 'object') return;
    if (typeof data.pushEnabled === 'boolean') state.pushEnabled = data.pushEnabled;
    if (typeof data.pushAvailable === 'boolean') state.pushAvailable = data.pushAvailable;
    if (typeof data.pushUnavailableReason === 'string') state.pushUnavailableReason = data.pushUnavailableReason;
    else if (data.pushAvailable === true) state.pushUnavailableReason = '';
    if (typeof data.pushRunning === 'boolean') state.pushRunning = data.pushRunning;
    renderPushButton();
  }

  function showPushStatus(message, { isError = false, result = null, busy = false } = {}) {
    pushStatusMessage.textContent = message;
    pushStatusMessage.hidden = !message;
    pushStatus.replaceChildren(pushStatusMessage, ...outcomeTable(PUSH_RESULT_VIEW, result));
    pushStatus.className = isError ? 'push-status push-status-error' : 'push-status';
    pushStatusDismiss.hidden = !message || busy;
  }

  // Disabling the focused push button while a request runs drops keyboard
  // focus to the page body; return it to the button once it is usable again.
  function pushFocusLost() {
    const active = document.activeElement;
    return !active || active === document.body || active === pushButton;
  }

  function restorePushFocus() {
    if (aborter.signal.aborted) return;
    if (!pushButton.hidden && !pushButton.disabled) pushButton.focus();
    else heading.focus();
  }

  function showError(message) {
    errorBanner.textContent = message;
    errorBanner.hidden = false;
  }

  // --- Server interactions -------------------------------------------------

  function applyPage(resp) {
    if (!resp || typeof resp !== 'object') return;
    const rows = pick(resp, 'rows');
    if (Array.isArray(rows)) {
      state.pageRows = rows;
      for (const row of rows) {
        const urn = pick(row, 'urn');
        if (urn) state.rowsByUrn.set(urn, row);
      }
    }
    const totals = pick(resp, 'totals');
    if (totals) state.totals = totals;
    const page = pick(resp, 'page');
    if (typeof page === 'number') state.page = page;
    const totalPages = pick(resp, 'totalPages');
    if (typeof totalPages === 'number') state.totalPages = Math.max(totalPages, 1);
    const expanded = pick(resp, 'expanded');
    if (Array.isArray(expanded)) state.expanded = expanded;
    renderTable();
    // An omitted key means the stack has no included licenses.
    state.licenseCount = pick(resp, 'licenses')?.length ?? 0;
    renderTotals();
    renderPager();
  }

  async function runQuery() {
    const version = ++queryVersion;
    try {
      const resp = await api.post(
        '/api/overview/query',
        {
          filter: state.filter,
          sort: state.sort,
          page: state.page,
          expanded: state.expanded,
        },
        { signal: aborter.signal },
      );
      if (aborter.signal.aborted || version !== queryVersion) return;
      state.loading = false;
      applyPage(resp);
    } catch (err) {
      if (err.name === 'AbortError' || aborter.signal.aborted || version !== queryVersion) return;
      state.loading = false;
      showError(err.message);
      renderTable();
    }
  }

  async function toggleCluster(urn) {
    const version = ++queryVersion;
    const previous = state.expanded;
    const tentative = state.expanded.includes(urn)
      ? state.expanded.filter((u) => u !== urn)
      : [...state.expanded, urn];
    state.expanded = tentative;
    try {
      const resp = await api.post(
        '/api/overview/cluster/toggle',
        { urn, expanded: previous, filter: state.filter, sort: state.sort, page: state.page },
        { signal: aborter.signal },
      );
      if (aborter.signal.aborted || version !== queryVersion) return;
      state.expanded = Array.isArray(pick(resp, 'expanded')) ? resp.expanded : tentative;
      applyPage(resp);
    } catch (err) {
      if (err.name !== 'AbortError' && !aborter.signal.aborted && version === queryVersion) {
        state.expanded = previous;
        showError(err.message);
        runQuery();
      }
    }
  }

  function openDetail(urn, { from, back } = {}) {
    const version = ++detailVersion;
    const results = policyVersion;
    historyAbort?.abort();
    if (from) {
      detailTrail.push(from);
    } else if (!back) {
      detailTrail.length = 0;
      lastFocus = document.activeElement;
      detailLauncher = captureRowFocus();
    }
    detailPanel.replaceChildren(el('p', { class: 'view-loading', role: 'status', text: 'Loading detail…' }));
    detailPanel.hidden = false;
    api
      .get(`/api/overview/resource?urn=${encodeURIComponent(urn)}`, { signal: aborter.signal })
      .then((resp) => {
        if (!aborter.signal.aborted && version === detailVersion) {
          renderDetail(resp, urn);
          if (results !== policyVersion) refreshDetailPolicy();
          showResourceHistory(urn, version);
        }
      })
      .catch((err) => {
        if (err.name === 'AbortError' || aborter.signal.aborted || version !== detailVersion) return;
        detailPanel.replaceChildren(
          el('p', { class: 'error-banner', role: 'alert', text: err.message }),
          detailBackButton(),
          closeDetailButton(),
        );
      });
  }

  function closeDetailButton() {
    return el('button', {
      type: 'button',
      class: 'detail-close',
      text: 'Close detail',
      onclick: closeDetail,
    });
  }

  function detailBackButton() {
    const previous = detailTrail.at(-1);
    if (!previous) return null;
    return el('button', {
      type: 'button',
      class: 'detail-back',
      text: `Back to ${previous.name}`,
      onclick: () => {
        detailTrail.pop();
        openDetail(previous.urn, { back: true });
      },
    });
  }

  function showResourceHistory(urn, version) {
    historyAbort?.abort();
    historyAbort = new AbortController();
    appendResourceHistory(detailPanel, {
      get: (path, options) => api.get(path, options),
      id: urn,
      signal: historyAbort.signal,
      current: () => version === detailVersion && !detailPanel.hidden,
    });
  }

  function closeDetail() {
    detailVersion += 1;
    historyAbort?.abort();
    detailTrail.length = 0;
    detailPanel.hidden = true;
    detailPanel.replaceChildren();
    if (detailLauncher) restoreRowFocus(detailLauncher);
    else if (lastFocus?.isConnected && typeof lastFocus.focus === 'function') lastFocus.focus();
    else filterInput.focus();
  }

  // The server lists dependents by distance; order them so each follows its
  // tree parent (via) and the indent reads as nesting. Each entry carries the
  // connector text: a guide per ancestor level that has later siblings, then
  // a branch for the entry itself.
  function blastTreeOrder(radius) {
    const children = new Map();
    for (const d of radius.dependents) {
      if (!children.has(d.via)) children.set(d.via, []);
      children.get(d.via).push(d);
    }
    const ordered = [];
    const walk = (parent, guides) => {
      const siblings = children.get(parent) ?? [];
      siblings.forEach((d, index) => {
        const last = index === siblings.length - 1;
        ordered.push({ dependent: d, guides: guides + (last ? '\u2514 ' : '\u251c ') });
        walk(d.urn, guides + (last ? '  ' : '\u2502 '));
      });
    };
    walk(radius.urn, '');
    return ordered;
  }

  function blastRadiusSection(radius, onOpen) {
    if (!radius) return [];
    const heading = el('h4', { text: 'Blast radius' });
    if (!radius.available) {
      return [heading, el('p', { class: 'detail-note', text: 'Dependency information is not available' })];
    }
    const dependents = radius.dependents ?? [];
    // The note sits outside the sticky caption so it can wrap and stay readable
    // on a narrow screen, after the tree as in the terminal.
    const note = radius.noteDisplay ? [el('p', { class: 'detail-note blast-note', text: radius.noteDisplay })] : [];
    if (dependents.length === 0) {
      return [heading, el('p', { class: 'detail-note', text: 'Nothing depends on this resource' }), ...note];
    }
    const summary = radius.summaryDisplay ?? '';
    const caption = el('caption', {}, el('span', { class: 'blast-summary', title: summary, text: summary }));
    return [
      heading,
      el('div', { class: 'table-wrap blast-scroll', tabindex: '0', role: 'region', 'aria-label': 'Blast radius dependents' },
        el('table', { class: 'detail-table blast-table' },
          caption,
          el('thead', {},
            el('tr', {},
              el('th', { scope: 'col', text: 'Resource' }),
              el('th', { scope: 'col', class: 'blast-type', text: 'Type' }),
              el('th', { scope: 'col', text: 'Status' }),
              el('th', { scope: 'col', class: 'col-num', text: 'Monthly' }))),
          el('tbody', {},
            blastTreeOrder(radius).map(({ dependent: d, guides }) =>
              el('tr', {},
                el('th', { scope: 'row', class: 'blast-name' },
                  el('span', { class: 'blast-guides', 'aria-hidden': 'true', text: guides }),
                  d.component
                    ? el('span', { class: 'blast-component', text: d.displayName })
                    : el('button', { type: 'button', class: 'blast-link', text: d.displayName, onclick: () => onOpen(d.urn) }),
                  el('span', { class: 'visually-hidden', text: `Level ${d.depth}` })),
                el('td', { class: 'blast-type', title: d.type ?? '', text: d.type ?? '' }),
                el('td', { class: `blast-status blast-status-${d.statusLabel || 'active'}`, text: d.statusLabel ?? '' }),
                el('td', { class: 'col-num', text: d.monthlyDisplay ?? '' })))))),
      ...note,
    ];
  }

  function renderDetail(resp, urn) {
    const row =
      resp && typeof resp === 'object' && resp.urn !== undefined
        ? resp
        : pick(resp, 'row', 'resource') ?? {};
    const title = pick(row, 'displayName') ?? urn;
    currentDetail = { urn, name: title };
    const children = [
      el('div', { class: 'detail-header' },
        el('h3', { tabindex: '-1', text: title }),
        el('div', { class: 'detail-actions' }, detailBackButton(), closeDetailButton())),
      el('dl', { class: 'detail-list' },
        ...[
          [urn.startsWith('urn:') ? 'URN' : 'Address', urn],
          ['Type', pick(row, 'type')],
          ['Declared at', declaredAtRow(resp.display)],
          ['Status', pick(row, 'statusDisplay')],
          ['Actual MTD', pick(row, 'actualDisplay')],
          ['Projected', priceUnavailable(row) ? 'Price unavailable' : pick(row, 'projectedDisplay')],
          ['Pricing', pick(row, 'spotDisplay')],
          ['Support', pick(row, 'supportDisplay')],
          ['Lifetime cost', pick(row, 'lifetimeDisplay')],
          ['Basis', pick(row, 'basisDisplay')],
          ['Basis note', pick(row, 'basisNote')],
          ['Billed', resp.display?.billedCostDisplay],
          ['Calculated', resp.display?.calculatedCostDisplay],
          ['Billed through', resp.display?.billedThrough],
          ['Calculated note', resp.display?.calculatedNote],
          ['Delta', pick(row, 'deltaDisplay')],
          ['Drift', pick(row, 'driftDisplay')],
        ]
          .filter(([, value]) => value !== undefined && value !== '' && !(Array.isArray(value) && value.length === 0))
          .flatMap(([label, value]) => {
            if (label === 'Declared at') return value;
            const term = el('dt', { text: label });
            if (label === 'Pricing') return [term, el('dd', {}, spotBadge(String(value)))];
            return [term, el('dd', { text: String(value) })];
          })),
    ];

    const diffs = pick(row, 'propertyDiffs');
    for (const [key, title] of [['actualBreakdown', 'Actual cost breakdown'], ['projectedBreakdown', 'Projected cost breakdown']]) {
      const values = resp.display?.[key];
      if (values?.length) children.push(el('h4', { text: title }), el('dl', { class: 'detail-list breakdown-list' },
        values.flatMap(item => [el('dt', { text: item.name }), el('dd', { text: item.costDisplay })])));
    }
    for (const [key, title] of [['impact', 'Cost impact'], ['drift', 'Cost drift']]) {
      const fields = resp.display?.[key];
      if (fields?.length) children.push(el('h4', { text: title }), el('dl', { class: 'detail-list' },
        fields.flatMap(field => [el('dt', { text: field.name }), el('dd', { text: field.value })])));
    }
    if (Array.isArray(diffs) && diffs.length > 0) {
      children.push(
        el('h4', { text: 'Property changes' }),
        el('div', { class: 'table-wrap' },
          el('table', { class: 'detail-table' },
            el('thead', {},
              el('tr', {},
                el('th', { scope: 'col', text: 'Property' }),
                el('th', { scope: 'col', text: 'Before' }),
                el('th', { scope: 'col', text: 'After' }))),
            el('tbody', {},
              diffs.map((d) =>
                el('tr', {},
                  el('td', { text: pick(d, 'key') ?? '' }),
                  el('td', { text: pick(d, 'oldValue') ?? '' }),
                  el('td', { text: pick(d, 'newValue') ?? '' })))))),
      );
    }

    const warnings = pick(row, 'warnings');
    if (Array.isArray(warnings) && warnings.length > 0) {
      children.push(
        el('h4', { text: 'Warnings' }),
        el('ul', { class: 'detail-warnings' }, warnings.map((w) => el('li', { text: String(w) }))),
      );
    }

    const unpriced = resp.display?.unpriced;
    if (unpriced?.length) {
      children.push(
        el('h4', { text: 'Not priced' }),
        el('ul', { class: 'detail-warnings' }, unpriced.map((line) => el('li', { text: String(line) }))),
      );
    }

    const error = pick(row, 'error');
    if (error && typeof error === 'object') {
      children.push(
        el('h4', { text: 'Error' }),
        el('p', { class: 'error-banner', text: pick(error, 'message') ?? String(error) }),
      );
    }

    detailPolicy.replaceChildren(...policySections(resp.display?.policy));
    children.push(detailPolicy);

    const recs = pick(resp, 'activeRecommendations');
    if (Array.isArray(recs) && recs.length > 0) {
      const list = el('ul', { class: 'detail-recs' });
      for (const entry of recs) {
        const rec = entry.recommendation;
        const action = entry.actionDisplay;
        const description = pick(rec, 'description');
        list.append(
          el('li', {},
            el('span', { class: 'rec-type', text: action ? `[${action}] ` : '' }),
            el('span', { text: description ?? '' }),
            el('span', { class: 'rec-savings', text: entry.savingsDisplay ? ` — ${entry.savingsDisplay}` : '' }),
            spotBadge(entry.spotDisplay)),
        );
      }
      children.push(el('h4', { text: 'Recommendations' }), list);
    }

    children.push(...blastRadiusSection(resp.blastRadius, (dependentUrn) => openDetail(dependentUrn, { from: currentDetail })));

    if (resp.budgetDisplay?.details?.length) children.push(el('h4', { text: 'Budget status' }), ...budgetLists(resp.budgetDisplay.details, 'h5'));

    detailPanel.replaceChildren(...children);
    detailPanel.querySelector('h3')?.focus();
  }

  async function triggerPreview() {
    state.previewStatus = 'running';
    state.previewElapsedMs = 0;
    previewBase = { at: Date.now() };
    renderPreviewButton();
    startPreviewTimer();
    try {
      // 202 means attached to an already-running preview; both are fine.
      await api.post('/api/overview/preview', {}, { signal: aborter.signal });
    } catch (err) {
      if (err.name === 'AbortError') return;
      state.previewStatus = null;
      stopPreviewTimer();
      renderPreviewButton();
      showError(err.message);
    }
  }

  function startPreviewTimer() {
    stopPreviewTimer();
    previewTimer = setInterval(() => {
      if (state.previewStatus === 'running') renderPreviewButton();
    }, 1000);
  }

  function stopPreviewTimer() {
    if (previewTimer !== null) {
      clearInterval(previewTimer);
      previewTimer = null;
    }
  }

  // --- Passphrase modal -----------------------------------------------------

  function buildPassphraseDialog() {
    const input = el('input', {
      id: 'passphrase-input',
      type: 'password',
      autocomplete: 'off',
      'aria-describedby': 'passphrase-error',
    });
    const errorText = el('p', { id: 'passphrase-error', class: 'dialog-error', role: 'alert' });
    errorText.hidden = true;
    const stackLine = el('p', { class: 'dialog-stack' });
    const submit = el('button', { type: 'submit', class: 'dialog-submit', text: 'Unlock' });
    const cancel = el('button', { type: 'button', class: 'dialog-cancel', text: 'Cancel' });

    const form = el(
      'form',
      { class: 'passphrase-form' },
      el('h3', { id: 'passphrase-title', text: 'Encrypted stack' }),
      stackLine,
      el('label', { for: 'passphrase-input', text: 'Passphrase' }),
      input,
      errorText,
      el('div', { class: 'dialog-actions' }, submit, cancel),
    );
    const dialog = el('dialog', { class: 'passphrase-dialog', 'aria-labelledby': 'passphrase-title' }, form);

    let busy = false;
    let promptVersion = 0;
    form.addEventListener('submit', async (event) => {
      event.preventDefault();
      if (busy) return;
      const passphrase = input.value;
      const version = promptVersion;
      const requirement = stream.passphraseGeneration;
      // An empty passphrase is valid: Pulumi stacks can be created with one.
      busy = true;
      submit.disabled = true;
      errorText.hidden = true;
      try {
        await api.post('/api/passphrase', { passphrase }, { signal: aborter.signal });
        stream.acceptPassphrase(requirement);
        if (version === promptVersion && !aborter.signal.aborted) {
          // A newer prompt that arrived meanwhile keeps the requirement.
          state.passphraseRequired = stream.snapshot?.passphraseRequired === true;
          dialog.close();
        }
      } catch (err) {
        if (err.name !== 'AbortError' && version === promptVersion && !aborter.signal.aborted) {
          errorText.textContent = err.message;
          errorText.hidden = false;
        }
      } finally {
        if (version === promptVersion) {
          busy = false;
          submit.disabled = false;
          input.value = '';
        }
      }
    });
    cancel.addEventListener('click', () => dialog.close());
    dialog.addEventListener('close', () => {
      if (dialog.open) return;
      promptVersion += 1;
      input.value = '';
      busy = false;
      submit.disabled = false;
      renderUnlockPrompt();
    });

    return {
      dialog,
      close() {
        if (dialog.open) dialog.close();
      },
      open(stack) {
        promptVersion += 1;
        busy = false;
        submit.disabled = false;
        stackLine.textContent = stack
          ? `The stack "${stack}" is passphrase-protected.`
          : 'The stack is passphrase-protected.';
        if (!dialog.open) errorText.hidden = true;
        input.value = '';
        if (!dialog.open) dialog.showModal();
        renderUnlockPrompt();
        input.focus();
      },
      fail(message) {
        errorText.textContent = message;
        errorText.hidden = false;
      },
      get isOpen() {
        return dialog.open;
      },
    };
  }

  function buildPushDialog() {
    const stackSummary = el('dd', { class: 'push-dialog-stack' });
    const coverageSummary = el('dd', { class: 'push-dialog-coverage' });
    const basisTerm = el('dt', { text: 'Basis' });
    const basisSummary = el('dd', { class: 'push-dialog-basis' });
    const summaryList = el('dl', { class: 'push-dialog-summary' });
    const summaryItems = [el('dt', { text: 'Stack' }), stackSummary, el('dt', { text: 'Coverage' }), coverageSummary];
    summaryList.replaceChildren(...summaryItems);
    const items = el('div', { class: 'push-dialog-items' });
    const description = el('p', { id: 'push-dialog-description', class: 'dialog-stack' });
    const errorText = el('p', { class: 'dialog-error', role: 'alert' });
    errorText.hidden = true;
    const confirmBtn = el('button', { type: 'button', class: 'dialog-submit push-confirm', text: 'Confirm push' });
    const cancelBtn = el('button', { type: 'button', class: 'dialog-cancel push-cancel', text: 'Cancel' });

    const dialog = el(
      'dialog',
      { class: 'passphrase-dialog push-dialog', 'aria-labelledby': 'push-dialog-title', 'aria-describedby': 'push-dialog-description' },
      el('div', { class: 'push-dialog-content' },
        el('h3', { id: 'push-dialog-title', text: 'Push deployed costs to Pulumi Cloud' }),
        description,
        summaryList,
        items,
        errorText,
        el('div', { class: 'dialog-actions' }, confirmBtn, cancelBtn)),
    );

    let submitting = false;
    let lastPreview = null;

    // The dialog shows one server result at a time: the dry-run preview, or
    // the attempt that reported item outcomes.
    function showResult(result, view) {
      const display = pushDisplay(result);
      description.textContent = view.description;
      stackSummary.textContent = pick(display, 'stack') ?? '';
      coverageSummary.textContent = pick(display, 'coverage') ?? '';
      const basisNote = pick(display, 'basisNote') ?? '';
      basisSummary.textContent = basisNote;
      summaryList.replaceChildren(...summaryItems, ...(basisNote ? [basisTerm, basisSummary] : []));
      items.replaceChildren(...outcomeTable(view, result));
    }

    cancelBtn.addEventListener('click', () => {
      if (!submitting) dialog.close();
    });
    // Escape must not dismiss a write in flight any more than Cancel can.
    // Chrome closes the dialog on a repeated Escape without firing cancel,
    // so the keydown is cancelled too. It is caught on the document because
    // the disabled Confirm button leaves focus on the body.
    dialog.addEventListener('cancel', (event) => {
      if (submitting) event.preventDefault();
    });
    function holdEscapeWhileSubmitting(event) {
      if (submitting && event.key === 'Escape') event.preventDefault();
    }
    document.addEventListener('keydown', holdEscapeWhileSubmitting);
    unsubs.push(() => document.removeEventListener('keydown', holdEscapeWhileSubmitting));
    dialog.addEventListener('close', restorePushFocus);
    confirmBtn.addEventListener('click', async () => {
      if (submitting) return;
      submitting = true;
      state.pushRunning = true;
      confirmBtn.disabled = true;
      cancelBtn.disabled = true;
      errorText.hidden = true;
      renderPushButton();
      showPushStatus('Pushing deployed costs to Pulumi Cloud…', { busy: true });
      try {
        const res = await api.post('/api/overview/push', {}, { signal: aborter.signal });
        if (aborter.signal.aborted) return;
        // Close first: the modal makes the status region inert, and a live
        // region that changes while inert is never announced.
        dialog.close();
        showPushStatus('Push complete.', { result: res });
      } catch (err) {
        if (err.name === 'AbortError' || aborter.signal.aborted) return;
        errorText.textContent = err.message;
        errorText.hidden = false;
        if (pushOutcomes(err?.data).length > 0) showResult(err.data, PUSH_RESULT_VIEW);
        else showResult(lastPreview, PUSH_PREVIEW_VIEW);
        showPushStatus(err.message, { isError: true, result: err?.data });
      } finally {
        submitting = false;
        state.pushRunning = false;
        confirmBtn.disabled = false;
        cancelBtn.disabled = false;
        renderPushButton();
        if (!dialog.open) restorePushFocus();
        else if (!aborter.signal.aborted) confirmBtn.focus();
      }
    });

    return {
      dialog,
      open(preview) {
        errorText.hidden = true;
        errorText.textContent = '';
        lastPreview = preview;
        showResult(preview, PUSH_PREVIEW_VIEW);
        if (!dialog.open) dialog.showModal();
        confirmBtn.focus();
      },
      get isOpen() {
        return dialog.open;
      },
    };
  }

  async function triggerPushPreview() {
    if (state.pushPreviewPending || state.pushRunning) return;
    const hadFocus = document.activeElement === pushButton;
    state.pushPreviewPending = true;
    renderPushButton();
    try {
      const preview = await api.post('/api/overview/push/preview', {}, { signal: aborter.signal });
      if (!aborter.signal.aborted) pushDialog.open(preview);
    } catch (err) {
      if (err.name === 'AbortError' || aborter.signal.aborted) return;
      showPushStatus(err.message, { isError: true });
    } finally {
      state.pushPreviewPending = false;
      renderPushButton();
      if (hadFocus && !pushDialog.isOpen && pushFocusLost()) restorePushFocus();
    }
  }

  function dismissPushStatus() {
    showPushStatus('');
    restorePushFocus();
  }

  // --- SSE event handlers ----------------------------------------------------

  function onSnapshot(data) {
    state.ready = Boolean(data?.ready);
    state.loading = !state.ready;
    registerExport.setReady(state.ready);
    state.phases.clear();
    state.rowsByUrn.clear();
    const phases = pick(data, 'phases');
    if (Array.isArray(phases)) {
      for (const p of phases) {
        const num = pick(p, 'phase');
        if (typeof num === 'number') {
          state.phases.set(num, { name: pick(p, 'name'), status: pick(p, 'status') });
        }
      }
    }
    const rows = pick(data, 'rows');
    if (Array.isArray(rows)) {
      for (const row of rows) {
        const urn = pick(row, 'urn');
        if (urn) state.rowsByUrn.set(urn, row);
      }
    }
    const totals = pick(data, 'totals');
    if (totals) state.totals = totals;
    const budget = pick(data, 'budget');
    if (budget) {
      budgetVersion += 1;
      state.budget = budget;
    }
    setExpansionNotes(pick(data, 'expansionNotes'));
    renderPolicy(data.policy);
    renderPhases();
    renderTotals();
    renderBudget();
    if (data?.progress) onProgress(data.progress);
    if (data?.preview) onPreview(data.preview);
    if (Array.isArray(data?.errors)) {
      state.errorPhase = null;
      errorBanner.hidden = true;
      errorBanner.textContent = '';
      for (const error of data.errors) onError(error);
    }
    // Every reconnect, including a hidden tab's resume, sends a snapshot. One
    // that repeats a known requirement must not reopen a cancelled prompt or
    // clear typed text; only a passphrase_required rejection reopens it.
    if (data?.passphraseRequired) {
      if (state.passphraseRequired) renderUnlockPrompt();
      else onPassphraseRequired({ stack: data.stack });
    } else if (data?.passphraseRequired === false) {
      state.passphraseRequired = false;
      passphraseDialog.close();
      renderUnlockPrompt();
    }
    if (!data.parserSource) renderParserSource(null);
    applyRunStatus(data);
    applyPushSnapshot(data);
    runQuery();
  }

  function onPhase(data) {
    const num = pick(data, 'phase');
    if (typeof num !== 'number') return;
    state.phases.set(num, { name: pick(data, 'name'), status: pick(data, 'status') });
    // An on-demand preview re-emits its phase after ready; that must not
    // reopen the initial load, which only ready or a query clears.
    state.loading = !state.ready;
    if ((data.status === 'active' || data.status === 'done') && state.errorPhase === num) {
      state.errorPhase = null;
      errorBanner.hidden = true;
      errorBanner.textContent = '';
    }
    renderPhases();
  }

  function onRow(row) {
    const urn = pick(row, 'urn');
    if (!urn) return;
    state.rowsByUrn.set(urn, row);
    const index = state.pageRows.findIndex((r) => pick(r, 'urn') === urn);
    if (index >= 0) {
      state.pageRows[index] = row;
      const existing = tbody.querySelector(`tr[data-urn="${CSS.escape(urn)}"]`);
      if (syncOptionalColumns()) renderTable();
      else if (existing) {
        const focus = captureRowFocus();
        existing.replaceWith(renderRow(row));
        restoreRowFocus(focus);
      }
    }
    // Ask the shared Go view model for the current page as enrichment can
    // change ordering, filter matches, and previously unseen rows.
    if (queryTimer === null) {
      queryTimer = setTimeout(() => { queryTimer = null; runQuery(); }, 50);
    }
  }

  function onProgress(data) {
    const loaded = pick(data, 'loaded');
    const total = pick(data, 'total');
    if (typeof loaded === 'number' && typeof total === 'number') {
      state.progress = { loaded, total };
      renderProgress();
    }
  }

  function onBudget(data) {
    budgetVersion += 1;
    state.budget = data;
    renderBudget();
  }

  function onError(data) {
    state.errorPhase = typeof data?.phase === 'number' ? data.phase : null;
    const message = pick(data, 'message') ?? 'An unknown error occurred.';
    const phase = pick(data, 'phase');
    const text = typeof phase === 'number' ? `Phase ${phase}: ${message}` : message;
    if (passphraseDialog.isOpen) {
      passphraseDialog.fail(message);
    } else {
      showError(text);
    }
    if (typeof phase === 'number' && state.phases.has(phase)) {
      const info = state.phases.get(phase);
      state.phases.set(phase, { ...info, status: 'error' });
      renderPhases();
    }
  }

  // Cluster-expansion footnotes stay visible after loading: one can explain
  // why live expansion was skipped.
  function setExpansionNotes(notes) {
    state.expansionNotes = Array.isArray(notes) ? notes.filter((n) => typeof n === 'string') : [];
    expansionNote.hidden = state.expansionNotes.length === 0;
    expansionNote.textContent = state.expansionNotes.map((n) => `† ${n}`).join(' ');
  }

  function onExpansion(data) {
    const rows = pick(data, 'rows');
    if (Array.isArray(rows)) {
      state.rowsByUrn.clear();
      for (const row of rows) {
        const urn = pick(row, 'urn');
        if (urn) state.rowsByUrn.set(urn, row);
      }
    }
    setExpansionNotes(pick(data, 'notes'));
    runQuery();
  }

  function onReady(data) {
    if (state.errorPhase !== null) {
      state.errorPhase = null;
      errorBanner.hidden = true;
      errorBanner.textContent = '';
    }
    const totals = pick(data, 'totals');
    if (totals) state.totals = totals;
    state.ready = true;
    state.loading = false;
    registerExport.setReady(true);
    state.passphraseRequired = false;
    renderUnlockPrompt();
    for (const [phase, info] of state.phases) {
      if (info.status === 'active') state.phases.set(phase, { ...info, status: 'done' });
    }
    renderPhases();
    renderProgress();
    renderTotals();
    renderRunStatus();
    renderPushButton();
    runQuery();
  }

  function onPassphraseRequired(data) {
    state.passphraseRequired = true;
    const stack = pick(data, 'stack');
    if (stack) state.passphraseStack = stack;
    passphraseDialog.open(state.passphraseStack);
    // A rejection can arrive after the POST was accepted and the previous
    // dialog closed. Keep that error next to the retry input as well.
    if (!errorBanner.hidden) {
      passphraseDialog.fail(errorBanner.textContent);
      errorBanner.hidden = true;
    }
  }

  function onPreview(data) {
    const status = pick(data, 'status');
    const elapsedMs = pick(data, 'elapsedMs');
    if (typeof elapsedMs === 'number') {
      state.previewElapsedMs = elapsedMs;
      previewBase.at = Date.now();
    }
    const rows = pick(data, 'rows');
    if (Array.isArray(rows)) {
      for (const row of rows) {
        const urn = pick(row, 'urn');
        if (urn) state.rowsByUrn.set(urn, row);
      }
      state.previewStatus = 'done';
      stopPreviewTimer();
      renderPreviewButton();
      runQuery();
      return;
    }
    if (status === 'running' || status === 'started') {
      state.previewStatus = 'running';
      startPreviewTimer();
    } else if (status) {
      state.previewStatus = status === 'error' || status === 'failed' ? null : status;
      if (state.previewStatus !== 'running') stopPreviewTimer();
      if (status === 'error' || status === 'failed') {
        showError('Preview failed.');
        state.previewStatus = null;
      }
    }
    renderPreviewButton();
  }

  // --- Wiring ----------------------------------------------------------------

  for (const [event, handler] of [
    ['snapshot', onSnapshot],
    ['phase', onPhase],
    ['row', onRow],
    ['progress', onProgress],
    ['budget', onBudget],
    ['policy', onPolicy],
    ['error', onError],
    ['expansion', onExpansion],
    ['ready', onReady],
    ['passphrase_required', onPassphraseRequired],
    ['preview', onPreview],
    ['run_status', applyRunStatus],
  ]) {
    unsubs.push(stream.on(event, handler));
  }

  filterInput.addEventListener('input', () => {
    clearTimeout(filterTimer);
    filterTimer = setTimeout(() => {
      state.filter = filterInput.value;
      state.page = 1;
      runQuery();
    }, FILTER_DEBOUNCE_MS);
  });
  filterInput.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      filterInput.value = '';
      state.filter = '';
      state.page = 1;
      runQuery();
    }
  });

  sortButton.addEventListener('click', () => {
    const index = SORT_CYCLE.indexOf(state.sort);
    state.sort = SORT_CYCLE[(index + 1) % SORT_CYCLE.length];
    sortButton.textContent = `Sort: ${SORT_LABELS[state.sort]}`;
    sortButton.setAttribute(
      'aria-label',
      `Cycle sort field. Currently sorting by ${SORT_LABELS[state.sort]}`,
    );
    state.page = 1;
    runQuery();
  });

  prevButton.addEventListener('click', () => {
    if (state.page > 1) {
      state.page -= 1;
      runQuery();
    }
  });
  nextButton.addEventListener('click', () => {
    if (state.page < state.totalPages) {
      state.page += 1;
      runQuery();
    }
  });

  previewButton.addEventListener('click', triggerPreview);
  pushButton.addEventListener('click', triggerPushPreview);
  pushStatusDismiss.addEventListener('click', dismissPushStatus);
  unlockButton.addEventListener('click', () => passphraseDialog.open(state.passphraseStack));

  document.addEventListener('keydown', onEscape);
  // Escape belongs to an open modal dialog, never to the detail behind it.
  function onEscape(event) {
    if (pushDialog.isOpen || passphraseDialog.isOpen) return;
    if (event.key === 'Escape' && !detailPanel.hidden) closeDetail();
  }
  unsubs.push(() => document.removeEventListener('keydown', onEscape));

  function onFocusIn(event) {
    if (!pendingUnpricedFocus) return;
    if (event.target !== heading && event.target !== unpricedAnchor) {
      pendingUnpricedFocus = false;
    }
  }
  document.addEventListener('focusin', onFocusIn);
  unsubs.push(() => document.removeEventListener('focusin', onFocusIn));

  renderPhases();
  renderTable();
  renderPager();
  renderPreviewButton();
  renderPushButton();
  if (stream.snapshot) onSnapshot(stream.snapshot);
  else runQuery();
  if (!state.budget) {
    const version = budgetVersion;
    api
      .get('/api/overview/budget', { signal: aborter.signal })
      .then((resp) => {
        if (resp && !aborter.signal.aborted && version === budgetVersion) {
          state.budget = resp;
          renderBudget();
        }
      })
      .catch(() => {
        // Budget data is optional; the SSE budget event may still deliver it.
      });
  }

  if (ctx.resource) {
    openDetail(ctx.resource);
    // The view that opened this detail is gone, so closing it goes here.
    lastFocus = heading;
    detailLauncher = null;
  }

  return {
    focusTarget() {
      if (ctx.returnTo !== 'unpriced') return null;
      if (!unpricedLink.hidden && unpricedAnchor.isConnected) {
        pendingUnpricedFocus = false;
        return unpricedAnchor;
      }
      if (!state.ready) pendingUnpricedFocus = true;
      return null;
    },
    unmount() {
      pendingUnpricedFocus = false;
      for (const unsub of unsubs) unsub();
      clearTimeout(filterTimer);
      clearTimeout(queryTimer);
      stopPreviewTimer();
      aborter.abort();
      historyAbort?.abort();
      if (passphraseDialog.isOpen) passphraseDialog.dialog.close();
      if (pushDialog.isOpen) pushDialog.dialog.close();
    },
  };
}
