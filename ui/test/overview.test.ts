import { describe, expect, test } from "bun:test";
import {
  attentionHTML,
  attentionItems,
  boardRowModel,
  estateBoards,
  estateCards,
  normalizeOverview,
  overviewCardIndex,
  overviewCardTarget,
  overviewGlyph,
  overviewHash,
  overviewShellHTML,
  overviewSummaryHTML,
  parseOverviewHash,
  pipelineGroupHTML,
  peekHTML,
  peekModel,
  pipelineGroups,
  progressGroupHTML,
  progressGroups,
  progressHTML,
  quietLineHTML,
  splitProjectName,
  resolveOverviewOrigin,
  wordmarkGlyphHTML,
  wordmarkModel,
} from "../src/overview";

describe("overview routes", () => {
  test("overview routes round-trip origin project and board and reject malformed hashes", () => {
    const origin = { project: "acme/tools", board: "release/1" };
    const hash = overviewHash(origin);
    expect(hash).toBe("#overview?project=acme%2Ftools&board=release%2F1");
    expect(parseOverviewHash(hash)).toEqual(origin);
    expect(parseOverviewHash("overview?project=a&board=b")).toEqual({ project: "a", board: "b" });
    for (const bad of [
      "",
      "board?project=a&board=b",
      "#overview",
      "#overview?",
      "#overview?project=a",
      "#overview?board=b",
      "#overview?project=&board=b",
      "#overview?project=a&board=",
      "#overview?project=a&board=b&extra=c",
      "#overview?project=a&project=b&board=c",
      "#overview?project=a&board",
      "#overview?project=%E0%A4%A&board=b",
    ]) {
      expect(parseOverviewHash(bad)).toBeNull();
    }
    expect(overviewHash(null)).toBe("#overview?project=&board=");
  });

  test("overview origin resolves to the served origin board or the default board", () => {
    const boards = [
      { project: "acme/tools", board: "build" },
      { project: "acme/tools", board: "review" },
      { project: "other/repo", board: "main" },
    ];
    expect(resolveOverviewOrigin({ project: "acme/tools", board: "review" }, boards, "other/repo/main")).toEqual({
      project: "acme/tools",
      board: "review",
    });
    expect(resolveOverviewOrigin({ project: "gone/x", board: "old" }, boards, "other/repo/main")).toEqual({
      project: "other/repo",
      board: "main",
    });
    expect(resolveOverviewOrigin({ project: "gone/x", board: "old" }, boards, "also/gone")).toEqual({
      project: "acme/tools",
      board: "build",
    });
    expect(resolveOverviewOrigin(null, boards, { project: "acme/tools", board: "review" })).toEqual({
      project: "acme/tools",
      board: "review",
    });
    expect(resolveOverviewOrigin(null, boards, "")).toEqual({ project: "acme/tools", board: "build" });
    expect(resolveOverviewOrigin(null, [], "acme/tools/build")).toBeNull();
    expect(resolveOverviewOrigin({ project: "acme/tools", board: "build" }, null, null)).toBeNull();
  });
});

