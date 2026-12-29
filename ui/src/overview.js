// Overview surface pure logic: URL route helpers, snapshot normalisation and the
// shell markup. Board activity and card verbs come from the server snapshot; this
// module never classifies boards or cards.
import { displayName } from "./column";
import { formatElapsed } from "./elapsed";
import { esc } from "./html";
import { icon } from "./icons";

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
    waiting_reason: str(o.waiting_reason),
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
    state: str(o.state),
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

const oneLine = (v) => str(v).split(/\r?\n/)[0];

const HEALTH_LABELS = {
  model_backoff: "Gateway backoff",
  pull_failed: "Pull failed",
  invalid_config: "Invalid board config",
  stream_disconnected: "Stream disconnected",
};

function healthItemHTML(item) {
  const h = objectOf(item);
  const kind = str(h.kind);
  const label = HEALTH_LABELS[kind] || kind || "Health warning";
  const where = [str(h.project), str(h.board)].filter(Boolean).join("/");
  const detail = [where, str(h.message)].filter(Boolean).join(": ");
  return `<span class="ov-health-item ov-health-${esc(kind.replace(/[^a-z0-9_-]/gi, ""))}" data-kind="${esc(kind)}"><strong>${esc(label)}</strong>${detail ? ` <span class="ov-health-detail">${esc(detail)}</span>` : ""}</span>`;
}

// overviewSummaryHTML renders one status line: the estate health strip or a
// quiet All healthy item, seat capacity, and inline per-project throughput. It
// never renders a sparkline, global oldest age, WIP limits or classification
// thresholds.
export function overviewSummaryHTML(snapshot, now, opts = {}) {
  const snap = normalizeOverview(snapshot);
  const o = objectOf(opts);
  const health = snap.health.map(healthItemHTML);
  if (o.streamDisconnected && !snap.health.some((h) => h.kind === "stream_disconnected")) {
    health.push(healthItemHTML({ kind: "stream_disconnected", message: "Overview updates are paused until the stream reconnects" }));
  }
  const throughput = snap.projects.map((p) => {
    const closed = num(p.throughput?.closed_today);
    const name = str(p.name || p.id);
    return `<span class="ov-throughput-project" data-project="${esc(p.id || name)}"><span class="ov-throughput-headline">${esc(name)}: ${esc(closed)} closed today</span></span>`;
  });
  const healthHTML = health.length ? health.join("") : `<span class="ov-health-item ov-health-ok" data-kind="ok"><strong>All healthy</strong></span>`;
  const throughputHTML = throughput.length ? throughput.join("") : `<span class="ov-throughput-empty">No served projects</span>`;
  return `<section class="ov-summary" aria-label="Estate summary">
  <div class="ov-health-strip" role="status" data-health="true">${healthHTML}</div>
  <span class="ov-seat-capacity" data-seats="${esc(snap.seats.used)}/${esc(snap.seats.agents)}" data-projects="${esc(snap.seats.projects)}">${esc(snap.seats.used)} / ${esc(snap.seats.agents)} × ${esc(snap.seats.projects)} projects</span>
  <div class="ov-throughput">${throughputHTML}</div>
</section>`;
}

// overviewCardTarget returns the project, board and card id a drill-through
// link needs.
export function overviewCardTarget(card) {
  const c = objectOf(card);
  return {
    project: str(c.project),
    board: str(c.board),
    id: str(c.id || c.card),
  };
}

const activitySlug = (activity) => str(activity).replace(/[^a-z0-9_-]/gi, "");

function activityHTML(activity) {
  const word = str(activity);
  return `<span class="ov-activity ov-activity-${esc(activitySlug(word))}"><span class="ov-activity-dot" aria-hidden="true"></span>${esc(word)}</span>`;
}

// splitProjectName splits a served project name into the owner and project
// segments on the first slash; names without an owner keep the whole name.
export function splitProjectName(name) {
  const n = str(name);
  const i = n.indexOf("/");
  if (i <= 0) return { owner: "", project: n };
  return { owner: n.slice(0, i), project: n.slice(i + 1) };
}

