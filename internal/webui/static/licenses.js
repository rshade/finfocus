import { el } from './app.js';
import { identifierNodes } from './text-breaks.js';

// Past this many resources a license lists them behind a disclosure, so a
// large stack still shows the resource table without a long scroll.
const COLLAPSE_AFTER = 8;

const SAVINGS_NOTE = 'License savings assume that you bring your own license, and the totals leave them out. '
  + 'Check eligibility with your license provider.';

// focusLicenseControl opens a closed list first: the browser ignores focus on
// a button inside one. The summary is reachable either way.
export function focusLicenseControl(node, options) {
  const list = node.closest('details');
  if (list && node.tagName.toLowerCase() !== 'summary') list.open = true;
  node.focus(options);
}

function licenseName({ publisher, product, edition }) {
  return [publisher || 'Unknown publisher', product || 'Unknown product', edition].filter(Boolean).join(' / ');
}

// licensePanel shows the stack's included licenses. The server groups the
// resources and builds every price and availability string. An omitted
// availability is unknown, which the panel leaves out; zero is a value.
export function licensePanel({ onOpen, fallbackFocus }) {
  const content = el('div');
  const section = el('section', { class: 'license-panel', 'aria-labelledby': 'license-heading' },
    el('h3', { id: 'license-heading', class: 'license-heading', text: 'Licenses' }), content);
  section.hidden = true;

  // Controls outlive a rebuild, so an open list stays open and the detail
  // panel can still return focus to the button that opened it.
  let controls = new Map();
  let rendered = '';

  function resourceTable(name, resources, keep) {
    return el('table', { class: 'license-table' },
      el('caption', { class: 'visually-hidden', text: `Resources that include ${name}` }),
      el('thead', {}, el('tr', {},
        el('th', { scope: 'col', text: 'Resource' }),
        el('th', { scope: 'col', text: 'License price' }))),
      el('tbody', {}, resources.map(({ urn, display }) => el('tr', {},
        el('th', { scope: 'row' }, keep(`resource ${urn}`, () => el('button', {
          type: 'button', class: 'license-resource', onclick: () => onOpen(urn),
        }, ...identifierNodes(urn)))),
        el('td', { text: display || 'Not reported' })))));
  }

  function resourceList(name, { publisher, product, edition, resources }, keep) {
    const table = resourceTable(name, resources, keep);
    if (resources.length <= COLLAPSE_AFTER) return table;
    const license = JSON.stringify([publisher, product, edition]);
    const summary = keep(`summary ${license}`, () => el('summary'));
    summary.textContent = `${resources.length} resources`;
    const disclosure = keep(`list ${license}`, () => el('details', { class: 'license-resources' }));
    disclosure.replaceChildren(summary, table);
    return disclosure;
  }

  function groupNodes(group, keep) {
    const name = licenseName(group);
    const available = group.available ?? [];
    return [
      el('h4', { class: 'license-name', text: name }),
      available.length > 0
        ? el('ul', { class: 'license-available' }, available.map(({ display }) => el('li', { text: display })))
        : null,
      resourceList(name, group, keep),
    ];
  }

  function render(groups = []) {
    const next = JSON.stringify(groups);
    if (next === rendered) return;
    rendered = next;

    const focused = [...controls.values()].find((node) => node === document.activeElement);
    const previous = controls;
    controls = new Map();
    // A replaced resource can be listed twice under one URN until its old copy
    // is deleted, and one button cannot sit in two rows.
    const keep = (name, create) => {
      let key = name;
      while (controls.has(key)) key += ' again';
      const node = previous.get(key) ?? create();
      controls.set(key, node);
      return node;
    };
    const saves = groups.some(({ resources }) => resources.some(({ monthlySavings }) => monthlySavings !== undefined));
    content.replaceChildren(
      ...groups.flatMap((group) => groupNodes(group, keep)).filter(Boolean),
      ...(saves ? [el('p', { class: 'license-note', text: SAVINGS_NOTE })] : []),
    );
    section.hidden = groups.length === 0;
    if (!focused) return;
    if (focused.isConnected) focusLicenseControl(focused, { preventScroll: true });
    else fallbackFocus.focus();
  }

  return { section, render };
}