describe("overview snapshot normalization", () => {
  test("normalizes a full snapshot without inventing classifications", () => {
    const raw = {
      seq: 12,
      thresholds: { moved_seconds: 600, stalled_seconds: 900, silent_seconds: 3600 },
      seats: { used: 2, agents: 4, projects: 1 },
      health: [{ kind: "pull_failed", project: "acme/tools", board: "build", message: "boom", until: "2026-01-01T00:00:00Z" }],
      attention: [
        {
          project: "acme/tools",
          board: "build",
          card: "c1",
          title: "Stuck",
          verb: "awaiting_human",
          step: "review",
          attempts: 2,
          since: "2026-01-01T00:00:00Z",
          age_seconds: 90,
        },
      ],
      projects: [
        {
          id: "p1",
          name: "acme/tools",
          url: "https://github.com/acme/tools",
          throughput: { closed_today: 3, days: [{ date: "2026-01-01", closed: 1 }] },
          boards: [
            {
              id: "build",
              name: "build",
              project: "acme/tools",
              frozen: false,
              empty: false,
              activity: "needs_you",
              last_activity_at: "2026-01-01T00:00:00Z",
              oldest_in_flow: { card: "c1", title: "Stuck", since: "2026-01-01T00:00:00Z", age_seconds: 90 },
              columns: [{ id: "build", name: "build", wip: 2, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
              cards: [
                {
                  id: "c1",
                  title: "Stuck",
                  kind: "story",
                  column: "build",
                  sub_column: "doing",
                  step: "review",
                  verb: "awaiting_human",
                  attempts: 2,
                  failed: true,
                  waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Dep" }],
                  waiting_reason: "dependency cycle: c1 → d1 → c1; waiting on d1",
                  children_open: 1,
                  since: "2026-01-01T00:00:00Z",
                  age_seconds: 90,
                  last_run: { step: "review", status: "succeeded", elapsed_seconds: 12, model: "fast", log_tail: "hello" },
                },
              ],
              seams: [{ kind: "waiting_on_dependency", card: "c1", target_project: "acme/tools", target_board: "build", target_card: "d1", count: 1, label: "waiting on build #d1" }],
            },
          ],
        },
      ],
    };
    const snap = normalizeOverview(raw);
    expect(snap.seq).toBe(12);
    expect(snap.thresholds).toEqual({ moved_seconds: 600, stalled_seconds: 900, silent_seconds: 3600 });
    expect(snap.seats).toEqual({ used: 2, agents: 4, projects: 1 });
    expect(snap.health[0].kind).toBe("pull_failed");
    expect(snap.attention[0].verb).toBe("awaiting_human");
    expect(snap.projects[0].throughput.closed_today).toBe(3);
    const board = snap.projects[0].boards[0];
    expect(board.activity).toBe("needs_you");
    expect(board.oldest_in_flow?.card).toBe("c1");
    expect(board.columns[0].wip).toBe(2);
    expect(board.cards[0].verb).toBe("awaiting_human");
    expect(board.cards[0].waiting_on[0].id).toBe("d1");
    expect(board.cards[0].waiting_reason).toBe("dependency cycle: c1 → d1 → c1; waiting on d1");
    expect(board.cards[0].last_run?.log_tail).toBe("hello");
    expect(board.seams[0].label).toBe("waiting on build #d1");
  });

  test("malformed snapshot payloads fall back to safe empty defaults", () => {
    const snap = normalizeOverview(null);
    expect(snap).toEqual({
      seq: 0,
      thresholds: { moved_seconds: 0, stalled_seconds: 0, silent_seconds: 0 },
      health: [],
      seats: { used: 0, agents: 0, projects: 0 },
      attention: [],
      projects: [],
    });
    const weird = normalizeOverview({
      seq: "oops",
      thresholds: null,
      projects: [null, { id: 1, name: null, boards: [null, { columns: [null, { wip: null }], cards: [null, { last_run: null }], seams: [null] }] }],
    });
    expect(weird.seq).toBe(0);
    expect(weird.projects[0].boards).toEqual([]);
    expect(weird.projects[1].boards[1].columns[1].wip).toBeNull();
    expect(weird.projects[1].boards[1].cards[0].last_run).toBeNull();
    expect(weird.projects[1].boards[1].cards[0].waiting_reason).toBe("");
    expect(normalizeOverview({ seq: 7 }).seq).toBe(7);
  });
});

describe("overview shell states", () => {
  test("renders loading, escaped error, empty and loaded shell states", () => {
    expect(overviewShellHTML({ loading: true })).toContain("Loading overview");
    const error = overviewShellHTML({ error: "<bad>" });
    expect(error).toContain("&lt;bad&gt;");
    expect(error).toContain('role="alert"');
    expect(overviewShellHTML({ snapshot: normalizeOverview({ projects: [] }) })).toContain("No boards are served yet.");
    const loaded = overviewShellHTML({
      snapshot: normalizeOverview({
        seq: 4,
        projects: [{ name: "acme/<tools>", boards: [{ id: "build", name: "bu<ild" }] }],
      }),
    });
    expect(loaded).toContain('data-seq="4"');
    expect(loaded).toContain("acme/&lt;tools&gt;");
    expect(loaded).toContain("bu&lt;ild");
  });
});


describe("overview wordmark", () => {
  test("wordmark model labels the destination surface and summarises needs-you, working and warning", () => {
    const snapshot = normalizeOverview({
      attention: [
        { project: "acme/tools", board: "build", card: "c1", title: "One", verb: "awaiting_human" },
        { project: "acme/tools", board: "build", card: "c2", title: "Two", verb: "failed" },
      ],
      health: [{ kind: "pull_failed", project: "acme/tools", board: "build", message: "pull failed" }],
      projects: [
        {
          name: "acme/tools",
          boards: [
            { id: "build", name: "build", activity: "working" },
            { id: "review", name: "review", activity: "working" },
            { id: "ideation", name: "ideation", activity: "needs_you" },
          ],
        },
      ],
    });
    expect(overviewGlyph(snapshot)).toEqual({ needsYou: 2, working: 2, warning: true });
    const board = wordmarkModel({ overviewOpen: false, snapshot });
    expect(board).toMatchObject({
      overviewOpen: false,
      destination: "Overview",
      ariaPressed: false,
      summary: "2 need you, 2 working, warning",
      ariaLabel: "Open overview: 2 need you, 2 working, warning",
      glyph: { needsYou: 2, working: 2, warning: true },
    });
    const overview = wordmarkModel({ overviewOpen: true, snapshot: null });
    expect(overview).toMatchObject({
      overviewOpen: true,
      destination: "Board",
      ariaPressed: true,
      summary: "",
      ariaLabel: "Back to board",
      glyph: { needsYou: 0, working: 0, warning: false },
    });
    expect(wordmarkModel().destination).toBe("Overview");
    expect(overviewGlyph(null)).toEqual({ needsYou: 0, working: 0, warning: false });
  });

  test("wordmark glyph markup escapes counts and keeps the warning mark accessible", () => {
    const warned = wordmarkGlyphHTML({ needsYou: "<2>", working: '3"', warning: true });
    expect(warned).toContain('data-needs="&lt;2&gt;"');
    expect(warned).toContain('data-working="3&quot;"');
    expect(warned).toContain("&lt;2&gt;");
    expect(warned).toContain("3&quot;");
    expect(warned).toContain('data-warning="true"');
    expect(warned).toContain('role="img" aria-label="Estate warning"');
    expect(warned).not.toContain("<2>");
    const quiet = wordmarkGlyphHTML(undefined);
    expect(quiet).toContain('data-needs="0"');
    expect(quiet).toContain('data-working="0"');
    expect(quiet).toContain('data-warning="false"');
    expect(quiet).toContain('aria-hidden="true"');
    expect(quiet.match(/class="wm-/g)?.length).toBe(3);
  });
});


describe("overview pipeline rows and summary", () => {
  const card = (id: string, column: string, verb: string, extra: Record<string, unknown> = {}) => ({
    id,
    title: `Card ${id}`,
    kind: "story",
    column,
    sub_column: "doing",
    step: "1",
    verb,
    attempts: 2,
    failed: verb === "failed",
    waiting_on: [],
    children_open: 0,
    since: "2026-01-01T00:00:00Z",
    age_seconds: 61,
    last_run: null,
    ...extra,
  });
  const snapshotWith = (overrides: Record<string, unknown> = {}) => normalizeOverview({
    seq: 3,
    thresholds: { moved_seconds: 600, stalled_seconds: 900, silent_seconds: 3600 },
    seats: { used: 2, agents: 4, projects: 3 },
    health: [
      { kind: "model_backoff", project: "acme/tools", board: "build", message: "backoff", until: "2026-01-01T00:10:00Z" },
      { kind: "pull_failed", project: "acme/tools", board: "review", message: "pull boom" },
      { kind: "invalid_config", project: "acme/tools", board: "bad", message: "bad yaml" },
    ],
    attention: [],
    projects: [
      {
        id: "p1",
        name: "acme/tools",
        url: "https://github.com/acme/tools",
        throughput: { closed_today: 5, days: [
          { date: "2026-01-01", closed: 1 }, { date: "2026-01-02", closed: 2 },
          { date: "2026-01-03", closed: 0 }, { date: "2026-01-04", closed: 3 },
          { date: "2026-01-05", closed: 1 }, { date: "2026-01-06", closed: 4 },
          { date: "2026-01-07", closed: 5 },
        ] },
        boards: [
          {
            id: "build",
            name: "build",
            project: "acme/tools",
            frozen: false,
            empty: false,
            activity: "working",
            last_activity_at: "2026-01-01T00:00:00Z",
            oldest_in_flow: { card: "r", title: "Run", since: "2026-01-01T00:00:00Z", age_seconds: 125 },
            columns: [
              { id: "review", name: "review", wip: null, full: false, ready: 0, doing: 1, done: 0, published: 0 },
              { id: "build", name: "build", wip: 2, full: true, ready: 1, doing: 1, done: 0, published: 0 },
              { id: "empty", name: "", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
            ],
            cards: [
              card("r", "review", "running", { since: "2026-01-01T00:00:00Z", age_seconds: 61, last_run: { step: "action", status: "running", elapsed_seconds: 60, model: "fast", log_tail: "line one\nline two" } }),
              card("dep", "review", "waiting_on_dependency", { waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Dep" }] }),
              card("seat", "build", "waiting_for_seat"),
              card("human", "build", "awaiting_human"),
              card("fail", "build", "failed"),
              card("kids", "build", "delivering", { children_open: 2 }),
            ],
            seams: [
              { kind: "waiting_on_dependency", card: "dep", target_project: "acme/tools", target_board: "build", target_card: "d1", count: 1, label: "waiting on build #d1" },
              { kind: "children_open", card: "kids", target_project: "", target_board: "", target_card: "", count: 2, label: "children open 2" },
            ],
          },
        ],
      },
    ],
    ...overrides,
  });

  test("pipeline rows render one line per board with occupancy tokens and no card tiles", () => {
    const snapshot = snapshotWith();
    const groups = pipelineGroups(snapshot);
    expect(groups).toHaveLength(1);
    expect(groups[0].project.name).toBe("acme/tools");
    expect(groups[0].boards).toHaveLength(1);
    const row = groups[0].boards[0];
    expect(row.columns.map((c: any) => c.id)).toEqual(["review", "build", "empty"]);
    expect(row.columns.every((c: any) => !("cards" in c))).toBe(true);
    expect(boardRowModel(snapshot.projects[0].boards[0]).columns.map((c: any) => c.id)).toEqual(["review", "build", "empty"]);
    const html = pipelineGroupHTML(groups[0]);
    expect(html.indexOf('data-column="review"')).toBeLessThan(html.indexOf('data-column="build"'));
    expect(html.indexOf('data-column="build"')).toBeLessThan(html.indexOf('data-column="empty"'));
    expect(html.match(/class="ov-col-token[ "]/g)).toHaveLength(3);
    for (const removed of ["ov-card-link", "ov-card-title", "ov-card-id", "ov-card-verbs", "ov-verb", "ov-seam", "ov-seams", "ov-columns", "ov-column ", "ov-board-oldest", "ov-board-empty"]) {
      expect(html).not.toContain(removed);
    }
    const tokens = [...html.matchAll(/<span class="ov-col-token[^>]*>.*?<\/span><\/span>/g)].map((m) => m[0]);
    expect(tokens).toHaveLength(3);
    const review = tokens[0];
    expect(review).toContain('data-full="false"');
    expect(review).not.toContain("title=");
    expect(review).not.toContain("ov-col-full");
    expect(review).toContain('<span class="ov-col-name">review</span><span class="ov-col-occ">1</span>');
    const build = tokens[1];
    expect(build).toContain('data-full="true"');
    expect(build).toContain('title="2/2"');
    expect(build).toContain("ov-col-full");
    expect(build).toContain('<span class="ov-col-name">build</span><span class="ov-col-occ">2/2</span>');
    const empty = tokens[2];
    expect(empty).toContain("ov-col-zero");
    expect(empty).toContain('<span class="ov-col-name">empty</span><span class="ov-col-occ">0</span>');
    expect(html).toContain('class="ov-board-row" data-project="acme/tools" data-board="build" data-activity="working" data-kind="full"');
    expect(html).toContain('<a class="ov-board-link" href="#board" data-project="acme/tools" data-board="build">build</a>');
    expect(html).toContain('<span class="ov-activity ov-activity-working"><span class="ov-activity-dot" aria-hidden="true"></span>working</span>');
    expect(html).toContain('<span class="ov-board-age">2m 05s</span>');
    expect(html.match(/<section class="ov-board-row/g)).toHaveLength(1);
  });

  test("active boards print their project once and thin empty boards stay visible", () => {
    const card = (id: string) => ({ id, title: id, column: "build", verb: "waiting_for_seat", since: "", age_seconds: 1 });
    const col = { id: "build", name: "build", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 };
    const group = pipelineGroups(normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [
          { id: "active", name: "active", project: "acme/tools", activity: "working", columns: [col], cards: [card("c1")] },
          { id: "second", name: "second", project: "acme/tools", activity: "working", columns: [col], cards: [card("c2")] },
          { id: "thin-cols", name: "thin-cols", project: "acme/tools", activity: "working", columns: [col, { id: "other", name: "other", wip: 1, full: false, ready: 0, doing: 0, done: 0, published: 0 }], cards: [], empty: true },
          { id: "thin-none", name: "thin-none", project: "acme/tools", activity: "working", columns: [], cards: [], empty: true },
        ],
      }],
    }))[0];
    const html = pipelineGroupHTML(group);
    expect(html.match(/<section class="ov-board-row/g)).toHaveLength(4);
    expect(html).not.toContain("ov-project-head");
    expect(html).not.toContain("ov-group-name");
    const projectCells = [...html.matchAll(/<span class="ov-row-project"([^>]*)>([^<]*)<\/span>/g)];
    expect(projectCells).toHaveLength(4);
    expect(projectCells[0][2]).toBe("acme/tools");
    expect(projectCells[0][1]).toBe("");
    expect(projectCells[1][1]).toBe(' aria-hidden="true"');
    expect(projectCells[1][2]).toBe("");
    expect(projectCells[2][1]).toBe(' aria-hidden="true"');
    expect(projectCells[3][2]).toBe("");
    const thinCols = html.slice(html.indexOf('data-board="thin-cols"'));
    expect(thinCols).toContain('class="ov-board-row ov-board-thin"');
    expect(thinCols).toContain('data-kind="thin"');
    expect(thinCols).not.toContain("No cards in flow");
    expect(thinCols).toContain('<span class="ov-board-age">—</span>');
    const thinColsSection = thinCols.split("</section>")[0];
    expect(thinColsSection.match(/class="ov-col-token[ "]/g)).toHaveLength(2);
    expect(thinColsSection).toContain('<span class="ov-col-occ">—</span>');
    const thinNoneSection = html.slice(html.indexOf('data-board="thin-none"')).split("</section>")[0];
    expect(thinNoneSection).toContain('data-kind="thin"');
    expect(thinNoneSection.match(/class="ov-col-token[ "]/)).toBeNull();
    expect(thinNoneSection).toContain('<span class="ov-col-tokens"></span>');
  });

  test("summary renders one status line with health, seats and closed today", () => {
    const html = overviewSummaryHTML(snapshotWith(), 0, { streamDisconnected: true });
    expect(html.match(/<section class="ov-summary"/g)).toHaveLength(1);
    expect(html).toContain("Gateway backoff");
    expect(html).toContain("Pull failed");
    expect(html).toContain("Invalid board config");
    expect(html).toContain("Stream disconnected");
    expect(html).toContain('data-seats="2/4" data-projects="3"');
    expect(html).toContain("2 / 4 × 3 projects");
    expect(html).toContain('<span class="ov-throughput-project" data-project="p1"><span class="ov-throughput-headline">acme/tools: 5 closed today</span></span>');
    const zero = overviewSummaryHTML(normalizeOverview({
      seats: { used: 0, agents: 2, projects: 1 },
      health: [{ kind: "stream_disconnected", message: "offline" }],
      projects: [{ id: "zero", name: "zero", throughput: { closed_today: 0, days: [] } }],
    }), 0, { streamDisconnected: true });
    expect(zero.match(/ov-health-stream_disconnected/g)).toHaveLength(1);
    expect(zero).toContain('<span class="ov-throughput-project" data-project="zero"><span class="ov-throughput-headline">zero: 0 closed today</span></span>');
    expect(zero).not.toContain("ov-spark");
    expect(html).not.toContain("ov-spark");
    expect(html).not.toContain("ov-oldest");
    expect(html).not.toContain("ov-wip");
    expect(html).not.toContain("oldest in flow");
    expect(html).not.toContain("No WIP limits");
    expect(html).not.toContain("2/2 full");
    expect(html).not.toContain("moved_seconds");
    expect(html).not.toContain("stalled_seconds");
    expect(html).not.toContain("silent_seconds");
    expect(html).not.toContain(">600<");
    expect(html).not.toContain(">900<");
    expect(html).not.toContain(">3600<");
    const empty = overviewSummaryHTML(normalizeOverview({}), 0);
    expect(empty).toContain("All healthy");
    expect(empty).toContain("0 / 0 × 0 projects");
    expect(empty).toContain("No served projects");
    expect(empty).not.toContain("oldest in flow");
    expect(empty).not.toContain("ov-spark");
    expect(empty).not.toContain("ov-wip");
  });

  test("overview markup escapes board, column, activity and health text", () => {
    const evil = normalizeOverview({
      seats: { used: 1, agents: 2, projects: 1 },
      health: [{ kind: "pull_failed", project: "<proj>", board: "<board>", message: "<boom>" }],
      projects: [{
        id: "p",
        name: "<proj>",
        throughput: { closed_today: 1, days: [] },
        boards: [{
          id: "<board>",
          name: "<board>",
          project: "<proj>",
          activity: "<activity>",
          oldest_in_flow: { card: "<c>", title: "<old>", since: "", age_seconds: 1 },
          columns: [{ id: "<col>", name: "<col>", wip: 1, full: true, ready: 1, doing: 0, done: 0, published: 0 }],
          cards: [card("<card>", "<col>", "<verb>", { title: "<title>" })],
          seams: [{ kind: "children_open", card: "<card>", target_project: "", target_board: "", target_card: "", count: 1, label: "<seam>" }],
        }],
      }],
    });
    const html = overviewShellHTML({ snapshot: evil, now: 0, streamDisconnected: true });
    for (const raw of ["<proj>", "<board>", "<activity>", "<col>", "<boom>"]) {
      expect(html).not.toContain(raw);
    }
    expect(html).toContain("&lt;proj&gt;");
    expect(html).toContain("&lt;board&gt;");
    expect(html).toContain("&lt;activity&gt;");
    expect(html).toContain("&lt;col&gt;");
    expect(html).toContain("&lt;boom&gt;");
  });
});


describe("overview cards in progress", () => {
  const card = (id: string, verb: string, extra: Record<string, unknown> = {}) => ({
    id,
    title: `Card ${id}`,
    kind: "story",
    column: "build",
    sub_column: "doing",
    step: "1",
    verb,
    attempts: 2,
    failed: verb === "failed",
    waiting_on: [],
    waiting_reason: "",
    children_open: 0,
    since: "2026-01-01T00:00:00Z",
    age_seconds: 61,
    last_run: null,
    ...extra,
  });
  const board = (id: string, name: string, project: string, cards: unknown[]) => ({
    id, name, project, frozen: false, empty: cards.length === 0, activity: "working", columns: [], cards, seams: [],
  });
  const sixVerbs = () => ([
    card("run", "running", { step: "action", waiting_reason: "ignored" }),
    card("dep", "waiting_on_dependency", { waiting_reason: "cycle path", waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Ignored" }] }),
    card("seat", "waiting_for_seat"),
    card("human", "awaiting_human", { step: "review" }),
    card("fail", "failed", { attempts: 2 }),
    card("kids", "delivering", { children_open: 2 }),
  ]);

  test("splitProjectName splits owner and project on the first slash", () => {
    expect(splitProjectName("graeme-lockley/ai-harness")).toEqual({ owner: "graeme-lockley", project: "ai-harness" });
    expect(splitProjectName("acme/tools/extra")).toEqual({ owner: "acme", project: "tools/extra" });
    expect(splitProjectName("noslash")).toEqual({ owner: "", project: "noslash" });
    expect(splitProjectName("/repo")).toEqual({ owner: "", project: "/repo" });
    expect(splitProjectName(null)).toEqual({ owner: "", project: "" });
    expect(splitProjectName(42)).toEqual({ owner: "", project: "" });
  });

  test("progress groups nest boards under owner and project in snapshot order", () => {
    const snapshot = {
      projects: [
        {
          id: "p1",
          name: "acme/tools",
          url: "https://github.com/acme/tools",
          boards: [
            board("build", "build", "acme/tools", sixVerbs()),
            board("empty", "empty", "acme/tools", []),
            board("review", "review", "acme/tools", [card("rev", "running")]),
          ],
        },
        { id: "p2", name: "zeta/empty", url: "https://github.com/zeta/empty", boards: [board("only", "only", "zeta/empty", [])] },
        { id: "p3", name: "acme/other", url: "https://github.com/acme/other", boards: [board("ideas", "ideas", "acme/other", [card("idea", "delivering")])] },
        { id: "p4", name: "standalone", url: "", boards: [board("main", "main", "standalone", [card("solo", "waiting_for_seat")])] },
        { id: "fallback", name: "", url: "", boards: [{ id: "", name: "named", project: "", frozen: false, empty: false, activity: "working", columns: [], cards: [card("fb", "running")], seams: [] }] },
      ],
    };
    const groups = progressGroups(snapshot);
    expect(groups.map((g: any) => g.owner)).toEqual(["acme", ""]);
    expect(groups[0].projects.map((p: any) => p.name)).toEqual(["acme/tools", "acme/other"]);
    expect(groups[0].projects.map((p: any) => p.label)).toEqual(["tools", "other"]);
    expect(groups[0].projects[0].project).toBeUndefined();
    expect(groups[0].projects[0].id).toBe("p1");
    expect(groups[0].projects[0].url).toBe("https://github.com/acme/tools");
    expect(groups[0].projects[0].boards.map((b: any) => b.id)).toEqual(["build", "review"]);
    expect(groups[0].projects[0].boards[0].project).toBe("acme/tools");
    expect(groups[0].projects[0].boards[0].cards.map((c: any) => c.id)).toEqual(["run", "dep", "seat", "human", "fail", "kids"]);
    expect(groups[0].projects[0].boards[0].cards[0]).toMatchObject({
      id: "run",
      title: "Card run",
      verb: "running",
      step: "action",
      attempts: 2,
      failed: false,
      waiting_reason: "ignored",
      waiting_on: [],
      children_open: 0,
      age_seconds: 61,
    });
    expect(groups[0].projects[0].boards[0].cards[1].waiting_on).toEqual([{ project: "acme/tools", board: "build", id: "d1", title: "Ignored" }]);
    expect(groups[0].projects[0].boards[0].cards[1].waiting_reason).toBe("cycle path");
    expect(groups[0].projects[0].boards[0].cards[5].children_open).toBe(2);
    expect(groups[1].projects.map((p: any) => p.name)).toEqual(["standalone", ""]);
    expect(groups[1].projects.map((p: any) => p.label)).toEqual(["standalone", "fallback"]);
    expect(groups[1].projects[1].boards[0]).toMatchObject({ id: "named", name: "named", project: "fallback" });
    expect(groups[1].projects[1].boards[0].cards[0].id).toBe("fb");
  });

  test("progress rows render one horizontal per board with compact card lines", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p1",
        name: "acme/tools",
        boards: [
          board("build", "build", "acme/tools", sixVerbs()),
          board("review", "review", "acme/tools", [card("dep2", "waiting_on_dependency", {
            waiting_on: [
              { project: "acme/tools", board: "build", id: "d1", title: "Dep" },
              { project: "acme/tools", board: "build", id: "d2", title: "" },
              { project: "acme/tools", board: "build", id: "", title: "" },
              { project: "acme/tools", board: "build", id: "", title: "Ignored" },
            ],
          })]),
        ],
      }, {
        id: "p2",
        name: "acme/other",
        boards: [board("ideas", "ideas", "acme/other", [
          card("fail1", "failed", { attempts: 1 }),
          card("kids0", "delivering", { children_open: 0 }),
          card("mystery", "paused", { title: "", step: "ignored" }),
        ])],
      }],
    });
    const html = progressHTML(snapshot);
    expect(html.startsWith('<section class="ov-progress" aria-label="Cards in progress"><h2 class="ov-progress-head">Cards in progress</h2>')).toBe(true);
    expect(html.endsWith("</section>")).toBe(true);
    expect(html).toContain('<section class="ov-progress-owner-group" data-owner="acme"><h3 class="ov-progress-owner">acme</h3>');
    expect(html.indexOf('<h3 class="ov-progress-owner">acme</h3>')).toBeLessThan(html.indexOf('<h4 class="ov-progress-project">tools</h4>'));
    expect(html.indexOf('<h4 class="ov-progress-project">tools</h4>')).toBeLessThan(html.indexOf('<h5 class="ov-progress-board">'));
    expect(html).toContain('<section class="ov-progress-project-group" data-project="acme/tools"><h4 class="ov-progress-project">tools</h4>');
    expect(html).toContain('<div class="ov-progress-board-group" data-board="build"><h5 class="ov-progress-board"><a class="ov-board-link" href="#board" data-project="acme/tools" data-board="build">build</a><span class="ov-progress-count">6 cards</span></h5>');
    expect(html).toContain('<div class="ov-progress-board-group" data-board="review"><h5 class="ov-progress-board"><a class="ov-board-link" href="#board" data-project="acme/tools" data-board="review">review</a><span class="ov-progress-count">1 card</span></h5>');
    expect(html).toContain('<span class="ov-progress-count">3 cards</span>');
    expect(html.indexOf('data-board="build"')).toBeLessThan(html.indexOf('data-board="review"'));
    expect(html.indexOf("Card run")).toBeLessThan(html.indexOf("Card dep"));
    expect(html.indexOf("Card dep")).toBeLessThan(html.indexOf("Card seat"));
    expect(html.indexOf("Card seat")).toBeLessThan(html.indexOf("Card human"));
    expect(html.indexOf("Card human")).toBeLessThan(html.indexOf("Card fail"));
    expect(html.indexOf("Card fail")).toBeLessThan(html.indexOf("Card kids"));

    const rows = [...html.matchAll(/<a class="ov-progress-card"[^>]*>.*?<\/a>/g)].map((m) => m[0]);
    expect(rows).toHaveLength(10);
    const find = (id: string) => rows.find((r) => r.includes(`data-id="${id}"`))!;
    expect(find("run")).toContain('href="#card/run" data-project="acme/tools" data-board="build" data-id="run"');
    expect(find("run")).toContain('<span class="ov-progress-verb ov-progress-verb-running">running</span>');
    expect(find("run")).toContain('<span class="ov-progress-title">Card run</span>');
    expect(find("run")).toContain('<span class="ov-progress-detail">action</span>');
    expect(find("run")).toContain('<span class="ov-progress-age">1m 01s</span>');
    expect(find("dep")).toContain('<span class="ov-progress-verb ov-progress-verb-waiting_on_dependency">waiting_on_dependency</span>');
    expect(find("dep")).toContain('<span class="ov-progress-detail">cycle path</span>');
    expect(find("dep")).not.toContain("Ignored");
    expect(find("seat")).toContain('<span class="ov-progress-verb ov-progress-verb-waiting_for_seat">waiting_for_seat</span>');
    expect(find("seat")).not.toContain("ov-progress-detail");
    expect(find("human")).toContain('<span class="ov-progress-verb ov-progress-verb-awaiting_human">awaiting_human</span>');
    expect(find("human")).toContain('<span class="ov-progress-detail">review</span>');
    expect(find("fail")).toContain('<span class="ov-progress-verb ov-progress-verb-failed">failed ×2</span>');
    expect(find("fail")).toContain('<span class="ov-progress-detail">2 attempts</span>');
    expect(find("fail1")).toContain('<span class="ov-progress-detail">1 attempt</span>');
    expect(find("kids")).toContain('<span class="ov-progress-verb ov-progress-verb-delivering">delivering</span>');
    expect(find("kids")).toContain('<span class="ov-progress-detail">2 open</span>');
    expect(find("kids0")).not.toContain("ov-progress-detail");
    expect(find("dep2")).toContain('<span class="ov-progress-detail">Dep, d2, Ignored</span>');
    expect(find("mystery")).toContain('<span class="ov-progress-verb ov-progress-verb-paused">paused</span>');
    expect(find("mystery")).not.toContain("ov-progress-detail");
    expect(find("mystery")).toContain('<span class="ov-progress-title">mystery</span>');
    for (const removed of ["ov-card-link", "ov-card-title", "ov-card-id", "ov-card-verbs", "ov-verb", "ov-seam", "<button", "log_tail", "fast"]) {
      expect(html).not.toContain(removed);
    }
  });

  test("progress collection escapes owner, project, board and card text", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p",
        name: "<own>/<proj>",
        boards: [{
          id: "<board>",
          name: "<bname>",
          project: "<own>/<proj>",
          columns: [],
          cards: [
            card("<cid>", "<bad>", { title: "<title>", step: "<step>", waiting_reason: "" }),
            card("<depcid>", "waiting_on_dependency", { waiting_reason: "<reason>" }),
            card("<waitcid>", "waiting_on_dependency", {
              waiting_on: [{ project: "p", board: "b", id: "<wid>", title: "<wt>" }],
            }),
            card("<empty>", "waiting_for_seat", { title: "" }),
          ],
        }],
      }],
    });
    const html = progressHTML(snapshot);
    for (const raw of ["<own>", "<proj>", "<board>", "<bname>", "<cid>", "<title>", "<bad>", "<reason>", "<step>", "<wid>", "<wt>", "<empty>"]) {
      expect(html).not.toContain(raw);
    }
    expect(html).toContain('data-owner="&lt;own&gt;"');
    expect(html).toContain('<h3 class="ov-progress-owner">&lt;own&gt;</h3>');
    expect(html).toContain('data-project="&lt;own&gt;/&lt;proj&gt;"');
    expect(html).toContain('<h4 class="ov-progress-project">&lt;proj&gt;</h4>');
    expect(html).toContain('data-board="&lt;board&gt;"');
    expect(html).toContain('>&lt;bname&gt;</a>');
    expect(html).toContain('href="#card/&lt;cid&gt;"');
    expect(html).toContain('data-id="&lt;cid&gt;"');
    expect(html).toContain('<span class="ov-progress-title">&lt;title&gt;</span>');
    expect(html).toContain('<span class="ov-progress-verb ov-progress-verb-bad">&lt;bad&gt;</span>');
    expect(html).toContain('<span class="ov-progress-detail">&lt;reason&gt;</span>');
    expect(html).toContain('<span class="ov-progress-detail">&lt;wt&gt;</span>');
    expect(html).toContain('<span class="ov-progress-title">&lt;empty&gt;</span>');
    expect(html).toContain('<span class="ov-progress-count">4 cards</span>');
    expect(html).toContain('<span class="ov-progress-age">1m 01s</span>');
  });

  test("progress section renders only when a board has in-flow cards", () => {
    expect(progressHTML(null)).toBe("");
    expect(progressHTML(normalizeOverview({ projects: [] }))).toBe("");
    const emptySnapshot = normalizeOverview({
      projects: [{ id: "p", name: "acme/tools", boards: [board("empty", "empty", "acme/tools", [])] }],
    });
    expect(progressHTML(emptySnapshot)).toBe("");
    const emptyShell = overviewShellHTML({ snapshot: emptySnapshot });
    expect(emptyShell).toContain("ov-estate");
    expect(emptyShell).not.toContain("ov-progress");
    expect(emptyShell).not.toContain("Cards in progress");
    const loadedCards = normalizeOverview({
      projects: [{ id: "p", name: "acme/tools", boards: [board("build", "build", "acme/tools", sixVerbs())] }],
    });
    const loadedShell = overviewShellHTML({ snapshot: loadedCards, now: 0 });
    expect(loadedShell).toContain('<div class="ov-pipeline">');
    expect(loadedShell).toContain('</div><section class="ov-progress" aria-label="Cards in progress">');
    expect(loadedShell.indexOf("ov-summary")).toBeLessThan(loadedShell.indexOf("ov-pipeline"));
    expect(loadedShell.indexOf("ov-pipeline")).toBeLessThan(loadedShell.indexOf("ov-progress"));
    expect(loadedShell.endsWith("</section></div>")).toBe(true);
    expect(overviewShellHTML({ loading: true })).not.toContain("ov-progress");
    expect(overviewShellHTML({ error: "bad" })).not.toContain("ov-progress");
    expect(overviewShellHTML({ snapshot: normalizeOverview({ projects: [] }) })).not.toContain("ov-progress");
    expect(progressGroups(null)).toEqual([]);
  });
});

