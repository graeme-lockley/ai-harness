// The keyboard map and the `?` overlay come from the same table, so the shipped keys and the
// advertised keys cannot drift. `keyAction` is pure over a KeyboardEvent-shaped object.
import { esc } from "./html";

const BINDINGS = [
  { action: "palette", label: "Command palette", display: "⌘K / Ctrl-K", bindings: [{ key: "k", mod: true }] },
  { action: "quick-open", label: "Quick open file", display: "⌘P / Ctrl-P", bindings: [{ key: "p", mod: true }] },
  { action: "save", label: "Save file", display: "⌘S / Ctrl-S", bindings: [{ key: "s", mod: true }] },
  { action: "focus-chat", label: "Focus chat", display: "⌘L / Ctrl-L", bindings: [{ key: "l", mod: true }] },
  { action: "next", label: "Next card", display: "j / ↓", bindings: [{ key: "j" }, { key: "ArrowDown" }] },
  { action: "prev", label: "Previous card", display: "k / ↑", bindings: [{ key: "k" }, { key: "ArrowUp" }] },
  { action: "next-column", label: "Next column", display: "l / →", bindings: [{ key: "l" }, { key: "ArrowRight" }] },
  { action: "prev-column", label: "Previous column", display: "h / ←", bindings: [{ key: "h" }, { key: "ArrowLeft" }] },
  { action: "open", label: "Open card", display: "Enter", bindings: [{ key: "Enter" }] },
  { action: "escape", label: "Close overlay or dialog", display: "Escape", bindings: [{ key: "Escape" }] },
  { action: "close-report", label: "Close report", display: "Escape", bindings: [{ key: "Escape", mode: "report" }] },
  { action: "close-overview", label: "Close overview", display: "Escape", bindings: [{ key: "Escape", mode: "overview" }] },
  { action: "toggle-panel", label: "Toggle panel", display: "⌘\\ / Ctrl-\\", bindings: [{ key: "\\", mod: true }] },
  { action: "new-card", label: "New card", display: "n", bindings: [{ key: "n" }] },
  { action: "zoom-in", label: "Zoom in", display: "+", bindings: [{ key: "+" }, { key: "=" }] },
  { action: "zoom-out", label: "Zoom out", display: "-", bindings: [{ key: "-" }] },
  { action: "zoom-reset", label: "Reset zoom", display: "0", bindings: [{ key: "0" }] },
  { action: "help", label: "Keyboard shortcuts", display: "?", bindings: [{ key: "?" }] },
];

export function shortcutMap() {
  return BINDINGS.map((b) => ({
    action: b.action,
    label: b.label,
    display: b.display,
    bindings: b.bindings.map((k) => ({ ...k })),
  }));
}

export function keyAction(e, { mode = "board" } = {}) {
  const key = e?.key;
  if (!key) return null;
  const mod = !!(e.metaKey || e.ctrlKey);
  const target = e.target;
  const inField = !!(
    target &&
    (target.isContentEditable || ["INPUT", "TEXTAREA", "SELECT"].includes(target.tagName))
  );

  if (key === "Escape") return mode === "report" ? "close-report" : mode === "overview" ? "close-overview" : "escape";
  if (mod && key === "\\") return "toggle-panel";
  if (mod && key.toLowerCase() === "p") return "quick-open";
  if (mod && key.toLowerCase() === "s") return "save";
  if (mod && key.toLowerCase() === "l") return "focus-chat";

  if (mode === "palette") {
    if (key === "ArrowDown") return "next";
    if (key === "ArrowUp") return "prev";
    if (key === "Enter") return "open";
    if (mod && key.toLowerCase() === "k") return "palette";
    return null;
  }

  if (mode === "edit" || mode === "dialog" || inField) return null;
  if (mod && key.toLowerCase() === "k") return "palette";
  if (mod || e.altKey) return null;
  // Overview hides the board, so board-only actions (focus, columns, open, new card, zoom)
  // stay inert there; only the help overlay remains.
  if (mode === "overview") return key === "?" ? "help" : null;

  for (const b of BINDINGS) {
    for (const k of b.bindings) {
      if (!k.mod && k.key === key) return b.action;
    }
  }
  return null;
}

export function shortcutHTML() {
  const rows = shortcutMap()
    .map((b) => `<div class="keys-row"><dt><kbd>${esc(b.display)}</kbd></dt><dd>${esc(b.label)}</dd></div>`)
    .join("");
  return `<h2>Keyboard shortcuts</h2><dl class="keys-list">${rows}</dl>`;
}
