import { el } from './app.js';

// The "Declared at" row shared by the Overview detail and the Recommendations
// dialog. The server sends the text (viewmodel.DeclaredAtDisplay); this module
// only lays it out.

const declaredAtHelp = 'Where this resource is declared in the program.';

// declaredAtValue returns the server path as text nodes with a break after
// each slash, or the server's explanation when the path is absent.
function declaredAtValue(display) {
  const path = display?.declaredAt;
  if (typeof path === 'string' && path !== '') {
    const nodes = [];
    path.split('/').forEach((part, index) => {
      if (index > 0) {
        nodes.push('/');
        nodes.push(el('wbr'));
      }
      nodes.push(part);
    });
    return nodes;
  }
  const note = display?.declaredAtNote;
  return typeof note === 'string' ? note : '';
}

function declaredAtTerm() {
  return el('dt', { title: declaredAtHelp },
    el('span', { class: 'declared-at-label', text: 'Declared at' }),
    el('span', { class: 'visually-hidden', text: ` ${declaredAtHelp}` }));
}

// declaredAtRow returns the term and definition for a display carrying
// declaredAt or declaredAtNote, and no elements when it carries neither.
export function declaredAtRow(display) {
  const value = declaredAtValue(display);
  if (Array.isArray(value)) return [declaredAtTerm(), el('dd', { class: 'declared-at' }, ...value)];
  if (value === '') return [];
  return [declaredAtTerm(), el('dd', { class: 'declared-at-note', text: value })];
}