describe("overview quiet fold and thin empty rows", () => {
  const boardFixture = (id: string, activity: string, cards: unknown[] = [], extra: Record<string, unknown> = {}) => ({
    id,
    name: id,
    project: "acme/tools",
    frozen: activity === "frozen",
    empty: cards.length === 0,
    activity,
    last_activity_at: "",
    oldest_in_flow: null,
    columns: [{ id: "build", name: "build", wip: null, full: false, ready: cards.length, doing: 0, done: 0, published: 0 }],
    cards,
    seams: [],
    ...extra,
  });
  const card = (id: string) => ({ id, title: id, column: "build", verb: "waiting_for_seat", since: "", age_seconds: 1 });
  const groupWith = () => pipelineGroups(normalizeOverview({
    projects: [{
      id: "p",
      name: "acme/tools",
      boards: [
        boardFixture("active", "working", [card("c1")]),
        boardFixture("empty", "working", []),
        boardFixture("quiet1", "silent", []),
        boardFixture("quiet2", "silent", [card("c2")]),
        boardFixture("parked", "silent", [card("c3")], { frozen: true }),
      ],
    }],
  }))[0];

  test("quiet line folds silent and frozen boards into one expandable line", () => {
    const group = groupWith();
    expect(group.boards.map((b: any) => b.kind)).toEqual(["full", "thin", "silent", "silent", "frozen"]);
    const html = pipelineGroupHTML(group);
    expect(html.match(/class="ov-board-row/g)).toHaveLength(2);
    expect(html).toContain('data-board="active"');
    expect(html).toContain('data-board="empty"');
    expect(html).toContain("ov-board-thin");
    expect(html).not.toContain("No cards in flow");
    expect(html).toContain('data-kind="thin"');
    const emptySection = html.slice(html.indexOf('data-board="empty"')).split("</section>")[0];
    expect(emptySection).not.toContain("ov-columns");
    expect(emptySection).toContain("ov-col-token");
    expect(emptySection).toContain("—");
    expect(html).not.toContain('data-board="quiet1" data-activity');
    expect(html).not.toContain('data-board="quiet2" data-activity');
    expect(html).not.toContain('data-board="parked" data-activity');
    expect(html).toContain('class="ov-quiet-line"');
    expect(html).toContain("silent (2)");
    expect(html).toContain('class="ov-quiet-label">frozen:</span>');
    expect(html).toContain('data-board="parked"');
    expect(html).not.toContain("quiet1</a>");
    expect(html).not.toContain("quiet2</a>");
    expect(html.indexOf('class="ov-board-row')).toBeLessThan(html.indexOf('class="ov-quiet-line"'));
    expect(html).not.toContain("ov-quiet-project");
    // Empty quiet line and thin-only groups.
    expect(quietLineHTML([])).toBe("");
    expect(quietLineHTML([boardFixture("empty", "working", [])])).toBe("");
    const thinOnly = pipelineGroups(normalizeOverview({ projects: [{ id: "p", name: "p", boards: [boardFixture("empty", "working", [])] }] }))[0];
    expect(pipelineGroupHTML(thinOnly)).not.toContain("ov-quiet-line");
  });

  test("quiet-only project groups prefix the project name on the quiet line", () => {
    const quietOnly = pipelineGroups(normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [
          boardFixture("quiet1", "silent", []),
          boardFixture("parked", "frozen", [], { frozen: true }),
        ],
      }],
    }))[0];
    const html = pipelineGroupHTML(quietOnly);
    expect(html).not.toContain("ov-board-row");
    expect(html).toContain('<span class="ov-quiet-project">acme/tools</span>');
    expect(quietLineHTML([boardFixture("quiet1", "silent", [])], false, { name: "proj" }, { withProject: true })).toContain('<span class="ov-quiet-project">proj</span>');
  });

  test("quiet line expands silent boards inline and labels frozen boards", () => {
    const collapsed = pipelineGroupHTML(groupWith());
    const toggle = collapsed.match(/<button[^>]*class="ov-quiet-toggle"[^>]*>[^<]*<\/button>/)![0];
    expect(toggle).toContain('aria-expanded="false"');
    expect(toggle).toContain("silent (2)");
    expect(collapsed).not.toContain('class="ov-quiet-silent"');
    const expanded = pipelineGroupHTML(groupWith(), { quietOpen: true });
    expect(expanded).toContain('aria-expanded="true"');
    expect(expanded).toContain('class="ov-quiet-silent"');
    expect(expanded).toContain('class="ov-quiet-board" href="#board" data-project="acme/tools" data-board="quiet1">quiet1</a>');
    expect(expanded).toContain('data-board="quiet2">quiet2</a>');
    expect(expanded).toContain("frozen:");
    expect(expanded).toContain('data-board="parked">parked</a>');
    expect(quietLineHTML([boardFixture("parked", "frozen", [], { frozen: true })], false, { name: "proj" })).toBe(
      '<div class="ov-quiet-line" data-expanded="false"><span class="ov-quiet-frozen"><span class="ov-quiet-label">frozen:</span> <a class="ov-quiet-board" href="#board" data-project="proj" data-board="parked">parked</a></span></div>',
    );
    expect(quietLineHTML([boardFixture("rawsilent", "silent", [])], true, { name: "proj" })).toContain("rawsilent</a>");
    expect(quietLineHTML([boardFixture("plain", "working", [])], false, { name: "proj" })).toBe("");
  });
});