function progressDetail(card) {
  switch (card.verb) {
    case "running":
    case "awaiting_human":
      return card.step;
    case "failed":
      return `${card.attempts} ${card.attempts === 1 ? "attempt" : "attempts"}`;
    case "waiting_on_dependency":
      if (card.waiting_reason) return card.waiting_reason;
      return card.waiting_on.map((r) => r.title || r.id).filter(Boolean).join(", ");
    case "delivering":
      return card.children_open > 0 ? `${card.children_open} open` : "";
    default:
      return "";
  }
}

function progressCardHTML(rawCard, projectName, boardId, { showColumn = false } = {}) {
  const card = normalizeCard(rawCard);
  const id = esc(card.id);
  const slug = esc(card.verb.replace(/[^a-z0-9_-]/gi, ""));
  const verbText = card.verb === "failed" ? `failed ×${card.attempts}` : card.verb;
  const columnHTML = showColumn && card.column ? `<span class="ov-progress-column">${esc(displayName(card.column))}</span>` : "";
  const detail = progressDetail(card);
  const detailHTML = detail ? `<span class="ov-progress-detail">${esc(detail)}</span>` : "";
  return `<a class="ov-progress-card" href="#card/${id}" data-project="${esc(projectName)}" data-board="${esc(boardId)}" data-id="${id}" data-column="${esc(card.column)}"><span class="ov-progress-verb ov-progress-verb-${slug}">${esc(verbText)}</span>${columnHTML}<span class="ov-progress-title">${esc(card.title || card.id)}</span>${detailHTML}<span class="ov-progress-age">${esc(formatElapsed(card.age_seconds * 1000))}</span></a>`;
}

// progressGroups nests every populated board's in-flow cards under the owner
// and project in snapshot order, merging projects that share an owner and
// omitting projects or boards with no cards.
export function progressGroups(snapshot) {
  const snap = normalizeOverview(snapshot);
  const owners = [];
  const byOwner = new Map();
  for (const p of snap.projects) {
    const boards = p.boards.filter((b) => b.cards.length > 0).map((b) => ({ id: b.id || b.name, name: b.name || b.id, project: str(p.name) || p.id, cards: b.cards }));
    if (!boards.length) continue;
    const projectName = str(p.name);
    const split = splitProjectName(projectName);
    const label = split.project || projectName || p.id;
    let group = byOwner.get(split.owner);
    if (!group) {
      group = { owner: split.owner, projects: [] };
      byOwner.set(split.owner, group);
      owners.push(group);
    }
    group.projects.push({ id: p.id, name: p.name, url: p.url, label, boards });
  }
  return owners;
}

// progressGroupHTML renders one owner group of the Cards in progress panel with
// the owner eyebrow only when non-empty and project and board headings.
export function progressGroupHTML(group) {
  const g = objectOf(group);
  const owner = str(g.owner);
  const ownerHead = owner ? `<h3 class="ov-progress-owner">${esc(owner)}</h3>` : "";
  const projects = listOf(g.projects).map((rawProject) => {
    const project = objectOf(rawProject);
    const projectLink = str(project.name) || str(project.id);
    const label = str(project.label) || projectLink;
    const boards = listOf(project.boards).map((rawBoard) => {
      const board = objectOf(rawBoard);
      const boardId = str(board.id) || str(board.name);
      const boardName = str(board.name) || boardId;
      const boardProject = str(board.project) || projectLink;
      const cards = listOf(board.cards);
      const count = `${cards.length} ${cards.length === 1 ? "card" : "cards"}`;
      const rows = cards.map((card) => progressCardHTML(card, boardProject, boardId, { showColumn: true })).join("");
      return `<div class="ov-progress-board-group" data-board="${esc(boardId)}"><h5 class="ov-progress-board"><a class="ov-board-link" href="#board" data-project="${esc(boardProject)}" data-board="${esc(boardId)}">${esc(boardName)}</a><span class="ov-progress-count">${esc(count)}</span></h5><div class="ov-progress-cards">${rows}</div></div>`;
    }).join("");
    return `<section class="ov-progress-project-group" data-project="${esc(projectLink)}"><h4 class="ov-progress-project">${esc(label)}</h4>${boards}</section>`;
  }).join("");
  return `<section class="ov-progress-owner-group" data-owner="${esc(owner)}">${ownerHead}${projects}</section>`;
}

