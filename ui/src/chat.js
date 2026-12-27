// Chat composer, slash command and draft models.

import { esc, short } from "./html";
import { linkifyCardIds } from "./links";
import { mentionChipHTML, parseMentions } from "./mentions";
import { harnessTouch, resolveTouch } from "./pulse";
import { entryHTML } from "./transcript";

export function draftKey(project, board) {
  return `harness:draft:${project || ""}:${board || ""}`;
}

export function loadDraft(project, board, storage = localStorage) {
  if (!storage || !project || !board) return "";
  try {
    return storage.getItem(draftKey(project, board)) ?? "";
  } catch {
    return "";
  }
}

export function saveDraft(project, board, text, storage = localStorage) {
  if (!storage || !project || !board) return;
  try {
    const key = draftKey(project, board);
    if (!text) {
      storage.removeItem(key);
    } else {
      storage.setItem(key, text);
    }
  } catch {
    /* ignore storage quota or disabled storage */
  }
}

export function parseSlash(text) {
  if (!text || typeof text !== "string") {
    return null;
  }
  const trimmed = text.trim();
  if (!trimmed.startsWith("/")) {
    return null;
  }
  const parts = trimmed.slice(1).trim().split(/\s+/);
  const name = parts[0] || "";
  const arg = parts.slice(1).join(" ");

  switch (name) {
    case "new":
    case "compact":
      return { command: name, arg: arg || null };
    case "reset":
    case "model":
      return { command: name, arg: arg || null };
    default:
      return { unknown: name };
  }
}

export function slashCompletions(query, models = []) {
  if (typeof query !== "string" || !query.startsWith("/")) {
    return [];
  }
  const q = query.slice(1).trim().toLowerCase();
  const commands = [
    { name: "/new", description: "Discard conversation and start fresh", command: "new" },
    { name: "/reset", description: "Reset session workspace [branch]", command: "reset" },
    { name: "/model", description: "Switch model", command: "model" },
    { name: "/compact", description: "Compact conversation history", command: "compact" },
  ];

  if (q.startsWith("model ") || q === "model") {
    const modelPrefix = q.startsWith("model ") ? q.slice(6).trim() : "";
    return models
      .filter((m) => m.toLowerCase().includes(modelPrefix))
      .map((m) => ({
        name: `/model ${m}`,
        description: `Switch model to ${m}`,
        command: "model",
        arg: m,
      }));
  }

  return commands.filter((c) => c.name.slice(1).startsWith(q));
}

export function composerMode(busy) {
  if (busy) {
    return { primary: "stop", secondary: "steer" };
  }
  return { primary: "send", secondary: null };
}

export function messageBody(text, { mode, context } = {}) {
  const body = { text };
  if (mode) {
    body.mode = mode;
  }
  if (context && typeof context === "object") {
    const ctx = {};
    if (context.card) ctx.card = context.card;
    if (context.file) ctx.file = context.file;
    if (Object.keys(ctx).length > 0) {
      body.context = ctx;
    }
  }
  return body;
}

export function historyPush(list = [], text, limit = 50) {
  if (!text || typeof text !== "string") {
    return [...list];
  }
  const trimmed = text.trim();
  if (!trimmed) {
    return [...list];
  }
  const next = [...list];
  if (next.length > 0 && next[next.length - 1] === trimmed) {
    return next;
  }
  next.push(trimmed);
  if (next.length > limit) {
    return next.slice(next.length - limit);
  }
  return next;
}

export function historyRecall(list = [], cursor) {
  if (!list || list.length === 0) {
    return { text: "", cursor: -1 };
  }
  const clamped = Math.max(0, Math.min(cursor, list.length - 1));
  return {
    text: list[clamped] ?? "",
    cursor: clamped,
  };
}

export function unreadCue({ working = false, replied = false } = {}) {
  if (working) return "working";
  if (replied) return "replied";
  return null;
}

export function chatUserHTML(text = "", cardIndex = new Map()) {
  const mentions = parseMentions(text);
  if (!mentions.length) {
    const lines = text.split("\n").map(esc).join("<br>");
    return `<div class="entry chat-user"><div class="chat-bubble prose">${lines}</div></div>`;
  }

  // Replace mention tokens with chips, preserving regular text escaped
  let html = "";
  let lastIndex = 0;
  for (const m of mentions) {
    if (m.start > lastIndex) {
      const chunk = text.slice(lastIndex, m.start);
      html += chunk.split("\n").map(esc).join("<br>");
    }
    html += mentionChipHTML(m.kind, m.ref, cardIndex);
    lastIndex = m.end;
  }
  if (lastIndex < text.length) {
    const chunk = text.slice(lastIndex);
    html += chunk.split("\n").map(esc).join("<br>");
  }

  return `<div class="entry chat-user"><div class="chat-bubble prose">${html}</div></div>`;
}

export function chatEntryHTML(entry, opts = {}) {
  if (!entry || !entry.kind) return "";
  const cardIndex = opts?.cardIndex || new Map();
  if (entry.kind === "user") {
    return chatUserHTML(entry.text ?? "", cardIndex);
  }

  const enhancedOpts = {
    ...opts,
    textTransform: (raw) => linkifyCardIds(raw, cardIndex),
    toolLinks: (toolEntry) => {
      const touch = harnessTouch(toolEntry);
      if (!touch) return "";
      const resolved = resolveTouch(touch, cardIndex);
      const target = resolved || touch.ref;
      if (!target) return "";
      return `<a class="tool-card-link" href="#card/${esc(target)}" title="Open card">${esc(short(target))}</a>`;
    },
  };

  return entryHTML(entry, enhancedOpts);
}

export function truncatedRow() {
  return `<div class="entry chat-truncated"><span class="chat-truncated-notice">Earlier messages not shown</span></div>`;
}