describe("overview attention rail", () => {
  const items = [
    { project: "acme/tools", board: "build", card: "human", title: "Human card", verb: "awaiting_human", step: "review", attempts: 0, since: "2026-01-01T00:00:00Z", age_seconds: 61 },
    { project: "acme/tools", board: "build", card: "run", title: "Running card", verb: "running", step: "1", attempts: 0, since: "2026-01-01T00:00:00Z", age_seconds: 600 },
    { project: "acme/tools", board: "review", card: "fail", title: "Failed card", verb: "failed", step: "2", attempts: 3, since: "2026-01-01T00:00:00Z", age_seconds: 125 },
    { project: "acme/tools", board: "review", card: "tie1", title: "Tie one", verb: "failed", step: "1", attempts: 1, since: "2026-01-01T00:00:00Z", age_seconds: 30 },
    { project: "acme/tools", board: "review", card: "tie2", title: "Tie two", verb: "awaiting_human", step: "review", attempts: 2, since: "2026-01-01T00:00:00Z", age_seconds: 30 },
  ];

  test("attention rail renders one compact link line per item", () => {
    const kept = attentionItems(items);
    expect(kept.map((a: any) => a.id)).toEqual(["fail", "human", "tie1", "tie2"]);
    expect(kept[0]).toEqual({
      project: "acme/tools",
      board: "review",
      id: "fail",
      title: "Failed card",
      verb: "failed",
      step: "2",
      attempts: 3,
      since: "2026-01-01T00:00:00Z",
      age_seconds: 125,
    });
    expect(kept.every((a: any) => !("actions" in a) && !("button" in a))).toBe(true);
    expect(attentionItems(null)).toEqual([]);
    expect(attentionHTML([])).toBe("");
    const html = attentionHTML(items);
    expect(html.match(/<li class="ov-attention-item"><a class="ov-attention-link"/g)).toHaveLength(4);
    expect(html).toContain('<a class="ov-attention-link" href="#card/fail" data-project="acme/tools" data-board="review" data-id="fail"><span class="ov-attention-verb ov-attention-verb-failed">failed ×3</span> <span class="ov-attention-title">Failed card</span> <span class="ov-attention-where">acme/tools/review</span> <span class="ov-attention-age">2m 05s</span></a>');
    const human = html.slice(html.indexOf('data-id="human"'));
    expect(human.slice(0, human.indexOf("</a>"))).toContain('<span class="ov-attention-verb ov-attention-verb-awaiting_human">awaiting_human</span>');
    expect(human.slice(0, human.indexOf("</a>"))).toContain('<span class="ov-attention-step">review</span>');
    const fail = html.slice(html.indexOf('data-id="fail"'), html.indexOf('data-id="human"'));
    expect(fail).not.toContain("ov-attention-step");
    expect(fail).not.toContain(">2</span>");
    expect(html).not.toContain("ov-attention-attempts");
    expect(html).not.toContain("attempt");
  });

  test("attention rail escapes compact link fields and renders links only without action buttons", () => {
    const html = attentionHTML([
      { project: "acme/<tools>", board: "<build>", card: "<card>", title: "<title>", verb: "awaiting_human", step: "<step>", attempts: 1, since: "", age_seconds: 1 },
      { project: "acme/<tools>", board: "<build>", card: "f1", title: "Fail", verb: "failed", step: "2", attempts: 2, since: "", age_seconds: 125 },
    ]);
    expect(html.match(/class="ov-attention-link"/g)).toHaveLength(2);
    expect(html).toContain('data-project="acme/&lt;tools&gt;"');
    expect(html).toContain('data-board="&lt;build&gt;"');
    expect(html).toContain('data-id="&lt;card&gt;"');
    expect(html).toContain("&lt;title&gt;");
    expect(html).toContain('<span class="ov-attention-where">acme/&lt;tools&gt;/&lt;build&gt;</span>');
    expect(html).toContain("&lt;step&gt;");
    expect(html).toContain("2m 05s");
    expect(html).toContain('<span class="ov-attention-verb ov-attention-verb-awaiting_human">awaiting_human</span>');
    expect(html).toContain('<span class="ov-attention-verb ov-attention-verb-failed">failed ×2</span>');
    expect(html).not.toContain("1 attempt");
    expect(html).not.toContain("2 attempts");
    expect(html).not.toContain("ov-attention-attempts");
    expect(html).not.toContain("<button");
    expect(html).not.toContain("<input");
    expect(html).not.toContain("onclick");
    expect(html).not.toContain("<title>");
    expect(html).toContain('href="#card/f1"');
    const fail = html.slice(html.indexOf('data-id="f1"'));
    expect(fail.slice(0, fail.indexOf("</a>"))).not.toContain("ov-attention-step");
  });
});


