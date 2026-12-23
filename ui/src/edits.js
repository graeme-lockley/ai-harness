// Unsaved-edit guard. The drawer's DOM wiring in main.js is outside coverage, so the
// "may this navigation drop the editor's text?" decision lives here as a DOM-free module
// taking a plain {editing, text, saved} record.

export const DISCARD = "Discard unsaved edits to this card?";

// dirty reports whether the editor holds text the server has not been told about.
export function dirty(state) {
  return !!state.editing && state.text !== state.saved;
}

// guard asks before a navigation that would drop unsaved text. ask defaults to window.confirm
// so tests can inject a stub and the module needs no DOM.
export function guard(state, { ask = (m) => confirm(m), message = DISCARD } = {}) {
  if (!dirty(state)) return true;
  return ask(message);
}
