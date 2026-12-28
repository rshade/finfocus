import { el } from './app.js';

// The Overview's asset register export: the same file `finfocus asset export`
// writes, built by the server for the page's stack.

const FORMATS = [['csv', 'CSV'], ['json', 'JSON'], ['cyclonedx', 'CycloneDX']];

// Safari and Firefox read the object URL after click() returns, so releasing it
// at once can cancel the download.
const RELEASE_DELAY_MS = 40000;

function saveFile({ blob, filename }) {
  const url = URL.createObjectURL(blob);
  const link = el('a', { href: url, download: filename });
  document.body.append(link);
  link.click();
  link.remove();
  setTimeout(() => URL.revokeObjectURL(url), RELEASE_DELAY_MS);
}

// assetExport builds the control and its status line. signal ends a running
// export when the view unmounts. fallbackFocus takes keyboard focus when the
// button that held it is still disabled after an export.
export function assetExport({ api, signal, fallbackFocus }) {
  let ready = false;
  let running = false;

  const format = el('select', { id: 'asset-export-format', class: 'asset-export-format' },
    ...FORMATS.map(([value, text]) => el('option', { value, text })));
  format.value = 'csv';
  const retired = el('input', { id: 'asset-export-retired', class: 'asset-export-retired', type: 'checkbox' });
  const button = el('button', {
    type: 'button',
    class: 'asset-export-button',
    'aria-describedby': 'asset-export-reason',
  });
  const reason = el('span', { id: 'asset-export-reason', class: 'asset-export-reason' });
  const controls = el('div', { class: 'asset-export', role: 'group', 'aria-label': 'Asset register export' },
    el('label', { class: 'filter-label', for: 'asset-export-format' }, 'Asset register format', format),
    el('label', { class: 'asset-export-retired-label', for: 'asset-export-retired' },
      retired, 'Include destroyed resources'),
    button, reason);

  // The live region stays mounted while empty: one that appears together with
  // its text is not reliably announced.
  const message = el('p', { class: 'asset-export-message' });
  message.hidden = true;
  const status = el('div', { class: 'asset-export-status', role: 'status' }, message);

  function render() {
    format.disabled = !ready;
    retired.disabled = !ready;
    button.disabled = !ready || running;
    button.textContent = running ? 'Exporting…' : 'Export assets';
    // A hidden element still describes the button, so empty it as well.
    reason.textContent = ready ? '' : 'Available once loading finishes.';
    reason.hidden = ready;
  }

  function show(text, isError = false) {
    message.textContent = text;
    message.hidden = false;
    status.className = isError ? 'asset-export-status asset-export-status-error' : 'asset-export-status';
  }

  // Disabling the focused button drops keyboard focus to the page body. Take it
  // back only when the user has not moved on meanwhile.
  function restoreFocus() {
    const active = document.activeElement;
    if (active && active !== document.body && active !== button) return;
    (button.disabled ? fallbackFocus : button).focus();
  }

  button.addEventListener('click', async () => {
    if (!ready || running) return;
    const hadFocus = document.activeElement === button;
    const query = new URLSearchParams({ format: format.value, includeRetired: String(Boolean(retired.checked)) });
    running = true;
    render();
    show('Building the asset register…');
    try {
      const file = await api.download(`/api/assets/export?${query}`, { signal });
      if (signal.aborted) return;
      saveFile(file);
      show(`Download started: ${file.filename}`);
    } catch (err) {
      if (signal.aborted) return;
      show(err.message, true);
    } finally {
      running = false;
      render();
      if (hadFocus && !signal.aborted) restoreFocus();
    }
  });

  render();
  return {
    controls,
    status,
    setReady(value) {
      ready = value;
      render();
    },
  };
}
