// Pure tab-list model and strip markup. KINDS is the registry later Chat, Files and
// file tabs plug into without reshaping the list operations.
import { esc, short } from "./html";
import { icon } from "./icons";

export const KINDS = Object.freeze({
  card: Object.freeze({
    icon: "sticky-note",
    label: (t) => t?.title || short(t?.id || ""),
    closable: true,
    pinned: false,
  }),
  chat: Object.freeze({
    icon: "message-square",
    label: (t) => t?.title || "Chat",
    closable: false,
    pinned: true,
  }),
  closed: Object.freeze({
    icon: "check",
    label: (t) => t?.title || "Closed",
    closable: false,
    pinned: true,
  }),
  files: Object.freeze({
    icon: "files",
    label: () => "Files",
    closable: false,
    pinned: true,
  }),
  report: Object.freeze({
    icon: "chart-column",
    label: () => "Report",
    closable: false,
    pinned: true,
  }),
  file: Object.freeze({
    icon: "file",
    label: (t) => t?.title || (t?.id || "").split("/").pop() || t?.id || "",
  }),
});

export const CLOSED_ID = "closed";
export const REPORT_ID = "report";
export const MRU_LIMIT = 20;

// touchMru moves id to the front of a recent-activation list, drops duplicates and keeps at
// most limit entries; a falsy id leaves the list unchanged.
export function touchMru(mru, id, limit = MRU_LIMIT) {
  const list = (mru || []).filter((x) => x !== id);
  if (!id) return list;
  return [id, ...list].slice(0, limit);
}

export function chatTab() {
  return tabModel("chat", "chat", "Chat");
}

export function closedTab(count = 0) {
  return tabModel(CLOSED_ID, "closed", "Closed " + count);
}

export function filesTab() {
  return tabModel("files", "files", "Files");
}

export function reportTab() {
  return tabModel(REPORT_ID, "report", "Report");
}

export function tabModel(id, kind, title) {
  const spec = KINDS[kind];
  return { id, kind, title: title ?? "", icon: spec ? spec.icon : null };
}

// tabLabel falls back to the short id for an unknown kind or an untitled tab.
export function tabLabel(tab) {
  const spec = KINDS[tab?.kind];
  return spec ? spec.label(tab) : short(tab?.id || "");
}

export function openTab(tabs, tab) {
  const list = tabs || [];
  if (list.some((t) => t.id === tab.id)) return { tabs: list, active: tab.id };
  return { tabs: [...list, tab], active: tab.id };
}

export function closeTab(tabs, id, active = null, mru = []) {
  const list = tabs || [];
  const tab = list.find((t) => t.id === id);
  const spec = KINDS[tab?.kind];
  if (spec && spec.closable === false) return { tabs: list, active };
  const index = list.findIndex((t) => t.id === id);
  if (index < 0) return { tabs: list, active };
  const next = list.filter((t) => t.id !== id);
  if (id !== active) return { tabs: next, active };
  const recent = (mru || []).find((rid) => next.some((t) => t.id === rid));
  if (recent) return { tabs: next, active: recent };
  const right = next[index];
  const left = next[index - 1];
  return { tabs: next, active: right?.id ?? left?.id ?? null };
}

// focusTab resolves the tab to focus: the id when present, otherwise nothing.
export function focusTab(tabs, id) {
  return (tabs || []).some((t) => t.id === id) ? id : null;
}

export function reorderTabs(tabs, from, to) {
  const list = [...(tabs || [])];
  if (!list.length) return list;
  const clamp = (n) => Math.max(0, Math.min(list.length - 1, Number.isFinite(Number(n)) ? Math.trunc(Number(n)) : 0));
  const a = clamp(from);
  const b = clamp(to);
  if (a === b) return list;
  const [moved] = list.splice(a, 1);
  list.splice(b, 0, moved);
  return list;
}

// panelTabs builds the strip from the saved ids: Chat, Closed, Files and Report are always
// pinned ahead of the saved tabs, and resolve(id) names any other open tab as { kind, title }.
// An id that resolves to nothing, or to an unknown kind, is dropped.
export function panelTabs(ids, resolve = () => null, { closed = 0 } = {}) {
  const tabs = [chatTab(), closedTab(closed), filesTab(), reportTab()];
  for (const id of ids || []) {
    if (tabs.some((t) => t.id === id)) continue;
    const found = resolve(id);
    if (!found || !KINDS[found.kind]) continue;
    tabs.push(tabModel(id, found.kind, found.title));
  }
  return tabs;
}

// restoreTabs rebuilds the strip on load and focuses the saved tab, else Chat.
export function restoreTabs(ids, active = null, resolve = undefined, opts = {}) {
  const tabs = panelTabs(ids, resolve, opts);
  return { tabs, active: focusTab(tabs, active) ?? "chat" };
}

// tabKind is the kind of the tab with id, or null when no such tab is open.
export function tabKind(tabs, id) {
  return (tabs || []).find((t) => t.id === id)?.kind ?? null;
}

export function tabsToIds(tabs) {
  return (tabs || []).map((t) => t.id);
}

export function tabStripHTML(tabs, active = null, cues = {}) {
  return (tabs || [])
    .map((t) => {
      const spec = KINDS[t.kind];
      const mark = spec ? icon(spec.icon, { size: 14 }) : "";
      const label = tabLabel(t);
      const on = t.id === active;
      const closable = spec ? spec.closable !== false : true;
      const closeBtn = closable
        ? `<button class="tab-close" data-close="${esc(t.id)}" title="Close" aria-label="Close ${esc(label)}">×</button>`
        : "";
      const draggable = spec ? !spec.pinned : true;
      const cue = !on && cues[t.id] ? ` cue-${cues[t.id]}` : "";
      const cls = `tab-item${on ? " active" : ""}${spec?.pinned ? " pinned" : ""}${cue}`;
      return `<div class="${cls}" data-id="${esc(t.id)}" title="${esc(label)}" role="tab" draggable="${draggable}" aria-selected="${on}">${mark}<span class="tab-label">${esc(label)}</span>${closeBtn}</div>`;
    })
    .join("");
}