// progressHTML renders the Cards in progress panel below the strips, with the
// total in-flow card count, or empty when no board has in-flow cards.
export function progressHTML(snapshot) {
  const groups = progressGroups(snapshot);
  if (!groups.length) return "";
  let total = 0;
  for (const group of groups) for (const project of group.projects) for (const board of project.boards) total += board.cards.length;
  const count = `${total} ${total === 1 ? "card" : "cards"}`;
  const heads = groups.map(progressGroupHTML).join("");
  return `<section class="ov-progress" aria-label="Cards in progress"><div class="ov-progress-head"><h2 class="ov-progress-heading">Cards in progress</h2><span class="ov-progress-total">${esc(count)}</span></div>${heads}</section>`;
}

// stripGroups nests every served board under its owner and project in snapshot
// order, merging projects that share an owner and omitting projects with no
// boards. Every board is kept with its declared columns and snapshot cards.
export function stripGroups(snapshot) {
  const snap = normalizeOverview(snapshot);
  const owners = [];
  const byOwner = new Map();
  for (const p of snap.projects) {
    if (!p.boards.length) continue;
    const projectName = str(p.name);
    const split = splitProjectName(projectName);
    const label = split.project || projectName || p.id;
    let group = byOwner.get(split.owner);
    if (!group) {
      group = { owner: split.owner, projects: [] };
      byOwner.set(split.owner, group);
      owners.push(group);
    }
    group.projects.push({
      id: p.id,
      name: p.name,
      url: p.url,
      label,
      boards: p.boards,
    });
  }
  return owners;
}

// columnCards returns the board's cards in the given column in snapshot order,
// without filtering verbs or reclassifying anything.
export function columnCards(board, columnId) {
  const b = normalizeBoard(board);
  const id = str(columnId);
  return b.cards.filter((card) => card.column === id);
}

const STATE_ICONS = {
  blocked: "x",
  human: "hand",
  waiting: "circle",
  ok: "circle-dot",
  idle: "",
};

const columnState = (state) => (Object.hasOwn(STATE_ICONS, state) ? state : "idle");

const columnCount = (col) => {
  const occ = col.ready + col.doing + col.done + col.published;
  return { occ, text: col.wip == null ? `${occ}` : `${occ} / ${col.wip}` };
};

function stripColumnHTML(board, column, projectLink) {
  const boardId = board.id || board.name;
  const state = columnState(column.state);
  const { occ, text } = columnCount(column);
  const name = displayName(column.id);
  const n = columnCards(board, column.id).length;
  const attrs = `data-project="${esc(projectLink)}" data-board="${esc(boardId)}" data-column="${esc(column.id)}" data-state="${esc(state)}" data-full="${column.full ? "true" : "false"}" data-zero="${occ === 0 ? "true" : "false"}"`;
  const markName = STATE_ICONS[state];
  const mark = markName ? icon(markName, { size: 12, cls: "ov-strip-col-mark" }) : "";
  const body = `${mark}<span class="ov-strip-col-name">${esc(name)}</span><span class="ov-strip-col-count">${esc(text)}</span>`;
  if (n > 0) {
    const aria = `${name} ${text}, ${state}, ${n} ${n === 1 ? "card" : "cards"}`;
    return `<button type="button" class="ov-strip-col" ${attrs} aria-haspopup="dialog" aria-expanded="false" aria-label="${esc(aria)}">${body}</button>`;
  }
  return `<span class="ov-strip-col" ${attrs}>${body}</span>`;
}

