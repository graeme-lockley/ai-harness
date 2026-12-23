// Unsaved-edit guard. The drawer's DOM wiring in main.js is outside coverage, so the
// "may this navigation drop the editor's text?" decision lives here as a DOM-free module
// taking a plain {editing, text, saved} record.

export const DISCARD = "Discard unsaved edits to this card?";

const defaultAsk = (m) => confirm(m);
let askFn = defaultAsk;

// setAsk swaps the default confirmation, letting production plug the in-app dialog in and
// tests inject a stub. A falsy value restores the window.confirm fallback.
export function setAsk(fn) {
  askFn = fn || defaultAsk;
}

// dirty reports whether the editor holds text the server has not been told about.
export function dirty(state) {
  return !!state.editing && state.text !== state.saved;
}

// editView decides what the shared editor control shows for the active card tab: an
// in-progress edit restores its own buffer and keeps the revision it loaded from, while an
// idle tab shows the saved file at the card's current revision.
export function editView(tab, card) {
  const editing = !!tab?.editing;
  return {
    value: tab?.editText ?? card?.file ?? "",
    revision: editing ? tab.editedRevision ?? null : card?.revision ?? null,
  };
}

// guard asks before a navigation that would drop unsaved text. It is async because the
// in-app confirmation is a dialog, not a blocking browser prompt.
export async function guard(state, { ask = askFn, message = DISCARD } = {}) {
  if (!dirty(state)) return true;
  return await ask(message);
}
