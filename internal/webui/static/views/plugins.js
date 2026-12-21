// Plugins view (specs/629-web-plugin-page). The server plans installs and
// owns setting values. This module confirms those plans and never copies a
// secret value into the page.
import { el, withBase } from '../app.js';

function setHidden(node, hidden) {
  node.hidden = hidden;
  if (hidden) node.setAttribute('hidden', '');
  else node.removeAttribute('hidden');
}

function versionSlug(version) {
  const slug = String(version).replace(/[^A-Za-z0-9_-]+/g, '-').replace(/^-+|-+$/g, '');
  return slug || 'version';
}

function uniqueId(used, base) {
  let id = base;
  for (let n = 2; used.has(id); n += 1) id = `${base}-${n}`;
  used.add(id);
  return id;
}

function errorLines(err) {
  const lines = [err?.message || 'Request failed.'];
  for (const field of err?.fields ?? []) {
    const where = field.path || field.key || '';
    const detail = field.message || '';
    if (where && detail) lines.push(`${where}: ${detail}`);
    else if (detail) lines.push(detail);
  }
  return lines;
}

function progressText(event) {
  const parts = [];
  if (event.phase) parts.push(String(event.phase));
  if (event.message) parts.push(String(event.message));
  const total = Number(event.total);
  if (Number.isFinite(total) && total > 0) parts.push(`${event.bytes ?? 0} / ${total} bytes`);
  if (event.warning) parts.push('warning');
  return parts.join(' ');
}

export function applyProgress(root, event) {
  const node = root?.querySelector?.('#plugin-progress');
  if (!node || event == null || typeof event !== 'object') return;
  if (event.status === 'failed') {
    node.textContent = event.error || 'The operation failed.';
    node.className = 'config-note';
    setHidden(node, false);
    return;
  }
  if (event.status === 'succeeded') {
    node.textContent = 'The operation finished.';
    node.className = 'config-note';
    setHidden(node, false);
    return;
  }
  if (Array.isArray(event.events)) {
    const last = event.events[event.events.length - 1];
    if (last) applyProgress(root, last);
    return;
  }
  const text = progressText(event);
  node.textContent = text;
  node.className = event.warning ? 'config-note detail-warnings' : 'config-note';
  setHidden(node, text === '');
}

function shortKey(name, key) {
  const prefix = `plugins.${name}.`;
  return typeof key === 'string' && key.startsWith(prefix) ? key.slice(prefix.length) : key;
}

function storageKey(name, key) {
  return `plugins.${name}.${shortKey(name, key)}`;
}

function tierSide(row, tier) {
  const side = tier === 'global' ? row?.global : row?.project;
  return { set: Boolean(side?.set), value: side?.value };
}

function statusText(field, tier) {
  const side = tierSide(field.row, tier);
  if (field.secret) return side.set ? 'set' : 'not set';
  if (!side.set) return 'not set';
  if (side.value === undefined || side.value === null) return 'not set';
  return String(side.value);
}

// escReference is the environment name the settings response already sent.
// It is never a variable value. A missing or blank name stays empty so the
// status does not render "from ESC ()".
function escReference(field) {
  const ref = field.row?.escEnvironment;
  return typeof ref === 'string' ? ref.trim() : '';
}

function escStatusLabel(field) {
  const ref = escReference(field);
  return ref === '' ? 'from ESC' : `from ESC (${ref})`;
}

function statusCell(field, tier) {
  if (field.row?.effectiveSource !== 'esc') {
    return el('td', { text: statusText(field, tier) });
  }
  const ref = escReference(field);
  const label = escStatusLabel(field);
  const visible = ref === ''
    ? ['from ESC']
    : ['from ESC (', el('code', { text: ref }), ')'];
  return el('td', { class: 'setting-source' },
    el('span', { class: 'setting-source-label', 'aria-label': label }, ...visible),
  );
}

function describePlugin(plugin) {
  const parts = [];
  if (plugin.description) parts.push(plugin.description);
  if (plugin.providers?.length) parts.push(`Providers: ${plugin.providers.join(', ')}`);
  if (plugin.capabilities?.length) parts.push(`Capabilities: ${plugin.capabilities.join(', ')}`);
  if (plugin.repository) parts.push(`Repository: ${plugin.repository}`);
  if (plugin.registry) parts.push(`Registry: ${plugin.registry}`);
  return parts.join('. ');
}