describe("overview drill-through card targets", () => {
  test("overview card links carry their project board and card target", () => {
    expect(overviewCardTarget({ project: "acme/tools", board: "review", id: "c1" })).toEqual({ project: "acme/tools", board: "review", id: "c1" });
    expect(overviewCardTarget({ project: "acme/tools", board: "review", card: "c2" })).toEqual({ project: "acme/tools", board: "review", id: "c2" });
    expect(overviewCardTarget(null)).toEqual({ project: "", board: "", id: "" });
    const snap = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [{
          id: "review",
          name: "review",
          project: "acme/tools",
          activity: "working",
          columns: [{ id: "build", name: "build" }],
          cards: [{ id: "c1", title: "Card one", column: "build", verb: "waiting_for_seat" }],
          seams: [],
        }],
      }],
    });
    const html = pipelineGroupHTML(pipelineGroups(snap)[0]);
    expect(html).not.toContain('href="#card/c1"');
    expect(html).toContain('data-project="acme/tools"');
    expect(html).toContain('data-board="review"');
    expect(html).toContain('class="ov-board-link" href="#board" data-project="acme/tools" data-board="review"');
    const rail = attentionHTML([{ project: "acme/tools", board: "review", card: "c1", title: "Card one", verb: "failed", step: "1", attempts: 1, since: "", age_seconds: 1 }]);
    expect(rail).toContain('href="#card/c1" data-project="acme/tools" data-board="review" data-id="c1"');
  });
});