// stripBoardHTML renders one board strip: its header link, server activity word
// and a wrapping row of declared column cells.
export function stripBoardHTML(board, projectLink) {
  const b = normalizeBoard(board);
  const linkProject = str(projectLink);
  const boardId = b.id || b.name;
  const boardName = b.name || b.id;
  const inactive = b.frozen || b.activity === "silent" || b.activity === "frozen";
  const cells = b.columns.map((col) => stripColumnHTML(b, col, linkProject)).join("");
  return `<section class="ov-strip-board" data-project="${esc(linkProject)}" data-board="${esc(boardId)}" data-activity="${esc(b.activity)}" data-inactive="${inactive ? "true" : "false"}"><div class="ov-strip-board-head"><h5 class="ov-strip-board-name"><a class="ov-board-link" href="#board" data-project="${esc(linkProject)}" data-board="${esc(boardId)}">${esc(boardName)}</a></h5>${activityHTML(b.activity)}</div><div class="ov-strip-cols">${cells}</div></section>`;
}

// stripGroupsHTML renders owner, project and board strips, omitting the owner
// heading for the ownerless group.
export function stripGroupsHTML(groups) {
  return listOf(groups).map((rawGroup) => {
    const g = objectOf(rawGroup);
    const owner = str(g.owner);
    const ownerHead = owner ? `<h3 class="ov-strip-owner-name">${esc(owner)}</h3>` : "";
    const projects = listOf(g.projects).map((rawProject) => {
      const project = objectOf(rawProject);
      const projectLink = str(project.name) || str(project.id);
      const label = str(project.label) || str(project.name) || str(project.id);
      const boards = listOf(project.boards).map((board) => stripBoardHTML(board, projectLink)).join("");
      return `<section class="ov-strip-project" data-project="${esc(projectLink)}"><h4 class="ov-strip-project-name">${esc(label)}</h4>${boards}</section>`;
    }).join("");
    return `<section class="ov-strip-owner" data-owner="${esc(owner)}">${ownerHead}${projects}</section>`;
  }).join("");
}

// columnPopoverHTML renders the column popover header and compact card rows, or
// empty when the column has no cards.
export function columnPopoverHTML(board, column) {
  const b = normalizeBoard(board);
  const col = normalizeColumn(column);
  const cards = columnCards(b, col.id);
  if (!cards.length) return "";
  const projectName = b.project || b.id;
  const boardId = b.id || b.name;
  const { text } = columnCount(col);
  const rows = cards.map((card) => progressCardHTML(card, projectName, boardId)).join("");
  return `<div class="ov-col-pop-head"><span class="ov-col-pop-name">${esc(displayName(col.id))}</span><span class="ov-col-pop-count">${esc(text)}</span></div><div class="ov-col-pop-list">${rows}</div>`;
}

// attentionItems keeps awaiting-human cards and failed cards from the snapshot,
// oldest first by server age with a stable tie-break, and returns link targets
// plus the attention fields only.
export function attentionItems(attention) {
  const kept = listOf(attention)
    .map((raw) => objectOf(raw))
    .filter((a) => {
      const verb = str(a.verb);
      return verb === "awaiting_human" || verb === "failed";
    })
    .map((a) => ({
      project: str(a.project),
      board: str(a.board),
      id: str(a.card),
      title: str(a.title),
      verb: str(a.verb),
      step: str(a.step),
      attempts: num(a.attempts),
      since: str(a.since),
      age_seconds: num(a.age_seconds),
    }));
  return kept.sort((a, b) => b.age_seconds - a.age_seconds);
}

// attentionHTML renders the estate attention rail as one compact link line per
// item with verb, title, project/board, optional step for awaiting-human items
// and age. It never renders action buttons or attempts text.
export function attentionHTML(attention) {
  const items = attentionItems(attention);
  if (!items.length) return "";
  const links = items.map((a) => {
    const id = esc(a.id);
    const slug = esc(a.verb.replace(/[^a-z0-9_-]/gi, ""));
    const verb = a.verb === "failed" ? `failed ×${a.attempts}` : a.verb;
    const step = a.verb === "awaiting_human" && a.step ? ` <span class="ov-attention-step">${esc(a.step)}</span>` : "";
    return `<li class="ov-attention-item"><a class="ov-attention-link" href="#card/${id}" data-project="${esc(a.project)}" data-board="${esc(a.board)}" data-id="${id}"><span class="ov-attention-verb ov-attention-verb-${slug}">${esc(verb)}</span> <span class="ov-attention-title">${esc(a.title)}</span> <span class="ov-attention-where">${esc(a.project)}/${esc(a.board)}</span>${step} <span class="ov-attention-age">${esc(formatElapsed(a.age_seconds * 1000))}</span></a></li>`;
  }).join("");
  return `<aside class="ov-attention-rail" aria-label="Attention">
  <h2 class="ov-attention-head">Needs you</h2>
  <ul class="ov-attention-list">${links}</ul>
</aside>`;
}