function statusFlags(plugin, installed) {
  const flags = [];
  if (plugin.inCatalog !== true) flags.push('Outside catalog');
  if (plugin.deprecated) {
    flags.push(plugin.replacement ? `Deprecated. Use ${plugin.replacement}.` : 'Deprecated');
  }
  if (plugin.updateAvailable) flags.push('Update available');
  if (installed.length === 0) flags.push('Not installed');
  else if (!plugin.updateAvailable) flags.push('Installed');
  return flags.map((flag) => flag.replace(/\.$/, '')).join('. ');
}

// confirmBlockReason explains a disabled Confirm button for a custom registry.
// An empty string means the plan can be confirmed.
function confirmBlockReason(current) {
  if (current?.kind !== 'operation' || !current.plan?.registry) return '';
  const { plan, registryInput } = current;
  if (plan.checksumFile !== 'present') {
    return 'Confirm stays disabled because this release has no checksum file.';
  }
  if (!plan.registryRevision) {
    return 'Confirm stays disabled because the registry could not be verified.';
  }
  if (plan.registryConfirmationRequired && registryInput?.value !== plan.registry) {
    return 'Confirm stays disabled because the typed name does not match the registry.';
  }
  return '';
}

function operationSummary(plan) {
  const lines = [
    `${plan.action} ${plan.name}`,
    `Version ${plan.version}`,
    `Repository ${plan.repository ?? ''}`,
    `Security level ${plan.securityLevel ?? ''}`,
  ];
  if (plan.registry) lines.push(`Registry ${plan.registry}`);
  if (plan.checksumFile === 'missing') lines.push('This release has no checksum file.');
  if (plan.fallbackFrom) {
    lines.push(`Version ${plan.fallbackFrom} has no files. Confirm to use version ${plan.version} instead.`);
  }
  if (plan.deprecated) {
    const instead = plan.replacement ? ` Use ${plan.replacement} for new installs.` : '';
    lines.push(`${plan.name} is deprecated.${instead}`);
  }
  return lines.join(' ');
}