describe("overview hover peek", () => {
  const snapshot = {
    projects: [{
      id: "p",
      name: "acme/tools",
      boards: [{
        id: "build",
        name: "build",
        project: "acme/tools",
        activity: "working",
        columns: [{ id: "build", name: "build" }],
        cards: [
          {
            id: "c1",
            title: "First",
            column: "build",
            verb: "running",
            last_run: { step: "build", status: "running", elapsed_seconds: 75, model: "fast", log_tail: "first line\nsecond line" },
          },
          {
            id: "c2",
            title: "Second",
            column: "build",
            verb: "waiting_for_seat",
            last_run: null,
          },
          { id: "", title: "Nameless", column: "build", verb: "waiting_for_seat" },
        ],
        seams: [],
      }],
    }],
  };

  test("hover peek renders the snapshot last-run summary with no actions", () => {
    const card = overviewCardIndex(snapshot).get("c1");
    const model = peekModel(card);
    expect(model).toEqual({ step: "build", status: "running", elapsed_seconds: 75, model: "fast", log_tail: "first line" });
    const html = peekHTML(model);
    expect(html).toContain('class="ov-peek"');
    expect(html).toContain("build");
    expect(html).toContain("running");
    expect(html).toContain("1m 15s");
    expect(html).toContain("fast");
    expect(html).toContain("first line");
    expect(html).not.toContain("second line");
    expect(html).not.toMatch(/<(button|a|form|input|select|textarea)\b/i);
    const escaped = peekHTML({ step: "<b>", status: "&", elapsed_seconds: 2, model: '"', log_tail: "<script>\nnext" });
    expect(escaped).toContain("&lt;b&gt;");
    expect(escaped).not.toContain("<script>");
    expect(peekHTML(peekModel({ last_run: null }))).toBe("");
    expect(peekHTML(null)).toBe("");
  });

  test("overview card lookup returns the nested summary for a hovered row", () => {
    const index = overviewCardIndex(snapshot);
    expect(index).toBeInstanceOf(Map);
    expect(index.size).toBe(2);
    expect(index.has("")).toBe(false);
    expect(index.get("c1").title).toBe("First");
    expect(index.get("c1").last_run).toEqual({ step: "build", status: "running", elapsed_seconds: 75, model: "fast", log_tail: "first line\nsecond line" });
    expect(peekModel(index.get("c1"))).toEqual({ step: "build", status: "running", elapsed_seconds: 75, model: "fast", log_tail: "first line" });
    expect(peekModel(index.get("c2"))).toEqual({ step: "", status: "", elapsed_seconds: 0, model: "", log_tail: "" });
    expect(overviewCardIndex(null).size).toBe(0);
  });
});


