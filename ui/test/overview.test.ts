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
  quietLineHTML,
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

  test("pipeline rows keep server column order and carry exactly one server verb per card", () => {
    const snapshot = snapshotWith();
    const groups = pipelineGroups(snapshot);
    expect(groups).toHaveLength(1);
    expect(groups[0].project.name).toBe("acme/tools");
    expect(groups[0].boards).toHaveLength(1);
    const row = groups[0].boards[0];
    expect(row.columns.map((c: any) => c.id)).toEqual(["review", "build"]);
    expect(row.columns[0].cards.map((c: any) => c.id)).toEqual(["r", "dep"]);
    expect(row.columns[1].cards.map((c: any) => c.id)).toEqual(["seat", "human", "fail", "kids"]);
    expect(boardRowModel(snapshot.projects[0].boards[0]).columns.map((c: any) => c.id)).toEqual(["review", "build"]);
    const html = pipelineGroupHTML(groups[0]);
    expect(html.indexOf('data-column="review"')).toBeLessThan(html.indexOf('data-column="build"'));
    expect(html.match(/class="ov-verb /g)).toHaveLength(6);
    for (const id of ["r", "dep", "seat", "human", "fail", "kids"]) {
      const link = html.split('data-id="' + id + '"')[1] || "";
      const untilNext = link.split('class="ov-card-link"')[0];
      expect(untilNext.match(/class="ov-verb /g)).toHaveLength(1);
    }
    expect(html).toContain('data-project="acme/tools"');
    expect(html).toContain('data-board="build"');
    expect(html).toContain('data-activity="working"');
    expect(html).toContain("waiting on build #d1");
    expect(html).toContain("children open 2");
    expect(html).toContain("2 / 2");
    expect(html).toContain("full");
    expect(html).toContain("oldest Run 2m 05s");
    const fallback = snapshotWith();
    fallback.projects[0].boards[0].seams = [];
    expect(pipelineGroupHTML(pipelineGroups(fallback)[0])).toContain('class="ov-wait">Dep</span>');
  });

  test("pipeline rows prefer a card waiting_reason over seam labels", () => {
    const snap = snapshotWith();
    const dep = snap.projects[0].boards[0].cards.find((c: any) => c.id === "dep");
    dep.waiting_reason = "failed dependency d1";
    const html = pipelineGroupHTML(pipelineGroups(snap)[0]);
    const cardHTML = html.slice(html.indexOf('data-id="dep"'), html.indexOf('data-id="seat"'));
    expect(cardHTML).toContain('<span class="ov-wait">failed dependency d1</span>');
    expect(cardHTML).not.toContain("waiting on build #d1");
    expect(html).toContain("waiting on build #d1");
    const fallback = snapshotWith();
    fallback.projects[0].boards[0].cards = fallback.projects[0].boards[0].cards.map((c: any) =>
      c.id === "dep" ? { ...c, waiting_reason: "" } : c,
    );
    expect(pipelineGroupHTML(pipelineGroups(fallback)[0])).toContain('<span class="ov-wait">waiting on build #d1</span>');
  });

  test("running verbs show live elapsed, model and one log tail line", () => {
    const snap = snapshotWith();
    const html = pipelineGroupHTML(pipelineGroups(snap)[0]);
    const running = html.slice(html.indexOf('data-id="r"'));
    expect(running).toContain('class="ov-verb ov-verb-running"');
    expect(running).toContain('class="elapsed" data-started-at="2026-01-01T00:00:00Z">1m 01s</span>');
    expect(running).toContain('class="ov-model">fast</span>');
    expect(running).toContain('class="ov-log-tail">line one</span>');
    expect(running).not.toContain("line two");
  });

  test("summary strip surfaces health, seat capacity, throughput, oldest age and WIP limits without thresholds", () => {
    const html = overviewSummaryHTML(snapshotWith(), 0, { streamDisconnected: true });
    expect(html).toContain("Gateway backoff");
    expect(html).toContain("Pull failed");
    expect(html).toContain("Invalid board config");
    expect(html).toContain("Stream disconnected");
    expect(html).toContain("2 / 4 × 3 projects");
    expect(html).toContain("acme/tools: 5 closed today");
    expect(html.match(/class="ov-spark-bar"/g)).toHaveLength(7);
    expect(html).toContain("oldest in flow 2m 05s");
    expect(html).toContain("acme/tools/build build 2/2 full");
    expect(html).not.toContain("moved_seconds");
    expect(html).not.toContain("stalled_seconds");
    expect(html).not.toContain("silent_seconds");
    expect(html).not.toContain(">600<");
    expect(html).not.toContain(">900<");
    expect(html).not.toContain(">3600<");
    const empty = overviewSummaryHTML(normalizeOverview({}), 0);
    expect(empty).toContain("All healthy");
    expect(empty).toContain("No served projects");
    expect(empty).toContain("oldest in flow —");
    expect(empty).toContain("No WIP limits");
  });

  test("overview markup escapes card, board and verb text", () => {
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
          activity: "working",
          oldest_in_flow: { card: "<c>", title: "<old>", since: "", age_seconds: 1 },
          columns: [{ id: "<col>", name: "<col>", wip: 1, full: true, ready: 1, doing: 0, done: 0, published: 0 }],
          cards: [card("<card>", "<col>", "<verb>", { title: "<title>", last_run: { step: "<step>", status: "running", elapsed_seconds: 1, model: "<model>", log_tail: "<tail>" }, waiting_on: [] })],
          seams: [{ kind: "children_open", card: "<card>", target_project: "", target_board: "", target_card: "", count: 1, label: "<seam>" }],
        }],
      }],
    });
    const html = overviewShellHTML({ snapshot: evil, now: 0, streamDisconnected: true });
    for (const raw of ["<proj>", "<board>", "<card>", "<verb>", "<title>", "<seam>", "<boom>", "<col>", "<step>", "<model>", "<tail>"]) {
      expect(html).not.toContain(raw);
    }
    expect(html).toContain("&lt;proj&gt;");
    expect(html).toContain("&lt;board&gt;");
    expect(html).toContain("&lt;card&gt;");
    expect(html).toContain("&lt;verb&gt;");
    expect(html).toContain("&lt;seam&gt;");
    expect(html).toContain("&lt;boom&gt;");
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

  test("silent and frozen boards fold onto one quiet line while empty boards stay thin", () => {
    const group = groupWith();
    expect(group.boards.map((b: any) => b.kind)).toEqual(["full", "thin", "silent", "silent", "frozen"]);
    const html = pipelineGroupHTML(group);
    expect(html.match(/class="ov-board-row/g)).toHaveLength(2);
    expect(html).toContain('data-board="active"');
    expect(html).toContain('data-board="empty"');
    expect(html).toContain("ov-board-thin");
    expect(html).toContain("No cards in flow");
    expect(html).toContain('data-kind="thin"');
    expect(html.split('data-board="empty"')[1].split("</section>")[0]).not.toContain("ov-columns");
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
    // Empty quiet line and thin-only groups.
    expect(quietLineHTML([])).toBe("");
    expect(quietLineHTML([boardFixture("empty", "working", [])])).toBe("");
    const thinOnly = pipelineGroups(normalizeOverview({ projects: [{ id: "p", name: "p", boards: [boardFixture("empty", "working", [])] }] }))[0];
    expect(pipelineGroupHTML(thinOnly)).not.toContain("ov-quiet-line");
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

  test("attention rail orders awaiting-human and unrouted failure links oldest first", () => {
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
    expect(attentionHTML(items)).toContain('href="#card/fail"');
  });

  test("attention rail renders links only without action buttons", () => {
    const html = attentionHTML([
      { project: "acme/<tools>", board: "<build>", card: "<card>", title: "<title>", verb: "awaiting_human", step: "<step>", attempts: 1, since: "", age_seconds: 1 },
      { project: "acme/<tools>", board: "<build>", card: "f1", title: "Fail", verb: "failed", step: "2", attempts: 2, since: "", age_seconds: 125 },
    ]);
    expect(html.match(/class="ov-attention-link"/g)).toHaveLength(2);
    expect(html).toContain('data-project="acme/&lt;tools&gt;"');
    expect(html).toContain('data-board="&lt;build&gt;"');
    expect(html).toContain('data-id="&lt;card&gt;"');
    expect(html).toContain("&lt;title&gt;");
    expect(html).toContain("&lt;step&gt;");
    expect(html).toContain("1 attempt</span>");
    expect(html).toContain("2 attempts</span>");
    expect(html).toContain("2m 05s");
    expect(html).not.toContain("<button");
    expect(html).not.toContain("<input");
    expect(html).not.toContain("onclick");
    expect(html).not.toContain("<title>");
    expect(html).toContain('href="#card/f1"');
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
    expect(html).toContain('href="#card/c1"');
    expect(html).toContain('data-project="acme/tools"');
    expect(html).toContain('data-board="review"');
    expect(html).toContain('data-id="c1"');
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
