// Overview surface pure logic: URL route helpers, snapshot normalisation and the
// shell markup. Board activity and card verbs come from the server snapshot; this
// module never classifies boards or cards.
import { formatElapsed } from "./elapsed";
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

function sparklineHTML(throughput) {
  const days = listOf(objectOf(throughput).days).slice(-7).map((d) => num(objectOf(d).closed));
  while (days.length < 7) days.unshift(0);
  const max = Math.max(1, ...days);
  const bars = days.map((n) => `<span class="ov-spark-bar" style="height:${Math.round((n / max) * 100)}%"></span>`).join("");
  return `<span class="ov-spark" role="img" aria-label="7-day throughput">${bars}</span>`;
}

function healthItemHTML(item) {
  const h = objectOf(item);
  const kind = str(h.kind);
  const label = HEALTH_LABELS[kind] || kind || "Health warning";
  const where = [str(h.project), str(h.board)].filter(Boolean).join("/");
  const detail = [where, str(h.message)].filter(Boolean).join(": ");
  return `<span class="ov-health-item ov-health-${esc(kind.replace(/[^a-z0-9_-]/gi, ""))}" data-kind="${esc(kind)}"><strong>${esc(label)}</strong>${detail ? ` <span class="ov-health-detail">${esc(detail)}</span>` : ""}</span>`;
}

// overviewSummaryHTML renders the estate health strip, seat capacity, per-project
// throughput with sparkline, oldest in-flow age and server WIP limits. It never
// renders or computes classification thresholds.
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
    return `<span class="ov-throughput-project" data-project="${esc(p.id || name)}"><span class="ov-throughput-headline">${esc(name)}: ${esc(closed)} closed today</span>${sparklineHTML(p.throughput)}</span>`;
  });
  let oldestAge = 0;
  let hasOldest = false;
  const wip = [];
  const atLimit = [];
  for (const p of snap.projects) {
    for (const b of p.boards) {
      if (b.oldest_in_flow) {
        hasOldest = true;
        oldestAge = Math.max(oldestAge, num(b.oldest_in_flow.age_seconds));
      }
      for (const c of b.columns) {
        if (c.wip == null) continue;
        const occupancy = c.ready + c.doing + c.done + c.published;
        const label = `${p.name || p.id}/${b.name || b.id} ${c.name || c.id} ${occupancy}/${c.wip}`;
        wip.push(`<span class="ov-wip-item" data-full="${c.full ? "true" : "false"}">${esc(label)}${c.full ? " full" : ""}</span>`);
        if (c.full) atLimit.push(`<span class="ov-wip-full">${esc(label)} full</span>`);
      }
    }
  }
  const healthHTML = health.length ? health.join("") : `<span class="ov-health-item ov-health-ok" data-kind="ok"><strong>All healthy</strong></span>`;
  const throughputHTML = throughput.length ? throughput.join("") : `<span class="ov-throughput-empty">No served projects</span>`;
  const oldestHTML = hasOldest ? esc(formatElapsed(oldestAge * 1000)) : "—";
  const wipHTML = wip.length ? wip.join("") : `<span class="ov-wip-item ov-wip-none">No WIP limits</span>`;
  const limitHTML = atLimit.length ? `<div class="ov-wip-at-limit">${atLimit.join("")}</div>` : "";
  return `<section class="ov-summary" aria-label="Estate summary">
  <div class="ov-health-strip" role="status" data-health="true">${healthHTML}</div>
  <div class="ov-summary-facts">
    <span class="ov-seat-capacity" data-seats="${esc(snap.seats.used)}/${esc(snap.seats.agents)}" data-projects="${esc(snap.seats.projects)}">${esc(snap.seats.used)} / ${esc(snap.seats.agents)} × ${esc(snap.seats.projects)} projects</span>
    <span class="ov-oldest">oldest in flow ${oldestHTML}</span>
  </div>
  <div class="ov-throughput">${throughputHTML}</div>
  <div class="ov-wip-limits">${wipHTML}</div>
  ${limitHTML}
</section>`;
}

// boardRowModel preserves the server's declared column order and attaches the
// in-flow cards and occupancy so presentation never reorders columns. Quiet
// boards (frozen first, then silent) fold; other boards with no in-flow cards
// stay as thin empty rows.
export function boardRowModel(board) {
  const b = normalizeBoard(board);
  const columns = b.columns.map((col) => {
    const cards = b.cards.filter((c) => c.column === col.id);
    const occupancy = col.ready + col.doing + col.done + col.published;
    return { ...col, occupancy, cards };
  });
  let kind = "full";
  if (b.frozen || b.activity === "frozen") kind = "frozen";
  else if (b.activity === "silent") kind = "silent";
  else if (b.empty || b.cards.length === 0) kind = "thin";
  return { ...b, columns, kind };
}

// pipelineGroups groups one board row model per served board under its project
// in the server's project and board order.
export function pipelineGroups(snapshot) {
  const snap = normalizeOverview(snapshot);
  return snap.projects.map((p) => ({
    project: {
      id: p.id,
      name: p.name,
      url: p.url,
      throughput: p.throughput,
    },
    boards: p.boards.map((b) => boardRowModel(b)),
  }));
}