export function mount(container, { api }) {
  let alive = true;
  let plugins = [];
  let settingsView = null;
  let settingsTier = 'project';
  let pending = null;
  let holdPending = false;
  let confirming = null;
  let operationSource = null;
  let catalogGeneration = 0;
  let registriesGeneration = 0;
  let settingsGeneration = 0;
  let planGeneration = 0;
  const usedIds = new Set();

  const message = el('p', { id: 'plugin-message', class: 'config-message', role: 'status' });
  const errorBanner = el('div', { id: 'plugin-error', class: 'error-banner', role: 'alert' });
  const progress = el('p', { id: 'plugin-progress', class: 'config-note', role: 'status' });
  const registryList = el('div', { id: 'plugin-registry-list' });
  const registryStatus = el('p', { id: 'plugin-registry-status', class: 'config-note', role: 'status' });
  const registryName = el('input', {
    id: 'plugin-registry-name', required: '', class: 'filter-input',
  });
  const registryURL = el('input', {
    id: 'plugin-registry-url', class: 'filter-input', type: 'url', required: '', autocomplete: 'off',
  });
  const registryTrust = el('select', { id: 'plugin-registry-trust', class: 'filter-input' },
    el('option', { value: 'community', text: 'Community' }),
    el('option', { value: 'experimental', text: 'Experimental' }),
  );
  const registrySHA256 = el('input', {
    id: 'plugin-registry-sha256', class: 'filter-input', pattern: '[A-Fa-f0-9]{64}',
  });
  const addRegistry = el('button', { id: 'plugin-registry-add', type: 'submit', text: 'Add registry' });
  const refreshRegistries = el('button', { id: 'plugin-registry-refresh', type: 'button', text: 'Refresh registries' });
  const registryForm = el('form', { id: 'plugin-registry-form', class: 'toolbar plugin-registry-form' },
    registryField('Registry name', registryName),
    registryField('HTTPS index URL', registryURL),
    registryField('Trust', registryTrust),
    registryField('Index SHA-256 (optional)', registrySHA256),
    addRegistry,
    refreshRegistries,
  );
  const registries = el('section', { id: 'plugin-registries', 'aria-labelledby': 'plugin-registries-heading' },
    el('h3', { id: 'plugin-registries-heading', text: 'Registries' }),
    registryForm,
    registryStatus,
    registryList,
  );
  const list = el('div', { id: 'plugins-list' });
  const settings = el('section', { id: 'plugin-settings' });
  const summary = el('div', { id: 'plugin-confirm-summary' });
  const confirmReason = el('p', {
    id: 'plugin-confirm-reason',
    class: 'config-note',
    role: 'status',
  });
  const title = el('h3', { id: 'plugin-confirm-title', text: 'Confirm' });
  const accept = el('button', { id: 'plugin-confirm-accept', class: 'dialog-submit', type: 'button', text: 'Confirm' });
  const cancel = el('button', { id: 'plugin-confirm-cancel', type: 'button', text: 'Cancel' });
  const dialog = el('dialog', {
    id: 'plugin-confirm-dialog',
    class: 'passphrase-dialog config-dialog',
    'aria-labelledby': 'plugin-confirm-title',
  },
  title,
  summary,
  confirmReason,
  el('div', { class: 'dialog-actions' }, cancel, accept));
  const root = el('section', { class: 'config-page' },
    el('h2', { text: 'Plugins' }),
    el('p', {
      class: 'config-note',
      text: 'Install, update, and remove catalog plugins after confirmation. Settings apply the next time that plugin is launched.',
    }),
    message,
    errorBanner,
    progress,
    registries,
    list,
    settings,
    dialog);
  container.replaceChildren(root);
  setHidden(message, true);
  setHidden(errorBanner, true);
  setHidden(progress, true);
  setHidden(settings, true);
  setHidden(confirmReason, true);
  accept.addEventListener('click', () => { void confirmPending(); });
  cancel.addEventListener('click', () => { if (dialog.open) dialog.close(); });
  dialog.addEventListener('close', () => { if (!holdPending) pending = null; });
  registryForm.addEventListener('submit', (event) => {
    event.preventDefault();
    const body = {
      name: registryName.value.trim(),
      url: registryURL.value.trim(),
      trust: registryTrust.value || 'community',
    };
    const sha256 = registrySHA256.value.trim();
    if (sha256) body.sha256 = sha256;
    void changeRegistry(addRegistry, async () => {
      await api.post('/api/plugins/registries', body);
      registryName.value = '';
      registryURL.value = '';
      registrySHA256.value = '';
    }, 'Registry added.');
  });
  refreshRegistries.addEventListener('click', () => {
    hideError();
    void refreshRegistryCatalog();
  });

  function registryField(label, input) {
    return el('label', { class: 'filter-label', text: label }, input);
  }

  function renderRegistries(rows) {
    if (rows.length === 0) {
      registryList.replaceChildren(el('p', {
        class: 'config-note',
        text: 'No custom registries. Add a name and an HTTPS index URL, then choose Add registry.',
      }));
      return;
    }
    registryList.replaceChildren(el('div', { class: 'table-wrap' },
      el('table', { class: 'config-table' },
        el('caption', { text: 'Custom registry sources' }),
        el('thead', {}, el('tr', {},
          el('th', { text: 'Registry' }),
          el('th', { text: 'Index' }),
          el('th', { text: 'Trust' }),
          el('th', { text: 'Actions' }),
        )),
        el('tbody', {}, ...rows.map((row) => el('tr', {},
          el('th', { scope: 'row', text: row.name }),
          el('td', { class: 'plugin-registry-url', text: row.url }),
          el('td', { text: row.trust }),
          el('td', {}, actionButton(`plugin-registry-remove-${row.name}`, `Remove ${row.name}`, (button) => (
            changeRegistry(button, () => api.del(`/api/plugin-registries/${encodeURIComponent(row.name)}`), 'Registry removed.')
          ))),
        ))),
      )));
  }

  async function loadRegistries(loadedMessage = '') {
    const generation = ++registriesGeneration;
    registryStatus.textContent = 'Loading registries…';
    try {
      const data = await api.get('/api/plugins/registries');
      if (!alive || generation !== registriesGeneration) return;
      renderRegistries(Array.isArray(data?.registries) ? data.registries : []);
      registryStatus.textContent = loadedMessage;
    } catch (err) {
      if (!alive || generation !== registriesGeneration) return;
      registryStatus.textContent = 'Registries could not be loaded.';
      showError(err);
    }
  }

  async function refreshRegistryCatalog(loadedMessage) {
    refreshRegistries.disabled = true;
    const loading = loadRegistries(loadedMessage);
    const generation = registriesGeneration;
    await Promise.all([loading, loadCatalog(false)]);
    if (alive && generation === registriesGeneration) refreshRegistries.disabled = false;
  }

  async function changeRegistry(button, change, loadedMessage) {
    if (button.disabled) return;
    button.disabled = true;
    hideError();
    try {
      await change();
      if (alive) await refreshRegistryCatalog(loadedMessage);
    } catch (err) {
      if (alive) showError(err);
    } finally {
      if (alive && button.isConnected) button.disabled = false;
    }
  }


  function setMessage(text) {
    message.textContent = text;
    setHidden(message, text === '');
  }

  function hideError() {
    setHidden(errorBanner, true);
    errorBanner.replaceChildren();
  }

  function showError(err) {
    setMessage('');
    setHidden(errorBanner, false);
    errorBanner.replaceChildren(...errorLines(err).map((text) => el('p', { text })));
  }

  function syncConfirmState(current) {
    const reason = confirmBlockReason(current);
    confirmReason.textContent = reason;
    setHidden(confirmReason, reason === '');
    accept.disabled = confirming === current || !canConfirm(current);
    if (reason) accept.setAttribute('aria-describedby', confirmReason.id);
    else accept.removeAttribute('aria-describedby');
    const input = current?.registryInput;
    if (!input) return;
    const nameBlocked = reason !== '' && input.value !== current.plan.registry;
    if (nameBlocked) {
      input.setAttribute('aria-describedby', confirmReason.id);
      if (input.value !== '') input.setAttribute('aria-invalid', 'true');
      else input.removeAttribute('aria-invalid');
      return;
    }
    input.removeAttribute('aria-describedby');
    input.removeAttribute('aria-invalid');
  }

  function showDialog() {
    holdPending = true;
    if (dialog.open) dialog.close();
    holdPending = false;
    syncConfirmState(pending);
    dialog.showModal();
    pending?.registryInput?.focus();
  }

  function closeOperation() {
    if (!operationSource) return;
    operationSource.close();
    operationSource = null;
  }

  function listen(operationId) {
    closeOperation();
    const Source = globalThis.EventSource;
    if (typeof Source !== 'function') return;
    const source = new Source(withBase(`/api/plugins/operations/${encodeURIComponent(operationId)}/stream`));
    operationSource = source;
    let sawEvent = false;
    const onNamed = (ev) => {
      if (!alive || operationSource !== source) return;
      let data;
      try {
        data = JSON.parse(ev.data);
      } catch {
        return;
      }
      sawEvent = true;
      applyProgress(container, data);
      if (ev.type !== 'done') return;
      closeOperation();
      if (data.status === 'succeeded') loadCatalog(false);
    };
    source.addEventListener('snapshot', onNamed);
    source.addEventListener('progress', onNamed);
    source.addEventListener('done', onNamed);
    source.addEventListener('error', () => {
      if (operationSource !== source || source.readyState !== Source.CLOSED) return;
      closeOperation();
      if (!sawEvent) setMessage('Plugin progress is unavailable.');
    });
  }

  function loadCatalog(initial) {
    const generation = ++catalogGeneration;
    return api.get('/api/plugins/catalog').then((data) => {
      if (!alive || generation !== catalogGeneration) return;
      plugins = Array.isArray(data?.plugins) ? data.plugins : [];
      renderList();
    }).catch((err) => {
      if (!alive || generation !== catalogGeneration) return;
      showError(err);
      if (initial) {
        list.replaceChildren(el('p', { class: 'view-loading', text: 'Plugins could not be loaded.' }));
      }
    });
  }

  function actionButton(id, label, run) {
    const button = el('button', { id, type: 'button', text: label });
    button.addEventListener('click', () => { void run(button); });
    return button;
  }

  function pluginRow(plugin) {
    const installed = Array.isArray(plugin.installedVersions) ? plugin.installedVersions : [];
    const inCatalog = plugin.inCatalog === true;
    const actions = [];
    if (inCatalog && installed.length === 0) {
      actions.push(actionButton(`plugin-install-${plugin.name}`, 'Install', (button) => (
        startPlan(plugin, 'install', plugin.latestVersion || '', button)
      )));
    }
    // An empty latest version is an unknown advisory result. The explicit
    // plan still resolves the release, including when checks are off.
    if (inCatalog && installed.length > 0 && (plugin.updateAvailable || !plugin.latestVersion)) {
      actions.push(actionButton(`plugin-update-${plugin.name}`, 'Update', (button) => (
        startPlan(plugin, 'update', plugin.latestVersion || '', button)
      )));
    }
    for (const version of installed) {
      const removeId = uniqueId(usedIds, `plugin-remove-${plugin.name}-${versionSlug(version)}`);
      actions.push(actionButton(removeId, `Remove ${version}`, (button) => (
        startPlan(plugin, 'remove', version, button)
      )));
    }
    if (installed.length > 0) {
      actions.push(actionButton(`plugin-validate-${plugin.name}`, 'Validate', (button) => validatePlugin(plugin, button)));
    }
    if (installed.length > 0) {
      actions.push(actionButton(`plugin-configure-${plugin.name}`, 'Settings', (button) => openSettings(plugin, button)));
    }
    return el('tr', {},
      el('th', { scope: 'row', text: plugin.name }),
      el('td', { text: describePlugin(plugin) }),
      el('td', { text: plugin.securityLevel || '' }),
      el('td', { text: installed.length ? installed.join(', ') : 'Not installed' }),
      el('td', { text: plugin.latestVersion || '' }),
      el('td', {},
        el('p', { text: statusFlags(plugin, installed) }),
        plugin.warning ? el('p', { class: 'detail-warnings', text: plugin.warning }) : null,
      ),
      el('td', { class: 'plugin-actions' }, ...actions),
    );
  }

  function renderList() {
    usedIds.clear();
    list.replaceChildren(el('div', { class: 'table-wrap' },
      el('table', { class: 'config-table' },
        el('caption', { text: 'Catalog and installed plugins' }),
        el('thead', {}, el('tr', {},
          el('th', { text: 'Plugin' }),
          el('th', { text: 'Description' }),
          el('th', { text: 'Security level' }),
          el('th', { text: 'Installed' }),
          el('th', { text: 'Latest' }),
          el('th', { text: 'Status' }),
          el('th', { text: 'Actions' }),
        )),
        el('tbody', {}, ...plugins.map(pluginRow)),
      )));
    setHidden(list, settingsView != null);
  }

  async function startPlan(plugin, action, version, button) {
    const generation = ++planGeneration;
    button.disabled = true;
    hideError();
    try {
      const body = { action };
      if (version) body.version = version;
      if (plugin.registry && action !== 'remove') body.registry = plugin.registry;
      const plan = await api.post(`/api/plugins/${encodeURIComponent(plugin.name)}/plan`, body);
      if (!alive || generation !== planGeneration) return;
      pending = { kind: 'operation', plan, action: plan?.action || action };
      title.textContent = `Confirm ${pending.action}`;
      fillOperationSummary(pending);
      showDialog();
    } catch (err) {
      if (!alive) return;
      showError(err);
    } finally {
      if (alive && button.isConnected) button.disabled = false;
    }
  }

  function canConfirm(current) {
    if (current?.kind !== 'operation' || !current.plan.registry) return true;
    const { plan, registryInput } = current;
    return plan.checksumFile === 'present' && Boolean(plan.registryRevision)
      && (!plan.registryConfirmationRequired || registryInput?.value === plan.registry);
  }

  function fillOperationSummary(current) {
    const { plan } = current;
    summary.replaceChildren(el('p', { text: operationSummary(plan) }));
    if (!plan.registry) return;
    if (plan.checksumFile !== 'present' || !plan.registryRevision || !plan.registryConfirmationRequired) return;
    const input = el('input', {
      id: 'plugin-registry-confirmation',
      class: 'filter-input',
      type: 'text',
      autocomplete: 'off',
      spellcheck: 'false',
    });
    current.registryInput = input;
    input.addEventListener('input', () => { syncConfirmState(current); });
    summary.append(registryField(`Type ${plan.registry} to confirm this registry`, input));
  }

  async function validatePlugin(plugin, button) {
    button.disabled = true;
    hideError();
    try {
      const result = await api.post(`/api/plugins/${encodeURIComponent(plugin.name)}/validate`, {});
      if (!alive) return;
      if (result?.passed) setMessage('Validation passed.');
      else setMessage(result?.reason || 'Validation failed.');
    } catch (err) {
      if (!alive) return;
      showError(err);
    } finally {
      if (alive && button.isConnected) button.disabled = false;
    }
  }

  function fields() {
    if (!settingsView) return [];
    const name = settingsView.name;
    if (settingsView.mode === 'generic') {
      return (settingsView.values ?? []).map((row) => ({
        key: shortKey(name, row.key),
        type: 'string',
        secret: Boolean(row.secret),
        required: false,
        description: '',
        env: '',
        enumValues: [],
        row,
      }));
    }
    const byKey = new Map((settingsView.values ?? []).map((row) => [shortKey(name, row.key), row]));
    return (settingsView.descriptors ?? []).map((descriptor) => {
      const key = shortKey(name, descriptor.key);
      const row = byKey.get(key);
      return {
        key,
        type: descriptor.type || 'string',
        secret: Boolean(descriptor.secret || row?.secret),
        required: Boolean(descriptor.required),
        description: descriptor.description || '',
        env: descriptor.env || '',
        enumValues: descriptor.enumValues ?? [],
        row,
      };
    });
  }

  function isSelectField(field) {
    return !field.secret && (field.type === 'bool' || field.type === 'enum');
  }

  function controlFor(field) {
    const id = `plugin-setting-${field.key}`;
    const side = tierSide(field.row, settingsTier);
    const initial = field.secret || !side.set ? '' : String(side.value ?? '');
    if (isSelectField(field)) {
      const select = el('select', { id });
      select.append(el('option', { value: '', text: side.set ? 'Remove from tier' : 'Not set' }));
      const options = field.type === 'bool' ? ['true', 'false'] : field.enumValues;
      for (const option of options) select.append(el('option', { value: option, text: option }));
      select.value = initial;
      return select;
    }
    const attrs = {
      id,
      type: field.secret ? 'password' : 'text',
      value: field.secret ? '' : initial,
      autocomplete: 'off',
      spellcheck: 'false',
    };
    if (field.type === 'int') attrs.inputmode = 'decimal';
    if (field.secret) attrs.placeholder = side.set ? 'Replace secret' : 'Not set';
    return el('input', attrs);
  }

  function clearControl(field) {
    const side = tierSide(field.row, settingsTier);
    if (!side.set || isSelectField(field)) return null;
    const id = `plugin-clear-${field.key}`;
    const box = el('input', { id, type: 'checkbox' });
    return el('label', { class: 'config-clear', for: id }, box, 'Remove');
  }

  function changeFor(field, input, clear) {
    const side = tierSide(field.row, settingsTier);
    const key = storageKey(settingsView.name, field.key);
    if (clear?.checked) return side.set ? { key, clear: true } : null;
    if (field.secret) {
      const next = String(input?.value ?? '').trim();
      if (next === '' || next === '[REDACTED]') return null;
      return { key, value: input.value };
    }
    const current = String(input?.value ?? '');
    const initial = side.set ? String(side.value ?? '') : '';
    if (current === initial) return null;
    if (current === '') return side.set ? { key, clear: true } : null;
    return { key, value: current };
  }

  const controls = new Map();

  function collectChanges() {
    const changes = [];
    for (const field of fields()) {
      const held = controls.get(field.key);
      if (!held?.input) continue;
      const change = changeFor(field, held.input, held.clear);
      if (change) changes.push(change);
    }
    return changes;
  }

  function helpParagraph(field, helpID) {
    const parts = [];
    if (field.description) parts.push(field.description);
    if (field.env) parts.push(`Environment variable ${field.env}.`);
    if (field.required) parts.push('Required.');
    if (field.row?.envSet) parts.push('An environment value is set and overrides the file.');
    const children = [];
    if (parts.length) children.push(parts.join(' '));
    if (field.row?.effectiveSource === 'esc') {
      if (children.length) children.push(' ');
      const ref = escReference(field);
      if (ref === '') {
        children.push('Supplied by a Pulumi ESC environment, which overrides the shell and both files.');
      } else {
        children.push(
          'Supplied by Pulumi ESC environment ',
          el('code', { text: ref }),
          ', which overrides the shell and both files.',
        );
      }
    }
    return el('p', { id: helpID, class: 'config-help' }, ...children);
  }

  function fieldRow(field) {
    const input = controlFor(field);
    const clear = clearControl(field);
    controls.set(field.key, { input, clear: clear?.querySelector('input') ?? null });
    const helpID = `plugin-help-${field.key}`;
    input.setAttribute('aria-describedby', helpID);
    return el('tr', {},
      el('th', { scope: 'row' },
        el('label', { for: input.id, text: field.key }),
        helpParagraph(field, helpID),
      ),
      statusCell(field, settingsTier),
      el('td', { class: 'config-edit' }, input, clear),
    );
  }

  function renderSettings() {
    controls.clear();
    if (!settingsView) {
      settings.replaceChildren();
      setHidden(settings, true);
      setHidden(list, false);
      setHidden(registries, false);
      return;
    }
    if (!settingsView.projectAvailable && settingsTier === 'project') settingsTier = 'global';
    const tierSelect = el('select', { id: 'plugin-tier' });
    const projectOption = el('option', { value: 'project', text: 'Project' });
    if (!settingsView.projectAvailable) {
      projectOption.disabled = true;
      projectOption.setAttribute('disabled', '');
    }
    tierSelect.append(projectOption, el('option', { value: 'global', text: 'Global' }));
    tierSelect.value = settingsTier;
    tierSelect.addEventListener('change', () => {
      settingsTier = tierSelect.value === 'global' ? 'global' : 'project';
      setMessage('');
      renderSettings();
    });
    const save = el('button', { id: 'plugin-save', type: 'button', class: 'dialog-submit', text: 'Review changes' });
    save.addEventListener('click', () => { void reviewSettings(save); });
    const back = el('button', { id: 'plugin-settings-back', type: 'button', text: 'Back' });
    back.addEventListener('click', () => {
      settingsView = null;
      setMessage('');
      renderSettings();
    });
    const unavailable = settingsView.projectAvailable ? null : el('p', {
      class: 'config-note',
      text: 'no project directory is available',
    });
    const modeNote = settingsView.mode === 'generic'
      ? 'This plugin does not describe its settings. Each stored name is a text value. Credential names stay write-only.'
      : 'Choose a tier, review the diff, then confirm. A save does not change a plugin that is already running.';
    settings.replaceChildren(...[
      el('h3', { text: `Settings for ${settingsView.name}` }),
      el('p', { class: 'config-note', text: modeNote }),
      unavailable,
      el('div', { class: 'toolbar' },
        el('label', { class: 'filter-label', text: 'Edit tier' }, tierSelect),
        save,
        back,
      ),
      el('div', { class: 'table-wrap' },
        el('table', { class: 'config-table' },
          el('caption', { text: settingsView.mode === 'generic' ? 'Stored settings' : 'Plugin settings' }),
          el('thead', {}, el('tr', {},
            el('th', { text: 'Setting' }),
            el('th', { text: 'Status' }),
            el('th', { text: 'Edit' }),
          )),
          el('tbody', {}, ...fields().map(fieldRow)),
        ),
      ),
    ].filter((node) => node != null));
    setHidden(settings, false);
    setHidden(list, true);
    setHidden(registries, true);
  }

  async function openSettings(plugin, button) {
    const generation = ++settingsGeneration;
    button.disabled = true;
    hideError();
    try {
      const view = await api.get(`/api/plugins/${encodeURIComponent(plugin.name)}/settings`);
      if (!alive || generation !== settingsGeneration) return;
      settingsView = view;
      settingsTier = view?.projectAvailable ? 'project' : 'global';
      setMessage('');
      renderSettings();
    } catch (err) {
      if (!alive) return;
      showError(err);
    } finally {
      if (alive && button.isConnected) button.disabled = false;
    }
  }

  function fillSettingsSummary(preview) {
    const rows = (preview.diff ?? []).map((entry) => el('tr', {},
      el('td', { text: entry.key }),
      el('td', { text: entry.before || 'not set' }),
      el('td', { text: entry.after ?? '' }),
    ));
    summary.replaceChildren(
      el('p', { text: `Confirm writes these values to the ${pending.body.tier} configuration file. Settings apply the next time this plugin is launched.` }),
      el('table', { class: 'config-diff' },
        el('thead', {}, el('tr', {},
          el('th', { text: 'Setting' }),
          el('th', { text: 'Before' }),
          el('th', { text: 'After' }),
        )),
        el('tbody', {}, ...rows),
      ),
    );
  }

  async function reviewSettings(button) {
    const changes = collectChanges();
    if (changes.length === 0) {
      setMessage('No changes for this tier.');
      return;
    }
    button.disabled = true;
    hideError();
    try {
      const body = {
        tier: settingsTier,
        baseVersion: settingsView.versions?.[settingsTier] ?? 'absent',
        changes,
      };
      const preview = await api.post(`/api/plugins/${encodeURIComponent(settingsView.name)}/settings/preview`, body);
      if (!alive) return;
      if (!preview?.diff?.length) {
        setMessage('No changes for this tier.');
        return;
      }
      pending = { kind: 'settings', name: settingsView.name, body };
      title.textContent = 'Review changes';
      fillSettingsSummary(preview);
      showDialog();
    } catch (err) {
      if (!alive) return;
      showError(err);
    } finally {
      if (alive && button.isConnected) button.disabled = false;
    }
  }

  async function confirmPending() {
    const current = pending;
    if (!current || !alive || confirming === current || !canConfirm(current)) return;
    confirming = current;
    accept.disabled = true;
    try {
      if (current.kind === 'settings') {
        const saved = await api.post(`/api/plugins/${encodeURIComponent(current.name)}/settings`, current.body);
        if (!alive) return;
        settingsView = saved;
        setMessage(saved?.message || '');
        pending = null;
        if (dialog.open) dialog.close();
        renderSettings();
        return;
      }
      const plan = current.plan;
      const name = encodeURIComponent(plan.name);
      let accepted;
      if (current.action === 'remove') {
        accepted = await api.del(`/api/plugins/${name}/${encodeURIComponent(plan.version)}`, {
          repository: plan.repository ?? '',
          securityLevel: plan.securityLevel ?? '',
          acceptMissingChecksum: false,
          acceptFallbackFrom: '',
        });
      } else {
        const action = current.action === 'update' ? 'update' : 'install';
        const body = {
          version: plan.version,
          repository: plan.repository ?? '',
          securityLevel: plan.securityLevel ?? '',
          acceptMissingChecksum: !plan.registry && plan.checksumFile === 'missing',
          acceptFallbackFrom: plan.fallbackFrom ?? '',
        };
        if (plan.registry) {
          body.registry = plan.registry;
          body.registryRevision = plan.registryRevision;
          if (current.registryInput) body.registryConfirmation = current.registryInput.value;
        }
        accepted = await api.post(`/api/plugins/${name}/${action}`, body);
      }
      if (!alive) return;
      if (pending === current) {
        pending = null;
        if (dialog.open) dialog.close();
      }
      if (accepted?.operationId) {
        applyProgress(container, { phase: 'resolve', message: 'Operation started.' });
        listen(accepted.operationId);
      } else {
        setMessage('The operation did not return an id.');
      }
    } catch (err) {
      if (!alive) return;
      showError(err);
    } finally {
      if (confirming === current) confirming = null;
      if (alive && pending) accept.disabled = confirming === pending || !canConfirm(pending);
    }
  }

  list.replaceChildren(el('p', { class: 'view-loading', role: 'status', text: 'Loading plugins…' }));
  loadCatalog(true);
  void loadRegistries();

  return {
    unmount() {
      alive = false;
      closeOperation();
    },
  };
}
