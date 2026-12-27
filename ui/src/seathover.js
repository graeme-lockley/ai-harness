// Pure model and markup for the agent-seat hover/focus detail. One held seat describes only
// the card it currently holds: identity, position, run state and the ordered column stages
// from that card's report history. No DOM, fetch, clock or storage lives here.
import { elapsedText, formatElapsed, timedRun } from "./elapsed";
import { esc, short } from "./html";

// hoverRange bounds /report to the card's own lifetime, up to now. An unparseable or
// future created_at cannot form a valid half-open window, so the caller skips /report.
export function hoverRange(card, now) {
  const created = Date.parse(card?.created_at);
  if (Number.isNaN(created) || !(created < now)) return null;
  return { from: new Date(created).toISOString(), to: new Date(now).toISOString() };
}

// selectCardHistory returns only the report entry for cardId; board-wide aggregates and the
// other cards in the payload are deliberately ignored.
export function selectCardHistory(payload, cardId) {
  if (!cardId || !payload || !Array.isArray(payload.cards)) return null;
  for (const card of payload.cards) if (card?.id === cardId) return card;
  return null;
}

function withComplete(stages, complete) {
  Object.defineProperty(stages, "complete", { value: complete, enumerable: false, configurable: true });
  return stages;
}

function durationText(startMs, endMs) {
  return startMs === null || endMs === null ? "—" : formatElapsed(endMs - startMs);
}

function finalize(stage, live, now) {
  const endMs = live ? now : stage.endMs;
  return {
    column: stage.column,
    sub_column: stage.sub_column || null,
    started_at: stage.startRaw,
    ended_at: live ? null : stage.endRaw,
    duration: durationText(stage.startMs, endMs),
    live,
    rework: !!stage.rework,
  };
}

function fallbackStages(card, now) {
  const p = card?.position || {};
  return withComplete(
    [
      finalize(
        {
          column: p.column || "—",
          sub_column: p.sub_column || null,
          startMs: null,
          startRaw: null,
          endMs: null,
          endRaw: null,
          rework: false,
        },
        true,
        now,
      ),
    ],
    false,
  );
}

// columnStages turns the selected report card's opening_column and transition/rework events
// into ordered visits. Opening history starts at the card's creation; malformed events make
// the history partial instead of throwing, and a report lagging behind the fetched card
// position appends an honest unknown-start live stage.
export function columnStages(card, reportPayload, now) {
  const reportCard = selectCardHistory(reportPayload, card?.id);
  if (!reportCard || typeof reportCard.opening_column !== "string" || !reportCard.opening_column) {
    return fallbackStages(card, now);
  }

  const created = Date.parse(card?.created_at);
  const createdMs = Number.isNaN(created) ? null : created;
  const createdRaw = createdMs === null ? null : card.created_at;
  let complete = createdMs !== null;
  let current = {
    column: reportCard.opening_column,
    sub_column: null,
    startMs: createdMs,
    startRaw: createdRaw,
    endMs: null,
    endRaw: null,
    rework: false,
  };
  const ordered = [];
  const events = Array.isArray(reportCard.events) ? reportCard.events : [];
  events.forEach((ev, i) => {
    if (ev?.kind !== "transition" && ev?.kind !== "rework") return;
    ordered.push({ ev, i, at: Date.parse(ev.at) });
  });
  ordered.sort((a, b) => {
    const av = Number.isNaN(a.at) ? Infinity : a.at;
    const bv = Number.isNaN(b.at) ? Infinity : b.at;
    return av - bv || a.i - b.i;
  });

  const open = [];
  for (const { ev, at } of ordered) {
    if (Number.isNaN(at)) {
      complete = false;
      continue;
    }
    const destination = typeof ev.to === "string" && ev.to ? ev.to : null;
    if (!destination) {
      complete = false;
      continue;
    }
    const sub = ev.sub_column || null;
    if (ev.kind === "transition") {
      if (destination === current.column) {
        current.sub_column = sub;
      } else {
        current.endMs = at;
        current.endRaw = ev.at;
        open.push(current);
        current = {
          column: destination,
          sub_column: sub,
          startMs: at,
          startRaw: ev.at,
          endMs: null,
          endRaw: null,
          rework: false,
        };
      }
    } else if (destination === current.column) {
      // A rework paired with a transition to the same column at the same instant marks the
      // visit instead of creating an empty duplicate stage.
      current.rework = true;
    } else {
      current.endMs = at;
      current.endRaw = ev.at;
      open.push(current);
      current = {
        column: destination,
        sub_column: sub,
        startMs: at,
        startRaw: ev.at,
        endMs: null,
        endRaw: null,
        rework: true,
      };
    }
  }
  open.push(current);

  const p = card?.position || {};
  const cardColumn = p.column || "—";
  const race = current.column !== cardColumn;
  if (race) {
    current.endMs = now;
    current.endRaw = new Date(now).toISOString();
  }
  const stages = open.map((stage, i) => finalize(stage, !race && i === open.length - 1, now));
  if (race) {
    stages.push(
      finalize(
        {
          column: cardColumn,
          sub_column: p.sub_column || null,
          startMs: null,
          startRaw: null,
          endMs: null,
          endRaw: null,
          rework: false,
        },
        true,
        now,
      ),
    );
  }
  return withComplete(stages, complete && !race);
}

