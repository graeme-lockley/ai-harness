// In-app confirmation vocabulary. The decision is a plain descriptor and the dialog body is a
// pure string builder, so `main.js` only runs the dialog's event loop.
import { esc } from "./html";

export function confirmSpec(action, card) {
  const title = card?.title || "this card";
  switch (action) {
    case "delete":
      return {
        title: "Delete draft",
        message: `Delete “${title}”? This cannot be undone.`,
        confirmLabel: "Delete",
        danger: true,
      };
    case "restart":
      return {
        title: "Restart card",
        message: `Restart “${title}” in its column?`,
        confirmLabel: "Restart",
        danger: false,
      };
    case "discard":
      return {
        title: "Discard unsaved edits",
        message: "Discard unsaved edits to this card?",
        confirmLabel: "Discard",
        danger: true,
      };
    case "restart-harness":
      return {
        title: "Restart and rebuild harness",
        message:
          "Stop the harness, pull, rebuild and start it again? Running cards and the project session will be interrupted.",
        confirmLabel: "Restart and rebuild",
        danger: true,
      };
    default:
      throw new Error(`unknown confirmation: ${action}`);
  }
}

export function confirmHTML(spec) {
  const cls = spec.danger ? ' class="danger"' : "";
  return (
    `<h3 id="confirm-title">${esc(spec.title)}</h3>` +
    `<p id="confirm-message">${esc(spec.message)}</p>` +
    `<menu><button value="cancel" formnovalidate>Cancel</button>` +
    `<button id="confirm-ok" value="ok"${cls}>${esc(spec.confirmLabel)}</button></menu>`
  );
}
