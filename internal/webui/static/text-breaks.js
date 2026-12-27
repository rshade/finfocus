import { el } from './app.js';

// Line-break hints for long names. The text itself never changes, so copying,
// searching, and screen readers still get the exact name.

const identifierParts = /[^/:]+[/:]*|[/:]+/g;
const propertyNameParts = /(?:[A-Z]+|[^A-Z./:])[^A-Z./:]*[./:]*|[./:]+/g;

function withBreaks(text, parts) {
  return (text?.match(parts) ?? []).flatMap((part, index) => (index > 0 ? [el('wbr'), part] : [part]));
}

// identifierNodes lets a URN, ARN, or resource type wrap after ":" and "/".
export function identifierNodes(text) {
  return withBreaks(text, identifierParts);
}

// propertyNameNodes lets a dotted camelCase name wrap between its words.
export function propertyNameNodes(text) {
  return withBreaks(text, propertyNameParts);
}
