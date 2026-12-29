// Overview surface pure logic: URL route helpers, snapshot normalisation and the
// shell markup. Board activity and card verbs come from the server snapshot; this
// module never classifies boards or cards.
import { esc } from "./html";

const isObject = (v) => v !== null && typeof v === "object" && !Array.isArray(v);
const objectOf = (v) => (isObject(v) ? v : {});
const listOf = (v) => (Array.isArray(v) ? v : []);
const str = (v) => (typeof v === "string" ? v : "");
const num = (v) => (typeof v === "number" && Number.isFinite(v) ? v : Number.parseInt(v ?? 0, 10) || 0);
const bool = (v) => v === true;

// overviewHash returns the deep-linkable overview route carrying the origin board.
export function overviewHash(origin) {
  const o = objectOf(origin);
  return `#overview?project=${encodeURIComponent(str(o.project))}&board=${encodeURIComponent(str(o.board))}`;
}

// parseOverviewHash accepts only an #overview?project=...&board=... hash with both
// origin values present, returning {project, board} or null.
export function parseOverviewHash(hash) {
  const raw = str(hash).replace(/^#/, "");
  const q = raw.indexOf("?");
  if (q < 0 || raw.slice(0, q) !== "overview") return null;
  const query = raw.slice(q + 1);
  if (!query) return null;
  const params = query.split("&");
  const values = {};
  for (const part of params) {
    const eq = part.indexOf("=");
    if (eq <= 0) return null;
    let k;
    let v;
    try {
      k = decodeURIComponent(part.slice(0, eq));
      v = decodeURIComponent(part.slice(eq + 1));
    } catch {
      return null;
    }
    if ((k !== "project" && k !== "board") || Object.prototype.hasOwnProperty.call(values, k)) return null;
    values[k] = v;
  }
  if (!values.project || !values.board) return null;
  return { project: values.project, board: values.board };
}

const samePair = (a, b) => !!a && !!b && a.project === b.project && a.board === b.board;

// resolveOverviewOrigin prefers the served route board, then the saved board, then
// the first served board, and returns null when nothing is served.
export function resolveOverviewOrigin(route, boards, saved) {
  const served = listOf(boards).map((b) => ({ project: str(objectOf(b).project), board: str(objectOf(b).board) }));
  const pick = (candidate) => {
    const c = objectOf(candidate);
    if (!c.project || !c.board) return null;
    return served.find((b) => samePair(b, c)) || null;
  };
  const fromRoute = pick(route);
  if (fromRoute) return fromRoute;
  const savedText = str(saved);
  const fromSaved = isObject(saved)
    ? pick(saved)
    : served.find((b) => `${b.project}/${b.board}` === savedText) || null;
  if (fromSaved) return fromSaved;
  return served.length ? served[0] : null;
}

function normalizeCardRef(v) {
  const o = objectOf(v);
  return { project: str(o.project), board: str(o.board), id: str(o.id), title: str(o.title) };
}

function normalizeRun(v) {
  if (!isObject(v)) return null;
  return {
    step: str(v.step),
    status: str(v.status),
    elapsed_seconds: num(v.elapsed_seconds),
    model: str(v.model),
    log_tail: str(v.log_tail),
  };
}

function normalizeCard(v) {
  const o = objectOf(v);
  return {
    id: str(o.id),
    title: str(o.title),
    kind: str(o.kind),
    column: str(o.column),
    sub_column: str(o.sub_column),
    step: str(o.step),
    verb: str(o.verb),
    attempts: num(o.attempts),
    failed: bool(o.failed),
    waiting_on: listOf(o.waiting_on).map(normalizeCardRef),
    children_open: num(o.children_open),
    since: str(o.since),
    age_seconds: num(o.age_seconds),
    last_run: normalizeRun(o.last_run),
  };
}

function normalizeColumn(v) {
  const o = objectOf(v);
  return {
    id: str(o.id),
    name: str(o.name),
    wip: o.wip === null || o.wip === undefined ? null : num(o.wip),
    full: bool(o.full),
    ready: num(o.ready),
    doing: num(o.doing),
    done: num(o.done),
    published: num(o.published),
  };
}

function normalizeSeam(v) {
  const o = objectOf(v);
  return {
    kind: str(o.kind),
    card: str(o.card),
    target_project: str(o.target_project),
    target_board: str(o.target_board),
    target_card: str(o.target_card),
    count: num(o.count),
    label: str(o.label),
  };
}

function normalizeOldest(v) {
  if (!isObject(v)) return null;
  return {
    card: str(v.card),
    title: str(v.title),
    since: str(v.since),
    age_seconds: num(v.age_seconds),
  };
}

function normalizeBoard(v) {
  const o = objectOf(v);
  return {
    id: str(o.id),
    name: str(o.name),
    project: str(o.project),
    frozen: bool(o.frozen),
    empty: bool(o.empty),
    activity: str(o.activity),
    last_activity_at: str(o.last_activity_at),
    oldest_in_flow: normalizeOldest(o.oldest_in_flow),
    columns: listOf(o.columns).map(normalizeColumn),
    cards: listOf(o.cards).map(normalizeCard),
    seams: listOf(o.seams).map(normalizeSeam),
  };
}

function normalizeThroughput(v) {
  const o = objectOf(v);
  return {
    closed_today: num(o.closed_today),
    days: listOf(o.days).map((day) => {
      const d = objectOf(day);
      return { date: str(d.date), closed: num(d.closed) };
    }),
  };
}

function normalizeHealth(v) {
  const o = objectOf(v);
  return {
    kind: str(o.kind),
    project: str(o.project),
    board: str(o.board),
    message: str(o.message),
    until: str(o.until),
  };
}

function normalizeAttention(v) {
  const o = objectOf(v);
  return {
    project: str(o.project),
    board: str(o.board),
    card: str(o.card),
    title: str(o.title),
    verb: str(o.verb),
    step: str(o.step),
    attempts: num(o.attempts),
    since: str(o.since),
    age_seconds: num(o.age_seconds),
  };
}

// normalizeOverview turns an /overview payload or push snapshot into a safe,
// fully-shaped model with escaped-safe string fields and zero defaults.
export function normalizeOverview(payload) {
  const p = objectOf(payload);
  const t = objectOf(p.thresholds);
  const seats = objectOf(p.seats);
  return {
    seq: num(p.seq),
    thresholds: {
      moved_seconds: num(t.moved_seconds),
      stalled_seconds: num(t.stalled_seconds),
      silent_seconds: num(t.silent_seconds),
    },
    health: listOf(p.health).map(normalizeHealth),
    seats: { used: num(seats.used), agents: num(seats.agents), projects: num(seats.projects) },
    attention: listOf(p.attention).map(normalizeAttention),
    projects: listOf(p.projects).map((item) => {
      const proj = objectOf(item);
      return {
        id: str(proj.id),
        name: str(proj.name),
        url: str(proj.url),
        throughput: normalizeThroughput(proj.throughput),
        boards: listOf(proj.boards).map(normalizeBoard),
      };
    }),
  };
}

// overviewShellHTML renders the load, error, empty and loaded states for the
// overview surface. Loaded snapshots start with the project and board summary.
export function overviewShellHTML({ snapshot = null, loading = false, error = "" } = {}) {
  if (error) {
    return `<div class="ov-state ov-error" role="alert"><p class="message err">${esc(error)}</p></div>`;
  }
  if (loading && !snapshot) {
    return `<div class="ov-state ov-loading" role="status">Loading overview…</div>`;
  }
  if (!snapshot || snapshot.projects.length === 0) {
    return `<div class="ov-state ov-empty"><p class="ov-empty-text">No boards are served yet.</p></div>`;
  }
  const projects = snapshot.projects.map((project) => {
    const boards = project.boards.map((board) => `<li class="ov-shell-board">${esc(board.name || board.id)}</li>`).join("");
    return `<section class="ov-shell-project"><h2 class="ov-project-name">${esc(project.name || project.id)}</h2><ul class="ov-shell-boards">${boards}</ul></section>`;
  }).join("");
  return `<div class="ov-estate" data-seq="${snapshot.seq}">${projects}</div>`;
}

// overviewGlyph summarises the estate snapshot for the wordmark: needs-you comes
// from server attention rows, working from server board activity, warning from
// estate health. It never derives a classification.
export function overviewGlyph(snapshot) {
  const snap = normalizeOverview(snapshot);
  let working = 0;
  for (const project of snap.projects) {
    for (const board of project.boards) {
      if (board.activity === "working") working++;
    }
  }
  return { needsYou: snap.attention.length, working, warning: snap.health.length > 0 };
}

// wordmarkModel labels the destination surface and describes the live glyph for
// the wordmark button's accessible name.
export function wordmarkModel({ overviewOpen = false, snapshot = null } = {}) {
  const open = overviewOpen === true;
  const destination = open ? "Board" : "Overview";
  const glyph = overviewGlyph(snapshot);
  const summary = [];
  if (glyph.needsYou) summary.push(`${glyph.needsYou} need you`);
  if (glyph.working) summary.push(`${glyph.working} working`);
  if (glyph.warning) summary.push("warning");
  return {
    overviewOpen: open,
    destination,
    ariaLabel: `${open ? "Back to board" : "Open overview"}${summary.length ? `: ${summary.join(", ")}` : ""}`,
    ariaPressed: open,
    summary: summary.join(", "),
    glyph,
  };
}

// wordmarkGlyphHTML always renders the three glyph slots, escaping every numeric
// count and keeping the warning mark accessible when health is degraded.
export function wordmarkGlyphHTML(glyph) {
  const g = objectOf(glyph);
  const needs = g.needsYou ?? 0;
  const working = g.working ?? 0;
  const warning = Boolean(g.warning);
  return `<span class="wordmark-marks" data-needs="${esc(needs)}" data-working="${esc(working)}" data-warning="${warning ? "true" : "false"}"><span class="wm-mark wm-needs" title="Needs you">${esc(needs)}</span><span class="wm-mark wm-working" title="Working">${esc(working)}</span><span class="wm-warning" ${warning ? 'role="img" aria-label="Estate warning"' : 'aria-hidden="true"'}>!</span></span>`;
}
