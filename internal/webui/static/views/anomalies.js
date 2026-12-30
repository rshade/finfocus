import { el } from '../app.js';
import { appendResourceBlame } from '../blame.js';
import { identifierNodes } from '../text-breaks.js';

// Every amount, percentage, period, method, and scope shown here is display
// text from the server (internal/viewmodel). This view only fetches the list
// and renders it.
const ABSENT = '—';
const ALSO_VENDOR_SUFFIX = ' +vendor';
const ALSO_VENDOR_TEXT = 'A vendor anomaly also flagged this resource.';
const ONGOING_SUFFIX = ' – ongoing';
const ONGOING_WORD = 'ongoing';
const shown = text => text || ABSENT;
const utcDate = date => date.toISOString().slice(0, 10);

// blameWindow returns the UTC dates of an anomaly's period, or nothing for a
// missing or zero one, so the server's default window applies. A period still
// open ends today: the server rejects a future date.
function blameWindow(period) {
  const unset = value => !value || value.startsWith('0001-01-01');
  if (unset(period?.start) || unset(period?.end)) return {};
  const end = utcDate(new Date(period.end));
  const today = utcDate(new Date());
  return { from: utcDate(new Date(period.start)), to: end > today ? today : end };
}

const headerRow = columns => el('tr', {}, ...columns.map(([text, cls]) =>
  el('th', { scope: 'col', class: cls === 'col-num' ? cls : '', text })));

const numCell = key => item => el('td', { class: 'col-num', text: item.display?.[key] });