export function cardStep(card) {
  return card?.running || (card?.awaiting ? `awaiting ${card.awaiting}` : "—");
}

function stageWhere(stage) {
  return stage.sub_column ? `${stage.column} / ${stage.sub_column}` : stage.column;
}

function positionText(card) {
  const p = card?.position || {};
  return p.sub_column ? `${p.column || "—"} / ${p.sub_column}` : p.column || "—";
}

function detailHeadHTML(title, shortId) {
  return `<div class="seat-detail-head"><span class="seat-detail-title">${esc(title)}</span><span class="seat-detail-id">${esc(shortId)}</span></div>`;
}

function detailMetaHTML(card, position) {
  const project = card?.project?.name || "—";
  const board = card?.board || "—";
  return `<div class="seat-detail-meta"><span class="seat-detail-project">${esc(project)} / ${esc(board)}</span><span class="seat-detail-position">${esc(position)}</span></div>`;
}

function detailStatsHTML(entries) {
  const stats = entries
    .map(
      (entry) =>
        `<span class="seat-detail-stat"><span class="seat-detail-label">${esc(entry.label)}</span> <span class="seat-detail-value${entry.cls ? ` ${entry.cls}` : ""}">${esc(entry.value)}</span></span>`,
    )
    .join("");
  return `<div class="seat-detail-stats">${stats}</div>`;
}

function detailStagesHTML(stages) {
  const stageList = stages
    .map(
      (s) =>
        `<li class="seat-detail-stage${s.live ? " live" : ""}${s.rework ? " rework" : ""}"><span class="seat-detail-stage-col">${esc(stageWhere(s))}</span><span class="seat-detail-duration">${esc(s.duration)}</span>${s.live ? `<span class="seat-detail-live">live</span>` : ""}${s.rework ? `<span class="seat-detail-rework">rework</span>` : ""}</li>`,
    )
    .join("");
  const note = stages.complete === false ? `<div class="seat-detail-note">History unavailable or incomplete.</div>` : "";
  return `<ol class="seat-detail-stages">${stageList}</ol>${note}`;
}

// seatDetailHTML renders the fixed popover body. Loading and error keep the seat identity;
// ready renders the fetched card only, never the board index's guessed project or title.
export function seatDetailHTML({ slot, seat, card, report, now, status } = {}) {
  const rawId = card?.id || seat?.cardId || "";
  const shortId = rawId ? short(rawId) : "";
  const title = card?.title || seat?.title || shortId || (slot !== undefined ? `slot ${slot}` : "");
  const head = detailHeadHTML(title, shortId);

  if (status === "loading") {
    return `${head}<div class="seat-detail-loading">Loading card details…</div>`;
  }
  if (status === "error") {
    return `${head}<div class="seat-detail-unavailable"><span class="seat-detail-elapsed">${esc(seat?.elapsed || "—")}</span> Details unavailable</div>`;
  }

  const position = positionText(card);
  const pi = seat?.piStatus || "—";
  const step = cardStep(card);
  const runElapsed = elapsedText(timedRun(card), now) || "—";
  const stats = detailStatsHTML([
    { label: "Pi", value: pi },
    { label: "Step", value: step },
    { label: "Run", value: runElapsed, cls: "seat-detail-elapsed" },
  ]);
  return `${head}${detailMetaHTML(card, position)}${stats}${detailStagesHTML(columnStages(card, report, now))}`;
}

// cardProgressHTML renders the card-tab progress popover body. It shares the seat-detail
// markup helpers but never invents a seat Pi status; missing history degrades to a note
// and loading/error keep the card identity instead of rendering an empty box.
export function cardProgressHTML({ card, report, now, status } = {}) {
  const rawId = card?.id || "";
  const shortId = rawId ? short(rawId) : "";
  const title = card?.title || shortId || "Card progress";
  const head = detailHeadHTML(title, shortId);
  const runElapsed = elapsedText(timedRun(card), now) || "—";

  if (status === "loading") {
    return `<div class="card-progress-body">${head}<div class="seat-detail-loading">Loading card progress…</div></div>`;
  }
  if (status === "error") {
    return `<div class="card-progress-body">${head}<div class="seat-detail-unavailable"><span class="seat-detail-elapsed">${esc(runElapsed)}</span> Details unavailable</div></div>`;
  }

  const stats = detailStatsHTML([
    { label: "Step", value: cardStep(card) },
    { label: "Run", value: runElapsed, cls: "seat-detail-elapsed" },
  ]);
  const body = `${head}${detailMetaHTML(card, positionText(card))}${stats}${detailStagesHTML(columnStages(card, report, now))}`;
  return `<div class="card-progress-body">${body}</div>`;
}