function seamLabels(board, cardId, kind) {
  return board.seams
    .filter((s) => s.card === cardId && s.kind === kind && s.label)
    .map((s) => s.label);
}

function cardVerbHTML(card, board) {
  const verb = card.verb;
  const slug = verb.replace(/[^a-z0-9_-]/gi, "");
  const verbHTML = `<span class="ov-verb ov-verb-${esc(slug)}">${esc(verb)}</span>`;
  let meta = "";
  const last = card.last_run;
  if (verb === "running") {
    const elapsed = formatElapsed(card.age_seconds * 1000);
    const model = last && last.model ? `<span class="ov-model">${esc(last.model)}</span>` : "";
    const tail = last && last.log_tail ? `<span class="ov-log-tail">${esc(oneLine(last.log_tail))}</span>` : "";
    meta = `<span class="ov-step">${esc(card.step)}</span><span class="elapsed" data-started-at="${esc(card.since)}">${esc(elapsed)}</span>${model}${tail}`;
  } else if (verb === "waiting_on_dependency") {
    const labels = seamLabels(board, card.id, "waiting_on_dependency");
    const wait = card.waiting_reason
      ? card.waiting_reason
      : labels.length
        ? labels.join(", ")
        : card.waiting_on.map((r) => r.title || r.id).filter(Boolean).join(", ");
    meta = wait ? `<span class="ov-wait">${esc(wait)}</span>` : "";
  } else if (verb === "waiting_for_seat") {
    meta = card.step ? `<span class="ov-step">${esc(card.step)}</span>` : "";
  } else if (verb === "awaiting_human") {
    meta = `<span class="ov-step">${esc(card.step)}</span><span class="ov-age">${esc(formatElapsed(card.age_seconds * 1000))}</span>`;
  } else if (verb === "failed") {
    const attempts = `${card.attempts} ${card.attempts === 1 ? "attempt" : "attempts"}`;
    meta = `<span class="ov-attempts">${esc(attempts)}</span><span class="ov-age">${esc(formatElapsed(card.age_seconds * 1000))}</span>`;
  } else if (verb === "delivering") {
    const labels = seamLabels(board, card.id, "children_open");
    const count = labels.length ? labels.join(", ") : `${card.children_open} open`;
    meta = `<span class="ov-children">${esc(count)}</span>`;
  }
  return `<div class="ov-card-verbs">${verbHTML}${meta}</div>`;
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

function cardRowHTML(card, board, project) {
  const projectName = project.name || project.id || board.project;
  const boardId = board.id || board.name;
  const target = overviewCardTarget({ ...card, project: projectName, board: boardId });
  const id = esc(target.id);
  const title = esc(card.title || card.id);
  const col = esc(card.column);
  const sub = esc(card.sub_column);
  return `<a class="ov-card-link" href="#card/${id}" data-project="${esc(target.project)}" data-board="${esc(target.board)}" data-id="${id}" data-column="${col}" data-sub-column="${sub}">
  <span class="ov-card-title">${title}</span>
  <span class="ov-card-id">${esc(str(card.id).slice(0, 8))}</span>
  ${cardVerbHTML(card, board)}
</a>`;
}

function boardRowHTML(board, project) {
  const activity = board.activity || "";
  const projectName = project.name || project.id;
  const boardId = board.id || board.name;
  if (board.kind === "thin") {
    return `<section class="ov-board-row ov-board-thin" data-project="${esc(projectName)}" data-board="${esc(boardId)}" data-activity="${esc(activity)}" data-kind="thin">
  <header class="ov-board-head">
    <a class="ov-board-link" href="#board" data-project="${esc(projectName)}" data-board="${esc(boardId)}">${esc(board.name || board.id)}</a>
    <span class="ov-activity ov-activity-${esc(activity.replace(/[^a-z0-9_-]/gi, ""))}">${esc(activity)}</span>
    <span class="ov-board-empty">No cards in flow</span>
  </header>
</section>`;
  }
  const columns = board.columns.map((col) => {
    const cards = col.cards.map((card) => cardRowHTML(card, board, project)).join("");
    const wip = col.wip == null ? "" : ` / ${esc(col.wip)}`;
    const label = col.wip == null ? `${esc(col.occupancy)}` : `${esc(col.occupancy)}${wip}`;
    const full = col.full ? `<span class="ov-col-full">full</span>` : "";
    return `<div class="ov-column" data-column="${esc(col.id)}" data-full="${col.full ? "true" : "false"}">
  <span class="ov-column-name">${esc(col.name || col.id)}</span>
  <span class="ov-column-occ">${label}</span>
  ${full}
  <div class="ov-column-cards">${cards}</div>
</div>`;
  }).join("");
  const oldest = board.oldest_in_flow
    ? `<span class="ov-board-oldest">oldest ${esc(board.oldest_in_flow.title || board.oldest_in_flow.card)} ${esc(formatElapsed(board.oldest_in_flow.age_seconds * 1000))}</span>`
    : "";
  const seams = board.seams
    .filter((s) => s.label)
    .map((s) => `<span class="ov-seam" data-kind="${esc(s.kind)}">${esc(s.label)}</span>`)
    .join("");
  return `<section class="ov-board-row" data-project="${esc(projectName)}" data-board="${esc(boardId)}" data-activity="${esc(activity)}" data-kind="${esc(board.kind || "full")}">
  <header class="ov-board-head">
    <a class="ov-board-link" href="#board" data-project="${esc(projectName)}" data-board="${esc(boardId)}">${esc(board.name || board.id)}</a>
    <span class="ov-activity ov-activity-${esc(activity.replace(/[^a-z0-9_-]/gi, ""))}">${esc(activity)}</span>
    ${oldest}
  </header>
  <div class="ov-columns">${columns}</div>
  <div class="ov-seams">${seams}</div>
</section>`;
}

function quietBoardLink(board, project) {
  const projectName = project.name || project.id;
  const boardId = board.id || board.name;
  return `<a class="ov-quiet-board" href="#board" data-project="${esc(projectName)}" data-board="${esc(boardId)}">${esc(board.name || board.id)}</a>`;
}

// quietLineHTML renders the quiet line at the end of a project: frozen boards
// are listed under `frozen:` and silent boards fold behind an inline
// `silent (N)` control that expands their links without leaving the overview.
export function quietLineHTML(quiet, expanded = false, project = {}) {
  const boards = listOf(quiet);
  const kindOf = (b) => b.kind || (b.frozen || b.activity === "frozen" ? "frozen" : b.activity === "silent" ? "silent" : "");
  const silent = boards.filter((b) => kindOf(b) === "silent");
  const frozen = boards.filter((b) => kindOf(b) === "frozen");
  if (!silent.length && !frozen.length) return "";
  const p = objectOf(project);
  let silentHTML = "";
  if (silent.length) {
    const items = expanded
      ? `<span class="ov-quiet-silent">${silent.map((b) => quietBoardLink(b, p)).join("")}</span>`
      : "";
    silentHTML = `<button type="button" class="ov-quiet-toggle" data-quiet-toggle="silent" aria-expanded="${expanded ? "true" : "false"}">silent (${silent.length})</button>${items}`;
  }
  const frozenHTML = frozen.length
    ? `<span class="ov-quiet-frozen"><span class="ov-quiet-label">frozen:</span> ${frozen.map((b) => quietBoardLink(b, p)).join(", ")}</span>`
    : "";
  return `<div class="ov-quiet-line" data-expanded="${expanded ? "true" : "false"}">${silentHTML}${frozenHTML}</div>`;
}

// pipelineGroupHTML renders one project's active and thin rows followed by
// its quiet line for folded silent and frozen boards.
export function pipelineGroupHTML(group, opts = {}) {
  const g = objectOf(group);
  const p = objectOf(g.project || g);
  const boards = listOf(g.boards);
  const visible = boards.filter((b) => b.kind !== "silent" && b.kind !== "frozen");
  const quiet = boards.filter((b) => b.kind === "silent" || b.kind === "frozen");
  const rows = visible.map((b) => boardRowHTML(b, p)).join("");
  const qline = quietLineHTML(quiet, Boolean(objectOf(opts).quietOpen), p);
  return `<section class="ov-project-group" data-project="${esc(p.id || p.name)}">
  <header class="ov-project-head"><h2 class="ov-group-name">${esc(p.name || p.id)}</h2></header>
  ${rows}${qline}
</section>`;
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

// attentionHTML renders the estate attention rail as links only, with no action
// buttons.
export function attentionHTML(attention) {
  const items = attentionItems(attention);
  if (!items.length) return "";
  const links = items.map((a) => {
    const id = esc(a.id);
    const attempts = `${a.attempts} ${a.attempts === 1 ? "attempt" : "attempts"}`;
    return `<li class="ov-attention-item"><a class="ov-attention-link" href="#card/${id}" data-project="${esc(a.project)}" data-board="${esc(a.board)}" data-id="${id}">
  <span class="ov-attention-title">${esc(a.title)}</span>
  <span class="ov-attention-where">${esc(a.project)} / ${esc(a.board)}</span>
  <span class="ov-attention-verb">${esc(a.verb)}</span>
  <span class="ov-attention-step">${esc(a.step)}</span>
  <span class="ov-attention-attempts">${esc(attempts)}</span>
  <span class="ov-attention-age">${esc(formatElapsed(a.age_seconds * 1000))}</span>
</a></li>`;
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
export function overviewShellHTML({ snapshot = null, loading = false, error = "", now = 0, streamDisconnected = false, quietOpen = false } = {}) {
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
  const groups = pipelineGroups(snapshot).map((g) => pipelineGroupHTML(g, { now, quietOpen })).join("");
  return `<div class="ov-estate" data-seq="${snapshot.seq}">${attention}${summary}<div class="ov-pipeline">${groups}</div></div>`;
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
