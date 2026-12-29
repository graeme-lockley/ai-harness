import { describe, expect, test } from "bun:test";
import {
  normalizeOverview,
  overviewGlyph,
  overviewHash,
  overviewShellHTML,
  parseOverviewHash,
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
