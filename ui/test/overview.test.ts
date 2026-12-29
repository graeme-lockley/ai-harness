import { describe, expect, test } from "bun:test";
import {
  attentionHTML,
  attentionItems,
  columnCards,
  columnPopoverHTML,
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
  peekHTML,
  peekModel,
  progressGroupHTML,
  progressGroups,
  progressHTML,
  splitProjectName,
  resolveOverviewOrigin,
  stripBoardHTML,
  stripGroups,
  stripGroupsHTML,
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
              columns: [{ id: "build", name: "build", state: "ok", wip: 2, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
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
    expect(board.columns[0].state).toBe("ok");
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
    expect(weird.projects[1].boards[1].columns[1].state).toBe("");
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
    expect(loaded).toContain('<div class="ov-strips">');
    expect(loaded).not.toContain("ov-pipeline");
    expect(loaded).not.toContain("ov-progress");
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


describe("overview board strips", () => {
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
    waiting_reason: "",
    children_open: 0,
    since: "2026-01-01T00:00:00Z",
    age_seconds: 61,
    last_run: null,
    ...extra,
  });
  const board = (id: string, name: string, project: string, cards: unknown[], extra: Record<string, unknown> = {}) => ({
    id,
    name,
    project,
    frozen: false,
    empty: cards.length === 0,
    activity: "working",
    columns: [],
    cards,
    seams: [],
    ...extra,
  });
  const sixVerbs = () => ([
    card("run", "build", "running", { step: "action", waiting_reason: "ignored" }),
    card("dep", "build", "waiting_on_dependency", { waiting_reason: "cycle path", waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Ignored" }] }),
    card("seat", "build", "waiting_for_seat"),
    card("human", "build", "awaiting_human", { step: "review" }),
    card("fail", "build", "failed", { attempts: 2 }),
    card("kids", "build", "delivering", { children_open: 2 }),
  ]);

  test("splitProjectName splits owner and project on the first slash", () => {
    expect(splitProjectName("graeme-lockley/ai-harness")).toEqual({ owner: "graeme-lockley", project: "ai-harness" });
    expect(splitProjectName("acme/tools/extra")).toEqual({ owner: "acme", project: "tools/extra" });
    expect(splitProjectName("noslash")).toEqual({ owner: "", project: "noslash" });
    expect(splitProjectName("/repo")).toEqual({ owner: "", project: "/repo" });
    expect(splitProjectName(null)).toEqual({ owner: "", project: "" });
    expect(splitProjectName(42)).toEqual({ owner: "", project: "" });
  });

  test("strips list every board under owner and project including silent, frozen and empty boards", () => {
    const col = { id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 };
    const snapshot = {
      projects: [
        {
          id: "p1",
          name: "acme/tools",
          url: "https://github.com/acme/tools",
          boards: [
            board("active", "active", "acme/tools", [card("c1", "build", "running")], { activity: "working", columns: [col] }),
            board("empty", "empty", "acme/tools", [], { activity: "working", columns: [col], empty: true }),
            board("silent", "silent", "acme/tools", [], { activity: "silent", columns: [] }),
            board("parked", "parkedboard", "acme/tools", [], { activity: "frozen", frozen: true, columns: [] }),
          ],
        },
        { id: "p2", name: "zeta/empty", url: "", boards: [{ id: "only", name: "only", project: "zeta/empty", activity: "working", columns: [col], cards: [], seams: [] }] },
        { id: "p3", name: "acme/other", url: "https://github.com/acme/other", boards: [board("ideas", "ideas", "acme/other", [card("idea", "build", "delivering")], { columns: [col] })] },
        { id: "noboards", name: "acme/none", url: "", boards: [] },
        { id: "p4", name: "standalone", url: "", boards: [board("main", "main", "standalone", [], { columns: [col] })] },
        { id: "fallback", name: "", url: "", boards: [{ id: "", name: "named", project: "", frozen: true, empty: false, activity: "silent", columns: [], cards: [card("fb", "build", "running")], seams: [] }] },
      ],
    };
    const groups = stripGroups(snapshot);
    expect(groups.map((g: any) => g.owner)).toEqual(["acme", "zeta", ""]);
    expect(groups[0].projects.map((p: any) => p.name)).toEqual(["acme/tools", "acme/other"]);
    expect(groups[0].projects.map((p: any) => p.label)).toEqual(["tools", "other"]);
    expect(groups[0].projects[0].project).toBeUndefined();
    expect(groups[0].projects[0].id).toBe("p1");
    expect(groups[0].projects[0].url).toBe("https://github.com/acme/tools");
    expect(groups[0].projects[0].boards.map((b: any) => b.id)).toEqual(["active", "empty", "silent", "parked"]);
    expect(groups[0].projects[0].boards[0].columns).toHaveLength(1);
    expect(groups[0].projects[0].boards[0].cards.map((c: any) => c.id)).toEqual(["c1"]);
    expect(groups.some((g: any) => g.projects.some((p: any) => p.id === "noboards"))).toBe(false);
    expect(groups[1].projects.map((p: any) => p.name)).toEqual(["zeta/empty"]);
    expect(groups[2].projects.map((p: any) => p.name)).toEqual(["standalone", ""]);
    expect(groups[2].projects.map((p: any) => p.label)).toEqual(["standalone", "fallback"]);
    expect(groups[2].projects[1].boards[0]).toMatchObject({ id: "", name: "named", activity: "silent", frozen: true });
    expect(groups[2].projects[1].boards[0].cards[0].id).toBe("fb");

    const html = stripGroupsHTML(groups);
    expect(html).toContain('<section class="ov-strip-owner" data-owner="acme"><h3 class="ov-strip-owner-name">acme</h3>');
    expect(html.indexOf('<h3 class="ov-strip-owner-name">acme</h3>')).toBeLessThan(html.indexOf('<h4 class="ov-strip-project-name">tools</h4>'));
    expect(html.indexOf('<h4 class="ov-strip-project-name">tools</h4>')).toBeLessThan(html.indexOf('data-board="active"'));
    expect(html).toContain('<section class="ov-strip-project" data-project="acme/tools"><h4 class="ov-strip-project-name">tools</h4>');
    expect(html).toContain('class="ov-strip-board" data-project="acme/tools" data-board="active" data-activity="working" data-inactive="false"');
    expect(html).toContain('class="ov-strip-board" data-project="acme/tools" data-board="silent" data-activity="silent" data-inactive="true"');
    expect(html).toContain('class="ov-strip-board" data-project="acme/tools" data-board="parked" data-activity="frozen" data-inactive="true"');
    expect(html).toContain('data-board="empty" data-activity="working" data-inactive="false"');
    expect(html).toContain('<a class="ov-board-link" href="#board" data-project="acme/tools" data-board="active">active</a></h5><span class="ov-activity ov-activity-working"><span class="ov-activity-dot" aria-hidden="true"></span>working</span>');
    expect(html).toContain('data-board="silent">silent</a></h5><span class="ov-activity ov-activity-silent">');
    expect(html).toContain('data-board="parked">parkedboard</a>');
    expect(html).toContain('data-board="named">named</a>');
    expect(html.indexOf('data-board="active"')).toBeLessThan(html.indexOf('data-board="empty"'));
    expect(html.indexOf('data-board="empty"')).toBeLessThan(html.indexOf('data-board="silent"'));
    expect(html.indexOf('data-board="silent"')).toBeLessThan(html.indexOf('data-board="parked"'));
    expect(html).not.toContain("ov-quiet");
    expect(html).not.toContain("ov-pipeline");
    expect(html).not.toContain("silent (");
    expect(html).not.toContain("frozen:");
    expect(html).not.toContain("ov-progress-card");
    expect(stripGroupsHTML(null)).toBe("");
    expect(stripGroups(null)).toEqual([]);
    expect(stripGroupsHTML([{ owner: "", projects: [{ id: "p", name: "plain", boards: [] }] }])).toContain('data-owner=""');
    expect(stripGroupsHTML([{ owner: "", projects: [{ id: "p", name: "plain", boards: [] }] }])).not.toContain("ov-strip-owner-name");
  });

  test("strip columns show display names and one occupancy over wip count", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p1",
        name: "acme/tools",
        boards: [{
          id: "build",
          name: "build",
          project: "acme/tools",
          activity: "working",
          columns: [
            { id: "plan", name: "plan-name", state: "ok", wip: null, full: false, ready: 2, doing: 0, done: 0, published: 0 },
            { id: "menard-lang", name: "ml", state: "ok", wip: 3, full: true, ready: 1, doing: 1, done: 0, published: 0 },
            { id: "empty", name: "", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
          ],
          cards: [card("c1", "plan", "running")],
          seams: [],
        }],
      }],
    });
    const html = stripGroupsHTML(stripGroups(snapshot));
    expect(html).toContain('<div class="ov-strip-cols">');
    expect(html.indexOf('data-column="plan"')).toBeLessThan(html.indexOf('data-column="menard-lang"'));
    expect(html.indexOf('data-column="menard-lang"')).toBeLessThan(html.indexOf('data-column="empty"'));
    const plan = html.slice(html.indexOf('data-column="plan"'), html.indexOf('data-column="menard-lang"'));
    expect(plan).toContain('<span class="ov-strip-col-name">Plan</span><span class="ov-strip-col-count">2</span>');
    expect(plan).toContain('data-full="false"');
    expect(plan).toContain('data-zero="false"');
    expect(plan).not.toContain("2 / ");
    const menard = html.slice(html.indexOf('data-column="menard-lang"'), html.indexOf('data-column="empty"'));
    expect(menard).toContain('<span class="ov-strip-col-name">Menard Lang</span><span class="ov-strip-col-count">2 / 3</span>');
    expect(menard).toContain('data-full="true"');
    expect(menard).toContain('data-zero="false"');
    const empty = html.slice(html.indexOf('data-column="empty"'));
    expect(empty).toContain('<span class="ov-strip-col-name">Empty</span><span class="ov-strip-col-count">0</span>');
    expect(empty).toContain('data-zero="true"');
    expect(empty).toContain('data-full="false"');
    for (const removed of [".ov-col-", "ov-col-token", "ov-col-name", "ov-col-occ", "ov-column"]) {
      expect(html).not.toContain(removed);
    }
    const cells = html.slice(html.indexOf('<div class="ov-strip-cols">'), html.indexOf("</div></section>"));
    expect(cells).not.toContain("<a ");
    expect(html).not.toContain("∞");
  });

  test("strip column states colour and mark blocked, human, waiting, ok and idle from the server state", () => {
    const columns = [
      { id: "blocked-col", state: "blocked", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
      { id: "human-col", state: "human", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
      { id: "waiting-col", state: "waiting", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
      { id: "ok-col", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 },
      { id: "idle-col", state: "idle", wip: null, full: false, ready: 0, doing: 1, done: 0, published: 0 },
      { id: "missing-col", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
      { id: "unknown-col", state: "weird", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
    ];
    const snapshot = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [{
          id: "build",
          name: "build",
          project: "acme/tools",
          activity: "stalled",
          columns,
          cards: [card("c1", "idle-col", "running"), card("c2", "unknown-col", "failed")],
          seams: [],
        }],
      }],
    });
    const html = stripGroupsHTML(stripGroups(snapshot));
    for (const state of ["blocked", "human", "waiting", "ok", "idle"]) {
      expect(html).toContain(`data-state="${state}"`);
    }
    expect(html).toContain('data-column="blocked-col" data-state="blocked"');
    expect(html).toContain('data-column="human-col" data-state="human"');
    expect(html).toContain('data-column="waiting-col" data-state="waiting"');
    expect(html).toContain('data-column="ok-col" data-state="ok"');
    expect(html).toContain('data-column="idle-col" data-state="idle"');
    expect(html).toContain('data-column="missing-col" data-state="idle"');
    expect(html).toContain('data-column="unknown-col" data-state="idle"');
    expect(html.match(/ov-strip-col-mark/g)).toHaveLength(4);
    expect(html).toContain('data-column="blocked-col"');
    expect(html.slice(html.indexOf('data-column="idle-col"'), html.indexOf('data-column="missing-col"'))).not.toContain("ov-strip-col-mark");

    expect(html).toContain('<span class="ov-strip-col" data-project="acme/tools" data-board="build" data-column="ok-col" data-state="ok" data-full="false" data-zero="false">');
    expect(html).toContain('data-column="idle-col" data-state="idle" data-full="false" data-zero="false" aria-haspopup="dialog" aria-expanded="false" aria-label="Idle Col 1, idle, 1 card"');
    expect(html).toContain('data-column="unknown-col" data-state="idle" data-full="false" data-zero="true" aria-haspopup="dialog" aria-expanded="false" aria-label="Unknown Col 0, idle, 1 card"');
    expect(stripBoardHTML({ id: "b", name: "b", activity: "stalled", columns, cards: [], seams: [] }, "acme/tools")).toContain('data-state="idle"');
  });

  test("empty columns render without popover buttons and cards stay out of strips", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [
          {
            id: "build",
            name: "build",
            project: "acme/tools",
            activity: "working",
            columns: [
              { id: "full", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 },
              { id: "none", state: "idle", wip: 1, full: false, ready: 0, doing: 0, done: 0, published: 0 },
            ],
            cards: [card("c1", "full", "running")],
            seams: [],
          },
          { id: "bare", name: "bare", project: "acme/tools", activity: "working", columns: [], cards: [], seams: [] },
        ],
      }],
    });
    const html = stripGroupsHTML(stripGroups(snapshot));
    expect(html).toContain('<button type="button" class="ov-strip-col" data-project="acme/tools" data-board="build" data-column="full"');
    expect(html).toContain('class="ov-strip-col" data-project="acme/tools" data-board="build" data-column="full" data-state="ok" data-full="false" data-zero="false" aria-haspopup="dialog" aria-expanded="false"');
    expect(html).toContain('<span class="ov-strip-col" data-project="acme/tools" data-board="build" data-column="none"');
    expect(html).not.toContain('data-column="none" data-state="idle" data-full="false" data-zero="true" aria');
    expect(html).toContain('data-board="bare"');
    expect(html).toContain('<div class="ov-strip-cols"></div>');
    expect(html).not.toContain("ov-progress-card");
    expect(html).not.toContain('href="#card/');
    const bare = stripBoardHTML({ id: "", name: "bare", activity: "working", columns: [], cards: [], seams: [] }, "acme/tools");
    expect(bare).toContain('data-board="bare"');
    expect(bare).not.toContain("data-column=");
  });

  test("columnCards and columnPopoverHTML list a column's cards in snapshot order with compact lines", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p1",
        name: "acme/tools",
        boards: [
          board("build", "build", "acme/tools", sixVerbs(), {
            columns: [
              { id: "build", name: "build", state: "blocked", wip: 3, full: false, ready: 5, doing: 0, done: 0, published: 0 },
              { id: "empty", name: "empty", state: "idle", wip: null, full: false, ready: 0, doing: 0, done: 0, published: 0 },
            ],
          }),
          board("review", "review", "acme/tools", [
            card("dep2", "build", "waiting_on_dependency", {
              waiting_on: [
                { project: "acme/tools", board: "build", id: "d1", title: "Dep" },
                { project: "acme/tools", board: "build", id: "d2", title: "" },
                { project: "acme/tools", board: "build", id: "", title: "" },
                { project: "acme/tools", board: "build", id: "", title: "Ignored" },
              ],
            }),
            card("fail1", "build", "failed", { attempts: 1 }),
            card("kids0", "build", "delivering", { children_open: 0 }),
            card("mystery", "build", "paused", { title: "", step: "ignored" }),
          ], {
            columns: [{ id: "build", name: "build", state: "idle", wip: null, full: false, ready: 4, doing: 0, done: 0, published: 0 }],
          }),
        ],
      }],
    });
    const buildBoard = snapshot.projects[0].boards[0];
    expect(columnCards(buildBoard, "build").map((c: any) => c.id)).toEqual(["run", "dep", "seat", "human", "fail", "kids"]);
    expect(columnCards(buildBoard, "nope")).toEqual([]);
    expect(columnCards(null, "build")).toEqual([]);

    const pop = columnPopoverHTML(buildBoard, buildBoard.columns[0]);
    expect(pop).toContain('<div class="ov-col-pop-head"><span class="ov-col-pop-name">Build</span><span class="ov-col-pop-count">5 / 3</span></div>');
    expect(pop).toContain('<div class="ov-col-pop-list">');
    expect(pop.indexOf("Card run")).toBeLessThan(pop.indexOf("Card dep"));
    expect(pop.indexOf("Card dep")).toBeLessThan(pop.indexOf("Card seat"));
    expect(pop.indexOf("Card seat")).toBeLessThan(pop.indexOf("Card human"));
    expect(pop.indexOf("Card human")).toBeLessThan(pop.indexOf("Card fail"));
    expect(pop.indexOf("Card fail")).toBeLessThan(pop.indexOf("Card kids"));
    const rows = [...pop.matchAll(/<a class="ov-progress-card"[^>]*>.*?<\/a>/g)].map((m) => m[0]);
    expect(rows).toHaveLength(6);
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
    expect(find("kids")).toContain('<span class="ov-progress-verb ov-progress-verb-delivering">delivering</span>');
    expect(find("kids")).toContain('<span class="ov-progress-detail">2 open</span>');
    expect(pop).not.toContain("<button");
    expect(pop).not.toContain("log_tail");
    expect(pop).not.toContain("fast");
    expect(columnPopoverHTML(buildBoard, buildBoard.columns[1])).toBe("");
    expect(columnPopoverHTML(null, { id: "build" })).toBe("");

    const reviewBoard = snapshot.projects[0].boards[1];
    const pop2 = columnPopoverHTML(reviewBoard, reviewBoard.columns[0]);
    expect(pop2).toContain('<span class="ov-col-pop-count">4</span>');
    const find2 = (id: string) => pop2.slice(pop2.indexOf(`data-id="${id}"`), pop2.indexOf(`data-id="${id}"`) + 300);
    expect(find2("fail1")).toContain('<span class="ov-progress-detail">1 attempt</span>');
    expect(find2("kids0")).not.toContain("ov-progress-detail");
    expect(find2("dep2")).toContain('<span class="ov-progress-detail">Dep, d2, Ignored</span>');
    expect(find2("mystery")).toContain('<span class="ov-progress-verb ov-progress-verb-paused">paused</span>');
    expect(find2("mystery")).toContain('<span class="ov-progress-title">mystery</span>');
    expect(find2("mystery")).not.toContain("ov-progress-detail");
  });

  test("strip headings and cells escape owner, project, board, column and card text", () => {
    const snapshot = normalizeOverview({
      seats: { used: 1, agents: 2, projects: 1 },
      health: [{ kind: "pull_failed", project: "<proj>", board: "<board>", message: "<boom>" }],
      projects: [{
        id: "p",
        name: "<own>/<proj>",
        throughput: { closed_today: 1, days: [] },
        boards: [{
          id: "<board>",
          name: "<bname>",
          project: "<own>/<proj>",
          activity: "<activity>",
          columns: [{ id: "<col>", name: "<colname>", state: "<state>", wip: 1, full: true, ready: 1, doing: 0, done: 0, published: 0 }],
          cards: [card("<cid>", "<col>", "<verb>", { title: "<title>", step: "<step>", waiting_reason: "" })],
          seams: [],
        }],
      }],
    });
    const html = overviewShellHTML({ snapshot, now: 0, streamDisconnected: true });
    const pop = columnPopoverHTML(snapshot.projects[0].boards[0], snapshot.projects[0].boards[0].columns[0]);
    for (const raw of ["<own>", "<proj>", "<board>", "<bname>", "<activity>", "<col>", "<state>", "<cid>", "<title>", "<verb>", "<step>", "<boom>"]) {
      expect(html).not.toContain(raw);
      expect(pop).not.toContain(raw);
    }
    expect(html).toContain("&lt;own&gt;");
    expect(html).toContain("&lt;proj&gt;");
    expect(html).toContain("&lt;board&gt;");
    expect(html).toContain("&lt;bname&gt;");
    expect(html).toContain("&lt;activity&gt;");
    expect(html).toContain("&lt;col&gt;");
    expect(html).toContain("&lt;boom&gt;");
    expect(pop).toContain('href="#card/&lt;cid&gt;"');
    expect(pop).toContain('data-id="&lt;cid&gt;"');
    expect(pop).toContain('<span class="ov-progress-title">&lt;title&gt;</span>');
    expect(pop).toContain('<span class="ov-progress-verb ov-progress-verb-verb">&lt;verb&gt;</span>');
    expect(pop).toContain('data-project="&lt;own&gt;/&lt;proj&gt;"');
    expect(pop).toContain('data-board="&lt;board&gt;"');
    expect(html).toContain('data-state="idle"');
  });
});

