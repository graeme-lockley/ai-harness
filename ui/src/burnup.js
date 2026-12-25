// Pure burn-up model for the Report tab: UTC day helpers, selection parsing and matching,
// per-project selection storage, daily series, throughput forecast and chart markup. No DOM,
// fetch or colour literals; charts.js owns every SVG mark.
const ISO_DAY_RE = /^(\d{4})-(\d{2})-(\d{2})$/;

function parseDay(value) {
  if (typeof value !== "string" || value.length < 10) return "";
  const head = value.slice(0, 10);
  const match = ISO_DAY_RE.exec(head);
  if (!match) return "";
  const year = Number(match[1]);
  const month = Number(match[2]);
  const day = Number(match[3]);
  const probe = new Date(Date.UTC(year, month - 1, day));
  if (probe.getUTCFullYear() !== year || probe.getUTCMonth() !== month - 1 || probe.getUTCDate() !== day) return "";
  return head;
}

// dayOf keeps only the UTC YYYY-MM-DD prefix of an ISO date or timestamp; invalid input is "".
export function dayOf(value) {
  return parseDay(value);
}

// addDays walks the UTC calendar so DST never changes a day count or skips a date.
export function addDays(day, n) {
  const base = parseDay(day);
  if (!base || typeof n !== "number" || !Number.isFinite(n)) return "";
  const [year, month, date] = base.split("-").map(Number);
  const at = new Date(Date.UTC(year, month - 1, date + Math.trunc(n)));
  if (!Number.isFinite(at.getTime())) return "";
  return at.toISOString().slice(0, 10);
}

// eachDay returns every UTC day from and to inclusive, or [] for invalid or inverted bounds.
export function eachDay(from, to) {
  const first = parseDay(from);
  const last = parseDay(to);
  if (!first || !last || first > last) return [];
  const days = [];
  for (let day = first; day && day <= last; day = addDays(day, 1)) days.push(day);
  return days;
}

const EMPTY_SELECTION = Object.freeze({ ids: "", from: "", to: "", title: "" });

export function selectionKey(project) {
  return `harness:burnup:${project}`;
}

// normalizeSelection keeps only the four string fields, defaulting missing or non-strings.
export function normalizeSelection(value) {
  const source = value && typeof value === "object" && !Array.isArray(value) ? value : {};
  const field = (key) => (typeof source[key] === "string" ? source[key] : "");
  return { ids: field("ids"), from: field("from"), to: field("to"), title: field("title") };
}

// parseRefs splits on commas and whitespace, drops empties and dedupes preserving order.
export function parseRefs(text) {
  if (typeof text !== "string") return [];
  const refs = [];
  const seen = new Set();
  for (const piece of text.split(/[\s,]+/)) {
    const ref = piece.trim();
    if (!ref || seen.has(ref)) continue;
    seen.add(ref);
    refs.push(ref);
  }
  return refs;
}

// matchRefs resolves refs case-insensitively: an exact id wins, then a unique prefix; misses
// are unknown and several prefix hits are ambiguous with all matching ids. Ambiguous refs
// contribute no card.
export function matchRefs(cards, refs) {
  const list = Array.isArray(cards) ? cards : [];
  const matched = [];
  const ids = [];
  const unknown = [];
  const ambiguous = [];
  const added = new Set();
  const add = (card) => {
    const id = String(card?.id ?? "");
    if (added.has(id)) return;
    added.add(id);
    matched.push(card);
    ids.push(id);
  };
  for (const raw of Array.isArray(refs) ? refs : []) {
    const ref = String(raw ?? "").trim();
    if (!ref) continue;
    const needle = ref.toLowerCase();
    const exact = list.find((card) => String(card?.id ?? "").toLowerCase() === needle);
    if (exact) {
      add(exact);
      continue;
    }
    const hits = list.filter((card) => String(card?.id ?? "").toLowerCase().startsWith(needle));
    if (hits.length === 1) add(hits[0]);
    else if (hits.length === 0) unknown.push(ref);
    else ambiguous.push({ ref, ids: hits.map((card) => String(card?.id ?? "")) });
  }
  return { matched, ids, unknown, ambiguous };
}

// selectCards takes the union of ref matches, created-day window matches and a case-insensitive
// title substring, keeping report order. An empty title matches none; an absent date window
// imposes no date match.
export function selectCards(cards, selection) {
  const list = Array.isArray(cards) ? cards : [];
  const sel = normalizeSelection(selection);
  const refMatch = matchRefs(list, parseRefs(sel.ids));
  const refIds = new Set(refMatch.ids);
  const fromRaw = sel.from.trim() !== "";
  const toRaw = sel.to.trim() !== "";
  const fromDay = fromRaw ? dayOf(sel.from) : "";
  const toDay = toRaw ? dayOf(sel.to) : "";
  const dateActive = fromRaw || toRaw;
  const dateValid = (!fromRaw || !!fromDay) && (!toRaw || !!toDay) && (!fromRaw || !toRaw || fromDay <= toDay);
  const needle = sel.title.toLowerCase();
  const picked = [];
  for (const card of list) {
    if (!card || typeof card !== "object") continue;
    const byRef = refIds.has(String(card.id ?? ""));
    const created = dayOf(card.created_at);
    const byDate = dateActive && dateValid && !!created && (!fromDay || created >= fromDay) && (!toDay || created <= toDay);
    const byTitle = needle !== "" && String(card.title ?? "").toLowerCase().includes(needle);
    if (byRef || byDate || byTitle) picked.push(card);
  }
  return {
    cards: picked,
    ids: picked.map((card) => String(card.id ?? "")),
    matchedRefs: refMatch.matched,
    unknown: refMatch.unknown,
    ambiguous: refMatch.ambiguous,
  };
}

// loadSelection reads and normalises a project's selection, returning the empty selection on
// missing or malformed JSON and swallowing disabled storage.
export function loadSelection(project, storage = null) {
  if (!storage) return normalizeSelection(EMPTY_SELECTION);
  let raw;
  try {
    raw = storage.getItem(selectionKey(project));
  } catch {
    return normalizeSelection(EMPTY_SELECTION);
  }
  if (!raw) return normalizeSelection(EMPTY_SELECTION);
  try {
    return normalizeSelection(JSON.parse(raw));
  } catch {
    return normalizeSelection(EMPTY_SELECTION);
  }
}

// saveSelection writes the normalised selection for one project and swallows storage errors.
export function saveSelection(project, selection, storage = null) {
  const normal = normalizeSelection(selection);
  if (!storage) return normal;
  try {
    storage.setItem(selectionKey(project), JSON.stringify(normal));
  } catch {
    /* keep rendering when storage is disabled or full */
  }
  return normal;
}