describe("overview estate palette source", () => {
  test("estate palette source flattens cards and boards from every project", () => {
    const snapshot = {
      projects: [
        {
          id: "p1",
          name: "acme/tools",
          boards: [
            {
              id: "build",
              name: "build",
              project: "acme/tools",
              activity: "working",
              columns: [{ id: "build", name: "build" }],
              cards: [
                { id: "c1", title: "One", column: "build", sub_column: "doing", verb: "running" },
                { id: "", title: "No id", column: "build", verb: "running" },
              ],
              seams: [],
            },
            {
              id: "review",
              name: "review",
              project: "acme/tools",
              activity: "working",
              columns: [{ id: "review", name: "review" }],
              cards: [{ id: "c2", title: "Two", column: "review", verb: "awaiting_human" }],
              seams: [],
            },
          ],
        },
        {
          id: "p2",
          name: "other/repo",
          boards: [
            {
              id: "ops",
              name: "ops",
              activity: "working",
              columns: [{ id: "ops", name: "ops" }],
              cards: [{ id: "c3", title: "Three", column: "ops", verb: "waiting_for_seat" }],
              seams: [],
            },
          ],
        },
      ],
    };
    const cards = estateCards(snapshot);
    expect(cards).toBeInstanceOf(Map);
    expect([...cards.keys()]).toEqual(["c1", "c2", "c3"]);
    expect(cards.get("c1")).toMatchObject({ id: "c1", project: "acme/tools", board: "build", title: "One", column: "build", sub_column: "doing" });
    expect(cards.get("c2")).toMatchObject({ id: "c2", project: "acme/tools", board: "review", title: "Two", column: "review" });
    expect(cards.get("c3")).toMatchObject({ id: "c3", project: "other/repo", board: "ops", title: "Three", column: "ops" });
    expect(estateBoards(snapshot)).toEqual([
      { project: "acme/tools", board: "build" },
      { project: "acme/tools", board: "review" },
      { project: "other/repo", board: "ops" },
    ]);
    expect(estateCards(null).size).toBe(0);
    expect(estateBoards(null)).toEqual([]);
    const fallback = {
      projects: [{
        id: "fallback-id",
        boards: [
          { name: "named-board", project: "fallback-id", cards: [{ id: "c4", title: "Four", column: "build" }] },
          { id: "", name: "", cards: [] },
        ],
      }],
    };
    expect(estateCards(fallback).get("c4")).toMatchObject({ project: "fallback-id", board: "named-board" });
    expect(estateBoards(fallback)).toEqual([{ project: "fallback-id", board: "named-board" }]);
  });
});