describe("overview summary", () => {
  const snapshotWith = () => normalizeOverview({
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
        throughput: { closed_today: 5, days: [{ date: "2026-01-01", closed: 1 }] },
        boards: [],
      },
    ],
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
    expect(html).not.toContain("ov-progress");
  });

});

describe("overview cards in progress panel", () => {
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
    waiting_reason: "",
    children_open: 0,
    since: "2026-01-01T00:00:00Z",
    age_seconds: 61,
    last_run: null,
    ...extra,
  });
  const board = (id: string, name: string, project: string, cards: unknown[], extra: Record<string, unknown> = {}) => ({
    id,
    name,
    project,
    frozen: false,
    empty: cards.length === 0,
    activity: "working",
    columns: [],
    cards,
    seams: [],
    ...extra,
  });

  test("progressGroups nests boards with in-flow cards under owner and project", () => {
    const snapshot = {
      projects: [
        {
          id: "p1",
          name: "acme/tools",
          url: "https://github.com/acme/tools",
          boards: [
            board("active", "active", "acme/tools", [card("c1", "build", "running"), card("c2", "build", "failed")]),
            board("empty", "empty", "acme/tools", []),
          ],
        },
        { id: "p2", name: "zeta/empty", url: "", boards: [board("only", "only", "zeta/empty", [])] },
        { id: "p3", name: "acme/other", url: "https://github.com/acme/other", boards: [board("ideas", "ideas", "acme/other", [card("idea", "build", "delivering")])] },
        { id: "noboards", name: "acme/none", url: "", boards: [] },
        { id: "p4", name: "standalone", url: "", boards: [board("main", "main", "standalone", [card("s1", "build", "running")])] },
        { id: "p5", name: "/repo", url: "", boards: [board("main", "main", "/repo", [card("r1", "build", "running")])] },
        { id: "fallback", name: "", url: "", boards: [{ id: "", name: "named", project: "", frozen: true, empty: false, activity: "silent", columns: [], cards: [card("fb", "build", "running")], seams: [] }] },
      ],
    };
    const groups = progressGroups(snapshot);
    expect(groups.map((g: any) => g.owner)).toEqual(["acme", ""]);
    expect(groups[0].projects.map((p: any) => p.name)).toEqual(["acme/tools", "acme/other"]);
    expect(groups[0].projects.map((p: any) => p.label)).toEqual(["tools", "other"]);
    expect(groups[0].projects[0].boards.map((b: any) => b.id)).toEqual(["active"]);
    expect(groups[0].projects[0].boards[0].project).toBe("acme/tools");
    expect(groups[0].projects[0].boards[0].cards.map((c: any) => c.id)).toEqual(["c1", "c2"]);
    expect(groups.some((g: any) => g.projects.some((p: any) => p.id === "p2" || p.id === "noboards"))).toBe(false);
    expect(groups[1].projects.map((p: any) => p.name)).toEqual(["standalone", "/repo", ""]);
    expect(groups[1].projects.map((p: any) => p.label)).toEqual(["standalone", "/repo", "fallback"]);
    expect(groups[1].projects[2].boards[0]).toMatchObject({ id: "named", name: "named", project: "fallback" });
    expect(progressGroups(null)).toEqual([]);
    expect(progressGroups({ projects: [{ id: "p", name: "acme/empty", boards: [board("b", "b", "acme/empty", [])] }] })).toEqual([]);
  });

  test("progressHTML renders a header-less panel and stays empty without cards", () => {
    const loaded = normalizeOverview({
      attention: [{ project: "acme/tools", board: "build", card: "c1", title: "Card c1", verb: "awaiting_human", step: "review", attempts: 1, since: "2026-01-01T00:00:00Z", age_seconds: 61 }],
      seats: { used: 1, agents: 2, projects: 1 },
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [{
          id: "build",
          name: "build",
          project: "acme/tools",
          activity: "working",
          columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
          cards: [card("c1", "build", "running")],
          seams: [],
        }],
      }],
    });
    const html = overviewShellHTML({ snapshot: loaded, now: 0 });
    expect(html).toContain('<section class="ov-progress" aria-label="Cards in progress">');
    expect(html).not.toContain("ov-progress-head");
    expect(html).not.toContain("ov-progress-heading");
    expect(html).not.toContain("ov-progress-total");
    expect(html).toContain('<span class="ov-progress-count">1 card</span>');
    expect(html.indexOf("ov-attention-rail")).toBeLessThan(html.indexOf("ov-summary"));
    expect(html.indexOf("ov-summary")).toBeLessThan(html.indexOf("ov-strips"));
    expect(html.indexOf("ov-strips")).toBeLessThan(html.indexOf("ov-progress"));
    expect(progressHTML(loaded)).toContain('aria-label="Cards in progress"');
    expect(progressHTML(loaded)).not.toContain("ov-progress-head");
    expect(progressHTML(loaded)).not.toContain("ov-progress-heading");
    expect(progressHTML(loaded)).not.toContain("ov-progress-total");
    const two = {
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [
          board("b1", "b1", "acme/tools", [card("c1", "build", "running")]),
          board("b2", "b2", "acme/tools", [card("c2", "build", "running")]),
        ],
      }],
    };
    const twoHtml = progressHTML(two);
    expect(twoHtml).not.toContain("ov-progress-head");
    expect(twoHtml).not.toContain("ov-progress-total");
    expect(twoHtml.match(/ov-progress-count/g)).toHaveLength(2);
    expect(twoHtml).toContain('<span class="ov-progress-count">1 card</span>');
    expect(progressHTML({ projects: [{ id: "p", name: "acme/tools", boards: [board("b", "b", "acme/tools", [])] }] })).toBe("");
    expect(progressHTML(null)).toBe("");
    expect(overviewShellHTML({ snapshot: normalizeOverview({ projects: [{ id: "p", name: "acme/tools", boards: [board("b", "b", "acme/tools", [])] }] }) })).not.toContain("ov-progress");
    expect(overviewShellHTML({ loading: true })).not.toContain("ov-progress");
    expect(overviewShellHTML({ error: "bad" })).not.toContain("ov-progress");
    expect(overviewShellHTML({ snapshot: normalizeOverview({ projects: [] }) })).not.toContain("ov-progress");
  });

  test("progress rows order verb, column display name, title, detail and age", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [{
          id: "build",
          name: "build",
          project: "acme/tools",
          activity: "working",
          columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
          cards: [
            card("run", "build", "running", { step: "compile" }),
            card("lang", "menard-lang", "awaiting_human", { step: "review" }),
            card("fail", "build", "failed", { attempts: 3 }),
            card("dep", "build", "waiting_on_dependency", { waiting_reason: "cycle path", waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Ignored" }] }),
            card("dep2", "build", "waiting_on_dependency", { waiting_reason: "", waiting_on: [{ project: "acme/tools", board: "build", id: "d1", title: "Dep" }] }),
            card("kids", "build", "delivering", { children_open: 2 }),
            card("seat", "build", "waiting_for_seat", { step: "ignored" }),
          ],
          seams: [],
        }],
      }],
    });
    const html = progressHTML(snapshot);
    expect(html).toContain('<a class="ov-board-link" href="#board" data-project="acme/tools" data-board="build">build</a>');
    expect(html).toContain('<span class="ov-progress-count">7 cards</span>');
    const row = (id: string) => {
      const start = html.indexOf(`data-id="${id}"`);
      const open = html.lastIndexOf("<a ", start);
      const end = html.indexOf("</a>", start);
      return html.slice(open, end + 4);
    };
    const run = row("run");
    expect(run).toContain('href="#card/run" data-project="acme/tools" data-board="build" data-id="run" data-column="build"');
    const order = [
      'class="ov-progress-verb',
      'class="ov-progress-column">Build<',
      'class="ov-progress-title">Card run<',
      'class="ov-progress-tail"',
      'class="ov-progress-detail">compile<',
      'class="ov-progress-age">1m 01s<',
    ];
    for (let i = 1; i < order.length; i++) expect(run.indexOf(order[i - 1])).toBeLessThan(run.indexOf(order[i]));
    expect(run).toContain('</span></span></a>');
    expect(run.slice(run.indexOf('class="ov-progress-tail"'))).toBe(
      'class="ov-progress-tail"><span class="ov-progress-detail">compile</span><span class="ov-progress-age">1m 01s</span></span></a>',
    );
    expect(row("lang")).toContain('class="ov-progress-column">Menard Lang<');
    expect(row("lang")).toContain('<span class="ov-progress-tail"><span class="ov-progress-detail">review</span><span class="ov-progress-age">');
    expect(row("fail")).toContain('class="ov-progress-verb ov-progress-verb-failed">failed ×3<');
    expect(row("fail")).toContain('class="ov-progress-detail">3 attempts<');
    expect(row("dep")).toContain('class="ov-progress-detail">cycle path<');
    expect(row("dep2")).toContain('class="ov-progress-detail">Dep<');
    expect(row("kids")).toContain('class="ov-progress-detail">2 open<');
    const seatRow = row("seat");
    expect(seatRow).not.toContain("ov-progress-detail");
    expect(seatRow).toContain('<span class="ov-progress-tail"><span class="ov-progress-age">1m 01s</span></span></a>');
    expect(seatRow.indexOf('class="ov-progress-title"')).toBeLessThan(seatRow.indexOf('class="ov-progress-tail"'));
    const one = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [board("build", "build", "acme/tools", [card("only", "build", "running")])],
      }],
    });
    expect(progressHTML(one)).toContain('<span class="ov-progress-count">1 card</span>');
    expect(progressGroupHTML(progressGroups(one)[0])).toContain('<h3 class="ov-progress-owner">acme</h3>');
    const ownerless = normalizeOverview({ projects: [{ id: "p", name: "standalone", boards: [board("b", "b", "standalone", [card("x", "build", "running")])] }] });
    expect(progressGroupHTML(progressGroups(ownerless)[0])).not.toContain("<h3");
  });

  test("progress rows omit the column label for a missing column and popover rows never repeat it", () => {
    const missing = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [board("build", "build", "acme/tools", [card("c1", "", "running"), card("c2", "build", "running")])],
      }],
    });
    const html = progressHTML(missing);
    const missingRow = html.slice(html.indexOf('data-id="c1"'), html.indexOf('data-id="c2"'));
    expect(missingRow).toContain('data-column=""');
    expect(missingRow).not.toContain("ov-progress-column");
    expect(html).toContain('<span class="ov-progress-column">Build</span>');
    const boardWithColumns = normalizeOverview({
      projects: [{
        id: "p",
        name: "acme/tools",
        boards: [board("build", "build", "acme/tools", [card("c2", "build", "running")], {
          columns: [{ id: "build", name: "build", state: "ok", wip: null, full: false, ready: 1, doing: 0, done: 0, published: 0 }],
        })],
      }],
    });
    const pop = columnPopoverHTML(boardWithColumns.projects[0].boards[0], boardWithColumns.projects[0].boards[0].columns[0]);
    expect(pop).toContain("ov-progress-verb");
    expect(pop).toContain("ov-progress-title");
    expect(pop).toContain('<span class="ov-progress-tail"><span class="ov-progress-detail">');
    expect(pop.indexOf('class="ov-progress-title"')).toBeLessThan(pop.indexOf('class="ov-progress-tail"'));
    expect(pop).toContain('<span class="ov-progress-age">');
    expect(pop).not.toContain("ov-progress-column");
  });

  test("progress panel escapes owner, project, board, column and card text", () => {
    const snapshot = normalizeOverview({
      projects: [{
        id: "p",
        name: "<own>/<proj>",
        boards: [{
          id: "<board>",
          name: "<bname>",
          project: "<own>/<proj>",
          activity: "working",
          columns: [],
          cards: [card("<cid>", "<col>", "running", { title: "<title>", step: "<step>" })],
          seams: [],
        }],
      }],
    });
    const html = progressHTML(snapshot);
    for (const raw of ["<own>", "<proj>", "<board>", "<bname>", "<col>", "<cid>", "<title>", "<step>"]) {
      expect(html).not.toContain(raw);
    }
    expect(html).toContain('data-owner="&lt;own&gt;"');
    expect(html).toContain('<h3 class="ov-progress-owner">&lt;own&gt;</h3>');
    expect(html).toContain('<h4 class="ov-progress-project">&lt;proj&gt;</h4>');
    expect(html).toContain('data-board="&lt;board&gt;"');
    expect(html).toContain('>&lt;bname&gt;</a>');
    expect(html).toContain('data-column="&lt;col&gt;"');
    expect(html).toContain('<span class="ov-progress-column">&lt;col&gt;</span>');
    expect(html).toContain('<span class="ov-progress-title">&lt;title&gt;</span>');
    expect(html).toContain('<span class="ov-progress-detail">&lt;step&gt;</span>');
    expect(html.indexOf('class="ov-progress-verb')).toBeLessThan(html.indexOf('class="ov-progress-column'));
    expect(html.indexOf('class="ov-progress-column')).toBeLessThan(html.indexOf('class="ov-progress-title'));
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
    const html = stripGroupsHTML(stripGroups(snap));
    expect(html).not.toContain('href="#card/c1"');
    expect(html).toContain('data-project="acme/tools"');
    expect(html).toContain('data-board="review"');
    expect(html).toContain('class="ov-board-link" href="#board" data-project="acme/tools" data-board="review"');
    const pop = columnPopoverHTML(snap.projects[0].boards[0], snap.projects[0].boards[0].columns[0]);
    expect(pop).toContain('href="#card/c1"');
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