export function mount(container, { api, stream }) {
  let alive = true, version = 0, queryAbort;
  let activeBtn = null, activeTip = null, activeWrap = null, pinnedTip = null, tipSeq = 0;
  let quietFocus = false;
  const tipParts = new WeakMap();
  let detailVersion = 0, detailAbort, launcher, launcherID;

  function closeTip(tip) {
    if (!tip) return;
    delete tip.dataset.open;
    if (tip.style) {
      tip.style.left = '';
      tip.style.top = '';
    }
    if (activeTip === tip) {
      activeTip = null;
      activeBtn = null;
      activeWrap = null;
      pinnedTip = null;
    }
  }

  function closeActiveTip() {
    if (activeTip) closeTip(activeTip);
  }

  function positionTip(btn, tip) {
    if (typeof btn.getBoundingClientRect === 'function' &&
        typeof tip.getBoundingClientRect === 'function' &&
        typeof window !== 'undefined') {
      const rect = btn.getBoundingClientRect();
      const tipRect = tip.getBoundingClientRect();
      const pad = 8;
      const gap = 6;
      let top = rect.bottom + gap;
      if (top + tipRect.height > window.innerHeight - pad && rect.top - gap - tipRect.height >= pad) {
        top = rect.top - gap - tipRect.height;
      }
      let left = rect.left;
      const maxLeft = window.innerWidth - tipRect.width - pad;
      if (left > maxLeft) left = maxLeft;
      if (left < pad) left = pad;
      tip.style.left = `${left}px`;
      tip.style.top = `${top}px`;
    }
  }

  function openTip(btn, tip, tipWrap) {
    if (activeTip && activeTip !== tip) closeTip(activeTip);
    tip.dataset.open = 'true';
    activeBtn = btn;
    activeTip = tip;
    activeWrap = tipWrap;
    positionTip(btn, tip);
  }

  function methodCell(item) {
    const raw = item.display?.method ?? '';
    if (!raw) return el('td', { class: 'col-method', text: ABSENT });
    const hasAlso = Array.isArray(item.alsoFlagged) && item.alsoFlagged.length > 0;
    const base = hasAlso && raw.endsWith(ALSO_VENDOR_SUFFIX)
      ? raw.slice(0, -ALSO_VENDOR_SUFFIX.length)
      : raw;
    const parts = [];
    if (item.method === 'vendor') {
      if (base === 'vendor') {
        parts.push(el('span', { class: 'anomaly-method-badge anomaly-method-vendor', text: 'vendor' }));
      } else if (base.startsWith('vendor ')) {
        parts.push(
          el('span', { class: 'anomaly-method-badge anomaly-method-vendor', text: 'vendor' }),
          el('span', { class: 'anomaly-method-source', text: base.slice('vendor'.length) }),
        );
      } else {
        parts.push(el('span', { class: 'anomaly-method-badge anomaly-method-vendor', text: base }));
      }
    } else {
      parts.push(el('span', { class: 'anomaly-method-label', text: base }));
    }
    if (hasAlso) {
      const tipId = `anomaly-also-tip-${++tipSeq}`;
      const btn = el('button', {
        type: 'button',
        class: 'anomaly-also-vendor',
        'aria-describedby': tipId,
        dataset: { alsoResource: item.resource },
        text: '+vendor',
      });
      const tip = el('span', {
        id: tipId,
        role: 'tooltip',
        class: 'anomaly-tooltip',
        text: ALSO_VENDOR_TEXT,
      });
      const tipWrap = el('span', { class: 'anomaly-also-wrap' }, btn, ' ', tip);
      tipParts.set(btn, { tip, tipWrap });
      btn.addEventListener('focus', () => { if (!quietFocus) openTip(btn, tip, tipWrap); });
      btn.addEventListener('blur', () => closeTip(tip));
      btn.addEventListener('click', () => {
        if (activeTip === tip && pinnedTip === tip) {
          closeTip(tip);
        } else {
          openTip(btn, tip, tipWrap);
          pinnedTip = tip;
        }
      });
      tipWrap.addEventListener('mouseenter', () => openTip(btn, tip, tipWrap));
      tipWrap.addEventListener('mouseleave', () => {
        if (document.activeElement !== btn && pinnedTip !== tip) closeTip(tip);
      });
      parts.push(' ', tipWrap);
    }
    return el('td', { class: 'col-method' }, ...parts);
  }

  function periodCell(item) {
    const raw = item.display?.period;
    if (!raw) return el('td', { class: 'col-period', text: ABSENT });
    if (item.vendor?.ongoing !== true) return el('td', { class: 'col-period', text: raw });
    if (raw.endsWith(ONGOING_SUFFIX)) {
      const prefix = raw.slice(0, -ONGOING_WORD.length);
      return el('td', { class: 'col-period anomaly-period-ongoing' },
        el('span', { class: 'anomaly-period-start', text: prefix }),
        el('span', { class: 'anomaly-ongoing-badge', title: 'Anomaly window is still open', text: ONGOING_WORD }));
    }
    return el('td', { class: 'col-period anomaly-period-ongoing' },
      el('span', { class: 'anomaly-ongoing-badge', title: 'Anomaly window is still open', text: raw }));
  }

  function scopeCell(item) {
    const raw = item.display?.scope;
    const attrs = raw
      ? { class: 'anomaly-scope', title: raw, text: raw }
      : { class: 'anomaly-scope', text: ABSENT };
    return el('td', { class: 'col-resource col-scope' }, el('span', attrs));
  }

  function resourceCell(item) {
    const button = el('button', { type: 'button', class: 'detail-button', dataset: { id: item.resource } },
      ...identifierNodes(item.resource));
    button.addEventListener('click', () => showBlame(item, button));
    return el('td', { class: 'col-resource' }, button);
  }

  const AMOUNT_COLUMNS = [
    ['Period', '', periodCell],
    ['Baseline', 'col-num', numCell('baseline')],
    ['Observed', 'col-num', numCell('observed')],
    ['Deviation', 'col-num', numCell('deviation')],
    ['Drift %', 'col-num', numCell('drift')],
    ['Currency', '', item => el('td', { text: shown(item.currency) })],
  ];
  const METHOD_COLUMN = ['Method', '', methodCell];
  // The method column follows Type only when the server sets showMethod: a
  // list without vendor anomalies keeps the columns it always had.
  const stackColumns = showMethod => [
    ['Resource', 'col-resource', resourceCell],
    ['Type', '', item => el('td', { class: 'col-type', text: item.type })],
    ...(showMethod ? [METHOD_COLUMN] : []),
    ...AMOUNT_COLUMNS,
  ];
  const OUTSIDE_COLUMNS = [
    ['Scope', 'col-resource', scopeCell],
    ['Source', '', item => el('td', { class: 'col-source', text: shown(item.source) })],
    ...AMOUNT_COLUMNS,
  ];

  const buildRow = (columns, isStackTable) => item => {
    const attrs = isStackTable && item.method === 'vendor' ? { class: 'anomaly-row-vendor' } : {};
    return el('tr', attrs, ...columns.map(([, , renderCell]) => renderCell(item)));
  };

  const heading = el('h2', { tabindex: '-1', text: 'Anomalies' });
  const intro = el('p', { class: 'anomalies-intro', text: 'Resources whose month-to-date run-rate has diverged from the projected month, and the anomalies plugins report.' });
  const error = el('p', { class: 'error-banner', role: 'alert' }); error.hidden = true;
  const statusText = el('p', { class: 'anomalies-status', text: 'Loading anomalies…' });
  const notesList = el('ul', { class: 'anomalies-notes', 'aria-label': 'Anomaly notes' }); notesList.hidden = true;
  const statusGroup = el('div', { class: 'anomalies-status-group', role: 'status', 'aria-live': 'polite' }, statusText, notesList);
  const head = el('thead', {}, headerRow(stackColumns(false)));
  const body = el('tbody');
  const table = el('table', { class: 'overview-table anomalies-table' },
    el('caption', { text: 'Cost anomalies' }), head, body);
  const wrap = el('div', { class: 'table-wrap anomalies-wrap', tabindex: '0', 'aria-label': 'Scrollable anomalies' }, table); wrap.hidden = true;

  // A button that cannot be measured counts as in view: only a button
  // measurably outside the table or the viewport closes its tooltip.
  function buttonInView(btn) {
    if (typeof btn.getBoundingClientRect !== 'function' || typeof wrap.getBoundingClientRect !== 'function') return true;
    const br = btn.getBoundingClientRect();
    const wr = wrap.getBoundingClientRect();
    const inWrap = br.right > wr.left && br.left < wr.right && br.bottom > wr.top && br.top < wr.bottom;
    const inViewport = typeof window === 'undefined' ||
      (br.bottom > 0 && br.top < window.innerHeight && br.right > 0 && br.left < window.innerWidth);
    return inWrap && inViewport;
  }

  function syncActiveTip() {
    if (!activeTip || !activeBtn) return;
    const held = document.activeElement === activeBtn || pinnedTip === activeTip;
    if (held && buttonInView(activeBtn)) {
      positionTip(activeBtn, activeTip);
      return;
    }
    closeActiveTip();
  }

  function onDocKeydown(e) {
    if (e.key === 'Escape' && activeTip) {
      e.preventDefault?.();
      e.stopPropagation?.();
      closeActiveTip();
    }
  }

  function onDocPointerDown(e) {
    if (activeTip && activeWrap && typeof activeWrap.contains === 'function' && !activeWrap.contains(e.target)) {
      closeActiveTip();
    }
  }

  wrap.addEventListener('scroll', syncActiveTip);
  document.addEventListener('keydown', onDocKeydown);
  document.addEventListener('pointerdown', onDocPointerDown);
  const hasWindow = typeof window !== 'undefined' && typeof window.addEventListener === 'function';
  if (hasWindow) {
    window.addEventListener('scroll', syncActiveTip, true);
    window.addEventListener('resize', syncActiveTip);
  }

  const outsideHeading = el('h3', {
    id: 'anomalies-outside-heading',
    class: 'anomalies-outside-heading',
    text: 'Vendor anomalies outside this stack',
  });
  const outsideNote = el('p', {
    class: 'anomalies-section-note',
    text: 'Plugin-reported anomalies scoped by billing dimensions or naming resources outside this stack.',
  });
  const outsideWrap = el('div', {
    class: 'table-wrap anomalies-outside-wrap',
    tabindex: '0',
    'aria-label': 'Scrollable vendor anomalies outside this stack',
  });
  outsideWrap.hidden = true;
  const outsideSection = el('section', {
    class: 'anomalies-outside',
    'aria-labelledby': 'anomalies-outside-heading',
  }, outsideHeading, outsideNote, outsideWrap);
  outsideSection.hidden = true;

  const detailContent = el('div');
  const close = el('button', { type: 'button', text: 'Close details' });
  const dialog = el('dialog', { class: 'detail-panel passphrase-dialog', 'aria-labelledby': 'anomalies-detail-title' },
    el('h3', { id: 'anomalies-detail-title', text: 'Anomaly blame details' }), close, detailContent);

  container.append(heading, intro, error, statusGroup, wrap, outsideSection, dialog);

  function closeDetails() {
    detailVersion += 1;
    detailAbort?.abort();
    if (!alive) return;
    const active = document.activeElement;
    if (active && active !== document.body && active.isConnected) return;
    if (launcher?.isConnected && !wrap.hidden) {
      launcher.focus();
      return;
    }
    const replacement = !wrap.hidden &&
      [...body.querySelectorAll('.detail-button')].find(button => button.dataset.id === launcherID);
    (replacement || heading).focus();
  }
  dialog.addEventListener('close', closeDetails);
  close.addEventListener('click', () => dialog.close());

  function showBlame(item, button) {
    launcher = button;
    launcherID = item.resource;
    detailAbort?.abort();
    detailAbort = new AbortController();
    const current = ++detailVersion;
    closeActiveTip();
    detailContent.replaceChildren(el('p', {}, ...identifierNodes(item.resource)));
    appendResourceBlame(detailContent, {
      get: (path, options) => api.get(path, options),
      id: item.resource,
      signal: detailAbort.signal,
      current: () => alive && current === detailVersion && dialog.open,
      loading: 'Loading blame details…',
      ...blameWindow(item.period),
      minDelta: 0,
    });
    dialog.showModal();
  }

  function renderOutside(items) {
    const empty = items.length === 0;
    outsideSection.hidden = empty;
    outsideWrap.hidden = empty;
    outsideWrap.replaceChildren(...(empty ? [] : [el('table', { class: 'overview-table anomalies-table anomalies-outside-table' },
      el('caption', { class: 'visually-hidden', text: 'Vendor anomalies outside this stack' }),
      el('thead', {}, headerRow(OUTSIDE_COLUMNS)),
      el('tbody', {}, ...items.map(buildRow(OUTSIDE_COLUMNS, false))))]));
  }

  function render(result) {
    const focused = document.activeElement;
    const focusedResource = focused?.dataset?.alsoResource ?? null;
    const tipWasOpen = focusedResource !== null && activeBtn === focused;
    const pinnedResource = pinnedTip && activeBtn ? activeBtn.dataset.alsoResource : null;
    closeActiveTip();
    error.hidden = true;
    const columns = stackColumns(result.showMethod === true);
    head.replaceChildren(headerRow(columns));
    body.replaceChildren(...result.anomalies.map(buildRow(columns, true)));
    wrap.hidden = result.anomalies.length === 0;
    renderOutside(result.outsideStack ?? []);
    const notes = Array.isArray(result.notes) ? result.notes.filter(Boolean) : [];
    const summaryText = result.anomalies.length ? result.summary : `No anomalies found (${result.summary}).`;
    if (notes.length > 0) {
      const tail = ` ${notes.join(' ')}`;
      const lead = typeof result.status === 'string' && result.status.endsWith(tail)
        ? result.status.slice(0, -tail.length)
        : summaryText;
      statusText.textContent = lead;
      notesList.replaceChildren(...notes.map(note => el('li', { class: 'anomalies-note', text: note })));
      notesList.hidden = false;
    } else {
      statusText.textContent = result.status ?? summaryText;
      notesList.replaceChildren();
      notesList.hidden = true;
    }
    // Focus and pins return last, after the notes above the table settle, so
    // a reopened tooltip is placed against the final layout. A tooltip
    // dismissed before the refresh stays closed. A pin is restored from the
    // pinned button, not from focus: Safari does not focus a clicked button.
    // Restoring focus never scrolls the page, and a tooltip whose button the
    // refresh moved out of view closes.
    if (wrap.hidden) return;
    const buttonFor = resource => [...body.querySelectorAll('.anomaly-also-vendor')].find(b => b.dataset.alsoResource === resource);
    if (focusedResource) {
      quietFocus = !tipWasOpen;
      buttonFor(focusedResource)?.focus?.({ preventScroll: true });
      quietFocus = false;
    }
    const pinned = pinnedResource && buttonFor(pinnedResource);
    const parts = pinned && tipParts.get(pinned);
    if (parts) {
      openTip(pinned, parts.tip, parts.tipWrap);
      pinnedTip = parts.tip;
    }
    syncActiveTip();
  }

  function showFailure(err) {
    closeActiveTip();
    body.replaceChildren(); wrap.hidden = true; renderOutside([]);
    notesList.replaceChildren(); notesList.hidden = true;
    if (err.status === 503) { error.hidden = true; statusText.textContent = 'Waiting for stack data…'; return; }
    error.textContent = err.message; error.hidden = false;
    statusText.textContent = 'Unable to load anomalies.';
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
  return {
    unmount() {
      alive = false;
      version += 1;
      closeActiveTip();
      document.removeEventListener?.('keydown', onDocKeydown);
      document.removeEventListener?.('pointerdown', onDocPointerDown);
      if (hasWindow) {
        window.removeEventListener('scroll', syncActiveTip, true);
        window.removeEventListener('resize', syncActiveTip);
      }
      queryAbort?.abort();
      detailVersion += 1;
      detailAbort?.abort();
      if (dialog.open) dialog.close();
      for (const off of unsubs) off();
    },
  };
}