// estateCards flattens every snapshot card into a Map carrying its project and
// board plus the card fields the command palette searches and drills with.
export function estateCards(snapshot) {
  const snap = normalizeOverview(snapshot);
  const cards = new Map();
  for (const project of snap.projects) {
    for (const board of project.boards) {
      const projectName = board.project || project.name || project.id;
      const boardId = board.id || board.name;
      for (const card of board.cards) {
        if (!card.id) continue;
        cards.set(card.id, { ...card, project: projectName, board: boardId });
      }
    }
  }
  return cards;
}

// estateBoards returns every served { project, board } pair in snapshot order.
export function estateBoards(snapshot) {
  const snap = normalizeOverview(snapshot);
  const boards = [];
  for (const project of snap.projects) {
    for (const board of project.boards) {
      const projectName = board.project || project.name || project.id;
      const boardId = board.id || board.name;
      if (projectName && boardId) boards.push({ project: projectName, board: boardId });
    }
  }
  return boards;
}

// overviewCardIndex indexes every snapshot card summary by id for hover peek
// lookup without fetching or subscribing to anything.
export function overviewCardIndex(snapshot) {
  const snap = normalizeOverview(snapshot);
  const index = new Map();
  for (const project of snap.projects) {
    for (const board of project.boards) {
      for (const card of board.cards) {
        if (card.id) index.set(card.id, card);
      }
    }
  }
  return index;
}

// peekModel exposes only the card's nested last-run summary, with the log tail
// clipped to one line.
export function peekModel(card) {
  const run = objectOf(objectOf(card).last_run);
  return {
    step: str(run.step),
    status: str(run.status),
    elapsed_seconds: num(run.elapsed_seconds),
    model: str(run.model),
    log_tail: oneLine(run.log_tail),
  };
}

// peekHTML renders the hover-peek summary with escaped text and no actions.
export function peekHTML(model) {
  const m = objectOf(model);
  const step = str(m.step);
  const status = str(m.status);
  const elapsedSeconds = num(m.elapsed_seconds);
  const modelName = str(m.model);
  const tail = oneLine(m.log_tail);
  if (!step && !status && !modelName && !tail && !elapsedSeconds) return "";
  return `<div class="ov-peek"><div class="ov-peek-head"><span class="ov-peek-step">${esc(step)}</span><span class="ov-peek-status">${esc(status)}</span><span class="ov-peek-elapsed">${esc(formatElapsed(elapsedSeconds * 1000))}</span></div><div class="ov-peek-model">${esc(modelName)}</div><div class="ov-peek-tail">${esc(tail)}</div></div>`;
}

// overviewShellHTML renders the load, error, empty and loaded states for the
// overview surface.
export function overviewShellHTML({ snapshot = null, loading = false, error = "", now = 0, streamDisconnected = false } = {}) {
  if (error) {
    return `<div class="ov-state ov-error" role="alert"><p class="message err">${esc(error)}</p></div>`;
  }
  if (loading && !snapshot) {
    return `<div class="ov-state ov-loading" role="status">Loading overview…</div>`;
  }
  if (!snapshot || snapshot.projects.length === 0) {
    return `<div class="ov-state ov-empty"><p class="ov-empty-text">No boards are served yet.</p></div>`;
  }
  const attention = attentionHTML(snapshot.attention);
  const summary = overviewSummaryHTML(snapshot, now, { streamDisconnected });
  return `<div class="ov-estate" data-seq="${snapshot.seq}">${attention}${summary}<div class="ov-strips">${stripGroupsHTML(stripGroups(snapshot))}</div>${progressHTML(snapshot)}</div>`;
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
