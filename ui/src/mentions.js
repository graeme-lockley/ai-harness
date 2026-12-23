import { depMatch, esc, short, where } from "./html.js";
import { icon } from "./icons.js";
import { matchAndSort } from "./quickopen.js";

// mentionCandidates({cards, files}, query)
// cards: Map of id -> card record (or cardIndex)
// files: string array of relative file paths
// query: string to filter by (or empty)
// returns ranked candidate rows:
// card candidate: { kind: "card", ref: id, label: title, sub: `${short(id)} · ${where(card)}` }
// file candidate: { kind: "file", ref: path, label: filename, sub: dirname or "" }
export function mentionCandidates({ cards, files } = {}, query = "") {
  const q = (query || "").trim().toLowerCase();
  const cardRows = [];

  if (cards instanceof Map || (cards && typeof cards.entries === "function")) {
    for (const [id, c] of cards.entries()) {
      const title = c?.title || "";
      const sId = short(id);
      const loc = c?.position ? where(c) : "";
      const sub = [sId, loc].filter(Boolean).join(" · ");
      const row = {
        kind: "card",
        ref: id,
        label: title || sId,
        sub,
      };

      if (!q) {
        cardRows.push({ row, score: 0 });
      } else {
        const titleLower = title.toLowerCase();
        const idLower = id.toLowerCase();
        let score = -1;
        if (titleLower.startsWith(q)) score = 0;
        else if (idLower.startsWith(q)) score = 1;
        else if (titleLower.includes(q)) score = 2;
        else if (idLower.includes(q)) score = 3;

        if (score >= 0) {
          cardRows.push({ row, score });
        }
      }
    }
  }

  cardRows.sort((a, b) => {
    if (a.score !== b.score) return a.score - b.score;
    return a.row.label.localeCompare(b.row.label);
  });

  const fileList = Array.isArray(files) ? files : [];
  const sortedFiles = matchAndSort(fileList, query);
  const fileRows = sortedFiles.map((p) => {
    const parts = p.split("/");
    const name = parts.pop() || p;
    const dir = parts.join("/");
    return {
      kind: "file",
      ref: p,
      label: name,
      sub: dir,
    };
  });

  return [...cardRows.map((c) => c.row), ...fileRows];
}

// mentionToken(kind, ref) -> "@card <ref>" / "@file <path>"
export function mentionToken(kind, ref) {
  if (kind === "file") {
    return `@file ${ref}`;
  }
  return `@card ${ref}`;
}

// parseMentions(text) -> [{kind, ref, start, end}]
// recognizes @card <ref> and @file <path> where ref/path runs until whitespace or end of string.
export function parseMentions(text = "") {
  if (typeof text !== "string" || !text) return [];
  const regex = /@(card|file)\s+([^\s]+)/g;
  const matches = [];
  let m;
  while ((m = regex.exec(text)) !== null) {
    matches.push({
      kind: m[1],
      ref: m[2],
      start: m.index,
      end: m.index + m[0].length,
    });
  }
  return matches;
}

// contextFromMentions(tokens) -> {card?, file?}
// Last card ref and last file ref, singular per wire context spec.
export function contextFromMentions(tokens = []) {
  if (!Array.isArray(tokens) || tokens.length === 0) return {};
  const ctx = {};
  for (const t of tokens) {
    if (t?.kind === "card" && t.ref) {
      ctx.card = t.ref;
    } else if (t?.kind === "file" && t.ref) {
      ctx.file = t.ref;
    }
  }
  return ctx;
}

// mentionChipHTML(kind, ref, index)
// card chips resolve title/position via depMatch; file chips show the path.
export function mentionChipHTML(kind, ref = "", index = new Map()) {
  if (kind === "card") {
    const [resolvedId, match] = depMatch(ref, index);
    const label = match?.title ? match.title : short(resolvedId || ref);
    const target = resolvedId || ref;
    return `<a href="#card/${esc(target)}" class="mention-chip card" data-id="${esc(target)}" title="${esc(label)}">${icon("sticky-note")}<span class="mention-label">${esc(label)}</span></a>`;
  }
  return `<span class="mention-chip file" data-path="${esc(ref)}" title="${esc(ref)}">${icon("file")}<span class="mention-label">${esc(ref)}</span></span>`;
}
